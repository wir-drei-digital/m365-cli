package cli

import (
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/wir-drei-digital/m365-cli/internal/api"
	"github.com/wir-drei-digital/m365-cli/internal/dates"
	"github.com/wir-drei-digital/m365-cli/internal/refs"
	"github.com/wir-drei-digital/m365-cli/internal/tz"
)

// eventSelect is the narrow $select of calendar listings and of the reads
// before a change.
const eventSelect = "id,subject,start,end,isAllDay,location,organizer,attendees,isOrganizer,responseStatus,type,seriesMasterId,showAs,onlineMeeting,isCancelled"

// maxEventPages bounds how many nextLink pages one listing follows.
const maxEventPages = 20

// maxSearchEvents is how many events a search with words reads at most
// (pages of maxTop), before it filters them here.
const maxSearchEvents = maxEventPages * maxTop

// openEvents applies the guardrails for one calendar operation (before any
// network I/O), then resolves account, mailbox and, if given, an event ref.
func (a *app) openEvents(cmd *cobra.Command, what, class string, leaves bool, ref string) (*mailSession, string, error) {
	if err := a.checkRisk(cmd, what, class, leaves, a.currentAccount(cmd)); err != nil {
		return nil, "", err
	}
	return a.openCalendar(cmd, ref)
}

// openCalendar is openBox for events, without a guardrail check.
func (a *app) openCalendar(cmd *cobra.Command, ref string) (*mailSession, string, error) {
	s, id, err := a.openBox(cmd, ref, refs.KindEvent)
	if err != nil {
		return nil, "", err
	}
	s.calendar = true
	return s, id, nil
}

func addCalendarFlags(cmd *cobra.Command) {
	cmd.Flags().String("mailbox", "", "shared mailbox whose calendar to use: an alias from account.<name>.mailboxes, or its address")
	cmd.Flags().String("calendar", "", "a calendar by its name (default: the main calendar)")
}

// Graph shapes.

type graphAttendee struct {
	EmailAddress struct {
		Name    string `json:"name"`
		Address string `json:"address"`
	} `json:"emailAddress"`
	Type   string `json:"type"`
	Status struct {
		Response string `json:"response"`
	} `json:"status"`
}

type graphEvent struct {
	ID       string        `json:"id"`
	ETag     string        `json:"@odata.etag"`
	Subject  string        `json:"subject"`
	Start    graphDateTime `json:"start"`
	End      graphDateTime `json:"end"`
	IsAllDay bool          `json:"isAllDay"`
	Location struct {
		DisplayName string `json:"displayName"`
	} `json:"location"`
	Organizer      *graphAddress   `json:"organizer"`
	Attendees      []graphAttendee `json:"attendees"`
	IsOrganizer    bool            `json:"isOrganizer"`
	ResponseStatus struct {
		Response string `json:"response"`
	} `json:"responseStatus"`
	Type           string `json:"type"`
	SeriesMasterID string `json:"seriesMasterId"`
	ShowAs         string `json:"showAs"`
	OnlineMeeting  *struct {
		JoinURL string `json:"joinUrl"`
	} `json:"onlineMeeting"`
	IsCancelled bool `json:"isCancelled"`
}

// attendeeView is an attendee in --json output.
type attendeeView struct {
	Name     string `json:"name"`
	Address  string `json:"address"`
	Type     string `json:"type"`
	Response string `json:"response"`
}

// eventView is an event in --json output (schema_version 1). Times are RFC
// 3339 in the configured timezone; all-day events run from midnight to the
// midnight after the last day.
type eventView struct {
	Ref              string         `json:"ref"`
	ID               string         `json:"id"`
	Account          string         `json:"account,omitempty"`
	Mailbox          string         `json:"mailbox,omitempty"`
	Subject          string         `json:"subject"`
	Start            string         `json:"start"`
	End              string         `json:"end"`
	AllDay           bool           `json:"all_day"`
	Location         string         `json:"location"`
	Organizer        string         `json:"organizer"`
	Attendees        []attendeeView `json:"attendees"`
	IsOrganizer      bool           `json:"is_organizer"`
	Response         string         `json:"response"`
	Type             string         `json:"type"`
	SeriesMasterID   string         `json:"series_master_id"`
	ShowAs           string         `json:"show_as"`
	OnlineMeetingURL string         `json:"online_meeting_url"`
	Cancelled        bool           `json:"cancelled"`
	ETag             string         `json:"etag"`

	start, end time.Time
}

func (s *mailSession) eventView(ref string, e graphEvent) eventView {
	loc := s.a.location()
	v := eventView{
		Ref: ref, ID: e.ID, Account: s.t.name, Mailbox: s.mb.alias, Subject: e.Subject, AllDay: e.IsAllDay,
		Location: e.Location.DisplayName, Attendees: []attendeeView{}, IsOrganizer: e.IsOrganizer,
		Response: e.ResponseStatus.Response, Type: e.Type, SeriesMasterID: e.SeriesMasterID, ShowAs: e.ShowAs,
		Cancelled: e.IsCancelled, ETag: e.ETag,
	}
	if e.Organizer != nil {
		v.Organizer = formatAddress(*e.Organizer)
	}
	for _, at := range e.Attendees {
		v.Attendees = append(v.Attendees, attendeeView{Name: at.EmailAddress.Name, Address: at.EmailAddress.Address,
			Type: at.Type, Response: at.Status.Response})
	}
	if e.OnlineMeeting != nil {
		v.OnlineMeetingURL = e.OnlineMeeting.JoinURL
	}
	if t, ok := parseGraphTime(e.Start, loc); ok {
		v.start = t.In(loc)
		v.Start = v.start.Format(time.RFC3339)
	}
	if t, ok := parseGraphTime(e.End, loc); ok {
		v.end = t.In(loc)
		v.End = v.end.Format(time.RFC3339)
	}
	return v
}

// facts reads what the class of a change depends on.
func (s *mailSession) facts(e graphEvent) eventFacts {
	own := s.mb.address
	if own == "" && s.t.acct != nil {
		own = s.t.acct.Login
	}
	org := ""
	if e.Organizer != nil {
		org = e.Organizer.EmailAddress.Address
	}
	var addrs []string
	for _, at := range e.Attendees {
		addrs = append(addrs, at.EmailAddress.Address)
	}
	return eventFacts{isOrganizer: e.IsOrganizer, cancelled: e.IsCancelled, others: hasOthers(e.IsOrganizer, org, addrs, own)}
}

func eventPath(id string) string { return "/events/" + url.PathEscape(id) }

// deleteCheckSelect is what the read right before a delete needs: the etag
// (always returned) and the fields of the class decision.
const deleteCheckSelect = "id,attendees,organizer,isOrganizer,isCancelled,type"

// getEvent reads one event with the fields the class decision needs.
func (s *mailSession) getEvent(id string) (graphEvent, error) {
	return s.getEventSelect(id, eventSelect)
}

func (s *mailSession) getEventSelect(id, sel string) (graphEvent, error) {
	var e graphEvent
	resp, err := s.do("GET", eventPath(id), url.Values{"$select": {sel}}, nil)
	if err != nil {
		return e, err
	}
	if err := s.decode(resp, "GET event", &e); err != nil {
		return e, err
	}
	if !validID(e.ID) {
		return e, api.New(api.KindServer, s.a.t("event.bad_id"))
	}
	return e, nil
}

// resolveCalendar finds a calendar by its name among the mailbox's
// calendars. Names come from the mailbox and stay out of errors.
func (s *mailSession) resolveCalendar(name string) (string, error) {
	resp, err := s.do("GET", "/calendars", url.Values{"$select": {"id,name"}, "$top": {"100"}}, nil)
	if err != nil {
		return "", err
	}
	var list struct {
		Value []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"value"`
	}
	if err := s.decode(resp, "GET calendars", &list); err != nil {
		return "", err
	}
	var hits []string
	for _, c := range list.Value {
		if strings.EqualFold(strings.TrimSpace(c.Name), strings.TrimSpace(name)) {
			hits = append(hits, c.ID)
		}
	}
	switch len(hits) {
	case 0:
		return "", api.New(api.KindUsage, s.a.t("event.no_calendar", name))
	case 1:
		if !validID(hits[0]) {
			return "", api.New(api.KindServer, s.a.t("event.bad_id"))
		}
		return hits[0], nil
	}
	return "", api.New(api.KindUsage, s.a.t("event.ambiguous_calendar", name, len(hits)))
}

// calendarBase is the path events of --calendar (or the main calendar) live
// under: "" or /calendars/<id>.
func (s *mailSession) calendarBase(cmd *cobra.Command) (string, error) {
	name := flagString(cmd, "calendar")
	if strings.TrimSpace(name) == "" {
		return "", nil
	}
	id, err := s.resolveCalendar(name)
	if err != nil {
		return "", err
	}
	return "/calendars/" + url.PathEscape(id), nil
}

// nextQuery takes the query of an @odata.nextLink. Only the query is used:
// the request goes to the configured base and path, never to the host the
// link names.
func nextQuery(link string) (url.Values, bool) {
	u, err := url.Parse(link)
	if err != nil {
		return nil, false
	}
	q, err := url.ParseQuery(u.RawQuery)
	if err != nil || len(q) == 0 {
		return nil, false
	}
	return q, true
}

// collectEvents reads a calendarView up to limit events, following
// nextLink. complete is false when more remain.
func (s *mailSession) collectEvents(path string, q url.Values, limit int) (evs []graphEvent, complete bool, err error) {
	for page := 1; ; page++ {
		resp, err := s.do("GET", path, q, nil)
		if err != nil {
			return nil, false, err
		}
		var list struct {
			Value    []graphEvent `json:"value"`
			NextLink string       `json:"@odata.nextLink"`
		}
		if err := s.decode(resp, "GET calendarView", &list); err != nil {
			return nil, false, err
		}
		evs = append(evs, list.Value...)
		if len(evs) > limit {
			return evs[:limit], false, nil
		}
		if list.NextLink == "" {
			return evs, true, nil
		}
		if len(evs) == limit || page >= maxEventPages {
			return evs, false, nil
		}
		if q, err = nextQueryErr(s.a, list.NextLink); err != nil {
			return nil, false, err
		}
	}
}

func nextQueryErr(a *app, link string) (url.Values, error) {
	q, ok := nextQuery(link)
	if !ok {
		return nil, api.New(api.KindServer, a.t("event.bad_next_link"))
	}
	return q, nil
}

// searchHits keeps the events that match words, at most top of them.
// read says whether the whole range was read; reason is the message key
// when the result is partial: the search cap was reached, or there are more
// hits than top.
func searchHits(evs []graphEvent, words []string, top int, read bool) (hits []graphEvent, complete bool, reason string) {
	for _, e := range evs {
		if matchesWords(words, e.Subject, e.Location.DisplayName) {
			hits = append(hits, e)
		}
	}
	complete = read
	if !read {
		reason = "event.incomplete_search"
	}
	if len(hits) > top {
		hits, complete = hits[:top], false
		if reason == "" {
			reason = "event.incomplete_hits"
		}
	}
	return hits, complete, reason
}

// listEvents is today, week and events.
func (a *app) listEvents(cmd *cobra.Command, name string, rng dayRange, words []string, showEmpty bool) error {
	spec := lookupSpec(name)
	top := flagInt(cmd, "top")
	if err := checkTop(a, top); err != nil {
		return err
	}
	s, _, err := a.openEvents(cmd, spec.Command, spec.Class, spec.LeavesMailbox, "")
	if err != nil {
		return err
	}
	base, err := s.calendarBase(cmd)
	if err != nil {
		return err
	}
	// Without words a listing reads --top events. Words are matched here,
	// so a search reads the whole range (up to maxSearchEvents) and then
	// keeps --top of the hits.
	limit, page := top, top
	if len(words) > 0 {
		limit, page = maxSearchEvents, maxTop
	}
	q := url.Values{
		"startDateTime": {utcParam(rng.from)},
		"endDateTime":   {utcParam(rng.to)},
		"$select":       {eventSelect},
		"$orderby":      {"start/dateTime"},
		"$top":          {strconv.Itoa(page)},
	}
	evs, complete, err := s.collectEvents(base+"/calendarView", q, limit)
	if err != nil {
		return err
	}
	incomplete := ""
	if !complete {
		incomplete = a.t("event.incomplete", top)
	}
	if len(words) > 0 {
		var reason string
		evs, complete, reason = searchHits(evs, words, top, complete)
		switch reason {
		case "event.incomplete_search":
			incomplete = a.t(reason, maxSearchEvents)
		case "event.incomplete_hits":
			incomplete = a.t(reason, top)
		}
	}
	ids := make([]string, len(evs))
	for i, e := range evs {
		ids[i] = e.ID
	}
	rs, err := s.assign(ids)
	if err != nil {
		return err
	}
	views := make([]eventView, len(evs))
	for i, e := range evs {
		views[i] = s.eventView(rs[i], e)
	}
	if err := s.printEvents(cmd, rng, views, showEmpty, complete); err != nil {
		return err
	}
	if !complete {
		return api.New(api.KindIncomplete, incomplete)
	}
	return nil
}

func (s *mailSession) printEvents(cmd *cobra.Command, rng dayRange, views []eventView, showEmpty, complete bool) error {
	a := s.a
	cal := flagString(cmd, "calendar")
	if wantJSON(cmd) {
		return a.printJSON(struct {
			Account  string      `json:"account,omitempty"`
			Mailbox  string      `json:"mailbox,omitempty"`
			Calendar string      `json:"calendar,omitempty"`
			From     string      `json:"from"`
			To       string      `json:"to"`
			Events   []eventView `json:"events"`
			Complete bool        `json:"complete"`
		}{s.t.name, s.mb.alias, cal, rng.from.Format(time.RFC3339), rng.to.Format(time.RFC3339), views, complete})
	}
	head := s.ns.Name()
	if s.mb.address != "" {
		head += " · " + s.mb.address
	}
	if cal != "" {
		head += " · " + cal
	}
	head += " · " + a.t("event.range", a.dayLabel(rng.from), a.dayLabel(rng.to.AddDate(0, 0, -1)))
	a.println("%s", head)
	if len(views) == 0 {
		a.println("  %s", a.t("event.none"))
	}
	loc := a.location()
	spans := make([]span, len(views))
	for i, v := range views {
		spans[i] = span{start: v.start, end: v.end, allDay: v.AllDay}
	}
	today := midnight(a.clock().In(loc))
	for _, g := range groupByDay(spans, rng, loc) {
		if len(g.items) == 0 && (!showEmpty || len(views) == 0) {
			continue
		}
		a.println("")
		a.println("%s", a.relativeDay(g.day, today))
		if len(g.items) == 0 {
			a.println("  %s", a.t("event.none_day"))
		}
		for _, it := range g.items {
			a.println("%s", a.eventLine(views[it.idx], g.day, it.cont))
		}
	}
	if !complete {
		a.println("  %s", a.t("event.more"))
	}
	if len(views) > 0 {
		a.println("")
		a.println("%s", a.t("event.list_hint"))
	}
	return nil
}

// Display helpers.

func (a *app) weekday(t time.Time) string { return a.weekdayName(t.Weekday()) }

func (a *app) weekdayName(wd time.Weekday) string {
	names, ok := weekdayNames[a.lang]
	if !ok {
		names = weekdayNames["en"]
	}
	return names[wd]
}

// dayLabel is "Mon 30.11.2026".
func (a *app) dayLabel(t time.Time) string { return a.weekday(t) + " " + t.Format("02.01.2006") }

// shortDay is "Mon 30.11.".
func (a *app) shortDay(t time.Time) string { return a.weekday(t) + " " + t.Format("02.01.") }

// relativeDay is "today, Mon 30.11.2026", "tomorrow, …" or the plain label.
func (a *app) relativeDay(day, today time.Time) string {
	switch daysBetween(today, day) {
	case 0:
		return a.t("event.today", a.dayLabel(day))
	case 1:
		return a.t("event.tomorrow", a.dayLabel(day))
	}
	return a.dayLabel(day)
}

// whenLabel is the time column of an event shown on day: "14:00-15:00",
// "all day", or with dates where the event starts or ends on another day.
func (a *app) whenLabel(v eventView, day time.Time) string {
	if v.start.IsZero() || v.end.IsZero() {
		return "?"
	}
	if v.AllDay {
		last := v.end.AddDate(0, 0, -1)
		if daysBetween(v.start, last) <= 0 {
			return a.t("event.all_day")
		}
		return a.t("event.all_day_until", a.shortDay(last))
	}
	start := v.start.Format("15:04")
	if daysBetween(day, v.start) != 0 {
		start = a.shortDay(v.start) + " " + start
	}
	end := v.end.Format("15:04")
	if daysBetween(v.start, v.end) != 0 {
		end = a.shortDay(v.end) + " " + end
	}
	return start + "-" + end
}

var responseKeys = map[string]string{
	"accepted": "event.r_accepted", "tentativelyAccepted": "event.r_tentative", "declined": "event.r_declined",
	"notResponded": "event.r_open", "none": "event.r_open", "": "event.r_open",
}

// eventLine is one event in text output.
func (a *app) eventLine(v eventView, day time.Time, cont bool) string {
	subj := v.Subject
	if subj == "" {
		subj = a.t("mail.no_subject")
	}
	parts := []string{subj}
	if v.Location != "" {
		parts = append(parts, v.Location)
	}
	if v.Type == "occurrence" || v.Type == "exception" || v.Type == "seriesMaster" {
		parts = append(parts, a.t("event.series"))
	}
	if v.Cancelled {
		parts = append(parts, a.t("event.cancelled"))
	}
	if !v.IsOrganizer {
		if k, ok := responseKeys[v.Response]; ok {
			parts = append(parts, a.t(k))
		}
	}
	if v.OnlineMeetingURL != "" {
		parts = append(parts, a.t("event.online"))
	}
	if cont {
		parts = append(parts, a.t("event.continues"))
	}
	return fmt.Sprintf("  %-11s  %s  %s", a.whenLabel(v, day), v.Ref, strings.Join(parts, " · "))
}

// Commands.

func addListFlags(cmd *cobra.Command) {
	addCalendarFlags(cmd)
	cmd.Flags().Int("top", maxTop, fmt.Sprintf("how many events at most (at most %d)", maxTop))
}

func (a *app) todayCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "today",
		Short: lookupSpec("today").Summary,
		Long: "Events today and tomorrow, grouped by day; days without events are shown too.\n" +
			"Series show as their single occurrences. Events get refs such as work/e3.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.listEvents(cmd, "today", newDayRange(a.clock().In(a.location()), 2), nil, true)
		},
	}
	addListFlags(cmd)
	return cmd
}

func (a *app) weekCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "week",
		Short: lookupSpec("week").Summary,
		Long:  "Events of the next seven days from today, grouped by day.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.listEvents(cmd, "week", newDayRange(a.clock().In(a.location()), 7), nil, false)
		},
	}
	addListFlags(cmd)
	return cmd
}

func (a *app) eventsCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "events [words...]",
		Short: lookupSpec("events").Summary,
		Long: "Events in a range of days, grouped by day. Without --from the range starts today;\n" +
			"with words it starts 14 days back. --to is the last day; without --to or --days the\n" +
			"range is 7 days, with words 100 days (the most). Words match subject and location.\n" +
			"Dates: today, tomorrow, monday, next week, +3, -7, 2026-12-01, 1.12. (also German).",
		RunE: func(cmd *cobra.Command, args []string) error {
			loc := a.location()
			var words []string
			for _, w := range args {
				words = append(words, strings.Fields(w)...)
			}
			rng, err := a.eventRange(rangeInput{
				from: flagString(cmd, "from"), to: flagString(cmd, "to"),
				days: flagInt(cmd, "days"), daysSet: cmd.Flags().Changed("days"), search: len(words) > 0,
			}, a.clock(), loc)
			if err != nil {
				return err
			}
			return a.listEvents(cmd, "events", rng, words, false)
		},
	}
	cmd.Flags().String("from", "", "first day (default: today)")
	cmd.Flags().String("to", "", "last day")
	cmd.Flags().Int("days", 0, fmt.Sprintf("number of days from --from (at most %d)", maxRangeDays))
	addListFlags(cmd)
	return cmd
}

// Free/busy.

type graphSchedule struct {
	ScheduleID       string `json:"scheduleId"`
	AvailabilityView string `json:"availabilityView"`
	ScheduleItems    []struct {
		Status string        `json:"status"`
		Start  graphDateTime `json:"start"`
		End    graphDateTime `json:"end"`
	} `json:"scheduleItems"`
	WorkingHours *struct {
		DaysOfWeek []string `json:"daysOfWeek"`
		StartTime  string   `json:"startTime"`
		EndTime    string   `json:"endTime"`
		TimeZone   struct {
			Name string `json:"name"`
		} `json:"timeZone"`
	} `json:"workingHours"`
	Error *struct {
		Message      string `json:"message"`
		ResponseCode string `json:"responseCode"`
	} `json:"error"`
}

type blockView struct {
	Start  string `json:"start"`
	End    string `json:"end"`
	Status string `json:"status,omitempty"`
}

type workingHoursView struct {
	Days     []string `json:"days"`
	Start    string   `json:"start"`
	End      string   `json:"end"`
	TimeZone string   `json:"time_zone"`
}

type scheduleView struct {
	User             string            `json:"user"`
	Busy             []blockView       `json:"busy"`
	Free             []blockView       `json:"free"`
	WorkingHours     *workingHoursView `json:"working_hours"`
	AvailabilityView string            `json:"availability_view"`
	Error            string            `json:"error,omitempty"`

	busy, free []busyBlock
	// workZone is the working hours' zone when its offset differs from the
	// configured zone's, for the text output.
	workZone string
}

// schedule turns one getSchedule answer into busy blocks (scheduleItems,
// else availabilityView) and free gaps within working hours.
func (a *app) schedule(g graphSchedule, from, to time.Time, interval time.Duration) scheduleView {
	loc := a.location()
	v := scheduleView{User: g.ScheduleID, Busy: []blockView{}, Free: []blockView{}, AvailabilityView: g.AvailabilityView}
	if g.Error != nil {
		v.Error = strings.TrimSpace(g.Error.ResponseCode + " " + g.Error.Message)
		return v
	}
	var items []busyBlock
	for _, it := range g.ScheduleItems {
		s, ok1 := parseGraphTime(it.Start, loc)
		e, ok2 := parseGraphTime(it.End, loc)
		if ok1 && ok2 {
			items = append(items, busyBlock{start: s.In(loc), end: e.In(loc), status: it.Status})
		}
	}
	if len(g.ScheduleItems) > 0 {
		v.busy = mergeBusy(items)
	} else {
		v.busy = busyFromView(g.AvailabilityView, from, interval)
	}
	if wh := g.WorkingHours; wh != nil {
		st, ok1 := parseClock(wh.StartTime)
		en, ok2 := parseClock(wh.EndTime)
		if ok1 && ok2 && en > st && len(wh.DaysOfWeek) > 0 {
			// Graph names the zone the Windows way ("W. Europe Standard
			// Time", measured); a custom zone without a usable name falls
			// back to the configured zone.
			wloc, _ := tz.Location(wh.TimeZone.Name, loc)
			w := workingHours{days: map[time.Weekday]bool{}, start: st, end: en, loc: wloc}
			for _, d := range wh.DaysOfWeek {
				if wd, ok := weekdayByName[strings.ToLower(d)]; ok {
					w.days[wd] = true
				}
			}
			v.free = freeGaps(v.busy, w, from, to)
			_, off1 := from.In(wloc).Zone()
			_, off2 := from.In(loc).Zone()
			if off1 != off2 {
				v.workZone = wloc.String()
			}
			v.WorkingHours = &workingHoursView{Days: wh.DaysOfWeek, Start: fmtClock(st), End: fmtClock(en), TimeZone: wh.TimeZone.Name}
		}
	}
	for _, b := range v.busy {
		v.Busy = append(v.Busy, blockView{b.start.In(loc).Format(time.RFC3339), b.end.In(loc).Format(time.RFC3339), b.status})
	}
	for _, b := range v.free {
		v.Free = append(v.Free, blockView{Start: b.start.In(loc).Format(time.RFC3339), End: b.end.In(loc).Format(time.RFC3339)})
	}
	return v
}

func fmtClock(d time.Duration) string {
	return fmt.Sprintf("%02d:%02d", int(d.Hours()), int(d.Minutes())%60)
}

var statusKeys = map[string]string{
	"busy": "event.s_busy", "tentative": "event.s_tentative", "oof": "event.s_oof",
	"workingElsewhere": "event.s_elsewhere", "free": "event.s_free",
}

func (a *app) blockLine(b busyBlock) string {
	loc := a.location()
	s, e := b.start.In(loc), b.end.In(loc)
	end := e.Format("15:04")
	if daysBetween(s, e) != 0 {
		end = a.shortDay(e) + " " + end
	}
	label := b.status
	if k, ok := statusKeys[b.status]; ok {
		label = a.t(k)
	}
	return fmt.Sprintf("  %s %s-%s  %s", a.shortDay(s), s.Format("15:04"), end, label)
}

func (a *app) freebusyCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "freebusy --user <addr> --from <date> --to <date>",
		Short: lookupSpec("freebusy").Summary,
		Long: "Busy times of up to 20 people, and their free times within working hours when\n" +
			"Microsoft reports them. --from and --to take a day (from its start, to its end) or a\n" +
			"day and time; at most 100 days. --interval is the resolution in minutes (default 30).",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			spec := lookupSpec("freebusy")
			list, err := parseRecipients(flagStrings(cmd, "user"))
			if err != nil {
				return api.New(api.KindUsage, a.t("mail.bad_recipient", "--user"))
			}
			if len(list) == 0 || len(list) > maxFreeBusyUsers {
				return api.New(api.KindUsage, a.t("event.bad_users", len(list), maxFreeBusyUsers))
			}
			interval := flagInt(cmd, "interval")
			if interval < minInterval || interval > maxInterval {
				return api.New(api.KindUsage, a.t("event.bad_interval", interval, minInterval, maxInterval))
			}
			from, to, err := a.freebusyRange(flagString(cmd, "from"), flagString(cmd, "to"))
			if err != nil {
				return err
			}
			s, _, err := a.openEvents(cmd, spec.Command, spec.Class, spec.LeavesMailbox, "")
			if err != nil {
				return err
			}
			users := make([]string, len(list))
			for i, u := range list {
				users[i] = u.Address
			}
			resp, err := s.do("POST", "/calendar/getSchedule", nil, map[string]any{
				"schedules":                users,
				"startTime":                toGraphTime(from.UTC(), "UTC"),
				"endTime":                  toGraphTime(to.UTC(), "UTC"),
				"availabilityViewInterval": interval,
			})
			if err != nil {
				return err
			}
			var out struct {
				Value []graphSchedule `json:"value"`
			}
			if err := s.decode(resp, "POST getSchedule", &out); err != nil {
				return err
			}
			views := []scheduleView{}
			for _, g := range out.Value {
				views = append(views, a.schedule(g, from, to, time.Duration(interval)*time.Minute))
			}
			if wantJSON(cmd) {
				return a.printJSON(struct {
					From      string         `json:"from"`
					To        string         `json:"to"`
					Interval  int            `json:"interval"`
					Schedules []scheduleView `json:"schedules"`
				}{from.Format(time.RFC3339), to.Format(time.RFC3339), interval, views})
			}
			a.println("%s", a.t("event.freebusy_head", a.shortDay(from)+" "+from.Format("15:04"), a.shortDay(to)+" "+to.Format("15:04")))
			for _, v := range views {
				a.println("")
				head := v.User
				if v.WorkingHours != nil {
					var days []string
					for _, d := range v.WorkingHours.Days {
						if wd, ok := weekdayByName[strings.ToLower(d)]; ok {
							days = append(days, a.weekdayName(wd))
						}
					}
					head += " · " + a.t("event.working_hours", strings.Join(days, ","), v.WorkingHours.Start, v.WorkingHours.End)
					if v.workZone != "" {
						head += " " + v.workZone
					}
				}
				a.println("%s", head)
				if v.Error != "" {
					a.println("  %s", a.t("event.no_schedule", v.Error))
					continue
				}
				blocks := append(append([]busyBlock(nil), v.busy...), v.free...)
				sort.SliceStable(blocks, func(i, j int) bool { return blocks[i].start.Before(blocks[j].start) })
				if len(blocks) == 0 {
					a.println("  %s", a.t("event.all_free"))
				}
				for _, b := range blocks {
					a.println("%s", a.blockLine(b))
				}
			}
			return nil
		},
	}
	cmd.Flags().StringArray("user", nil, "a person's address (repeatable, at most 20)")
	cmd.Flags().String("from", "", "start: a day, or a day and time")
	cmd.Flags().String("to", "", "end: a day (until its end), or a day and time")
	cmd.Flags().Int("interval", defaultInterval, "resolution in minutes (5 to 1440)")
	cmd.Flags().String("mailbox", "", "ask as this shared mailbox: an alias from account.<name>.mailboxes, or its address")
	return cmd
}

// freebusyRange reads --from and --to: a day means its start (--from) or
// its end (--to); at most maxRangeDays.
func (a *app) freebusyRange(fromArg, toArg string) (time.Time, time.Time, error) {
	if fromArg == "" || toArg == "" {
		return time.Time{}, time.Time{}, api.New(api.KindUsage, a.t("event.need_from_to"))
	}
	now, loc := a.clock(), a.location()
	f, err := dates.Parse(fromArg, now, loc)
	if err != nil {
		return time.Time{}, time.Time{}, api.New(api.KindUsage, a.t("mail.bad_date", fromArg))
	}
	t, err := dates.Parse(toArg, now, loc)
	if err != nil {
		return time.Time{}, time.Time{}, api.New(api.KindUsage, a.t("mail.bad_date", toArg))
	}
	to := t.Time
	if !t.HasTime {
		to = midnight(to).AddDate(0, 0, 1)
	}
	if !to.After(f.Time) {
		return time.Time{}, time.Time{}, api.New(api.KindUsage, a.t("event.end_before_start"))
	}
	if to.After(f.Time.AddDate(0, 0, maxRangeDays)) {
		return time.Time{}, time.Time{}, api.New(api.KindUsage, a.t("event.bad_range", daysBetween(f.Time, to), maxRangeDays))
	}
	return f.Time, to, nil
}

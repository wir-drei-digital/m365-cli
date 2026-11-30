package cli

import (
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/wir-drei-digital/m365-cli/internal/api"
	"github.com/wir-drei-digital/m365-cli/internal/dates"
	"github.com/wir-drei-digital/m365-cli/internal/tz"
)

// This file holds the pure helpers of the calendar, contacts and people
// commands; calendar_test.go covers them with tables.

// Limits of the calendar commands (spec: Limits).
const (
	maxRangeDays      = 100
	maxFreeBusyUsers  = 20
	defaultInterval   = 30
	minInterval       = 5
	maxInterval       = 1440
	maxEventDuration  = 14 * 24 * time.Hour
	defaultEventHours = time.Hour
	// searchBackDays: events with words and without --from look this far
	// back, and maxRangeDays in total.
	searchBackDays = 14
)

// dayRange is [from, to) between two local midnights.
type dayRange struct {
	from, to time.Time
	days     int
}

func midnight(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, t.Location())
}

// daysBetween counts calendar days from a to b, both read in their own
// location, independent of daylight saving.
func daysBetween(a, b time.Time) int {
	ay, am, ad := a.Date()
	by, bm, bd := b.Date()
	ua := time.Date(ay, am, ad, 0, 0, 0, 0, time.UTC)
	ub := time.Date(by, bm, bd, 0, 0, 0, 0, time.UTC)
	return int(ub.Sub(ua).Hours() / 24)
}

// newDayRange is days whole days from the local midnight of first. Days
// added with AddDate keep midnight across daylight saving changes, so a
// range may be 23 or 25 hours longer or shorter than days*24h.
func newDayRange(first time.Time, days int) dayRange {
	f := midnight(first)
	return dayRange{from: f, to: f.AddDate(0, 0, days), days: days}
}

// rangeInput is what the listing commands read from their flags.
type rangeInput struct {
	from, to string
	days     int
	daysSet  bool
	search   bool // words were given
}

// eventRange computes the listing range. Without --from it starts today
// (with search words searchBackDays earlier); --to names the last day
// (inclusive); without --to or --days it covers 7 days, with search words
// maxRangeDays. More than maxRangeDays is a usage error.
func (a *app) eventRange(in rangeInput, now time.Time, loc *time.Location) (dayRange, error) {
	today := midnight(now.In(loc))
	first := today
	if in.from != "" {
		r, err := dates.Parse(in.from, now, loc)
		if err != nil {
			return dayRange{}, api.New(api.KindUsage, a.t("mail.bad_date", in.from))
		}
		first = midnight(r.Time)
	} else if in.search {
		first = today.AddDate(0, 0, -searchBackDays)
	}
	days := 7
	switch {
	case in.to != "" && in.daysSet:
		return dayRange{}, api.New(api.KindUsage, a.t("event.to_and_days"))
	case in.to != "":
		r, err := dates.Parse(in.to, now, loc)
		if err != nil {
			return dayRange{}, api.New(api.KindUsage, a.t("mail.bad_date", in.to))
		}
		days = daysBetween(first, r.Time) + 1
	case in.daysSet:
		days = in.days
	case in.search && in.from == "":
		days = maxRangeDays
	}
	if days < 1 || days > maxRangeDays {
		return dayRange{}, api.New(api.KindUsage, a.t("event.bad_range", days, maxRangeDays))
	}
	return newDayRange(first, days), nil
}

// utcParam formats a time for startDateTime/endDateTime.
func utcParam(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05Z") }

// graphDateTime is Graph's dateTimeTimeZone.
type graphDateTime struct {
	DateTime string `json:"dateTime"`
	TimeZone string `json:"timeZone"`
}

// parseGraphTime reads a dateTimeTimeZone. Graph answers in the zone of
// the Prefer header (measured: YYYY-MM-DDThh:mm:ss.fffffff); a Windows zone
// name is mapped through CLDR, and a name neither knows falls back to
// fallback.
func parseGraphTime(g graphDateTime, fallback *time.Location) (time.Time, bool) {
	loc, _ := tz.Location(g.TimeZone, fallback)
	s := strings.TrimSuffix(strings.TrimSpace(g.DateTime), "Z")
	for _, layout := range []string{"2006-01-02T15:04:05.9999999", "2006-01-02T15:04:05", "2006-01-02T15:04"} {
		if t, err := time.ParseInLocation(layout, s, loc); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// toGraphTime writes a local time as dateTimeTimeZone in zone.
func toGraphTime(t time.Time, zone string) graphDateTime {
	return graphDateTime{DateTime: t.Format("2006-01-02T15:04:05"), TimeZone: zone}
}

var (
	clockDurRe = regexp.MustCompile(`^(\d{1,3}):(\d{2})$`)
	unitDurRe  = regexp.MustCompile(`^(?:(\d+(?:\.\d+)?)(?:h|std|hours?|stunden?))?(?:(\d+)(?:m|min|minutes?|minuten?))?$`)
)

// parseDuration reads 1h, 90m, 1h30m, 1.5h, 1:30 or a plain number of
// minutes; between one minute and 14 days.
func parseDuration(s string) (time.Duration, bool) {
	raw := strings.ReplaceAll(strings.ToLower(strings.TrimSpace(s)), " ", "")
	raw = strings.ReplaceAll(raw, ",", ".")
	var d time.Duration
	switch {
	case raw == "":
		return 0, false
	case clockDurRe.MatchString(raw):
		m := clockDurRe.FindStringSubmatch(raw)
		h, _ := strconv.Atoi(m[1])
		mi, _ := strconv.Atoi(m[2])
		if mi > 59 {
			return 0, false
		}
		d = time.Duration(h)*time.Hour + time.Duration(mi)*time.Minute
	case isDigits(raw):
		n, err := strconv.Atoi(raw)
		if err != nil {
			return 0, false
		}
		d = time.Duration(n) * time.Minute
	default:
		m := unitDurRe.FindStringSubmatch(raw)
		if m == nil || (m[1] == "" && m[2] == "") {
			return 0, false
		}
		if m[1] != "" {
			h, err := strconv.ParseFloat(m[1], 64)
			if err != nil {
				return 0, false
			}
			d = time.Duration(h * float64(time.Hour)).Round(time.Minute)
		}
		if m[2] != "" {
			mi, _ := strconv.Atoi(m[2])
			d += time.Duration(mi) * time.Minute
		}
	}
	if d < time.Minute || d > maxEventDuration {
		return 0, false
	}
	return d, true
}

func isDigits(s string) bool {
	if s == "" || len(s) > 6 {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// timeInput is what event create and update read for the event's times.
type timeInput struct {
	start, end, duration string
	allDay               bool
}

// span is an event's start and end; for all-day events two local
// midnights with an exclusive end.
type span struct {
	start, end time.Time
	allDay     bool
}

// eventTimes turns --start, --end and --duration into the event's span.
// cur is the event being updated (nil on create): unchanged fields keep
// their value, and a new start keeps the event's length. Timed events need
// a time at --start; a bare time at --end belongs to the start's day.
// All-day events take days only, --end is the last day (inclusive) and the
// span's end is the day after; they take no --duration. Without --end and
// --duration a new event lasts an hour (all day: one day).
func (a *app) eventTimes(in timeInput, cur *span, now time.Time, loc *time.Location) (span, error) {
	allDay := in.allDay
	if cur != nil {
		allDay = cur.allDay
	}
	if in.end != "" && in.duration != "" {
		return span{}, api.New(api.KindUsage, a.t("event.end_and_duration"))
	}
	out := span{allDay: allDay}
	if cur != nil {
		out.start, out.end = cur.start, cur.end
	}
	if in.start == "" && cur == nil {
		return span{}, api.New(api.KindUsage, a.t("event.need_start"))
	}
	if in.start != "" {
		r, err := dates.Parse(in.start, now, loc)
		if err != nil {
			return span{}, api.New(api.KindUsage, a.t("mail.bad_date", in.start))
		}
		switch {
		case allDay && r.HasTime:
			return span{}, api.New(api.KindUsage, a.t("event.all_day_no_time"))
		case !allDay && !r.HasTime:
			return span{}, api.New(api.KindUsage, a.t("event.start_needs_time"))
		}
		out.start = r.Time
		switch {
		case cur == nil && allDay:
			out.end = out.start.AddDate(0, 0, 1)
		case cur == nil:
			out.end = out.start.Add(defaultEventHours)
		case allDay:
			out.end = out.start.AddDate(0, 0, max(1, daysBetween(cur.start, cur.end)))
		default:
			out.end = out.start.Add(cur.end.Sub(cur.start))
		}
	}
	switch {
	case in.duration != "" && allDay:
		return span{}, api.New(api.KindUsage, a.t("event.all_day_no_duration"))
	case in.duration != "":
		d, ok := parseDuration(in.duration)
		if !ok {
			return span{}, api.New(api.KindUsage, a.t("event.bad_duration", in.duration))
		}
		out.end = out.start.Add(d)
	case in.end != "" && allDay:
		r, err := dates.Parse(in.end, now, loc)
		if err != nil {
			return span{}, api.New(api.KindUsage, a.t("mail.bad_date", in.end))
		}
		if r.HasTime {
			return span{}, api.New(api.KindUsage, a.t("event.all_day_no_time"))
		}
		out.end = midnight(r.Time).AddDate(0, 0, 1)
	case in.end != "":
		if h, m, ok := dates.TimeOnly(in.end); ok {
			y, mo, d := out.start.Date()
			out.end = time.Date(y, mo, d, h, m, 0, 0, out.start.Location())
			break
		}
		r, err := dates.Parse(in.end, now, loc)
		if err != nil {
			return span{}, api.New(api.KindUsage, a.t("mail.bad_date", in.end))
		}
		if !r.HasTime {
			return span{}, api.New(api.KindUsage, a.t("event.end_needs_time"))
		}
		out.end = r.Time
	}
	if !out.end.After(out.start) {
		return span{}, api.New(api.KindUsage, a.t("event.end_before_start"))
	}
	if !allDay && out.end.Sub(out.start) > maxEventDuration {
		return span{}, api.New(api.KindUsage, a.t("event.too_long"))
	}
	return out, nil
}

// eventFacts is what the class of a change depends on, read from the event
// before anything is changed.
type eventFacts struct {
	isOrganizer bool
	cancelled   bool
	// others: someone besides the mailbox owner is on the event, so
	// Exchange tells them about changes.
	others bool
}

// hasOthers reports whether the event involves anyone besides own (the
// mailbox's address, or the account's login): an attendee, or an organizer
// other than the owner. Without a known own address every attendee counts.
func hasOthers(isOrganizer bool, organizer string, attendees []string, own string) bool {
	for _, at := range attendees {
		if own == "" || !strings.EqualFold(strings.TrimSpace(at), own) {
			return true
		}
	}
	return !isOrganizer && organizer != "" && (own == "" || !strings.EqualFold(organizer, own))
}

// createClass: an event with attendees sends invitations.
func createClass(attendees int) string {
	if attendees > 0 {
		return ClassSend
	}
	return ClassWrite
}

// updateClass: Exchange notifies attendees of changes, and adding or
// removing one sends an invitation or a cancellation.
func updateClass(f eventFacts, attendeeChange bool) string {
	if f.others || attendeeChange {
		return ClassSend
	}
	return ClassWrite
}

// deleteClass: an organizer deleting a meeting with attendees sends
// cancellations; an attendee deleting an invitation that is not cancelled
// counts as a decline.
func deleteClass(f eventFacts) string {
	if (f.isOrganizer && f.others) || (!f.isOrganizer && !f.cancelled) {
		return ClassSend
	}
	return ClassDelete
}

// respondClass: an answer to the organizer is send; --no-notify only
// changes the own calendar.
func respondClass(notify bool) string {
	if notify {
		return ClassSend
	}
	return ClassWrite
}

// Free/busy.

// busyBlock is a time someone is not free.
type busyBlock struct {
	start, end time.Time
	status     string
}

var statusRank = map[string]int{"free": 0, "workingElsewhere": 1, "tentative": 2, "busy": 3, "oof": 4}

// availabilityStatus maps the digits of availabilityView.
var availabilityStatus = map[byte]string{'0': "free", '1': "tentative", '2': "busy", '3': "oof", '4': "workingElsewhere"}

func rank(status string) int {
	if r, ok := statusRank[status]; ok {
		return r
	}
	return statusRank["busy"] // unknown counts as busy
}

// mergeBusy drops free items, sorts the rest and merges blocks that overlap
// or touch; a merged block keeps the strongest status.
func mergeBusy(items []busyBlock) []busyBlock {
	var in []busyBlock
	for _, b := range items {
		if rank(b.status) > 0 && b.end.After(b.start) {
			in = append(in, b)
		}
	}
	sort.SliceStable(in, func(i, j int) bool { return in[i].start.Before(in[j].start) })
	var out []busyBlock
	for _, b := range in {
		if n := len(out); n > 0 && !b.start.After(out[n-1].end) {
			last := &out[n-1]
			if b.end.After(last.end) {
				last.end = b.end
			}
			if rank(b.status) > rank(last.status) {
				last.status = b.status
			}
			continue
		}
		out = append(out, b)
	}
	return out
}

// busyFromView reads availabilityView: one digit per interval from start.
func busyFromView(view string, start time.Time, interval time.Duration) []busyBlock {
	var items []busyBlock
	for i := 0; i < len(view); i++ {
		st, ok := availabilityStatus[view[i]]
		if !ok {
			st = "busy"
		}
		s := start.Add(time.Duration(i) * interval)
		items = append(items, busyBlock{start: s, end: s.Add(interval), status: st})
	}
	return mergeBusy(items)
}

// workingHours is a schedule's working time: days, a daily window, a zone.
type workingHours struct {
	days       map[time.Weekday]bool
	start, end time.Duration // since midnight
	loc        *time.Location
}

var weekdayByName = map[string]time.Weekday{
	"sunday": time.Sunday, "monday": time.Monday, "tuesday": time.Tuesday, "wednesday": time.Wednesday,
	"thursday": time.Thursday, "friday": time.Friday, "saturday": time.Saturday,
}

// parseClock reads "08:00:00.0000000" as the time since midnight.
func parseClock(s string) (time.Duration, bool) {
	parts := strings.Split(strings.TrimSpace(s), ":")
	if len(parts) < 2 {
		return 0, false
	}
	h, err1 := strconv.Atoi(parts[0])
	m, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil || h < 0 || h > 24 || m < 0 || m > 59 {
		return 0, false
	}
	return time.Duration(h)*time.Hour + time.Duration(m)*time.Minute, true
}

// freeGaps lists the free times inside working hours between from and to:
// each working day's window minus the busy blocks. Working elsewhere does
// not count as busy.
func freeGaps(busy []busyBlock, wh workingHours, from, to time.Time) []busyBlock {
	var out []busyBlock
	day := midnight(from.In(wh.loc))
	for ; day.Before(to); day = day.AddDate(0, 0, 1) {
		if !wh.days[day.Weekday()] {
			continue
		}
		y, m, d := day.Date()
		ws := time.Date(y, m, d, 0, 0, 0, 0, wh.loc).Add(wh.start)
		we := time.Date(y, m, d, 0, 0, 0, 0, wh.loc).Add(wh.end)
		if ws.Before(from) {
			ws = from
		}
		if we.After(to) {
			we = to
		}
		cursor := ws
		for _, b := range busy {
			if b.status == "workingElsewhere" || !b.end.After(cursor) || !b.start.Before(we) {
				continue
			}
			if b.start.After(cursor) {
				out = append(out, busyBlock{start: cursor, end: b.start, status: "free"})
			}
			if b.end.After(cursor) {
				cursor = b.end
			}
		}
		if we.After(cursor) {
			out = append(out, busyBlock{start: cursor, end: we, status: "free"})
		}
	}
	return out
}

// Contacts.

// odataString quotes s for an OData $filter: single quotes, with single
// quotes inside doubled.
func odataString(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

// contactFilter matches contacts whose display name, given name or surname
// starts with word.
func contactFilter(word string) string {
	q := odataString(word)
	return "startswith(displayName," + q + ") or startswith(givenName," + q + ") or startswith(surname," + q + ")"
}

// matchesWords reports whether every word occurs in one of fields,
// ignoring case.
func matchesWords(words []string, fields ...string) bool {
	hay := strings.ToLower(strings.Join(fields, "\n"))
	for _, w := range words {
		if !strings.Contains(hay, strings.ToLower(w)) {
			return false
		}
	}
	return true
}

// Grouping.

// dayGroup is one day of a listing and its events.
type dayGroup struct {
	day   time.Time
	items []dayItem
}

// dayItem is one event on a day; cont marks a day after the event's first.
type dayItem struct {
	idx  int
	cont bool
}

// lastDay is the last local day an event covers: the day before the
// exclusive end of an all-day event, the day of the last moment of a timed
// one (an event ending at midnight does not reach the next day).
func lastDay(sp span, loc *time.Location) time.Time {
	if sp.allDay {
		return midnight(sp.end.In(loc)).AddDate(0, 0, -1)
	}
	end := sp.end.In(loc)
	if sp.end.After(sp.start) {
		end = sp.end.Add(-time.Nanosecond).In(loc)
	}
	return midnight(end)
}

// groupByDay puts every event on each day of the range it covers. On the
// days after its first (and on the first day of the range, for one that
// started before) it is a continuation, listed before the events starting
// that day. Every day of the range is returned, empty ones too.
func groupByDay(spans []span, r dayRange, loc *time.Location) []dayGroup {
	groups := make([]dayGroup, r.days)
	for i := range groups {
		groups[i].day = r.from.AddDate(0, 0, i)
	}
	starts := make([][]dayItem, r.days)
	for i, sp := range spans {
		first := daysBetween(r.from, sp.start.In(loc))
		last := daysBetween(r.from, lastDay(sp, loc))
		if last < first {
			last = first
		}
		for n := max(first, 0); n <= last && n < r.days; n++ {
			if n == first {
				starts[n] = append(starts[n], dayItem{i, false})
			} else {
				groups[n].items = append(groups[n].items, dayItem{i, true})
			}
		}
	}
	for n := range groups {
		groups[n].items = append(groups[n].items, starts[n]...)
	}
	return groups
}

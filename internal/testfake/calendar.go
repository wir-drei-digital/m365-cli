package testfake

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// This file is the calendar, contacts and people part of the fake Graph:
// an in-memory calendar per mailbox ("me", or a shared mailbox's address)
// that expands weekly series into occurrences, honours If-Match with 412,
// and answers getSchedule, contacts and people. Every value is invented.
// All state is guarded by Graph.mu.

// MainCalendar is the id of every fake mailbox's default calendar.
const MainCalendar = "cal-main"

// Calendar is a calendar of the fake.
type Calendar struct{ ID, Name string }

// Attendee is an attendee of a fake event. Type is required or optional;
// Response is Graph's (none, accepted, declined, tentativelyAccepted, ...).
type Attendee struct{ Name, Address, Type, Response string }

// Event is a fake event. Weekly > 0 makes it a series master with that
// many weekly occurrences (same local time in Europe/Zurich).
type Event struct {
	ID, Calendar      string
	Subject, Location string
	Body, BodyType    string
	Start, End        time.Time
	AllDay            bool
	Organizer         string // "Name <addr>" or addr
	IsOrganizer       bool
	Attendees         []Attendee
	Response          string
	ShowAs            string
	OnlineURL         string
	Cancelled         bool
	Weekly            int
	// Type and SeriesMasterID are set on occurrences and exceptions.
	Type, SeriesMasterID string
	// Responded, ResponseSent and Comment record the last answer.
	Responded, ResponseSent bool
	Comment                 string
	// Version counts changes; the etag is derived from it.
	Version int
}

// ScheduleItem is a busy time in a fake schedule.
type ScheduleItem struct {
	Status     string // free, tentative, busy, oof, workingElsewhere
	Start, End time.Time
}

// Schedule is what getSchedule answers for one address. WorkDays empty
// means no working hours in the answer; NoItems leaves scheduleItems out,
// so only availabilityView is there.
type Schedule struct {
	Items              []ScheduleItem
	NoItems            bool
	WorkDays           []string
	WorkStart, WorkEnd string // "08:00:00.0000000"
	// WorkZone is a Windows zone name, as Graph sends it (measured);
	// default "W. Europe Standard Time".
	WorkZone string
}

// Contact is a fake Outlook contact.
type Contact struct {
	DisplayName, GivenName, Surname string
	Emails                          []string
	Company, JobTitle               string
	BusinessPhones                  []string
	MobilePhone                     string
}

// Person is a fake entry of /me/people.
type Person struct {
	DisplayName, Company, JobTitle string
	Emails                         []string
}

type calStore struct {
	calendars []Calendar
	events    []*Event
	overrides map[string]*Event // occurrence id -> exception
	deleted   map[string]bool   // occurrence ids
	pageSize  int
}

var zurich = func() *time.Location {
	l, err := time.LoadLocation("Europe/Zurich")
	if err != nil {
		panic(err)
	}
	return l
}()

// SeedCalendar creates (or replaces) the calendar of mailbox key ("me" or
// an address): the main calendar plus extra, holding copies of evs.
func (g *Graph) SeedCalendar(key string, extra []Calendar, evs []Event) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.cal == nil {
		g.cal = map[string]*calStore{}
	}
	cs := &calStore{calendars: append([]Calendar{{MainCalendar, "Calendar"}}, extra...),
		overrides: map[string]*Event{}, deleted: map[string]bool{}}
	for i := range evs {
		e := evs[i]
		if e.Calendar == "" {
			e.Calendar = MainCalendar
		}
		if e.Type == "" {
			e.Type = "singleInstance"
			if e.Weekly > 0 {
				e.Type = "seriesMaster"
			}
		}
		if e.Version == 0 {
			e.Version = 1
		}
		e.Attendees = append([]Attendee(nil), e.Attendees...)
		cs.events = append(cs.events, &e)
	}
	g.cal[strings.ToLower(key)] = cs
}

// SetCalendarPageSize makes calendarView of mailbox key answer at most n
// events per page, as Graph may.
func (g *Graph) SetCalendarPageSize(key string, n int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if cs := g.cal[strings.ToLower(key)]; cs != nil {
		cs.pageSize = n
	}
}

// SeedSchedule sets what getSchedule answers for addr.
func (g *Graph) SeedSchedule(addr string, s Schedule) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.schedules == nil {
		g.schedules = map[string]Schedule{}
	}
	g.schedules[strings.ToLower(addr)] = s
}

// SeedContacts sets the contacts of "me".
func (g *Graph) SeedContacts(cs []Contact) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.contacts = append([]Contact(nil), cs...)
}

// SeedPeople sets /me/people.
func (g *Graph) SeedPeople(ps []Person) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.people = append([]Person(nil), ps...)
}

// CalendarEvent returns a copy of an event (a single event, a master, an
// exception or an occurrence) of mailbox key.
func (g *Graph) CalendarEvent(key, id string) (Event, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	cs := g.cal[strings.ToLower(key)]
	if cs == nil {
		return Event{}, false
	}
	if e := cs.find(id); e != nil {
		return copyEvent(e), true
	}
	return Event{}, false
}

// CalendarEvents returns copies of the stored events of mailbox key (single
// events and series masters, not occurrences).
func (g *Graph) CalendarEvents(key string) []Event {
	g.mu.Lock()
	defer g.mu.Unlock()
	var out []Event
	if cs := g.cal[strings.ToLower(key)]; cs != nil {
		for _, e := range cs.events {
			out = append(out, copyEvent(e))
		}
	}
	return out
}

// TouchEvent changes an event as someone else would: its etag changes, so a
// write with the old etag gets 412.
func (g *Graph) TouchEvent(key, id string) bool { return g.ChangeEvent(key, id, func(*Event) {}) }

// ChangeEvent applies f to an event as someone else would, and changes its
// etag.
func (g *Graph) ChangeEvent(key, id string, f func(*Event)) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	cs := g.cal[strings.ToLower(key)]
	if cs == nil {
		return false
	}
	e := cs.mutable(id)
	if e == nil {
		return false
	}
	f(e)
	e.Version++
	return true
}

func copyEvent(e *Event) Event {
	c := *e
	c.Attendees = append([]Attendee(nil), e.Attendees...)
	return c
}

func etag(e *Event) string { return fmt.Sprintf(`W/"%s-v%d"`, e.ID, e.Version) }

// occurrences expands a master into its occurrences, exceptions included,
// deleted ones left out.
func (cs *calStore) occurrences(m *Event) []*Event {
	var out []*Event
	for i := 0; i < m.Weekly; i++ {
		id := fmt.Sprintf("%s-occ%02d", m.ID, i)
		if cs.deleted[id] {
			continue
		}
		if o := cs.overrides[id]; o != nil {
			out = append(out, o)
			continue
		}
		o := copyEvent(m)
		o.ID, o.Type, o.SeriesMasterID, o.Weekly, o.Version = id, "occurrence", m.ID, 0, 1
		o.Start = m.Start.In(zurich).AddDate(0, 0, 7*i)
		o.End = m.End.In(zurich).AddDate(0, 0, 7*i)
		out = append(out, &o)
	}
	return out
}

// find returns any event by id: stored, exception or (generated)
// occurrence.
func (cs *calStore) find(id string) *Event {
	for _, e := range cs.events {
		if e.ID == id {
			return e
		}
		if e.Weekly > 0 && strings.HasPrefix(id, e.ID+"-occ") {
			for _, o := range cs.occurrences(e) {
				if o.ID == id {
					return o
				}
			}
		}
	}
	return nil
}

// mutable returns the stored event for id, turning an occurrence into an
// exception first.
func (cs *calStore) mutable(id string) *Event {
	e := cs.find(id)
	if e == nil || e.Type != "occurrence" {
		return e
	}
	o := copyEvent(e)
	o.Type = "exception"
	cs.overrides[id] = &o
	return &o
}

// expanded lists every event a calendarView of one calendar shows (the
// main calendar for ""): single events, occurrences and exceptions, not
// masters.
func (cs *calStore) expanded(calID string) []*Event {
	if calID == "" {
		calID = MainCalendar
	}
	var out []*Event
	for _, e := range cs.events {
		if e.Calendar != calID {
			continue
		}
		if e.Weekly > 0 {
			out = append(out, cs.occurrences(e)...)
			continue
		}
		out = append(out, e)
	}
	return out
}

// preferZone reads outlook.timezone from the Prefer header.
var preferZoneRe = regexp.MustCompile(`outlook\.timezone="([^"]+)"`)

func preferZone(r *http.Request) (*time.Location, string) {
	if m := preferZoneRe.FindStringSubmatch(r.Header.Get("Prefer")); m != nil {
		if l, err := time.LoadLocation(m[1]); err == nil {
			return l, m[1]
		}
	}
	return time.UTC, "UTC"
}

func dtJSON(t time.Time, loc *time.Location, zone string) map[string]string {
	return map[string]string{"dateTime": t.In(loc).Format("2006-01-02T15:04:05.0000000"), "timeZone": zone}
}

func addrJSON(s string) map[string]any {
	name, addr := splitAddr(s)
	return map[string]any{"emailAddress": map[string]string{"name": name, "address": addr}}
}

func eventJSON(e *Event, loc *time.Location, zone string) map[string]any {
	atts := []map[string]any{}
	for _, a := range e.Attendees {
		resp := a.Response
		if resp == "" {
			resp = "none"
		}
		typ := a.Type
		if typ == "" {
			typ = "required"
		}
		atts = append(atts, map[string]any{
			"emailAddress": map[string]string{"name": a.Name, "address": a.Address},
			"type":         typ, "status": map[string]string{"response": resp, "time": "0001-01-01T00:00:00Z"},
		})
	}
	resp := e.Response
	if resp == "" {
		resp = "none"
		if e.IsOrganizer {
			resp = "organizer"
		}
	}
	showAs := e.ShowAs
	if showAs == "" {
		showAs = "busy"
	}
	v := map[string]any{
		"@odata.etag": etag(e), "id": e.ID, "subject": e.Subject,
		"start": dtJSON(e.Start, loc, zone), "end": dtJSON(e.End, loc, zone), "isAllDay": e.AllDay,
		"location": map[string]string{"displayName": e.Location}, "attendees": atts,
		"isOrganizer": e.IsOrganizer, "responseStatus": map[string]string{"response": resp, "time": "0001-01-01T00:00:00Z"},
		"type": e.Type, "seriesMasterId": nil, "showAs": showAs, "onlineMeeting": nil, "isCancelled": e.Cancelled,
	}
	if e.SeriesMasterID != "" {
		v["seriesMasterId"] = e.SeriesMasterID
	}
	if e.Organizer != "" {
		v["organizer"] = addrJSON(e.Organizer)
	}
	if e.OnlineURL != "" {
		v["onlineMeeting"] = map[string]string{"joinUrl": e.OnlineURL}
	}
	return v
}

// serveCalendar answers the calendar, contacts and people routes. The
// caller holds g.mu.
func (g *Graph) serveCalendar(w http.ResponseWriter, r *http.Request, body []byte) bool {
	rest, ok := strings.CutPrefix(r.URL.Path, "/v1.0/")
	if !ok {
		return false
	}
	segs := strings.Split(rest, "/")
	var key string
	switch {
	case segs[0] == "me":
		key, segs = "me", segs[1:]
	case segs[0] == "users" && len(segs) >= 2:
		key, segs = strings.ToLower(segs[1]), segs[2:]
	default:
		return false
	}
	if len(segs) == 0 {
		return false
	}
	if key == "me" && r.Method == "GET" && len(segs) == 1 && segs[0] == "contacts" {
		g.listContacts(w, r.URL.Query())
		return true
	}
	if key == "me" && r.Method == "GET" && len(segs) == 1 && segs[0] == "people" {
		g.listPeople(w, r.URL.Query())
		return true
	}
	if r.Method == "POST" && len(segs) == 2 && segs[0] == "calendar" && segs[1] == "getSchedule" {
		g.getSchedule(w, body)
		return true
	}
	cs := g.cal[key]
	if cs == nil {
		return false
	}
	loc, zone := preferZone(r)
	calID := ""
	if segs[0] == "calendars" && len(segs) >= 3 {
		calID = segs[1]
		found := false
		for _, c := range cs.calendars {
			found = found || c.ID == calID
		}
		if !found {
			graphError(w, 404, "ErrorItemNotFound")
			return true
		}
		segs = segs[2:]
	}
	switch {
	case len(segs) == 1 && segs[0] == "calendars" && r.Method == "GET":
		vals := []map[string]any{}
		for _, c := range cs.calendars {
			vals = append(vals, map[string]any{"id": c.ID, "name": c.Name})
		}
		writeJSON(w, 200, map[string]any{"value": vals})
	case len(segs) == 1 && segs[0] == "calendarView" && r.Method == "GET":
		g.calendarView(w, r, cs, calID, loc, zone)
	case len(segs) == 1 && segs[0] == "events" && r.Method == "POST":
		if calID == "" {
			calID = MainCalendar
		}
		g.seq++
		e := &Event{ID: fmt.Sprintf("event-%04d", g.seq), Calendar: calID, Type: "singleInstance", IsOrganizer: true,
			Response: "organizer", Version: 1}
		if !applyEvent(e, body) || e.Subject == "" || !e.End.After(e.Start) {
			graphError(w, 400, "ErrorInvalidRequest")
			return true
		}
		if e.OnlineURL == "" && strings.Contains(string(body), `"isOnlineMeeting":true`) {
			e.OnlineURL = "https://teams.example.com/meet/" + e.ID
		}
		cs.events = append(cs.events, e)
		writeJSON(w, 201, eventJSON(e, loc, zone))
	case len(segs) >= 2 && segs[0] == "events":
		e := cs.find(segs[1])
		if e == nil {
			graphError(w, 404, "ErrorItemNotFound")
			return true
		}
		g.serveEvent(w, r, cs, e, segs[2:], body, loc, zone)
	default:
		return false
	}
	return true
}

func (g *Graph) calendarView(w http.ResponseWriter, r *http.Request, cs *calStore, calID string, loc *time.Location, zone string) {
	q := r.URL.Query()
	from, err1 := time.Parse(time.RFC3339, q.Get("startDateTime"))
	to, err2 := time.Parse(time.RFC3339, q.Get("endDateTime"))
	if err1 != nil || err2 != nil || !to.After(from) {
		graphError(w, 400, "ErrorInvalidParameter")
		return
	}
	var hits []*Event
	for _, e := range cs.expanded(calID) {
		if e.Start.Before(to) && e.End.After(from) {
			hits = append(hits, e)
		}
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].Start.Before(hits[j].Start) })
	top := 10
	if v := q.Get("$top"); v != "" {
		top, _ = strconv.Atoi(v)
	}
	if cs.pageSize > 0 && cs.pageSize < top {
		top = cs.pageSize
	}
	skip, _ := strconv.Atoi(q.Get("$skip"))
	if skip > len(hits) {
		skip = len(hits)
	}
	page := hits[skip:]
	out := map[string]any{}
	if len(page) > top {
		page = page[:top]
		next := url.Values{}
		for k, v := range q {
			next[k] = v
		}
		next.Set("$skip", strconv.Itoa(skip+top))
		// Graph names its own host in the link, also behind a proxy; the
		// CLI must take only the query from it.
		out["@odata.nextLink"] = "https://graph.microsoft.com" + r.URL.Path + "?" + next.Encode()
	}
	vals := []map[string]any{}
	for _, e := range page {
		vals = append(vals, eventJSON(e, loc, zone))
	}
	out["value"] = vals
	writeJSON(w, 200, out)
}

// applyEvent applies a POST or PATCH body to e.
func applyEvent(e *Event, body []byte) bool {
	type dt struct {
		DateTime string `json:"dateTime"`
		TimeZone string `json:"timeZone"`
	}
	var in struct {
		Subject  *string `json:"subject"`
		Start    *dt     `json:"start"`
		End      *dt     `json:"end"`
		IsAllDay *bool   `json:"isAllDay"`
		Location *struct {
			DisplayName string `json:"displayName"`
		} `json:"location"`
		Body *struct {
			ContentType string `json:"contentType"`
			Content     string `json:"content"`
		} `json:"body"`
		Attendees *[]struct {
			EmailAddress struct {
				Name    string `json:"name"`
				Address string `json:"address"`
			} `json:"emailAddress"`
			Type string `json:"type"`
		} `json:"attendees"`
	}
	if json.Unmarshal(body, &in) != nil {
		return false
	}
	parse := func(d *dt) (time.Time, bool) {
		loc := time.UTC
		if d.TimeZone != "" && d.TimeZone != "UTC" {
			l, err := time.LoadLocation(d.TimeZone)
			if err != nil {
				return time.Time{}, false
			}
			loc = l
		}
		t, err := time.ParseInLocation("2006-01-02T15:04:05", d.DateTime, loc)
		return t, err == nil
	}
	if in.Subject != nil {
		e.Subject = *in.Subject
	}
	if in.Start != nil {
		t, ok := parse(in.Start)
		if !ok {
			return false
		}
		e.Start = t
	}
	if in.End != nil {
		t, ok := parse(in.End)
		if !ok {
			return false
		}
		e.End = t
	}
	if in.IsAllDay != nil {
		e.AllDay = *in.IsAllDay
	}
	if in.Location != nil {
		e.Location = in.Location.DisplayName
	}
	if in.Body != nil {
		e.Body, e.BodyType = in.Body.Content, strings.ToLower(in.Body.ContentType)
	}
	if in.Attendees != nil {
		e.Attendees = nil
		for _, a := range *in.Attendees {
			e.Attendees = append(e.Attendees, Attendee{Name: a.EmailAddress.Name, Address: a.EmailAddress.Address, Type: a.Type})
		}
	}
	return true
}

func (g *Graph) serveEvent(w http.ResponseWriter, r *http.Request, cs *calStore, e *Event, segs []string, body []byte, loc *time.Location, zone string) {
	// Graph honours If-Match on PATCH and ignores it on DELETE (measured: a
	// stale etag still deletes).
	if m := r.Header.Get("If-Match"); m != "" && m != etag(e) && r.Method != "DELETE" {
		graphError(w, 412, "ErrorIrresolvableConflict")
		return
	}
	switch {
	case len(segs) == 0 && r.Method == "GET":
		writeJSON(w, 200, eventJSON(e, loc, zone))
	case len(segs) == 0 && r.Method == "PATCH":
		m := cs.mutable(e.ID)
		upd := copyEvent(m)
		if !applyEvent(&upd, body) || !upd.End.After(upd.Start) {
			graphError(w, 400, "ErrorInvalidRequest")
			return
		}
		upd.Version++
		*m = upd
		writeJSON(w, 200, eventJSON(m, loc, zone))
	case len(segs) == 0 && r.Method == "DELETE":
		switch e.Type {
		case "occurrence", "exception":
			cs.deleted[e.ID] = true
			delete(cs.overrides, e.ID)
		default:
			for i, x := range cs.events {
				if x.ID == e.ID {
					cs.events = append(cs.events[:i], cs.events[i+1:]...)
					break
				}
			}
		}
		w.WriteHeader(204)
	case len(segs) == 1 && r.Method == "POST":
		resp := map[string]string{"accept": "accepted", "decline": "declined", "tentativelyAccept": "tentativelyAccepted"}[segs[0]]
		var in struct {
			Comment      string `json:"comment"`
			SendResponse *bool  `json:"sendResponse"`
		}
		if resp == "" || json.Unmarshal(body, &in) != nil || e.IsOrganizer {
			graphError(w, 400, "ErrorInvalidRequest")
			return
		}
		m := cs.mutable(e.ID)
		m.Response, m.Responded, m.Comment = resp, true, in.Comment
		m.ResponseSent = in.SendResponse == nil || *in.SendResponse
		m.Version++
		w.WriteHeader(202)
	default:
		graphError(w, 400, "ErrorInvalidRequest")
	}
}

var startswithRe = regexp.MustCompile(`^startswith\((\w+),'((?:[^']|'')*)'\)`)

// parseFilter reads "startswith(p,'v') or startswith(p,'v') ...".
func parseFilter(f string) ([][2]string, bool) {
	var out [][2]string
	for f != "" {
		m := startswithRe.FindStringSubmatch(f)
		if m == nil {
			return nil, false
		}
		out = append(out, [2]string{m[1], strings.ReplaceAll(m[2], "''", "'")})
		f = f[len(m[0]):]
		if f == "" {
			break
		}
		var ok bool
		if f, ok = strings.CutPrefix(f, " or "); !ok {
			return nil, false
		}
	}
	return out, true
}

func (g *Graph) listContacts(w http.ResponseWriter, q url.Values) {
	var conds [][2]string
	if f := q.Get("$filter"); f != "" {
		var ok bool
		if conds, ok = parseFilter(f); !ok {
			graphError(w, 400, "ErrorInvalidUrlQueryFilter")
			return
		}
	}
	var hits []Contact
	for _, c := range g.contacts {
		props := map[string]string{"displayName": c.DisplayName, "givenName": c.GivenName, "surname": c.Surname}
		match := len(conds) == 0
		for _, cond := range conds {
			v, known := props[cond[0]]
			if !known {
				graphError(w, 400, "ErrorInvalidProperty")
				return
			}
			match = match || strings.HasPrefix(strings.ToLower(v), strings.ToLower(cond[1]))
		}
		if match {
			hits = append(hits, c)
		}
	}
	if q.Get("$orderby") == "displayName" {
		sort.SliceStable(hits, func(i, j int) bool { return hits[i].DisplayName < hits[j].DisplayName })
	}
	top := 10
	if v := q.Get("$top"); v != "" {
		top, _ = strconv.Atoi(v)
	}
	out := map[string]any{}
	if len(hits) > top {
		hits = hits[:top]
		out["@odata.nextLink"] = "https://graph.microsoft.com/v1.0/me/contacts?$skip=" + strconv.Itoa(top)
	}
	vals := []map[string]any{}
	for _, c := range hits {
		emails := []map[string]string{}
		for _, e := range c.Emails {
			emails = append(emails, map[string]string{"name": c.DisplayName, "address": e})
		}
		vals = append(vals, map[string]any{
			"displayName": c.DisplayName, "givenName": c.GivenName, "surname": c.Surname, "emailAddresses": emails,
			"companyName": c.Company, "jobTitle": c.JobTitle, "businessPhones": append([]string{}, c.BusinessPhones...),
			"mobilePhone": c.MobilePhone,
		})
	}
	out["value"] = vals
	writeJSON(w, 200, out)
}

func (g *Graph) listPeople(w http.ResponseWriter, q url.Values) {
	search := strings.ToLower(strings.Trim(q.Get("$search"), `"`))
	top := 10
	if v := q.Get("$top"); v != "" {
		top, _ = strconv.Atoi(v)
	}
	vals := []map[string]any{}
	for _, p := range g.people {
		hay := strings.ToLower(p.DisplayName + " " + strings.Join(p.Emails, " "))
		if search != "" && !strings.Contains(hay, search) {
			continue
		}
		if len(vals) == top {
			break
		}
		emails := []map[string]any{}
		for _, e := range p.Emails {
			emails = append(emails, map[string]any{"address": e, "relevanceScore": 8.0})
		}
		vals = append(vals, map[string]any{"displayName": p.DisplayName, "scoredEmailAddresses": emails,
			"companyName": p.Company, "jobTitle": p.JobTitle})
	}
	writeJSON(w, 200, map[string]any{"value": vals})
}

var availabilityDigit = map[string]int{"free": 0, "tentative": 1, "busy": 2, "oof": 3, "workingElsewhere": 4}

// statusOrder ranks statuses for the availabilityView of one interval.
var statusOrder = map[int]int{0: 0, 4: 1, 1: 2, 2: 3, 3: 4}

func (g *Graph) getSchedule(w http.ResponseWriter, body []byte) {
	type dt struct {
		DateTime string `json:"dateTime"`
		TimeZone string `json:"timeZone"`
	}
	var in struct {
		Schedules []string `json:"schedules"`
		StartTime dt       `json:"startTime"`
		EndTime   dt       `json:"endTime"`
		Interval  int      `json:"availabilityViewInterval"`
	}
	if json.Unmarshal(body, &in) != nil || len(in.Schedules) == 0 || in.Interval < 5 || in.Interval > 1440 ||
		in.StartTime.TimeZone != "UTC" || in.EndTime.TimeZone != "UTC" {
		graphError(w, 400, "ErrorInvalidParameter")
		return
	}
	from, err1 := time.Parse("2006-01-02T15:04:05", in.StartTime.DateTime)
	to, err2 := time.Parse("2006-01-02T15:04:05", in.EndTime.DateTime)
	if err1 != nil || err2 != nil || !to.After(from) {
		graphError(w, 400, "ErrorInvalidParameter")
		return
	}
	// Items come back in the zone the range was asked in, UTC (measured).
	step := time.Duration(in.Interval) * time.Minute
	vals := []map[string]any{}
	for _, addr := range in.Schedules {
		s, ok := g.schedules[strings.ToLower(addr)]
		if !ok {
			vals = append(vals, map[string]any{"scheduleId": addr, "availabilityView": "",
				"error": map[string]string{"message": "invented: not found", "responseCode": "ErrorMailRecipientNotFound"}})
			continue
		}
		var view strings.Builder
		for t := from; t.Before(to); t = t.Add(step) {
			best := 0
			for _, it := range s.Items {
				if it.Start.Before(t.Add(step)) && it.End.After(t) {
					if d := availabilityDigit[it.Status]; statusOrder[d] > statusOrder[best] {
						best = d
					}
				}
			}
			view.WriteString(strconv.Itoa(best))
		}
		v := map[string]any{"scheduleId": addr, "availabilityView": view.String()}
		if !s.NoItems {
			items := []map[string]any{}
			for _, it := range s.Items {
				if it.Start.Before(to) && it.End.After(from) {
					items = append(items, map[string]any{"status": it.Status, "isPrivate": false,
						"start": dtJSON(it.Start, time.UTC, "UTC"), "end": dtJSON(it.End, time.UTC, "UTC")})
				}
			}
			v["scheduleItems"] = items
		}
		if len(s.WorkDays) > 0 {
			if s.WorkZone == "" {
				s.WorkZone = "W. Europe Standard Time"
			}
			v["workingHours"] = map[string]any{"daysOfWeek": s.WorkDays, "startTime": s.WorkStart, "endTime": s.WorkEnd,
				"timeZone": map[string]string{"name": s.WorkZone}}
		}
		vals = append(vals, v)
	}
	writeJSON(w, 200, map[string]any{"value": vals})
}

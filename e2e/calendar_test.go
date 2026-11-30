package e2e

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/wir-drei-digital/m365-cli/internal/testfake"
)

// The binary's calendar clock is fixed with the test seam M365_TEST_NOW
// (honoured with M365_ALLOW_CUSTOM_BASE=1): Monday, 7 December 2026, 08:00 in
// Europe/Zurich, the default timezone. The sample calendar is laid out
// relative to that day.

const testNow = "2026-12-07T08:00:00+01:00"

var zurich = func() *time.Location {
	l, err := time.LoadLocation("Europe/Zurich")
	if err != nil {
		panic(err)
	}
	return l
}()

func today() time.Time {
	now, err := time.Parse(time.RFC3339, testNow)
	if err != nil {
		panic(err)
	}
	y, m, d := now.In(zurich).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, zurich)
}

func at(days, h, m int) time.Time {
	return today().AddDate(0, 0, days).Add(time.Duration(h)*time.Hour + time.Duration(m)*time.Minute)
}

var weekdaysEN = [7]string{"Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"}

func dayLabel(t time.Time) string { return weekdaysEN[t.Weekday()] + " " + t.Format("02.01.2006") }

// Event ids of seedCalendar.
const (
	evStandup = "ev-standup" // weekly series, today 09:00, alone
	evReview  = "ev-review"  // tomorrow 14:00, an invitation from Anna
	evDentist = "ev-dentist" // in two days, alone
	evPlan    = "ev-plan"    // in three days, organized with Ben
	evTeam    = "ev-team"    // tomorrow, in the calendar "Team"
	evOffice  = "ev-office"  // today, in the shared mailbox office
	evSolo2   = "ev-solo2"   // in five days, alone
)

func seedCalendar(g *testfake.Graph) {
	me := testfake.Username
	g.SeedCalendar("me", []testfake.Calendar{{ID: "cal-team", Name: "Team"}, {ID: "cal-x1", Name: "Private"}, {ID: "cal-x2", Name: "private"}}, []testfake.Event{
		{ID: evStandup, Subject: "Standup", Start: at(0, 9, 0), End: at(0, 9, 15), Weekly: 3, IsOrganizer: true, Organizer: me},
		{ID: evReview, Subject: "Review", Location: "Room 1", Start: at(1, 14, 0), End: at(1, 15, 0),
			Organizer: "Anna Example <anna@example.com>", Response: "notResponded",
			Attendees: []testfake.Attendee{{Name: "Someone", Address: me}, {Name: "Ben Example", Address: "ben@example.com"}}},
		{ID: evDentist, Subject: "Dentist", Start: at(2, 10, 0), End: at(2, 11, 0), IsOrganizer: true, Organizer: me},
		{ID: evPlan, Subject: "Planning", Start: at(3, 11, 0), End: at(3, 12, 0), IsOrganizer: true, Organizer: me,
			Attendees: []testfake.Attendee{{Name: "Ben Example", Address: "ben@example.com", Response: "accepted"}},
			OnlineURL: "https://teams.example.com/meet/plan"},
		{ID: evSolo2, Subject: "Haircut", Start: at(5, 17, 0), End: at(5, 17, 30), IsOrganizer: true, Organizer: me},
		{ID: evTeam, Calendar: "cal-team", Subject: "Team lunch", Start: at(1, 12, 0), End: at(1, 13, 0), IsOrganizer: true, Organizer: me},
	})
	g.SeedCalendar("office@example.com", nil, []testfake.Event{
		{ID: evOffice, Subject: "Office hours", Start: at(0, 13, 0), End: at(0, 14, 0), IsOrganizer: true, Organizer: "office@example.com"},
	})
	g.SeedSchedule("anna@example.com", testfake.Schedule{
		Items:     []testfake.ScheduleItem{{Status: "busy", Start: at(1, 9, 0), End: at(1, 10, 0)}, {Status: "tentative", Start: at(1, 9, 30), End: at(1, 11, 0)}},
		WorkDays:  []string{"monday", "tuesday", "wednesday", "thursday", "friday", "saturday", "sunday"},
		WorkStart: "08:00:00.0000000", WorkEnd: "17:00:00.0000000",
	})
	g.SeedSchedule("carla@example.com", testfake.Schedule{
		WorkDays:  []string{"monday", "tuesday", "wednesday", "thursday", "friday", "saturday", "sunday"},
		WorkStart: "08:00:00.0000000", WorkEnd: "17:00:00.0000000", WorkZone: "GMT Standard Time",
	})
	g.SeedSchedule("ben@example.com", testfake.Schedule{
		Items: []testfake.ScheduleItem{{Status: "oof", Start: at(1, 13, 0), End: at(1, 14, 0)}}, NoItems: true,
	})
	g.SeedContacts([]testfake.Contact{
		{DisplayName: "Anna Example", GivenName: "Anna", Surname: "Example", Emails: []string{"anna@example.com"}, Company: "Example AG", JobTitle: "Lead"},
		{DisplayName: "Jeanne d'Arc", GivenName: "Jeanne", Surname: "d'Arc", Emails: []string{"jeanne@example.com"}, MobilePhone: "+41 00 000 00 00"},
		{DisplayName: "Ben Example", GivenName: "Ben", Surname: "Example", Emails: []string{"ben@example.com"}},
	})
	g.SeedPeople([]testfake.Person{
		{DisplayName: "Anna Example", Emails: []string{"anna@example.com"}, Company: "Example AG"},
		{DisplayName: "Carla Example", Emails: []string{"carla@example.com"}},
	})
}

func calEnv(t *testing.T, cfg ...string) (*env, *testfake.Graph) {
	t.Helper()
	e, g, _ := mailEnv(t, append([]string{"account.work.mailboxes.office", "office@example.com"}, cfg...)...)
	seedCalendar(g)
	return e.set("M365_TEST_NOW=" + testNow), g
}

func countReq(g *testfake.Graph, from int, method, substr string) int {
	n := 0
	for _, r := range since(g, from) {
		if r.Method == method && strings.Contains(r.Path, substr) {
			n++
		}
	}
	return n
}

func TestCalendarWeek(t *testing.T) {
	e, g := calEnv(t)

	r := e.run("week")
	expectOK(t, r)
	lines := strings.Split(r.stdout, "\n")
	if lines[0] != "work · "+dayLabel(today())+" to "+dayLabel(today().AddDate(0, 0, 6)) {
		t.Fatalf("header %q", lines[0])
	}
	for _, want := range []string{
		"today, " + dayLabel(today()) + "\n  09:00-09:15  work/e1  Standup · series\n",
		"tomorrow, " + dayLabel(at(1, 0, 0)) + "\n  14:00-15:00  work/e2  Review · Room 1 · not answered\n",
		"  10:00-11:00  work/e3  Dentist\n",
		"  11:00-12:00  work/e4  Planning · online\n",
		"m365 event update <ref>",
	} {
		if !strings.Contains(r.stdout, want) {
			t.Errorf("missing %q in\n%s", want, r.stdout)
		}
	}
	// Only the main calendar; the weekly series shows its occurrences.
	if strings.Contains(r.stdout, "Team lunch") || strings.Count(r.stdout, "Standup") != 1 {
		t.Fatalf("%s", r.stdout)
	}
	req := lastReq(t, g)
	q := query(t, req)
	if req.Path != "/v1.0/me/calendarView" || q.Get("startDateTime") != today().UTC().Format("2006-01-02T15:04:05Z") ||
		q.Get("$orderby") != "start/dateTime" || q.Get("$top") != "50" || !strings.Contains(q.Get("$select"), "seriesMasterId") ||
		!strings.Contains(req.Prefer, `outlook.timezone="Europe/Zurich"`) || !strings.Contains(req.Prefer, "ImmutableId") {
		t.Fatalf("%s ? %s (%s)", req.Path, req.RawQuery, req.Prefer)
	}

	out := jsonOut(t, e.run("week", "--json"))
	evs := out["events"].([]any)
	if len(evs) != 5 || out["complete"] != true || out["account"] != "work" {
		t.Fatalf("%v", out)
	}
	first := evs[0].(map[string]any)
	start, err := time.Parse(time.RFC3339, first["start"].(string))
	if err != nil || !start.Equal(at(0, 9, 0)) || first["ref"] != "work/e1" || first["type"] != "occurrence" ||
		first["series_master_id"] != evStandup || first["etag"] == "" || first["all_day"] != false || first["is_organizer"] != true {
		t.Fatalf("%v", first)
	}
	review := evs[1].(map[string]any)
	if review["organizer"] != "Anna Example <anna@example.com>" || review["response"] != "notResponded" || len(review["attendees"].([]any)) != 2 {
		t.Fatalf("%v", review)
	}
	if evs[3].(map[string]any)["online_meeting_url"] != "https://teams.example.com/meet/plan" {
		t.Fatalf("%v", evs[3])
	}

	// today: today and tomorrow, refs unchanged.
	r = e.run("today")
	expectOK(t, r)
	if !strings.Contains(r.stdout, "work/e1  Standup") || !strings.Contains(r.stdout, "tomorrow, ") || strings.Contains(r.stdout, "Dentist") {
		t.Fatalf("%s", r.stdout)
	}
}

func TestCalendarEvents(t *testing.T) {
	e, g := calEnv(t)

	// Words: 14 days back, 100 days, matched on subject and location.
	out := jsonOut(t, e.run("events", "room", "--json"))
	evs := out["events"].([]any)
	if len(evs) != 1 || evs[0].(map[string]any)["id"] != evReview {
		t.Fatalf("%v", evs)
	}
	q := query(t, lastReq(t, g))
	if q.Get("startDateTime") != today().AddDate(0, 0, -14).UTC().Format("2006-01-02T15:04:05Z") ||
		q.Get("endDateTime") != today().AddDate(0, 0, 86).UTC().Format("2006-01-02T15:04:05Z") {
		t.Fatalf("%v", q)
	}
	// All three standups in 15 days.
	out = jsonOut(t, e.run("events", "standup", "--from", "today", "--days", "15", "--json"))
	if n := len(out["events"].([]any)); n != 3 {
		t.Fatalf("%d", n)
	}

	// A named calendar.
	r := e.run("events", "--calendar", "team")
	expectOK(t, r)
	if !strings.Contains(r.stdout, "Team lunch") || lastReq(t, g).Path != "/v1.0/me/calendars/cal-team/calendarView" {
		t.Fatalf("%s %s", r.stdout, lastReq(t, g).Path)
	}
	m := expectErr(t, e.run("events", "--calendar", "Nowhere"), 2, "usage")
	if msg := m["error"].(string); strings.Contains(msg, "Team") || !strings.Contains(msg, "m365 api GET /me/calendars") {
		t.Fatal(msg)
	}
	m = expectErr(t, e.run("events", "--calendar", "PRIVATE"), 2, "usage")
	if msg := m["error"].(string); !strings.Contains(msg, "2 calendars") {
		t.Fatal(msg)
	}

	// A shared mailbox's calendar, with its own refs.
	r = e.run("events", "--mailbox", "office")
	expectOK(t, r)
	if !strings.HasPrefix(r.stdout, "office · office@example.com · ") || !strings.Contains(r.stdout, "office/e1  Office hours") ||
		lastReq(t, g).Path != "/v1.0/users/office@example.com/calendarView" {
		t.Fatalf("%s %s", r.stdout, lastReq(t, g).Path)
	}

	// Usage errors are found before any request.
	before := len(g.Requests())
	expectErr(t, e.run("events", "--days", "101"), 2, "usage")
	expectErr(t, e.run("events", "--to", "friday", "--days", "2"), 2, "usage")
	expectErr(t, e.run("events", "--from", "someday"), 2, "usage")
	expectErr(t, e.run("week", "--top", "51"), 2, "usage")
	if len(g.Requests()) != before {
		t.Fatal("usage errors sent requests")
	}
	// Message and event refs do not mix.
	expectOK(t, e.run("mail", "list"))
	expectOK(t, e.run("week"))
	before = len(g.Requests())
	m = expectErr(t, e.run("mail", "read", "work/e1"), 2, "usage")
	if !strings.Contains(m["error"].(string), "event ref") {
		t.Fatal(m["error"])
	}
	m = expectErr(t, e.run("event", "update", "work/1", "--title", "x"), 2, "usage")
	if !strings.Contains(m["error"].(string), "message ref") {
		t.Fatal(m["error"])
	}
	expectErr(t, e.run("event", "update", "work/e99", "--title", "x"), 2, "usage")
	if len(g.Requests()) != before {
		t.Fatal("usage errors sent requests")
	}
}

// Words are matched here, so a search pages through the whole range (up to
// 1000 events), not just the first --top.
func TestEventsSearchBeyondFirstPage(t *testing.T) {
	e, g := calEnv(t)
	var evs []testfake.Event
	for i := 0; i < 60; i++ {
		evs = append(evs, testfake.Event{ID: fmt.Sprintf("ev-fill-%02d", i), Subject: "Filler", IsOrganizer: true,
			Start: at(i/8, 8+i%8, 0), End: at(i/8, 8+i%8, 30)})
	}
	evs = append(evs, testfake.Event{ID: "ev-needle", Subject: "Needle", Start: at(9, 10, 0), End: at(9, 11, 0), IsOrganizer: true})
	g.SeedCalendar("me", nil, evs)

	out := jsonOut(t, e.run("events", "needle", "--from", "today", "--days", "10", "--json"))
	if hits := out["events"].([]any); len(hits) != 1 || hits[0].(map[string]any)["id"] != "ev-needle" || out["complete"] != true {
		t.Fatalf("%v", out)
	}
	// More hits than --top: partial, incomplete.
	r := e.run("events", "filler", "--from", "today", "--days", "10", "--top", "5")
	if r.code != 1 || errLine(t, r)["kind"] != "incomplete" || strings.Count(r.stdout, "Filler") != 5 {
		t.Fatalf("%d %q %q", r.code, r.stdout, r.stderr)
	}
	// Without words --top still bounds the listing.
	r = e.run("events", "--from", "today", "--days", "10")
	if r.code != 1 || errLine(t, r)["kind"] != "incomplete" {
		t.Fatalf("%d %q", r.code, r.stderr)
	}

	// More than 1000 events in the range: the search stops there and says so.
	evs = nil
	for i := 0; i < 1001; i++ {
		evs = append(evs, testfake.Event{ID: fmt.Sprintf("ev-many-%04d", i), Subject: "Many", IsOrganizer: true,
			Start: at(i/100, 8, 0), End: at(i/100, 9, 0)})
	}
	g.SeedCalendar("me", nil, evs)
	r = e.run("events", "nothing", "--from", "today", "--days", "20")
	if r.code != 1 || errLine(t, r)["kind"] != "incomplete" || !strings.Contains(errLine(t, r)["error"].(string), "1000") {
		t.Fatalf("%d %q", r.code, r.stderr)
	}
}

// An event that covers several days shows on each of them, marked as
// continuing after its first; --json keeps one entry per event.
func TestMultiDayEvents(t *testing.T) {
	e, g := calEnv(t)
	g.SeedCalendar("me", nil, []testfake.Event{
		{ID: "ev-offsite", Subject: "Offsite", AllDay: true, Start: at(1, 0, 0), End: at(4, 0, 0), IsOrganizer: true},
		{ID: "ev-night", Subject: "Night shift", Start: at(0, 22, 0), End: at(1, 6, 0), IsOrganizer: true},
	})
	r := e.run("week")
	expectOK(t, r)
	day := func(n int) string { return dayLabel(at(n, 0, 0)) }
	short := func(n int) string { return weekdaysEN[at(n, 0, 0).Weekday()] + " " + at(n, 0, 0).Format("02.01.") }
	for _, want := range []string{
		"today, " + day(0) + "\n  22:00-" + short(1) + " 06:00  work/e1  Night shift\n",
		"tomorrow, " + day(1) + "\n  " + short(0) + " 22:00-" + short(1) + " 06:00  work/e1  Night shift · continues\n  all day until " + short(3) + "  work/e2  Offsite\n",
		day(2) + "\n  all day until " + short(3) + "  work/e2  Offsite · continues\n",
		day(3) + "\n  all day until " + short(3) + "  work/e2  Offsite · continues\n",
	} {
		if !strings.Contains(r.stdout, want) {
			t.Errorf("missing %q in\n%s", want, r.stdout)
		}
	}
	if strings.Contains(r.stdout, day(4)) {
		t.Fatalf("the offsite ends with %s\n%s", day(3), r.stdout)
	}
	if out := jsonOut(t, e.run("week", "--json")); len(out["events"].([]any)) != 2 {
		t.Fatalf("%v", out)
	}
	de := *e
	de.vars = append(append([]string(nil), e.vars...), "M365_LANG=de")
	if r := de.run("week"); !strings.Contains(r.stdout, "Offsite · Fortsetzung") {
		t.Fatalf("%q", r.stdout)
	}
}

func TestFreeBusy(t *testing.T) {
	e, g := calEnv(t)
	r := e.run("freebusy", "--user", "anna@example.com", "--user", "Ben Example <ben@example.com>", "--user", "carla@example.com",
		"--from", "tomorrow", "--to", "tomorrow")
	expectOK(t, r)
	day := weekdaysEN[at(1, 0, 0).Weekday()] + " " + at(1, 0, 0).Format("02.01.")
	for _, want := range []string{
		"anna@example.com · working hours Mon,Tue,Wed,Thu,Fri,Sat,Sun 08:00-17:00",
		"  " + day + " 08:00-09:00  free\n  " + day + " 09:00-11:00  busy\n  " + day + " 11:00-17:00  free",
		"ben@example.com\n  " + day + " 13:00-14:00  out of office",
		// Working hours in a Windows zone: London 08:00-17:00 is 09:00-18:00 in Zurich.
		"carla@example.com · working hours Mon,Tue,Wed,Thu,Fri,Sat,Sun 08:00-17:00 Europe/London\n  " + day + " 09:00-18:00  free",
	} {
		if !strings.Contains(r.stdout, want) {
			t.Errorf("missing %q in\n%s", want, r.stdout)
		}
	}
	req := lastReq(t, g)
	var body map[string]any
	json.Unmarshal([]byte(req.Body), &body)
	if req.Method != "POST" || req.Path != "/v1.0/me/calendar/getSchedule" || body["availabilityViewInterval"] != float64(30) ||
		body["startTime"].(map[string]any)["timeZone"] != "UTC" || len(body["schedules"].([]any)) != 3 {
		t.Fatalf("%+v", req)
	}
	out := jsonOut(t, e.run("freebusy", "--user", "anna@example.com", "--user", "nobody@example.com", "--from", "tomorrow 08:00", "--to", "tomorrow 12:00", "--json"))
	scheds := out["schedules"].([]any)
	anna := scheds[0].(map[string]any)
	if len(anna["busy"].([]any)) != 1 || anna["busy"].([]any)[0].(map[string]any)["status"] != "busy" ||
		len(anna["free"].([]any)) != 2 || anna["working_hours"].(map[string]any)["start"] != "08:00" {
		t.Fatalf("%v", anna)
	}
	if nobody := scheds[1].(map[string]any); !strings.Contains(nobody["error"].(string), "ErrorMailRecipientNotFound") {
		t.Fatalf("%v", nobody)
	}
	// Read class: works in read-only mode; input errors send nothing.
	ro := *e
	ro.vars = append(append([]string(nil), e.vars...), "M365_READ_ONLY=1")
	expectOK(t, ro.run("freebusy", "--user", "anna@example.com", "--from", "today", "--to", "+2"))
	before := len(g.Requests())
	expectErr(t, e.run("freebusy", "--from", "today", "--to", "tomorrow"), 2, "usage")
	expectErr(t, e.run("freebusy", "--user", "anna@example.com", "--from", "today"), 2, "usage")
	expectErr(t, e.run("freebusy", "--user", "anna@example.com", "--from", "today", "--to", "+120"), 2, "usage")
	expectErr(t, e.run("freebusy", "--user", "anna@example.com", "--from", "today", "--to", "tomorrow", "--interval", "2"), 2, "usage")
	if len(g.Requests()) != before {
		t.Fatal("usage errors sent requests")
	}
}

func TestEventCreate(t *testing.T) {
	e, g := calEnv(t)

	r := e.run("event", "create", "Lunch", "with", "Anna", "--start", "tomorrow 12:30", "--duration", "1h30m", "--location", "Cafe")
	expectOK(t, r)
	if !strings.HasPrefix(r.stdout, "Event created: work/e1 · "+dayLabel(at(1, 0, 0))+" 12:30-14:00 · Lunch with Anna\nLocation: Cafe\n") {
		t.Fatalf("%q", r.stdout)
	}
	post := findLast(t, g, "POST", "/me/events")
	var body map[string]any
	json.Unmarshal([]byte(post.Body), &body)
	if body["subject"] != "Lunch with Anna" || body["start"].(map[string]any)["timeZone"] != "Europe/Zurich" ||
		body["start"].(map[string]any)["dateTime"] != at(1, 12, 30).Format("2006-01-02T15:04:05") || body["isAllDay"] != false {
		t.Fatalf("%s", post.Body)
	}
	if _, ok := body["attendees"]; ok {
		t.Fatal("no attendees")
	}
	// Read back after the create.
	if last := lastReq(t, g); last.Method != "GET" || !strings.HasPrefix(last.Path, "/v1.0/me/events/event-") {
		t.Fatalf("%+v", last)
	}
	var created testfake.Event
	for _, ev := range g.CalendarEvents("me") {
		if ev.Subject == "Lunch with Anna" {
			created = ev
		}
	}
	if !created.Start.Equal(at(1, 12, 30)) || !created.End.Equal(at(1, 14, 0)) || created.Location != "Cafe" {
		t.Fatalf("%+v", created)
	}
	// The new ref is reused by listings.
	if r := e.run("events", "lunch", "--from", "tomorrow", "--days", "1"); !strings.Contains(r.stdout, "work/e1  Lunch with Anna") {
		t.Fatalf("%q", r.stdout)
	}

	// All day, into a named calendar, as JSON.
	out := jsonOut(t, e.run("event", "create", "Holiday", "--all-day", "--start", "+5", "--end", "+6", "--calendar", "Team", "--json"))
	if out["action"] != "created" || out["all_day"] != true || out["start"] != at(5, 0, 0).Format(time.RFC3339) || out["end"] != at(7, 0, 0).Format(time.RFC3339) {
		t.Fatalf("%v", out)
	}
	if p := findLast(t, g, "POST", "/events").Path; p != "/v1.0/me/calendars/cal-team/events" {
		t.Fatal(p)
	}

	// Attendees make it an invitation: send class.
	before := len(g.Requests())
	m := expectErr(t, e.run("event", "create", "Meeting", "--start", "tomorrow 16:00", "--attendee", "Ben Example <ben@example.com>"), 2, "refused")
	if !strings.Contains(m["error"].(string), "policy.send") {
		t.Fatal(m["error"])
	}
	expectErr(t, e.run("event", "create", "Meeting", "--start", "tomorrow 16:00", "--attendee", "ben@example.com", "--force"), 2, "refused")
	expectErr(t, e.run("event", "create", "--start", "tomorrow 16:00"), 2, "usage")
	expectErr(t, e.run("event", "create", "X", "--start", "tomorrow"), 2, "usage")
	expectErr(t, e.run("event", "create", "X", "--start", "tomorrow 10:00", "--end", "9:00"), 2, "usage")
	expectErr(t, e.run("event", "create", "X", "--start", "tomorrow 10:00", "--attendee", "not an address"), 2, "usage")
	if len(g.Requests()) != before {
		t.Fatal("refusals sent requests")
	}

	ok, g2 := calEnv(t, "account.work.policy.send", "true")
	before = len(g2.Requests())
	m = expectErr(t, ok.run("event", "create", "Meeting", "--start", "tomorrow 16:00", "--attendee", "ben@example.com"), 2, "refused")
	if !strings.Contains(m["error"].(string), "--force") || len(g2.Requests()) != before {
		t.Fatal(m["error"])
	}
	out = jsonOut(t, ok.run("event", "create", "Meeting", "--start", "tomorrow 16:00", "--attendee", "Ben Example <ben@example.com>", "--online", "--force", "--json"))
	atts := out["attendees"].([]any)
	if len(atts) != 1 || atts[0].(map[string]any)["address"] != "ben@example.com" || out["online_meeting_url"] == "" {
		t.Fatalf("%v", out)
	}
}

func TestEventUpdate(t *testing.T) {
	e, g := calEnv(t)
	expectOK(t, e.run("week"))

	// Alone on the event: class write. The PATCH carries the etag.
	r := e.run("event", "update", "work/e3", "--title", "Dentist (moved)", "--start", "+2 15:00")
	expectOK(t, r)
	if !strings.HasPrefix(r.stdout, "Event updated: work/e3 · "+dayLabel(at(2, 0, 0))+" 15:00-16:00 · Dentist (moved)") {
		t.Fatalf("%q", r.stdout)
	}
	patch := findLast(t, g, "PATCH", "/me/events/"+evDentist)
	if patch.Header.Get("If-Match") != `W/"ev-dentist-v1"` {
		t.Fatalf("If-Match %q", patch.Header.Get("If-Match"))
	}
	if ev, _ := g.CalendarEvent("me", evDentist); ev.Subject != "Dentist (moved)" || !ev.Start.Equal(at(2, 15, 0)) {
		t.Fatalf("%+v", ev)
	}

	// Someone else changes it between our read and our write: conflict,
	// and nothing changed.
	g.SetHandler(func(w http.ResponseWriter, r *http.Request) bool {
		if r.Method == "PATCH" {
			g.TouchEvent("me", evDentist)
		}
		return false
	})
	m := expectErr(t, e.run("event", "update", "work/e3", "--title", "Lost"), 1, "conflict")
	if !strings.Contains(m["error"].(string), "changed the event") || m["status"] != float64(412) {
		t.Fatal(m)
	}
	g.SetHandler(nil)
	if ev, _ := g.CalendarEvent("me", evDentist); ev.Subject != "Dentist (moved)" {
		t.Fatalf("%+v", ev)
	}
	// An etag from an earlier listing that is stale by now: conflict too.
	expectErr(t, e.run("event", "update", "work/e3", "--title", "Lost", "--etag", `W/"ev-dentist-v1"`), 1, "conflict")
	// Without an etag there is no safe change: nothing is sent.
	g.SetHandler(func(w http.ResponseWriter, r *http.Request) bool {
		if r.Method == "GET" && strings.HasSuffix(r.URL.Path, "/events/"+evDentist) {
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(`{"id":"` + evDentist + `","subject":"x","type":"singleInstance","isOrganizer":true}`))
			return true
		}
		return false
	})
	before := len(g.Requests())
	expectErr(t, e.run("event", "update", "work/e3", "--title", "Blind"), 1, "server")
	if countReq(g, before, "PATCH", "/") != 0 {
		t.Fatal("a change without If-Match was sent")
	}
	g.SetHandler(nil)

	// One occurrence of a series changes alone; --series changes them all.
	expectOK(t, e.run("event", "update", "work/e1", "--location", "Kitchen"))
	if occ, _ := g.CalendarEvent("me", evStandup+"-occ00"); occ.Type != "exception" || occ.Location != "Kitchen" {
		t.Fatalf("%+v", occ)
	}
	if master, _ := g.CalendarEvent("me", evStandup); master.Location != "" {
		t.Fatalf("%+v", master)
	}
	out := jsonOut(t, e.run("event", "update", "work/e1", "--series", "--title", "Daily", "--json"))
	if out["id"] != evStandup || out["type"] != "seriesMaster" {
		t.Fatalf("%v", out)
	}
	m = expectErr(t, e.run("event", "update", evStandup, "--title", "x"), 2, "usage")
	if !strings.Contains(m["error"].(string), "--series") {
		t.Fatal(m["error"])
	}
	expectErr(t, e.run("event", "update", "work/e3", "--series", "--title", "x"), 2, "usage")

	// With attendees: send class, decided after the read; no PATCH.
	before = len(g.Requests())
	m = expectErr(t, e.run("event", "update", "work/e4", "--title", "Planning 2"), 2, "refused")
	if !strings.Contains(m["error"].(string), "with attendees") {
		t.Fatal(m["error"])
	}
	expectErr(t, e.run("event", "update", "work/e4", "--title", "Planning 2", "--force"), 2, "refused")
	if countReq(g, before, "PATCH", "/events/") != 0 || countReq(g, before, "GET", "/events/"+evPlan) != 2 {
		t.Fatal("the refusal must come after the read and before any change")
	}
	// Adding someone is send before any request.
	before = len(g.Requests())
	expectErr(t, e.run("event", "update", "work/e3", "--add-attendee", "carla@example.com"), 2, "refused")
	expectErr(t, e.run("event", "update", "work/e3"), 2, "usage")
	if len(g.Requests()) != before {
		t.Fatal("refusals sent requests")
	}
	// Times are checked against the event as read: no PATCH.
	expectErr(t, e.run("event", "update", "work/e3", "--end", "+2 9:00"), 2, "usage")
	if countReq(g, before, "PATCH", "/") != 0 {
		t.Fatal("an invalid change was sent")
	}

	// With policy.send and --force the attendee list changes.
	ok, g2 := calEnv(t, "account.work.policy.send", "true")
	expectOK(t, ok.run("week"))
	out = jsonOut(t, ok.run("event", "update", "work/e4", "--add-attendee", "Carla <carla@example.com>", "--remove-attendee", "ben@example.com", "--force", "--json"))
	if atts := out["attendees"].([]any); len(atts) != 1 || atts[0].(map[string]any)["address"] != "carla@example.com" {
		t.Fatalf("%v", out)
	}
	if ev, _ := g2.CalendarEvent("me", evPlan); len(ev.Attendees) != 1 {
		t.Fatalf("%+v", ev)
	}
	expectErr(t, ok.run("event", "update", "work/e4", "--remove-attendee", "nobody@example.com", "--force"), 2, "usage")
}

func TestEventDelete(t *testing.T) {
	e, g := calEnv(t)
	expectOK(t, e.run("week"))

	before := len(g.Requests())
	m := expectErr(t, e.run("event", "delete", "work/e3"), 2, "refused")
	if !strings.Contains(m["error"].(string), "--force") || len(g.Requests()) != before {
		t.Fatal(m["error"])
	}
	r := e.run("event", "delete", "work/e3", "--force")
	expectOK(t, r)
	if r.stdout != "Deleted work/e3\n" {
		t.Fatalf("%q", r.stdout)
	}
	if _, ok := g.CalendarEvent("me", evDentist); ok {
		t.Fatal("still there")
	}
	if del := findLast(t, g, "DELETE", "/events/"+evDentist); del.Header.Get("If-Match") == "" {
		t.Fatal("DELETE without If-Match")
	}

	// Organizer with attendees (cancellation) and an invitation (decline):
	// send, refused while policy.send is false, nothing deleted.
	before = len(g.Requests())
	for _, ref := range []string{"work/e4", "work/e2"} {
		m = expectErr(t, e.run("event", "delete", ref, "--force"), 2, "refused")
		if !strings.Contains(m["error"].(string), "policy.send") {
			t.Fatal(m["error"])
		}
	}
	if countReq(g, before, "DELETE", "/") != 0 {
		t.Fatal("refused deletes sent DELETE")
	}

	// One occurrence of a series.
	expectOK(t, e.run("event", "delete", "work/e1", "--force"))
	if out := jsonOut(t, e.run("events", "standup", "--from", "today", "--days", "15", "--json")); len(out["events"].([]any)) != 2 {
		t.Fatalf("%v", out)
	}

	ok, g2 := calEnv(t, "account.work.policy.send", "true")
	expectOK(t, ok.run("week"))
	out := jsonOut(t, ok.run("event", "delete", "work/e4", "--force", "--json"))
	if out["action"] != "deleted" || out["notified"] != true {
		t.Fatalf("%v", out)
	}
	if _, found := g2.CalendarEvent("me", evPlan); found {
		t.Fatal("still there")
	}
}

// Graph ignores If-Match on DELETE (measured). The CLI reads the event
// again right before deleting and compares etags; that catches a change
// since the listing (--etag) or since the class decision, but not one in
// the last moment before the DELETE.
func TestEventDeleteChangedMeanwhile(t *testing.T) {
	e, g := calEnv(t)
	out := jsonOut(t, e.run("week", "--json"))
	listed := out["events"].([]any)[2].(map[string]any)
	if listed["id"] != evDentist {
		t.Fatalf("%v", listed)
	}

	// Changed since the listing: --etag from the listing catches it.
	g.TouchEvent("me", evDentist)
	before := len(g.Requests())
	m := expectErr(t, e.run("event", "delete", "work/e3", "--force", "--etag", listed["etag"].(string)), 1, "conflict")
	if !strings.Contains(m["error"].(string), "changed the event") || countReq(g, before, "DELETE", "/") != 0 {
		t.Fatal(m)
	}

	// Changed between the class decision and the DELETE: the re-read
	// catches it.
	var gets atomic.Int32
	g.SetHandler(func(w http.ResponseWriter, r *http.Request) bool {
		if r.Method == "GET" && strings.HasSuffix(r.URL.Path, "/events/"+evDentist) && gets.Add(1) == 2 {
			g.TouchEvent("me", evDentist)
		}
		return false
	})
	before = len(g.Requests())
	expectErr(t, e.run("event", "delete", "work/e3", "--force"), 1, "conflict")
	if countReq(g, before, "DELETE", "/") != 0 || countReq(g, before, "GET", "/events/"+evDentist) != 2 {
		t.Fatal("the re-read must come right before the DELETE, and a mismatch must stop it")
	}

	// Someone added an attendee meanwhile: the fresh read makes it send,
	// and policy.send is false.
	gets.Store(0)
	g.SetHandler(func(w http.ResponseWriter, r *http.Request) bool {
		if r.Method == "GET" && strings.HasSuffix(r.URL.Path, "/events/"+evDentist) && gets.Add(1) == 2 {
			g.ChangeEvent("me", evDentist, func(ev *testfake.Event) {
				ev.Attendees = append(ev.Attendees, testfake.Attendee{Address: "ben@example.com"})
			})
		}
		return false
	})
	before = len(g.Requests())
	m = expectErr(t, e.run("event", "delete", "work/e3", "--force"), 2, "refused")
	if !strings.Contains(m["error"].(string), "policy.send") || countReq(g, before, "DELETE", "/") != 0 {
		t.Fatal(m)
	}
	if _, ok := g.CalendarEvent("me", evDentist); !ok {
		t.Fatal("deleted despite the refusal")
	}

	// The remaining race: a change in the last moment reaches Graph with a
	// stale If-Match, and Graph deletes anyway.
	g.SetHandler(func(w http.ResponseWriter, r *http.Request) bool {
		if r.Method == "DELETE" {
			g.TouchEvent("me", evSolo2)
		}
		return false
	})
	expectOK(t, e.run("event", "delete", evSolo2, "--force"))
	if _, ok := g.CalendarEvent("me", evSolo2); ok {
		t.Fatal("Graph deletes despite a stale If-Match")
	}
}

func TestEventRespond(t *testing.T) {
	e, g := calEnv(t)
	expectOK(t, e.run("week"))

	before := len(g.Requests())
	expectErr(t, e.run("event", "respond", "work/e2", "accept"), 2, "refused")
	expectErr(t, e.run("event", "respond", "work/e2", "accept", "--force"), 2, "refused")
	expectErr(t, e.run("event", "respond", "work/e2", "maybe"), 2, "usage")
	// A comment without notification would reach no one.
	m := expectErr(t, e.run("event", "respond", "work/e2", "accept", "--no-notify", "--comment", "x"), 2, "usage")
	if !strings.Contains(m["error"].(string), "--comment") {
		t.Fatal(m["error"])
	}
	if len(g.Requests()) != before {
		t.Fatal("refusals sent requests")
	}
	// --no-notify is write: no --force, nothing sent to the organizer.
	r := e.run("event", "respond", "work/e2", "tentative", "--no-notify")
	expectOK(t, r)
	if r.stdout != "Tentatively accepted work/e2; no answer was sent\n" {
		t.Fatalf("%q", r.stdout)
	}
	req := findLast(t, g, "POST", "/tentativelyAccept")
	if req.Body != `{"sendResponse":false}` {
		t.Fatalf("%q", req.Body)
	}
	if ev, _ := g.CalendarEvent("me", evReview); ev.Response != "tentativelyAccepted" || ev.ResponseSent {
		t.Fatalf("%+v", ev)
	}

	ok, g2 := calEnv(t, "account.work.policy.send", "true")
	expectOK(t, ok.run("week"))
	out := jsonOut(t, ok.run("event", "respond", "work/e2", "accept", "--comment", "Gern.", "--force", "--json"))
	if out["action"] != "accept" || out["response_sent"] != true {
		t.Fatalf("%v", out)
	}
	if ev, _ := g2.CalendarEvent("me", evReview); ev.Response != "accepted" || !ev.ResponseSent || ev.Comment != "Gern." {
		t.Fatalf("%+v", ev)
	}
}

func TestContactsAndPeople(t *testing.T) {
	e, g := calEnv(t)
	r := e.run("contacts")
	expectOK(t, r)
	want := "  Anna Example · anna@example.com · Example AG · Lead\n  Ben Example · ben@example.com\n  Jeanne d'Arc · jeanne@example.com · +41 00 000 00 00\n"
	if r.stdout != want {
		t.Fatalf("%q", r.stdout)
	}
	if q := query(t, lastReq(t, g)); lastReq(t, g).Path != "/v1.0/me/contacts" || q.Get("$orderby") != "displayName" || q.Get("$top") != "20" {
		t.Fatalf("%v", q)
	}
	// The first word goes to Microsoft (quotes doubled), the rest is
	// matched here.
	out := jsonOut(t, e.run("contacts", "d'Arc", "--json"))
	if cs := out["contacts"].([]any); len(cs) != 1 || cs[0].(map[string]any)["name"] != "Jeanne d'Arc" {
		t.Fatalf("%v", out)
	}
	q := query(t, lastReq(t, g))
	if f := q.Get("$filter"); f != "startswith(displayName,'d''Arc') or startswith(givenName,'d''Arc') or startswith(surname,'d''Arc')" {
		t.Fatal(f)
	}
	// Ordered by name on the server too, so --top keeps the first names.
	if q.Get("$orderby") != "displayName" {
		t.Fatal(q)
	}
	out = jsonOut(t, e.run("contacts", "example", "ben", "--json"))
	if cs := out["contacts"].([]any); len(cs) != 1 || cs[0].(map[string]any)["emails"].([]any)[0] != "ben@example.com" {
		t.Fatalf("%v", out)
	}

	r = e.run("people", "anna")
	expectOK(t, r)
	if r.stdout != "  Anna Example · anna@example.com · Example AG\n" {
		t.Fatalf("%q", r.stdout)
	}
	if q := query(t, lastReq(t, g)); q.Get("$search") != `"anna"` || !strings.Contains(q.Get("$select"), "scoredEmailAddresses") {
		t.Fatalf("%v", q)
	}
	out = jsonOut(t, e.run("people", "nobody", "--json"))
	if len(out["people"].([]any)) != 0 {
		t.Fatalf("%v", out)
	}
	expectErr(t, e.run("people"), 2, "usage")
}

func TestCalendarProxyMode(t *testing.T) {
	g := testfake.NewGraph()
	defer g.Close()
	seedCalendar(g)
	e := proxyEnv(t, g).set("M365_ALLOW_CUSTOM_BASE=1", "M365_TEST_NOW="+testNow)
	r := e.run("week")
	expectOK(t, r)
	if !strings.Contains(r.stdout, "me/e1  Standup") {
		t.Fatalf("%q", r.stdout)
	}
	expectOK(t, e.run("contacts"))
	expectOK(t, e.run("people", "anna"))
	expectOK(t, e.run("freebusy", "--user", "anna@example.com", "--from", "today", "--to", "tomorrow"))
	for _, req := range g.Requests() {
		if req.Authorization != "" {
			t.Fatal("proxy mode sent Authorization")
		}
	}
	before := len(g.Requests())
	for _, args := range [][]string{
		{"event", "create", "X", "--start", "tomorrow 10:00"},
		{"event", "update", "me/e1", "--title", "x"},
		{"event", "delete", "me/e1", "--force"},
		{"event", "respond", "me/e2", "accept", "--no-notify"},
	} {
		m := expectErr(t, e.run(args...), 2, "refused")
		if !strings.Contains(m["error"].(string), "proxy") {
			t.Fatalf("%v: %v", args, m["error"])
		}
	}
	if len(g.Requests()) != before {
		t.Fatal("refusals sent requests")
	}
}

func TestCalendarGerman(t *testing.T) {
	e, _ := calEnv(t)
	de := *e
	de.vars = append(append([]string(nil), e.vars...), "M365_LANG=de")
	expectOK(t, e.run("week"))
	r := de.run("today")
	expectOK(t, r)
	weekdaysDE := [7]string{"So", "Mo", "Di", "Mi", "Do", "Fr", "Sa"}
	if !strings.Contains(r.stdout, "heute, "+weekdaysDE[today().Weekday()]+" "+today().Format("02.01.2006")) ||
		!strings.Contains(r.stdout, "nicht beantwortet") {
		t.Fatalf("%q", r.stdout)
	}
	m := expectErr(t, de.run("event", "update", "work/e4", "--title", "x", "--force"), 2, "refused")
	if msg := m["error"].(string); !strings.Contains(msg, "eines Termins mit Teilnehmenden") || !strings.Contains(msg, "nichts wurde gesendet") {
		t.Fatal(msg)
	}
	m = expectErr(t, de.run("events", "--days", "200"), 2, "usage")
	if !strings.Contains(m["error"].(string), "Zeitraum") {
		t.Fatal(m["error"])
	}
}

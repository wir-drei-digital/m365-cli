package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/wir-drei-digital/m365-cli/internal/api"
	"github.com/wir-drei-digital/m365-cli/internal/config"
	"github.com/wir-drei-digital/m365-cli/internal/testfake"
)

func zurich(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("Europe/Zurich")
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

func kindOf(err error) string {
	if e, ok := err.(*api.Error); ok {
		return e.Kind
	}
	return ""
}

func TestEventRange(t *testing.T) {
	loc := zurich(t)
	a := &app{lang: "en"}
	// Wednesday, 2 December 2026, 10:30 in Zurich.
	now := time.Date(2026, 12, 2, 10, 30, 0, 0, loc)
	day := func(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, loc) }
	cases := []struct {
		name  string
		in    rangeInput
		from  time.Time
		days  int
		error bool
	}{
		{"default: a week from today", rangeInput{}, day(12, 2), 7, false},
		{"words: 14 days back, 100 days", rangeInput{search: true}, day(11, 18), 100, false},
		{"words with --from: a week", rangeInput{search: true, from: "monday"}, day(12, 7), 7, false},
		{"--to is inclusive", rangeInput{from: "1.12.", to: "3.12."}, day(12, 1), 3, false},
		{"--days", rangeInput{from: "tomorrow", days: 3, daysSet: true}, day(12, 3), 3, false},
		{"--from with a time counts the day", rangeInput{from: "friday 14:00"}, day(12, 4), 7, false},
		{"100 days is the most", rangeInput{days: 100, daysSet: true}, day(12, 2), 100, false},
		{"101 days", rangeInput{days: 101, daysSet: true}, time.Time{}, 0, true},
		{"--to before --from", rangeInput{from: "3.12.", to: "1.12."}, time.Time{}, 0, true},
		{"--to and --days", rangeInput{to: "friday", days: 2, daysSet: true}, time.Time{}, 0, true},
		{"zero days", rangeInput{days: 0, daysSet: true}, time.Time{}, 0, true},
		{"bad date", rangeInput{from: "someday"}, time.Time{}, 0, true},
	}
	for _, c := range cases {
		r, err := a.eventRange(c.in, now, loc)
		if c.error {
			if kindOf(err) != api.KindUsage {
				t.Errorf("%s: want usage, got %v", c.name, err)
			}
			continue
		}
		if err != nil || !r.from.Equal(c.from) || r.days != c.days || !r.to.Equal(c.from.AddDate(0, 0, c.days)) {
			t.Errorf("%s: %v %v %d", c.name, err, r.from, r.days)
		}
	}
}

// The range is computed in local days and sent in UTC; across a daylight
// saving change a day has 23 or 25 hours.
func TestDayRangeDST(t *testing.T) {
	loc := zurich(t)
	r := newDayRange(time.Date(2026, 10, 25, 15, 0, 0, 0, loc), 1) // clocks go back that night
	if utcParam(r.from) != "2026-10-24T22:00:00Z" || utcParam(r.to) != "2026-10-25T23:00:00Z" {
		t.Fatalf("%s %s", utcParam(r.from), utcParam(r.to))
	}
	r = newDayRange(time.Date(2026, 3, 29, 9, 0, 0, 0, loc), 1) // clocks go forward
	if r.to.Sub(r.from) != 23*time.Hour {
		t.Fatalf("%v", r.to.Sub(r.from))
	}
	if n := daysBetween(time.Date(2026, 3, 28, 0, 0, 0, 0, loc), time.Date(2026, 3, 30, 0, 0, 0, 0, loc)); n != 2 {
		t.Fatalf("daysBetween %d", n)
	}
}

func TestParseDuration(t *testing.T) {
	for in, want := range map[string]time.Duration{
		"1h": time.Hour, "90m": 90 * time.Minute, "1h30m": 90 * time.Minute, "1:30": 90 * time.Minute,
		"45": 45 * time.Minute, "1.5h": 90 * time.Minute, "2 h": 2 * time.Hour, "30min": 30 * time.Minute,
		"1,5h": 90 * time.Minute, "336h": 14 * 24 * time.Hour,
	} {
		if got, ok := parseDuration(in); !ok || got != want {
			t.Errorf("%q: %v %v", in, got, ok)
		}
	}
	for _, in := range []string{"", "0", "0m", "337h", "abc", "1:75", "h", "-1h"} {
		if _, ok := parseDuration(in); ok {
			t.Errorf("%q should fail", in)
		}
	}
}

func TestEventTimes(t *testing.T) {
	loc := zurich(t)
	a := &app{lang: "en"}
	now := time.Date(2026, 12, 2, 10, 30, 0, 0, loc) // Wednesday
	at := func(d, h, m int) time.Time { return time.Date(2026, 12, d, h, m, 0, 0, loc) }
	ok := func(name string, in timeInput, cur *span, start, end time.Time) {
		t.Helper()
		sp, err := a.eventTimes(in, cur, now, loc)
		if err != nil || !sp.start.Equal(start) || !sp.end.Equal(end) {
			t.Errorf("%s: %v %v-%v", name, err, sp.start, sp.end)
		}
	}
	bad := func(name string, in timeInput, cur *span) {
		t.Helper()
		if _, err := a.eventTimes(in, cur, now, loc); kindOf(err) != api.KindUsage {
			t.Errorf("%s: want usage, got %v", name, err)
		}
	}
	ok("an hour by default", timeInput{start: "friday 14:00"}, nil, at(4, 14, 0), at(4, 15, 0))
	ok("a bare end time is on the start day", timeInput{start: "friday 14:00", end: "15:30"}, nil, at(4, 14, 0), at(4, 15, 30))
	ok("end on another day", timeInput{start: "friday 14:00", end: "saturday 10:00"}, nil, at(4, 14, 0), at(5, 10, 0))
	ok("duration", timeInput{start: "friday 14:00", duration: "1h30m"}, nil, at(4, 14, 0), at(4, 15, 30))
	ok("all day: one day", timeInput{start: "friday", allDay: true}, nil, at(4, 0, 0), at(5, 0, 0))
	ok("all day: --end is the last day", timeInput{start: "friday", end: "sunday", allDay: true}, nil, at(4, 0, 0), at(7, 0, 0))
	bad("no start", timeInput{}, nil)
	bad("timed start without time", timeInput{start: "friday"}, nil)
	bad("all day with a time", timeInput{start: "friday 14:00", allDay: true}, nil)
	bad("all day with a duration", timeInput{start: "friday", duration: "2h", allDay: true}, nil)
	bad("end and duration", timeInput{start: "friday 14:00", end: "15:00", duration: "1h"}, nil)
	bad("end before start", timeInput{start: "friday 14:00", end: "13:00"}, nil)
	bad("end without time", timeInput{start: "friday 14:00", end: "saturday"}, nil)
	bad("bad duration", timeInput{start: "friday 14:00", duration: "forever"}, nil)
	bad("longer than 14 days", timeInput{start: "friday 14:00", end: "2027-01-30 10:00"}, nil)

	cur := &span{start: at(4, 14, 0), end: at(4, 15, 30)}
	ok("update: a new start keeps the length", timeInput{start: "monday 9:00"}, cur, at(7, 9, 0), at(7, 10, 30))
	ok("update: only the end", timeInput{end: "16:00"}, cur, at(4, 14, 0), at(4, 16, 0))
	ok("update: only a duration", timeInput{duration: "30m"}, cur, at(4, 14, 0), at(4, 14, 30))
	bad("update: end before the kept start", timeInput{end: "13:00"}, cur)
	allDay := &span{start: at(4, 0, 0), end: at(6, 0, 0), allDay: true}
	ok("update all day: keeps the days", timeInput{start: "monday"}, allDay, at(7, 0, 0), at(9, 0, 0))
	ok("update all day: new last day", timeInput{end: "saturday"}, allDay, at(4, 0, 0), at(6, 0, 0))
	bad("update all day: no times", timeInput{start: "monday 9:00"}, allDay)
}

func TestClassDecisions(t *testing.T) {
	if createClass(0) != ClassWrite || createClass(1) != ClassSend {
		t.Fatal("create")
	}
	if respondClass(true) != ClassSend || respondClass(false) != ClassWrite {
		t.Fatal("respond")
	}
	cases := []struct {
		name           string
		f              eventFacts
		attendeeChange bool
		update, delete string
	}{
		{"own event alone", eventFacts{isOrganizer: true}, false, ClassWrite, ClassDelete},
		{"own event, adding someone", eventFacts{isOrganizer: true}, true, ClassSend, ClassDelete},
		{"own meeting with attendees", eventFacts{isOrganizer: true, others: true}, false, ClassSend, ClassSend},
		{"invitation from someone", eventFacts{others: true}, false, ClassSend, ClassSend},
		{"cancelled invitation", eventFacts{others: true, cancelled: true}, false, ClassSend, ClassDelete},
		{"not organizer, nobody else known", eventFacts{}, false, ClassWrite, ClassSend},
	}
	for _, c := range cases {
		if got := updateClass(c.f, c.attendeeChange); got != c.update {
			t.Errorf("%s: update %s, want %s", c.name, got, c.update)
		}
		if got := deleteClass(c.f); got != c.delete {
			t.Errorf("%s: delete %s, want %s", c.name, got, c.delete)
		}
	}
}

func TestHasOthers(t *testing.T) {
	const own = "someone@example.com"
	cases := []struct {
		name      string
		organizer bool
		org       string
		attendees []string
		own       string
		want      bool
	}{
		{"alone", true, own, nil, own, false},
		{"only me on the list", true, own, []string{"Someone@Example.com"}, own, false},
		{"another attendee", true, own, []string{own, "anna@example.com"}, own, true},
		{"invitation: the organizer is someone else", false, "anna@example.com", []string{own}, own, true},
		{"own address unknown: every attendee counts", true, "", []string{own}, "", true},
		{"own address unknown, no attendees", true, "", nil, "", false},
	}
	for _, c := range cases {
		if got := hasOthers(c.organizer, c.org, c.attendees, c.own); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
}

func TestFreeBusyMerging(t *testing.T) {
	loc := zurich(t)
	at := func(d, h, m int) time.Time { return time.Date(2026, 11, d, h, m, 0, 0, loc) }
	got := mergeBusy([]busyBlock{
		{at(30, 13, 0), at(30, 14, 0), "tentative"},
		{at(30, 9, 0), at(30, 10, 0), "busy"},
		{at(30, 9, 30), at(30, 11, 0), "tentative"},
		{at(30, 11, 0), at(30, 11, 30), "oof"}, // touches: merged
		{at(30, 12, 0), at(30, 12, 30), "free"},
	})
	if len(got) != 2 || !got[0].start.Equal(at(30, 9, 0)) || !got[0].end.Equal(at(30, 11, 30)) || got[0].status != "oof" ||
		!got[1].start.Equal(at(30, 13, 0)) || got[1].status != "tentative" {
		t.Fatalf("%+v", got)
	}
	view := busyFromView("0022100", at(30, 8, 0), 30*time.Minute)
	if len(view) != 1 || !view[0].start.Equal(at(30, 9, 0)) || !view[0].end.Equal(at(30, 10, 30)) || view[0].status != "busy" {
		t.Fatalf("view %+v", view)
	}

	wh := workingHours{days: map[time.Weekday]bool{time.Monday: true, time.Tuesday: true}, start: 8 * time.Hour, end: 17 * time.Hour, loc: loc}
	busy := []busyBlock{
		{at(30, 7, 0), at(30, 9, 0), "busy"},
		{at(30, 12, 0), at(30, 13, 0), "workingElsewhere"},
		{at(30, 15, 0), at(30, 18, 0), "busy"},
	}
	// Monday 30.11. to Wednesday 2.12.: Monday and Tuesday are working days.
	free := freeGaps(busy, wh, at(30, 0, 0), time.Date(2026, 12, 2, 0, 0, 0, 0, loc))
	want := [][2]time.Time{{at(30, 9, 0), at(30, 15, 0)}, {time.Date(2026, 12, 1, 8, 0, 0, 0, loc), time.Date(2026, 12, 1, 17, 0, 0, 0, loc)}}
	if len(free) != len(want) {
		t.Fatalf("free %+v", free)
	}
	for i, w := range want {
		if !free[i].start.Equal(w[0]) || !free[i].end.Equal(w[1]) {
			t.Fatalf("free %d: %v-%v", i, free[i].start, free[i].end)
		}
	}
	// A range starting mid-day clips the window.
	free = freeGaps(nil, wh, at(30, 10, 0), at(30, 12, 0))
	if len(free) != 1 || !free[0].start.Equal(at(30, 10, 0)) || !free[0].end.Equal(at(30, 12, 0)) {
		t.Fatalf("clipped %+v", free)
	}
	if d, ok := parseClock("08:30:00.0000000"); !ok || d != 8*time.Hour+30*time.Minute {
		t.Fatal("parseClock")
	}
}

func TestContactFilterEscaping(t *testing.T) {
	if got := odataString("O'Brien"); got != "'O''Brien'" {
		t.Fatal(got)
	}
	want := "startswith(displayName,'d''Arc') or startswith(givenName,'d''Arc') or startswith(surname,'d''Arc')"
	if got := contactFilter("d'Arc"); got != want {
		t.Fatal(got)
	}
	if !matchesWords([]string{"anna", "EXAMPLE"}, "Anna Example", "") || matchesWords([]string{"ben"}, "Anna Example") {
		t.Fatal("matchesWords")
	}
}

func TestGroupByDay(t *testing.T) {
	loc := zurich(t)
	r := newDayRange(time.Date(2026, 11, 30, 0, 0, 0, 0, loc), 3) // 30.11. to 2.12.
	d := func(m time.Month, day, h, min int) time.Time { return time.Date(2026, m, day, h, min, 0, 0, loc) }
	spans := []span{
		{start: d(11, 29, 22, 0), end: d(11, 30, 2, 0)},                                // 0: started before: first day, continued
		{start: d(11, 30, 9, 0), end: d(11, 30, 10, 0)},                                // 1: one day
		{start: d(12, 1, 22, 0), end: d(12, 3, 9, 0)},                                  // 2: overnight, runs past the range
		{start: time.Date(2026, 12, 1, 22, 30, 0, 0, time.UTC), end: d(12, 1, 23, 45)}, // 3: 23:30 in Zurich, on 1.12.
		{start: d(11, 30, 0, 0), end: d(12, 2, 0, 0), allDay: true},                    // 4: all day 30.11. and 1.12.
		{start: d(12, 1, 23, 0), end: d(12, 2, 0, 0)},                                  // 5: ends at midnight: one day
	}
	g := groupByDay(spans, r, loc)
	want := [][]dayItem{
		{{0, true}, {1, false}, {4, false}},
		{{4, true}, {2, false}, {3, false}, {5, false}}, // continuing events first
		{{2, true}},
	}
	if len(g) != 3 {
		t.Fatalf("%+v", g)
	}
	for i, w := range want {
		if fmt.Sprint(g[i].items) != fmt.Sprint(w) {
			t.Errorf("day %d: %v, want %v", i, g[i].items, w)
		}
	}
}

func TestParseGraphTime(t *testing.T) {
	loc := zurich(t)
	got, ok := parseGraphTime(graphDateTime{"2026-11-30T14:00:00.0000000", "Europe/Zurich"}, time.UTC)
	if !ok || !got.Equal(time.Date(2026, 11, 30, 13, 0, 0, 0, time.UTC)) {
		t.Fatal(got)
	}
	got, ok = parseGraphTime(graphDateTime{"2026-11-30T13:00:00.0000000", "UTC"}, loc)
	if !ok || !got.Equal(time.Date(2026, 11, 30, 13, 0, 0, 0, time.UTC)) {
		t.Fatal(got)
	}
	// A Windows zone name falls back to the configured zone.
	got, ok = parseGraphTime(graphDateTime{"2026-11-30T14:00:00", "W. Europe Standard Time"}, loc)
	if !ok || !got.Equal(time.Date(2026, 11, 30, 13, 0, 0, 0, time.UTC)) {
		t.Fatal(got)
	}
	if _, ok := parseGraphTime(graphDateTime{"yesterday", "UTC"}, loc); ok {
		t.Fatal("garbage")
	}
}

// calendarApp is a proxy-mode test app against a fake calendar, its clock
// fixed at Monday, 30 November 2026, 08:00 in Zurich.
func calendarApp(t *testing.T) (*testApp, *testfake.Graph) {
	t.Helper()
	loc := zurich(t)
	g := testfake.NewGraph()
	t.Cleanup(g.Close)
	at := func(d, h, m int) time.Time { return time.Date(2026, 11, d, h, m, 0, 0, loc) }
	g.SeedCalendar("me", nil, []testfake.Event{
		{ID: "ev-standup", Subject: "Standup", Start: at(30, 9, 0), End: at(30, 9, 15), Weekly: 4, IsOrganizer: true,
			Organizer: "someone@example.com"},
		{ID: "ev-review", Subject: "Review", Location: "Room 1", Start: at(30, 14, 0), End: at(30, 15, 30),
			Organizer: "Anna Example <anna@example.com>", Response: "tentativelyAccepted",
			Attendees: []testfake.Attendee{{Name: "Someone", Address: "someone@example.com"}}, OnlineURL: "https://teams.example.com/x"},
		{ID: "ev-offsite", Subject: "Offsite", AllDay: true, Start: time.Date(2026, 12, 2, 0, 0, 0, 0, loc),
			End: time.Date(2026, 12, 4, 0, 0, 0, 0, loc), IsOrganizer: true},
	})
	ta := newTestApp(t, "M365_MODE=proxy", "M365_URL="+g.URL())
	ta.now = at(30, 8, 0)
	return ta, g
}

func TestWeekText(t *testing.T) {
	ta, g := calendarApp(t)
	o := ta.run("week").ok(t)
	want := []string{
		"me · Mon 30.11.2026 to Sun 06.12.2026",
		"",
		"today, Mon 30.11.2026",
		"  09:00-09:15  me/e1  Standup · series",
		"  14:00-15:30  me/e2  Review · Room 1 · tentative · online",
		"",
		"Wed 02.12.2026",
		"  all day until Thu 03.12.  me/e3  Offsite",
		"",
		"Thu 03.12.2026",
		"  all day until Thu 03.12.  me/e3  Offsite · continues",
	}
	lines := strings.Split(o.stdout, "\n")
	for i, w := range want {
		if i >= len(lines) || lines[i] != w {
			t.Fatalf("line %d: %q, want %q\n%s", i, lines[i], w, o.stdout)
		}
	}
	req := g.Requests()[0]
	if req.Path != "/v1.0/me/calendarView" || !strings.Contains(req.Prefer, `outlook.timezone="Europe/Zurich"`) ||
		!strings.Contains(req.RawQuery, "startDateTime=2026-11-29T23%3A00%3A00Z") || !strings.Contains(req.RawQuery, "endDateTime=2026-12-06T23%3A00%3A00Z") {
		t.Fatalf("%+v", req)
	}

	// today shows today and tomorrow, empty days included.
	o = ta.run("today").ok(t)
	if !strings.Contains(o.stdout, "tomorrow, Tue 01.12.2026\n  no events\n") {
		t.Fatalf("%q", o.stdout)
	}
	// German day headers.
	ta.env["M365_LANG"] = "de"
	o = ta.run("today").ok(t)
	if !strings.Contains(o.stdout, "heute, Mo 30.11.2026") || !strings.Contains(o.stdout, "morgen, Di 01.12.2026\n  keine Termine") ||
		!strings.Contains(o.stdout, "Review · Room 1 · mit Vorbehalt") {
		t.Fatalf("%q", o.stdout)
	}
}

// Paging follows nextLink to the configured base only, up to --top; more
// is kind incomplete after the partial list.
func TestEventsPaging(t *testing.T) {
	ta, g := calendarApp(t)
	g.SetCalendarPageSize("me", 2)
	m := ta.run("events", "--days", "30", "--json").json(t)
	if n := len(m["events"].([]any)); n != 6 || m["complete"] != true {
		t.Fatalf("%d %v", n, m["complete"])
	}
	for _, r := range g.Requests() {
		if r.Path != "/v1.0/me/calendarView" {
			t.Fatalf("%s", r.Path)
		}
	}
	o := ta.run("events", "--days", "30", "--top", "3")
	// Three events; the two-day one shows on both days.
	if o.code != 1 || o.err(t)["kind"] != "incomplete" || strings.Count(o.stdout, "me/e")-strings.Count(o.stdout, "continues") != 3 {
		t.Fatalf("%d %q %q", o.code, o.stdout, o.stderr)
	}
}

// Proxy mode reads the calendar but refuses every change, before any
// request.
func TestCalendarWritesRefusedInProxyMode(t *testing.T) {
	ta, g := calendarApp(t)
	ta.run("week").ok(t)
	before := len(g.Requests())
	for _, args := range [][]string{
		{"event", "create", "Lunch", "--start", "tomorrow 12:00"},
		{"event", "update", "me/e1", "--title", "Daily"},
		{"event", "delete", "me/e1", "--force"},
		{"event", "respond", "me/e2", "accept", "--no-notify"},
	} {
		m := ta.run(args...).wantErr(t, 2, "refused")
		if !strings.Contains(m["error"].(string), "proxy") {
			t.Fatalf("%v: %v", args, m["error"])
		}
	}
	if len(g.Requests()) != before {
		t.Fatal("refusals sent requests")
	}
}

// A timezone in the file that is not a real zone stops Graph commands (the
// calendar would be read in the wrong zone) but not config set, which fixes
// it.
func TestBadTimezoneInFile(t *testing.T) {
	g := testfake.NewGraph()
	defer g.Close()
	ta := newTestApp(t, "M365_MODE=proxy", "M365_URL="+g.URL())
	if err := os.MkdirAll(filepath.Dir(ta.env["M365_CONFIG"]), 0o700); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(ta.env["M365_CONFIG"], []byte(`{"timezone":"Local"}`), 0o600)
	m := ta.run("me").wantErr(t, 2, "usage")
	if !strings.Contains(m["error"].(string), "Local") || len(g.Requests()) != 0 {
		t.Fatal(m)
	}
	if proxyOnlyBuild {
		return // config set needs local mode
	}
	ta.env["M365_MODE"] = "local"
	ta.run("config", "set", "timezone", "Local").wantErr(t, 2, "usage")
	ta.run("config", "set", "timezone", "Europe/Zurich").ok(t)
	ta.env["M365_MODE"] = "proxy"
	ta.run("me").ok(t)
}

// M365_TEST_NOW fixes the calendar clock, but only with the test opt-in
// M365_ALLOW_CUSTOM_BASE=1.
func TestTestNow(t *testing.T) {
	ta, _ := calendarApp(t)
	ta.now = time.Time{}
	ta.env["M365_TEST_NOW"] = "2031-03-03T08:00:00+01:00"
	if o := ta.run("week").ok(t); strings.HasPrefix(o.stdout, "me · Mon 03.03.2031") {
		t.Fatal("honoured without the opt-in")
	}
	ta.env["M365_ALLOW_CUSTOM_BASE"] = "1"
	if o := ta.run("week").ok(t); !strings.HasPrefix(o.stdout, "me · Mon 03.03.2031 to Sun 09.03.2031") {
		t.Fatalf("%q", o.stdout)
	}
	ta.env["M365_TEST_NOW"] = "monday"
	ta.run("week").wantErr(t, 2, "usage")
}

// Graph names working-hours zones the Windows way (measured); a colleague
// in London working 08:00-17:00 is free 09:00-18:00 Zurich time.
func TestScheduleWindowsZones(t *testing.T) {
	loc := zurich(t)
	a := &app{lang: "en", res: &config.Resolved{Timezone: "Europe/Zurich"}}
	from := time.Date(2026, 12, 7, 0, 0, 0, 0, loc) // Monday
	to := from.AddDate(0, 0, 1)
	var g graphSchedule
	raw := `{"scheduleId":"carla@example.com","availabilityView":"","scheduleItems":[],
		"workingHours":{"daysOfWeek":["monday"],"startTime":"08:00:00.0000000","endTime":"17:00:00.0000000",
		"timeZone":{"name":"GMT Standard Time"}}}`
	if err := json.Unmarshal([]byte(raw), &g); err != nil {
		t.Fatal(err)
	}
	v := a.schedule(g, from, to, 30*time.Minute)
	if len(v.free) != 1 || v.free[0].start.In(loc).Format("15:04") != "09:00" || v.free[0].end.In(loc).Format("15:04") != "18:00" {
		t.Fatalf("%+v", v.free)
	}
	// A custom zone without a usable name: the configured zone.
	raw = strings.Replace(raw, `"name":"GMT Standard Time"`, `"@odata.type":"#microsoft.graph.customTimeZone","bias":0,"name":"Customized Time Zone"`, 1)
	g = graphSchedule{}
	json.Unmarshal([]byte(raw), &g)
	v = a.schedule(g, from, to, 30*time.Minute)
	if len(v.free) != 1 || v.free[0].start.In(loc).Format("15:04") != "08:00" {
		t.Fatalf("%+v", v.free)
	}
	// Busy items in UTC (as requested) are shown in the configured zone.
	raw = `{"scheduleId":"anna@example.com","availabilityView":"",
		"scheduleItems":[{"status":"busy","start":{"dateTime":"2026-12-07T08:00:00.0000000","timeZone":"UTC"},"end":{"dateTime":"2026-12-07T09:00:00.0000000","timeZone":"UTC"}}],
		"workingHours":{"daysOfWeek":["monday"],"startTime":"08:00:00.0000000","endTime":"17:00:00.0000000","timeZone":{"name":"W. Europe Standard Time"}}}`
	g = graphSchedule{}
	json.Unmarshal([]byte(raw), &g)
	v = a.schedule(g, from, to, 30*time.Minute)
	if len(v.busy) != 1 || v.busy[0].start.In(loc).Format("15:04") != "09:00" || len(v.free) != 2 ||
		v.free[0].end.In(loc).Format("15:04") != "09:00" || v.free[1].start.In(loc).Format("15:04") != "10:00" {
		t.Fatalf("%+v %+v", v.busy, v.free)
	}
}

// Commands whose class can rise at run time, from what the item they touch
// holds, say so in the catalog.
func TestCatalogEscalatesTo(t *testing.T) {
	m := newTestApp(t).run("commands", "--json").json(t)
	got := map[string]any{}
	for _, c := range m["commands"].([]any) {
		e := c.(map[string]any)
		if v, ok := e["escalates_to"]; ok {
			got[e["command"].(string)] = v
		}
	}
	if len(got) != 7 || got["event update"] != "send" || got["event delete"] != "send" ||
		got["mail move"] != "delete" || got["mail folder move"] != "delete" ||
		got["rules create"] != "send" || got["rules update"] != "send" || got["rules enable"] != "send" {
		t.Fatalf("%v", got)
	}
}

// Hits are always cut to --top; when the search cap was reached the message
// says so, whether or not there are more hits than --top.
func TestSearchHits(t *testing.T) {
	evs := []graphEvent{{Subject: "Needle 1"}, {Subject: "Hay"}, {Subject: "Needle 2"}, {Subject: "Needle 3"}}
	cases := []struct {
		name       string
		complete   bool
		top        int
		wantHits   int
		wantDone   bool
		wantReason string
	}{
		{"all read, few hits", true, 5, 3, true, ""},
		{"all read, more hits than --top", true, 2, 2, false, "event.incomplete_hits"},
		{"cap reached, few hits", false, 5, 3, false, "event.incomplete_search"},
		{"cap reached, more hits than --top", false, 2, 2, false, "event.incomplete_search"},
	}
	for _, c := range cases {
		hits, done, reason := searchHits(evs, []string{"needle"}, c.top, c.complete)
		if len(hits) != c.wantHits || done != c.wantDone || reason != c.wantReason {
			t.Errorf("%s: %d %v %q", c.name, len(hits), done, reason)
		}
	}
}

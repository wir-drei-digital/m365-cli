package dates

import (
	"testing"
	"time"
)

func TestParse(t *testing.T) {
	loc, err := time.LoadLocation("Europe/Zurich")
	if err != nil {
		t.Fatal(err)
	}
	// Wednesday, 2 December 2026, 10:30 in Zurich.
	now := time.Date(2026, 12, 2, 10, 30, 0, 0, loc)
	day := func(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, loc) }
	at := func(y int, m time.Month, d, h, min int) time.Time { return time.Date(y, m, d, h, min, 0, 0, loc) }

	cases := []struct {
		in      string
		want    time.Time
		hasTime bool
	}{
		{"today", day(2026, 12, 2), false},
		{"heute", day(2026, 12, 2), false},
		{"tomorrow", day(2026, 12, 3), false},
		{"Morgen", day(2026, 12, 3), false},
		{"yesterday", day(2026, 12, 1), false},
		{"gestern", day(2026, 12, 1), false},
		{"übermorgen", day(2026, 12, 4), false},
		{"wednesday", day(2026, 12, 2), false}, // today counts
		{"friday", day(2026, 12, 4), false},
		{"dienstag", day(2026, 12, 8), false},
		{"mo", day(2026, 12, 7), false},
		{"next wednesday", day(2026, 12, 9), false},
		{"nächsten freitag", day(2026, 12, 4), false},
		{"next week", day(2026, 12, 7), false},
		{"nächste woche", day(2026, 12, 7), false},
		{"+3", day(2026, 12, 5), false},
		{"-2", day(2026, 11, 30), false},
		{"2027-01-15", day(2027, 1, 15), false},
		{"24.12.", day(2026, 12, 24), false},
		{"24.12.2027", day(2027, 12, 24), false},
		{"1.3.27", day(2027, 3, 1), false},
		{"14:00", at(2026, 12, 2, 14, 0), true},
		{"tomorrow 9:15", at(2026, 12, 3, 9, 15), true},
		{"dienstag 14:00", at(2026, 12, 8, 14, 0), true},
		{"morgen um 8 uhr", at(2026, 12, 3, 8, 0), true},
		{"friday at 16:30", at(2026, 12, 4, 16, 30), true},
		{"24.12. 18:00", at(2026, 12, 24, 18, 0), true},
		{"2026-12-10T08:00", at(2026, 12, 10, 8, 0), true},
		{"2026-12-10T08:00:00Z", at(2026, 12, 10, 9, 0), true},
	}
	for _, tc := range cases {
		got, err := Parse(tc.in, now, loc)
		if err != nil {
			t.Errorf("%q: %v", tc.in, err)
			continue
		}
		if !got.Time.Equal(tc.want) || got.HasTime != tc.hasTime {
			t.Errorf("%q = %v (time %v), want %v (time %v)", tc.in, got.Time, got.HasTime, tc.want, tc.hasTime)
		}
	}

	for _, bad := range []string{"", "soon", "31.02.", "2026-13-01", "today 25:00", "tomorrow banana", "14"} {
		if _, err := Parse(bad, now, loc); err == nil {
			t.Errorf("%q should fail", bad)
		}
	}
}

// On the days the clocks change, "14:00" is 14:00 on the wall clock, not
// midnight plus 14 hours.
func TestParseDST(t *testing.T) {
	loc, _ := time.LoadLocation("Europe/Zurich")
	cases := []struct {
		now     time.Time
		in      string
		h, m    int
		day     int
		comment string
	}{
		{time.Date(2027, 3, 28, 9, 0, 0, 0, loc), "14:00", 14, 0, 28, "spring forward, time only"},
		{time.Date(2027, 3, 28, 9, 0, 0, 0, loc), "today 14:00", 14, 0, 28, "spring forward, day and time"},
		{time.Date(2027, 3, 27, 9, 0, 0, 0, loc), "tomorrow 14:00", 14, 0, 28, "spring forward, tomorrow"},
		{time.Date(2026, 10, 25, 9, 0, 0, 0, loc), "14:00", 14, 0, 25, "fall back, time only"},
		{time.Date(2026, 10, 25, 9, 0, 0, 0, loc), "heute 8 uhr", 8, 0, 25, "fall back, German"},
		{time.Date(2026, 10, 24, 9, 0, 0, 0, loc), "morgen 23:30", 23, 30, 25, "fall back, late"},
	}
	for _, tc := range cases {
		got, err := Parse(tc.in, tc.now, loc)
		if err != nil {
			t.Fatalf("%s: %v", tc.comment, err)
		}
		g := got.Time.In(loc)
		if g.Hour() != tc.h || g.Minute() != tc.m || g.Day() != tc.day {
			t.Errorf("%s: %q = %v", tc.comment, tc.in, g)
		}
	}
}

func TestTimeOnly(t *testing.T) {
	for in, want := range map[string][2]int{"15:00": {15, 0}, " 9:30 ": {9, 30}, "14 uhr": {14, 0}, "8h": {8, 0}} {
		h, m, ok := TimeOnly(in)
		if !ok || h != want[0] || m != want[1] {
			t.Errorf("TimeOnly(%q) = %d %d %v", in, h, m, ok)
		}
	}
	for _, in := range []string{"", "tuesday 15:00", "2026-12-01", "25:00", "x"} {
		if _, _, ok := TimeOnly(in); ok {
			t.Errorf("TimeOnly(%q) should fail", in)
		}
	}
}

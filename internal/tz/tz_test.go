package tz

import (
	"testing"
	"time"
	// The binary embeds the zone database (cmd/m365); so does this test, so
	// every target is known to load on Windows too.
	_ "time/tzdata"
)

func TestEveryWindowsZoneLoads(t *testing.T) {
	if len(windowsZones) < 100 {
		t.Fatalf("only %d zones", len(windowsZones))
	}
	for win, iana := range windowsZones {
		if _, err := time.LoadLocation(iana); err != nil {
			t.Errorf("%s -> %s: %v", win, iana, err)
		}
	}
}

func TestLocation(t *testing.T) {
	fallback := time.FixedZone("fallback", 3600)
	cases := map[string]string{
		"Europe/Zurich":           "Europe/Zurich", // IANA first
		"W. Europe Standard Time": "Europe/Berlin", // then Windows
		"GMT Standard Time":       "Europe/London",
		"Pacific Standard Time":   "America/Los_Angeles",
		"UTC":                     "UTC",
		"tzone://Microsoft/Utc":   "UTC",
		"Customized Time Zone":    "fallback", // customTimeZone: no usable name
		"":                        "fallback",
		"Local":                   "fallback",
		"Mars/Olympus":            "fallback",
	}
	for in, want := range cases {
		loc, known := Location(in, fallback)
		if loc.String() != want {
			t.Errorf("%q: %s, want %s", in, loc, want)
		}
		if known != (want != "fallback") {
			t.Errorf("%q: known %v", in, known)
		}
	}
}

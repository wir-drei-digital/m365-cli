// Package tz resolves the time zone names Microsoft Graph returns. Graph
// answers in the zone of the Prefer header (an IANA name), but some places,
// such as getSchedule's workingHours, carry Windows names ("W. Europe
// Standard Time"), and a custom zone may have no usable name at all.
package tz

//go:generate go run ../../tools/genwinzones -out windowszones.go

import (
	"strings"
	"time"
)

// Location resolves name: an IANA name first, then a Windows name through
// CLDR's mapping, else fallback (known is then false). "" and "Local" are
// never taken from the machine; they resolve to fallback.
func Location(name string, fallback *time.Location) (loc *time.Location, known bool) {
	n := strings.TrimSpace(name)
	switch {
	case n == "" || n == "Local":
		return fallback, false
	case strings.EqualFold(n, "UTC"), strings.EqualFold(n, "Etc/UTC"), strings.EqualFold(n, "tzone://Microsoft/Utc"):
		return time.UTC, true
	}
	if l, err := time.LoadLocation(n); err == nil {
		return l, true
	}
	if iana, ok := windowsZones[n]; ok {
		if l, err := time.LoadLocation(iana); err == nil {
			return l, true
		}
	}
	return fallback, false
}

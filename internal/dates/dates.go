// Package dates parses the date and time expressions the calendar and mail
// commands accept, in English and German: today, tomorrow, weekdays, next
// week, +N/-N days, ISO dates and DD.MM.[YYYY], each optionally followed by
// a time (14:00, 14 uhr). All in the configured timezone.
package dates

import (
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// ErrInvalid is returned for input that is not a date expression.
var ErrInvalid = errors.New("not a date")

// Result is a parsed expression. Time is midnight of the day when HasTime
// is false.
type Result struct {
	Time    time.Time
	HasTime bool
}

var weekdays = map[string]time.Weekday{
	"sunday": time.Sunday, "sun": time.Sunday, "sonntag": time.Sunday, "so": time.Sunday,
	"monday": time.Monday, "mon": time.Monday, "montag": time.Monday, "mo": time.Monday,
	"tuesday": time.Tuesday, "tue": time.Tuesday, "dienstag": time.Tuesday, "di": time.Tuesday,
	"wednesday": time.Wednesday, "wed": time.Wednesday, "mittwoch": time.Wednesday, "mi": time.Wednesday,
	"thursday": time.Thursday, "thu": time.Thursday, "donnerstag": time.Thursday, "do": time.Thursday,
	"friday": time.Friday, "fri": time.Friday, "freitag": time.Friday, "fr": time.Friday,
	"saturday": time.Saturday, "sat": time.Saturday, "samstag": time.Saturday, "sa": time.Saturday,
}

var relDays = map[string]int{
	"today": 0, "heute": 0,
	"tomorrow": 1, "morgen": 1,
	"yesterday": -1, "gestern": -1,
	"übermorgen": 2, "uebermorgen": 2,
	"vorgestern": -2,
}

var (
	offsetRe = regexp.MustCompile(`^([+-])(\d{1,3})$`)
	isoRe    = regexp.MustCompile(`^(\d{4})-(\d{2})-(\d{2})$`)
	dotRe    = regexp.MustCompile(`^(\d{1,2})\.(\d{1,2})\.(\d{2}|\d{4})?$`)
	timeRe   = regexp.MustCompile(`^(\d{1,2}):(\d{2})$`)
	hourRe   = regexp.MustCompile(`^(\d{1,2})(uhr|h)$`)
)

func midnight(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, t.Location())
}

func date(y, m, d int, loc *time.Location) (time.Time, bool) {
	t := time.Date(y, time.Month(m), d, 0, 0, 0, 0, loc)
	if t.Year() != y || int(t.Month()) != m || t.Day() != d {
		return time.Time{}, false // 31.02. and friends
	}
	return t, true
}

// parseTime reads a time from the tail tokens: "14:00", "14uhr", "14 uhr".
func parseTime(toks []string) (h, m int, ok bool) {
	s := strings.Join(toks, "")
	if mm := timeRe.FindStringSubmatch(s); mm != nil {
		h, _ = strconv.Atoi(mm[1])
		m, _ = strconv.Atoi(mm[2])
	} else if mm := hourRe.FindStringSubmatch(s); mm != nil {
		h, _ = strconv.Atoi(mm[1])
	} else {
		return 0, 0, false
	}
	if h > 23 || m > 59 {
		return 0, 0, false
	}
	return h, m, true
}

// parseDay reads a day from the head tokens and reports how many it used.
func parseDay(toks []string, now time.Time, loc *time.Location) (time.Time, int, bool) {
	today := midnight(now.In(loc))
	first := toks[0]
	if len(toks) >= 2 {
		pair := first + " " + toks[1]
		switch pair {
		case "next week", "nächste woche", "naechste woche":
			wd := int(today.Weekday()+6) % 7 // days since Monday
			return today.AddDate(0, 0, 7-wd), 2, true
		}
		if first == "next" || first == "nächsten" || first == "naechsten" || first == "nächster" || first == "naechster" {
			if wd, ok := weekdays[toks[1]]; ok {
				d := (int(wd) - int(today.Weekday()) + 7) % 7
				if d == 0 {
					d = 7
				}
				return today.AddDate(0, 0, d), 2, true
			}
		}
	}
	if d, ok := relDays[first]; ok {
		return today.AddDate(0, 0, d), 1, true
	}
	if wd, ok := weekdays[first]; ok {
		d := (int(wd) - int(today.Weekday()) + 7) % 7
		return today.AddDate(0, 0, d), 1, true
	}
	if m := offsetRe.FindStringSubmatch(first); m != nil {
		n, _ := strconv.Atoi(m[2])
		if m[1] == "-" {
			n = -n
		}
		return today.AddDate(0, 0, n), 1, true
	}
	if m := isoRe.FindStringSubmatch(first); m != nil {
		y, _ := strconv.Atoi(m[1])
		mo, _ := strconv.Atoi(m[2])
		d, _ := strconv.Atoi(m[3])
		t, ok := date(y, mo, d, loc)
		return t, 1, ok
	}
	if m := dotRe.FindStringSubmatch(first); m != nil {
		d, _ := strconv.Atoi(m[1])
		mo, _ := strconv.Atoi(m[2])
		y := today.Year()
		if m[3] != "" {
			y, _ = strconv.Atoi(m[3])
			if len(m[3]) == 2 {
				y += 2000
			}
		}
		t, ok := date(y, mo, d, loc)
		return t, 1, ok
	}
	return time.Time{}, 0, false
}

// Parse reads s relative to now in loc.
func Parse(s string, now time.Time, loc *time.Location) (Result, error) {
	in := strings.ToLower(strings.TrimSpace(s))
	if in == "" {
		return Result{}, ErrInvalid
	}
	// Full ISO timestamps, with or without offset.
	for _, layout := range []string{time.RFC3339, "2006-01-02T15:04:05", "2006-01-02T15:04"} {
		if t, err := time.ParseInLocation(layout, strings.ToUpper(in), loc); err == nil {
			return Result{Time: t.In(loc), HasTime: true}, nil
		}
	}
	toks := strings.Fields(in)
	// A time alone means today.
	if h, m, ok := parseTime(toks); ok {
		y, mo, d := now.In(loc).Date()
		return Result{Time: time.Date(y, mo, d, h, m, 0, 0, loc), HasTime: true}, nil
	}
	day, used, ok := parseDay(toks, now, loc)
	if !ok {
		return Result{}, ErrInvalid
	}
	rest := toks[used:]
	if len(rest) == 0 {
		return Result{Time: day}, nil
	}
	if len(rest) > 0 && (rest[0] == "at" || rest[0] == "um") {
		rest = rest[1:]
	}
	h, m, ok := parseTime(rest)
	if !ok {
		return Result{}, ErrInvalid
	}
	t := time.Date(day.Year(), day.Month(), day.Day(), h, m, 0, 0, loc)
	return Result{Time: t, HasTime: true}, nil
}

// TimeOnly reports whether s is a time without a day ("15:00", "15 uhr"),
// and returns it. Callers use it where a bare time belongs to another day
// than today, such as the end of an event that starts on Tuesday.
func TimeOnly(s string) (h, m int, ok bool) {
	toks := strings.Fields(strings.ToLower(strings.TrimSpace(s)))
	if len(toks) == 0 {
		return 0, 0, false
	}
	return parseTime(toks)
}

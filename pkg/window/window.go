// Package window decides when updates may be installed.
//
// An update window is written as optional days and a time range, such as
// "Sat,Sun 02:00-06:00". Several are separated by semicolons.
package window

import (
	"fmt"
	"strings"
	"time"
)

const minutesPerDay = 24 * 60

// span is one time range on some days of the week. A range that ends before it
// starts runs past midnight and belongs to the day it starts on.
type span struct {
	days       [7]bool
	start, end int // minutes since midnight
}

// Windows are the times updates may be installed. Without any, that is always.
type Windows struct {
	spans []span
	text  string
}

// Parse reads windows such as "Mon-Fri 22:00-06:00; Sat,Sun 01:00-08:00".
// An empty string gives no windows, so updates are always allowed.
func Parse(text string) (Windows, error) {
	w := Windows{text: strings.TrimSpace(text)}
	for _, part := range strings.Split(w.text, ";") {
		if strings.TrimSpace(part) == "" {
			continue
		}
		s, err := parseSpan(part)
		if err != nil {
			return Windows{}, fmt.Errorf("invalid update window %q: %w", strings.TrimSpace(part), err)
		}
		w.spans = append(w.spans, s)
	}
	if w.text != "" && len(w.spans) == 0 {
		// Reading this as "always" would install updates at any time.
		return Windows{}, fmt.Errorf("invalid update window %q: it has no times", w.text)
	}
	return w, nil
}

func parseSpan(text string) (span, error) {
	var s span
	fields := strings.Fields(text)
	switch len(fields) {
	case 1:
		for i := range s.days {
			s.days[i] = true
		}
	case 2:
		if err := s.parseDays(fields[0]); err != nil {
			return s, err
		}
	default:
		return s, fmt.Errorf(`expected something like "Sat,Sun 02:00-06:00"`)
	}

	from, to, found := strings.Cut(fields[len(fields)-1], "-")
	if !found {
		return s, fmt.Errorf(`expected a time range such as "02:00-06:00"`)
	}
	var err error
	if s.start, err = parseTime(from); err != nil {
		return s, err
	}
	if s.end, err = parseTime(to); err != nil {
		return s, err
	}
	if s.start == minutesPerDay {
		return s, fmt.Errorf("a window can't start at 24:00; use 00:00")
	}
	if s.start == s.end {
		return s, fmt.Errorf("it starts and ends at the same time; use 00:00-24:00 for a whole day")
	}
	return s, nil
}

func (s *span) parseDays(text string) error {
	for _, item := range strings.Split(text, ",") {
		from, to, isRange := strings.Cut(item, "-")
		first, err := parseDay(from)
		if err != nil {
			return err
		}
		last := first
		if isRange {
			if last, err = parseDay(to); err != nil {
				return err
			}
		}
		for d := first; ; d = (d + 1) % 7 {
			s.days[d] = true
			if d == last {
				break
			}
		}
	}
	return nil
}

func parseDay(text string) (time.Weekday, error) {
	for d := time.Sunday; d <= time.Saturday; d++ {
		if strings.EqualFold(text, d.String()) || strings.EqualFold(text, d.String()[:3]) {
			return d, nil
		}
	}
	return 0, fmt.Errorf("%q is not a day; use Mon, Tue, Wed, Thu, Fri, Sat or Sun", text)
}

func parseTime(text string) (int, error) {
	if text == "24:00" {
		return minutesPerDay, nil
	}
	t, err := time.Parse("15:04", text)
	if err != nil {
		return 0, fmt.Errorf("%q is not a time; use 24-hour times such as 02:00", text)
	}
	return t.Hour()*60 + t.Minute(), nil
}

// String returns the windows as they were written.
func (w Windows) String() string { return w.text }

// Always reports whether there are no windows, so that updates may be
// installed at any time.
func (w Windows) Always() bool { return len(w.spans) == 0 }

// Open reports whether updates may be installed at t, in the time zone of t.
func (w Windows) Open(t time.Time) bool {
	if w.Always() {
		return true
	}
	minute := t.Hour()*60 + t.Minute()
	today, yesterday := t.Weekday(), (t.Weekday()+6)%7
	for _, s := range w.spans {
		if s.start < s.end {
			if s.days[today] && minute >= s.start && minute < s.end {
				return true
			}
			continue
		}
		if s.days[today] && minute >= s.start || s.days[yesterday] && minute < s.end {
			return true
		}
	}
	return false
}

// NextOpen returns when the first window after t starts. It returns the zero
// time when there are no windows.
func (w Windows) NextOpen(t time.Time) time.Time {
	var next time.Time
	for _, s := range w.spans {
		for i := 0; i <= 7; i++ {
			start := time.Date(t.Year(), t.Month(), t.Day()+i, s.start/60, s.start%60, 0, 0, t.Location())
			if !s.days[start.Weekday()] || !start.After(t) {
				continue
			}
			if next.IsZero() || start.Before(next) {
				next = start
			}
			break
		}
	}
	return next
}

// Closed returns why no updates may be installed at t, or an empty string when
// they may.
func (w Windows) Closed(t time.Time) string {
	if w.Open(t) {
		return ""
	}
	return "outside the update window, which opens " + w.NextOpen(t).Format("Mon 2 Jan 15:04")
}

// Schedule is when runs start. The schedules of robfig/cron satisfy it.
type Schedule interface {
	Next(time.Time) time.Time
}

// Reaches reports whether a run of the schedule ever starts inside a window. If
// none does, no update is ever installed. It looks a year ahead, or as many
// runs as is reasonable for a very frequent schedule.
func (w Windows) Reaches(s Schedule, from time.Time) bool {
	if w.Always() {
		return true
	}
	const maxRuns = 50_000
	end := from.AddDate(1, 0, 0)
	run := from
	for i := 0; i < maxRuns; i++ {
		run = s.Next(run)
		if run.IsZero() || run.After(end) {
			return false
		}
		if w.Open(run) {
			return true
		}
	}
	return true
}

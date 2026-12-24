package window

import (
	"testing"
	"time"

	"github.com/robfig/cron"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 2026-12-26 is a Saturday.
func at(t *testing.T, s string) time.Time {
	t.Helper()
	v, err := time.ParseInLocation("2006-01-02 15:04", s, time.UTC)
	require.NoError(t, err)
	return v
}

func TestOpen(t *testing.T) {
	for _, tc := range []struct {
		window, at string
		open       bool
	}{
		{"", "2026-12-26 12:00", true},
		{"02:00-06:00", "2026-12-26 01:59", false},
		{"02:00-06:00", "2026-12-26 02:00", true},
		{"02:00-06:00", "2026-12-26 05:59", true},
		{"02:00-06:00", "2026-12-26 06:00", false},
		{"Sat,Sun 02:00-06:00", "2026-12-27 03:00", true},
		{"Sat,Sun 02:00-06:00", "2026-12-28 03:00", false},
		{"saturday 02:00-06:00", "2026-12-26 03:00", true},
		// Past midnight, the window belongs to the day it starts on.
		{"Sat 22:00-04:00", "2026-12-26 23:00", true},
		{"Sat 22:00-04:00", "2026-12-27 03:59", true},
		{"Sat 22:00-04:00", "2026-12-26 03:00", false},
		{"Sat 22:00-04:00", "2026-12-27 23:00", false},
		// Days past the end of the week.
		{"Fri-Mon 10:00-11:00", "2026-12-28 10:30", true},
		{"Fri-Mon 10:00-11:00", "2026-12-29 10:30", false},
		{"Sat 00:00-24:00", "2026-12-26 23:59", true},
		{"Sat 00:00-24:00", "2026-12-27 00:00", false},
		{"Mon 01:00-02:00; Sat 12:00-13:00", "2026-12-26 12:30", true},
	} {
		w, err := Parse(tc.window)
		require.NoError(t, err, tc.window)
		assert.Equal(t, tc.open, w.Open(at(t, tc.at)), "%q at %s", tc.window, tc.at)
		assert.Equal(t, tc.open, w.Closed(at(t, tc.at)) == "", "%q at %s", tc.window, tc.at)
	}
}

// A mistake must not be read as "always".
func TestParseRejects(t *testing.T) {
	for _, s := range []string{
		";", "Sat", "02:00", "2-6", "02:00-02:00", "25:00-26:00", "24:00-06:00", "02:00-06:60",
		"Someday 02:00-06:00", "Sat- 02:00-06:00", "Sat, Sun 02:00-06:00", "Sat 02:00 - 06:00",
		"02:00-06:00,Sat 01:00-02:00",
	} {
		_, err := Parse(s)
		assert.Error(t, err, s)
	}
}

func TestNextOpen(t *testing.T) {
	for _, tc := range []struct{ window, from, want string }{
		{"02:00-06:00", "2026-12-26 01:00", "2026-12-26 02:00"},
		{"02:00-06:00", "2026-12-26 07:00", "2026-12-27 02:00"},
		{"Sat 02:00-06:00", "2026-12-26 02:00", "2027-01-02 02:00"},
		{"Sat 02:00-06:00; Tue 03:00-04:00", "2026-12-26 07:00", "2026-12-29 03:00"},
	} {
		w, err := Parse(tc.window)
		require.NoError(t, err)
		assert.Equal(t, at(t, tc.want), w.NextOpen(at(t, tc.from)), tc.window)
	}
	assert.True(t, Windows{}.NextOpen(time.Now()).IsZero())
}

func TestReaches(t *testing.T) {
	from := at(t, "2026-12-24 15:00")
	for _, tc := range []struct {
		window, schedule string
		want             bool
	}{
		{"", "@every 24h", true},
		{"02:00-06:00", "@every 24h", false}, // always at 15:00
		{"02:00-06:00", "@every 1h", true},
		{"02:00-06:00", "0 0 4 * * *", true},
		{"02:00-06:00", "0 0 12 * * *", false},
		{"Sat 02:00-06:00", "0 0 4 1 * *", true}, // a first of the month on a Saturday
		{"Sat 02:00-06:00", "* * * * * *", true}, // too frequent to look a week ahead
	} {
		w, err := Parse(tc.window)
		require.NoError(t, err)
		s, err := cron.Parse(tc.schedule)
		require.NoError(t, err)
		assert.Equal(t, tc.want, w.Reaches(s, from), "%q with %q", tc.window, tc.schedule)
	}
}

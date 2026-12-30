package store

import (
	"testing"
	"time"
)

func TestDayStart(t *testing.T) {
	at := func(s string) int64 {
		v, _ := time.Parse(time.RFC3339, s)
		return v.UnixMilli()
	}
	for _, c := range []struct {
		zone string
		y, d int
		m    time.Month
		want string
	}{
		{"America/Santiago", 2026, 6, time.September, "2026-09-06T04:00:00Z"},
		{"America/Santiago", 2026, 7, time.September, "2026-09-07T03:00:00Z"},
		{"America/Havana", 2026, 8, time.March, "2026-03-08T05:00:00Z"},
		{"Europe/Paris", 2026, 29, time.March, "2026-03-28T23:00:00Z"},
		{"Europe/Paris", 2026, 31, time.March, "2026-03-30T22:00:00Z"},
		{"Europe/Paris", 2026, 32, time.March, "2026-03-31T22:00:00Z"},
		{"UTC", 2026, 1, time.January, "2026-01-01T00:00:00Z"},
	} {
		loc, _ := time.LoadLocation(c.zone)
		if got := DayStart(loc, c.y, c.m, c.d); got != at(c.want) {
			t.Errorf("%s %d-%v-%d: %s, want %s", c.zone, c.y, c.m, c.d, time.UnixMilli(got).UTC().Format(time.RFC3339), c.want)
		}
	}
}

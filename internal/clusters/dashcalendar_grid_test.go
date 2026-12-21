package clusters

import (
	"testing"
	"time"
)

func calParis(t *testing.T) *time.Location {
	t.Helper()
	l, err := time.LoadLocation("Europe/Paris")
	if err != nil {
		t.Skip("no tzdata: ", err)
	}
	return l
}

func calAt(l *time.Location, y int, mo time.Month, d, h, mi int) int64 {
	return time.Date(y, mo, d, h, mi, 0, 0, l).Unix()
}

func calCell(c *float64) string {
	if c == nil {
		return "null"
	}
	return time.Duration(*c * float64(time.Second)).String()
}

func TestCalendarGridLaysTheMeansOnTheLocalHours(t *testing.T) {
	p := calParis(t)
	utc := time.UTC
	cases := []struct {
		name   string
		points []CurvePoint
		loc    *time.Location
		now    time.Time
		days   int
		dates  []string
		cells  map[[2]int]float64 // (row, hour) -> value; every other cell of a row is null
		lens   []int              // length of each row, 0: 24
	}{
		{
			name: "mean per hour, hole of collection stays null, today stops at the current hour",
			points: []CurvePoint{
				{calAt(utc, 2026, 11, 10, 3, 0), 2}, {calAt(utc, 2026, 11, 10, 3, 55), 4},
				{calAt(utc, 2026, 11, 11, 5, 0), 7},
				{calAt(utc, 2026, 11, 11, 15, 0), 99}, // after now
				{calAt(utc, 2026, 11, 8, 3, 0), 50},   // before the first day
			},
			loc: utc, now: time.Date(2026, 11, 11, 6, 30, 0, 0, utc), days: 2,
			dates: []string{"2026-11-10", "2026-11-11"},
			cells: map[[2]int]float64{{0, 3}: 3, {1, 5}: 7},
			lens:  []int{24, 7},
		},
		{
			name:   "7 days are 7 rows",
			points: nil,
			loc:    utc, now: time.Date(2026, 12, 21, 23, 59, 0, 0, utc), days: 7,
			dates: []string{"2026-12-15", "2026-12-16", "2026-12-17", "2026-12-18", "2026-12-19", "2026-12-20", "2026-12-21"},
			cells: map[[2]int]float64{},
			lens:  []int{24, 24, 24, 24, 24, 24, 24},
		},
		{
			name: "doubled hour of 25 October 2026 is averaged over both passes",
			points: []CurvePoint{
				{calAt(utc, 2026, 10, 25, 0, 10), 10}, // 02:10 Paris (summer time)
				{calAt(utc, 2026, 10, 25, 1, 10), 20}, // 02:10 Paris (winter time)
				{calAt(utc, 2026, 10, 25, 2, 10), 30}, // 03:10 Paris
			},
			loc: p, now: time.Date(2026, 10, 26, 8, 0, 0, 0, p), days: 2,
			dates: []string{"2026-10-25", "2026-10-26"},
			cells: map[[2]int]float64{{0, 2}: 15, {0, 3}: 30},
			lens:  []int{24, 9},
		},
		{
			name: "skipped hour of 28 March 2027 stays null",
			points: []CurvePoint{
				{calAt(utc, 2027, 3, 28, 0, 30), 1}, // 01:30 Paris
				{calAt(utc, 2027, 3, 28, 1, 30), 3}, // 03:30 Paris
			},
			loc: p, now: time.Date(2027, 3, 28, 12, 0, 0, 0, p), days: 1,
			dates: []string{"2027-03-28"},
			cells: map[[2]int]float64{{0, 1}: 1, {0, 3}: 3},
			lens:  []int{13},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			from, dates, hours := calendarGrid(tc.points, tc.loc, tc.now, tc.days)
			if len(dates) != tc.days || len(hours) != tc.days {
				t.Fatalf("%d dates, %d rows, want %d", len(dates), len(hours), tc.days)
			}
			for i, d := range tc.dates {
				if dates[i] != d {
					t.Errorf("date %d: %s, want %s", i, dates[i], d)
				}
				if len(hours[i]) != tc.lens[i] {
					t.Errorf("row %d has %d cells, want %d", i, len(hours[i]), tc.lens[i])
				}
				for h, c := range hours[i] {
					want, has := tc.cells[[2]int{i, h}]
					if has != (c != nil) || has && *c != want {
						t.Errorf("cell %s %02d: %v, want %v (present %v)", d, h, calCell(c), want, has)
					}
				}
			}
			first, _ := time.ParseInLocation("2006-01-02", tc.dates[0], tc.loc)
			if from != first.Unix() {
				t.Errorf("from %d, want %d", from, first.Unix())
			}
		})
	}
}

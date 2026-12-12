package streams

import "testing"

// D2: the count of before is that of the last period above the count now that lasted 24 h.
func TestBeforeByPeriodTable(t *testing.T) {
	rep := func(n int, spec ...int64) []int64 {
		var out []int64
		for i := 0; i < n; i++ {
			out = append(out, spec...)
		}
		return out
	}
	cat := func(parts ...[]int64) []int64 {
		var out []int64
		for _, p := range parts {
			out = append(out, p...)
		}
		return out
	}
	for _, c := range []struct {
		name   string
		spec   []int64
		state  Presence
		count  int
		from   int64
		hole   int64
		red    bool
		reason string
	}{
		{"brief surges of 3 every 20 h after 10 days at 3: the drop is the end of the 10 days, neutral",
			cat([]int64{10 * day, 3}, rep(10, 20*hourMs, 2, 10*60_000, 3), []int64{hourMs, 2}), PresenceDropped, 3, 10 * day, 0, false, ""},
		{"3 for 5 days, 2 for 30 h, 3 for 10 min, 2: the brief 3 is no period",
			[]int64{5 * day, 3, 30 * hourMs, 2, 10 * 60_000, 3, 60_000, 2}, PresenceDropped, 3, 5 * day, 0, true, ""},
		{"3 with a hollow of 10 min every 20 h then 2 for an hour: 3 before, an hour ago",
			cat(rep(5, 20*hourMs, 3, 10*60_000, 2), []int64{20 * hourMs, 3, hourMs, 2}), PresenceDropped, 3, 5*(20*hourMs+10*60_000) + 20*hourMs, 0, true, ""},
		{"3, 0 for 8 days, 1 for 10 min, 0: absent, 3 before",
			[]int64{5 * day, 3, 8 * day, 0, 10 * 60_000, 1, 60_000, 0}, PresenceAbsent, 3, 5 * day, 0, true, ""},
		{"an unknown reading in the middle of the period is skipped",
			[]int64{3 * day, 3, day, -1, 2 * day, 3, hourMs, 2}, PresenceDropped, 3, 6 * day, 0, true, ""},
		{"an unknown reading right after the period: the date is a hole",
			[]int64{3 * day, 3, day, -1, day, 2}, PresenceDropped, 3, 0, day, true, ""},
		{"never above: stable", []int64{5 * day, 1, 5 * day, 2}, PresenceStable, 0, 0, 0, false, ""},
	} {
		iv := ivs(c.spec...)
		now := iv[len(iv)-1].To
		b := BeforeOf(iv, now)
		from := c.from
		if from == 0 && c.hole == 0 && c.count > 0 {
			from = 3 * day
		}
		if b.State != c.state || b.Count != c.count || b.Red != c.red || b.HoleMs != c.hole || (c.count > 0 && c.hole == 0 && b.DropFrom != from) {
			t.Errorf("%s: %+v", c.name, b)
		}
	}
}

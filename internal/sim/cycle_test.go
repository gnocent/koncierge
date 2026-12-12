package sim

import (
	"math"
	"testing"
	"time"

	"koncierge/internal/clock"
)

// The night is a third of the day, the ramps are between, and an hour never changes the rate by more than a
// quarter.
func TestCycleShapeIsADayAndANight(t *testing.T) {
	day := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		hour int
		want float64
	}{{0, 1.0 / 3}, {2, 1.0 / 3}, {12, 1}, {14, 1}, {23, 1.0 / 3}} {
		if got := cycleShape(day.Add(time.Duration(c.hour) * time.Hour)); math.Abs(got-c.want) > 1e-9 {
			t.Errorf("%02d:00: %g, want %g", c.hour, got, c.want)
		}
	}
	for at := day; at.Before(day.Add(24 * time.Hour)); at = at.Add(cycleStep) {
		a, b := cycleShape(at), cycleShape(at.Add(time.Hour))
		if b/a > 1.25 || a/b > 1.25 {
			t.Fatalf("%v: %g then %g an hour later", at, a, b)
		}
	}
}

// meanRate is the mean of the rates of a topic over [from, to), by slices.
func meanRate(topic string, from, to time.Time) float64 {
	sum, n := 0.0, 0
	for at := from; at.Before(to); at = at.Add(cycleStep) {
		r, _ := CycleRate(topic, at, 0, false)
		sum += r
		n++
	}
	return sum / float64(n)
}

// A topic that has no incident reads close to its usual at any time of the day: its last hour against the same hour of
// the day before stays within 35 % (the ramps and the noise of a day), the gap that a pill of 25 % would flag being the
// incidents'. The topics are not the same each day: the day before is not the day.
func TestCycleCalmTopicsStayCloseToTheirHabit(t *testing.T) {
	start := time.Date(2026, 11, 8, 0, 0, 0, 0, time.UTC)
	worst, at := 0.0, time.Time{}
	for _, ct := range CycleTopics {
		for tt := start; tt.Before(start.Add(24 * time.Hour)); tt = tt.Add(cycleStep) {
			now := meanRate(ct.Name, tt.Add(-time.Hour), tt)
			hour := tt.Truncate(time.Hour)
			usual := meanRate(ct.Name, hour.Add(-24*time.Hour), hour.Add(-23*time.Hour))
			if d := math.Abs(now/usual - 1); d > worst {
				worst, at = d, tt
			}
		}
	}
	if worst > 0.35 {
		t.Errorf("the last hour is %.0f %% from the same hour of the day before at %v", worst*100, at)
	}
}

// The noise is the one of the day: the same name and date give the same rate, two days are not the same, and it
// stays within its share.
func TestCycleNoiseIsDeterministicAndModerate(t *testing.T) {
	d1 := time.Date(2026, 11, 8, 14, 0, 0, 0, time.UTC)
	d2 := d1.Add(24 * time.Hour)
	a, _ := CycleRate("shop.carts", d1, 0, false)
	b, _ := CycleRate("shop.carts", d1, 0, false)
	c, _ := CycleRate("shop.carts", d2, 0, false)
	if a != b || a == c {
		t.Errorf("the same date gives %g and %g, the day after %g", a, b, c)
	}
	for _, ct := range CycleTopics {
		for at := d1; at.Before(d1.Add(10 * 24 * time.Hour)); at = at.Add(time.Hour) {
			r, _ := CycleRate(ct.Name, at, 0, false)
			if f := r / (ct.Peak * cycleShape(at)); f < 1-cycleNoiseShare-1e-9 || f > 1+cycleNoiseShare+1e-9 {
				t.Fatalf("%s at %v: %.3f of its cycle", ct.Name, at, f)
			}
		}
	}
	if _, ok := CycleRate("dlq.web", d1, 0, false); ok {
		t.Error("a flat topic has no cycle")
	}
}

// slices plays a preset for the given time in slices of the step and gives, for each topic, the messages written in
// each slice, and for each group the lag at the end of each slice.
func play(t *testing.T, name string, start time.Time, span time.Duration) (msgs map[string][]int64, lag map[string][]int64, c *Cluster) {
	t.Helper()
	clk := clock.NewManual(start)
	c, err := New(name, clk)
	if err != nil {
		t.Fatal(err)
	}
	msgs, lag = map[string][]int64{}, map[string][]int64{}
	prev := map[string]int64{}
	for after := time.Duration(0); after < span; after += cycleStep {
		clk.Advance(cycleStep)
		s := sample(t, c)
		for topic, parts := range s.End {
			var sum int64
			for _, e := range parts {
				sum += e
			}
			if p, ok := prev[topic]; ok {
				msgs[topic] = append(msgs[topic], sum-p)
			}
			prev[topic] = sum
		}
		for g, topics := range s.Commits {
			var l int64
			for topic, parts := range topics {
				for p, commit := range parts {
					l += s.End[topic][p] - commit
				}
			}
			lag[g] = append(lag[g], l)
		}
	}
	return msgs, lag, c
}

// The two presets are the same cluster: same topics and groups at the creation, same cluster id. cycle adds the new
// topic and its group at its start, cycle-calm has neither.
func TestCycleAndCycleCalmAreTheSameCluster(t *testing.T) {
	clk := clock.NewManual(t0)
	calm, err := New("cycle-calm", clk)
	if err != nil {
		t.Fatal(err)
	}
	inc, err := New("cycle", clock.NewManual(t0))
	if err != nil {
		t.Fatal(err)
	}
	idCalm, _ := calm.ClusterID(t.Context())
	idInc, _ := inc.ClusterID(t.Context())
	if idCalm == "" || idCalm != idInc {
		t.Errorf("cluster ids %q and %q", idCalm, idInc)
	}
	a, b := read(t, calm), read(t, inc)
	ta, tb := map[string]string{}, map[string]string{}
	for _, tp := range a.Topics {
		ta[tp.Name] = tp.ID
	}
	for _, tp := range b.Topics {
		tb[tp.Name] = tp.ID
	}
	if len(ta) < 30 || len(ta) > 40 || len(a.Groups) < 20 {
		t.Errorf("%d topics and %d groups: want a few dozen of each", len(ta), len(a.Groups))
	}
	parts := 0
	for _, tp := range a.Topics {
		parts += len(tp.Partitions)
	}
	if parts < 150 || parts > 500 {
		t.Errorf("%d partitions: want a few hundred", parts)
	}
	for name, id := range ta {
		if tb[name] != id {
			t.Errorf("topic %s: id %q in cycle-calm, %q in cycle", name, id, tb[name])
		}
	}
	// The new topic comes with the first step of the script.
	clk2 := clock.NewManual(t0)
	inc2, _ := New("cycle", clk2)
	clk2.Advance(cycleStep)
	after := read(t, inc2)
	if after.Topic(CycleNewTopic) == nil {
		t.Errorf("%s is not created by the start of cycle", CycleNewTopic)
	}
	clk.Advance(cycleStep)
	if read(t, calm).Topic(CycleNewTopic) != nil {
		t.Errorf("%s exists in cycle-calm", CycleNewTopic)
	}
}

// Played against its calm twin for three hours: until the incident the two write the same, then the topic
// CycleDoubled is written twice as much, CycleDropped a fifth of what it was, the other topics are not touched, and
// the group CycleSlowGroup reads half of the production of its topic: its lag rises, while the lag of the others
// does not.
func TestCyclePlaysTheIncidents(t *testing.T) {
	start := time.Date(2026, 11, 10, 8, 0, 0, 0, time.UTC)
	span := 3 * time.Hour
	calmMsgs, calmLag, _ := play(t, "cycle-calm", start, span)
	incMsgs, incLag, _ := play(t, "cycle", start, span)
	slices := func(from, to time.Duration) (int, int) { return int(from / cycleStep), int(to / cycleStep) }
	ratio := func(topic string, from, to time.Duration) float64 {
		i, j := slices(from, to)
		var a, b int64
		for k := i; k < j; k++ {
			a += incMsgs[topic][k-1]
			b += calmMsgs[topic][k-1]
		}
		return float64(a) / float64(b)
	}
	// k-1: the first slice has no previous reading.
	for _, c := range []struct {
		topic    string
		lo, hi   float64
		from, to time.Duration
		what     string
	}{
		{CycleDoubled, 0.97, 1.03, 5 * time.Minute, CycleIncidentFrom, "before the incident"},
		{CycleDoubled, 1.9, 2.1, CycleIncidentFrom + 10*time.Minute, span, "in it"},
		{CycleDropped, 0.97, 1.03, 5 * time.Minute, CycleIncidentFrom, "before the incident"},
		{CycleDropped, 0.17, 0.23, CycleIncidentFrom + 10*time.Minute, span, "in it"},
		{"shop.carts", 0.97, 1.03, 5 * time.Minute, span, "never touched"},
	} {
		if r := ratio(c.topic, c.from, c.to); r < c.lo || r > c.hi {
			t.Errorf("%s %s: %.2f times its calm self, want %.2f to %.2f", c.topic, c.what, r, c.lo, c.hi)
		}
	}
	last := len(incLag[CycleSlowGroup]) - 1
	if before, in := incLag[CycleSlowGroup][int(CycleIncidentFrom/cycleStep)-2], incLag[CycleSlowGroup][last]; in < 100*max(before, 1) {
		t.Errorf("%s: lag %d before the incident, %d after it: it should have risen", CycleSlowGroup, before, in)
	}
	if calmLag[CycleSlowGroup][last] > 5000 {
		t.Errorf("%s in cycle-calm: lag %d, want a group that is caught up", CycleSlowGroup, calmLag[CycleSlowGroup][last])
	}
	if l := incLag["shop-carts-analytics"][last]; l > 5000 {
		t.Errorf("shop-carts-analytics: lag %d, want a group that is caught up", l)
	}
	// The new topic is written from the start of cycle.
	if len(incMsgs[CycleNewTopic]) == 0 || incMsgs[CycleNewTopic][len(incMsgs[CycleNewTopic])-1] == 0 {
		t.Errorf("%s is not written to", CycleNewTopic)
	}
}

// The incidents end: past CycleIncidentTo the topics are back to their cycle.
func TestCycleIncidentsEnd(t *testing.T) {
	for _, topic := range []string{CycleDoubled, CycleDropped} {
		at := time.Date(2026, 11, 10, 8, 0, 0, 0, time.UTC)
		in, _ := CycleRate(topic, at, CycleIncidentTo-cycleStep, true)
		out, _ := CycleRate(topic, at, CycleIncidentTo, true)
		calm, _ := CycleRate(topic, at, CycleIncidentTo, false)
		if out != calm || in == calm {
			t.Errorf("%s: %g in the incident, %g after it, %g calm", topic, in, out, calm)
		}
	}
}

package clusters

import (
	"context"
	"testing"
	"time"

	"koncierge/internal/collector"
)

// writesRig is a cluster with agents and a produce_mean_ms for the broker 1 (in thousandths) from `from` to `at`.
func writesRig(t *testing.T, from, at time.Time, f func(t time.Time) (int64, bool)) *rig {
	t.Helper()
	r := rigWith(t, agentsYAML)
	r.c.usualZone = usualTestZone
	r.runAgents(1)
	r.seedRaw(collector.KindBrokerMetric, "1|produce_mean_ms", from, at, f)
	return r
}

func writesOf(t *testing.T, r *rig, at time.Time) BrokerWrite {
	t.Helper()
	p, err := r.c.readUsual(context.Background(), at)
	if err != nil {
		t.Fatal(err)
	}
	w, ok := p.writeMeans()[1]
	if !ok {
		t.Fatal("no usual of the time of a write for the broker 1")
	}
	return w
}

// An incident of 4 days in the week does not become the habit of a duration: it is a quiet day, as for a delay.
func TestTheUsualOfAWriteTimeIgnoresAnIncidentOf4Days(t *testing.T) {
	at := t0
	r := writesRig(t, at.AddDate(0, 0, -12), at, func(ts time.Time) (int64, bool) {
		if d := at.Sub(ts); d > 2*24*time.Hour && d < 6*24*time.Hour {
			return 400_000, true
		}
		return 10_000, true
	})
	w := writesOf(t, r, at)
	if w.Usual == nil || w.Usual.Value == nil || !usualNear(*w.Usual.Value, 10) {
		t.Fatalf("usual = %s, want 10 ms", usualJSON(w.Usual))
	}
	// the band says the same, in milliseconds
	if !usualIsDelay(collector.KindBrokerMetric, "1|produce_mean_ms") || usualIsDelay(collector.KindBrokerMetric, "1|bytes_in") {
		t.Error("only the time of a write is a delay among the metrics of a broker")
	}
}

// Under 7 days of history the usual is unknown, and says why.
func TestTheUsualOfAWriteTimeNeeds7DaysOfHistory(t *testing.T) {
	at := t0
	r := writesRig(t, at.AddDate(0, 0, -5), at, func(time.Time) (int64, bool) { return 10_000, true })
	w := writesOf(t, r, at)
	if w.Usual == nil || w.Usual.Value != nil || w.Usual.Reason != "short_history" {
		t.Fatalf("usual = %s", usualJSON(w.Usual))
	}
}

// On a Saturday the usual is taken on the weekend days.
func TestTheUsualOfAWriteTimeOfASaturdayIsTakenOnTheWeekend(t *testing.T) {
	at := time.Date(2026, 10, 31, 12, 0, 0, 0, time.UTC) // a Saturday
	r := writesRig(t, at.AddDate(0, 0, -13), at, func(ts time.Time) (int64, bool) {
		if w := ts.In(usualTestZone).Weekday(); w == time.Saturday || w == time.Sunday {
			return 4_000, true
		}
		return 20_000, true
	})
	w := writesOf(t, r, at)
	if w.Usual == nil || w.Usual.Value == nil || !usualNear(*w.Usual.Value, 4) || !w.Usual.Weekly {
		t.Fatalf("usual = %s, want 4 ms on the weekend", usualJSON(w.Usual))
	}
}

// Without a pass, no broker has a usual write time.
func TestNoPassNoWriteTime(t *testing.T) {
	if _, ok := (*usualPass)(nil).writeMeans()[1]; ok {
		t.Error("no pass, no write time")
	}
}

// The band of the time of a write is a quiet day too, in milliseconds.
func TestTheBandOfAWriteTimeIsAQuietDay(t *testing.T) {
	loc := usualParis(t)
	hour := usualHourOf(loc, 14)
	means := map[int]int64{1: 10_000, 2: 900_000, 3: 800_000, 4: 700_000, 5: 600_000, 6: 500_000, 7: 20_000}
	blocks := usualBlocks(loc, func(day, _ int) int64 { return means[day] })
	band := usualBand(collector.KindBrokerMetric, "1|produce_mean_ms", blocks, false, hour, hour.Add(time.Hour), loc)
	if len(band) != 1 || !band[0].Known || !usualNear(band[0].Value, 20_000) {
		t.Fatalf("band = %+v", band)
	}
	if _, ok := usualIsRate(collector.KindBrokerMetric, "3|produce_mean_ms"); !ok {
		t.Error("produce_mean_ms has a usual value")
	}
}

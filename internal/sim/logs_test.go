package sim

import (
	"context"
	"math"
	"strings"
	"testing"
	"time"

	"koncierge/internal/clock"
)

// TestTheLogsPresetReplaysAndDelaysTheAnswersOfBroker7 replays the whole time of the preset as the collector does, then reads the
// writes: the sending of the answers of broker 7 takes 45 ms more, the others do not change; the logs are a message a batch, many
// of them under 2 messages a second a partition, and every broker writes.
func TestTheLogsPresetReplaysAndDelaysTheAnswersOfBroker7(t *testing.T) {
	clk := clock.NewManual(agentStart)
	c, err := New("logs", clk)
	if err != nil {
		t.Fatal(err)
	}
	lateAt := agentStart.Add(LogsReplay - logsLateFor)
	var before map[int32][5]float64
	for clk.Now().Before(agentStart.Add(LogsReplay)) {
		if before == nil && !clk.Now().Before(lateAt.Add(-time.Hour)) {
			before = map[int32][5]float64{}
			for _, b := range c.brokers {
				before[b.id], _, _ = steps(t, c, clk, b.id)
			}
		}
		clk.Advance(5 * time.Minute)
		if _, err := c.Offsets(context.Background(), nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	if len(c.lateAnswers) != 1 || c.lateAnswers[logsLateBroker] != 45 {
		t.Fatalf("late answers: %v", c.lateAnswers)
	}
	for _, b := range c.brokers {
		st, total, _ := steps(t, c, clk, b.id)
		if math.Abs(sumOf(st)-total) > 1e-6 {
			t.Errorf("broker %d: steps %v, total %v", b.id, st, total)
		}
		for i, v := range st {
			want := before[b.id][i]
			if b.id == logsLateBroker && i == 4 {
				want += 45
			}
			if tol := 0.01; math.Abs(v-want) > tol && (i != 2 || math.Abs(v-want) > 0.1) {
				t.Errorf("broker %d: step %d is %v, was %v", b.id, i, v, before[b.id][i])
			}
		}
	}
	var names []string
	for _, tp := range c.topics {
		if strings.HasPrefix(tp.name, "logs.") {
			names = append(names, tp.name)
		}
	}
	if len(names) != 25 {
		t.Fatalf("%d topics of logs", len(names))
	}
	all := append(append([]string{}, names...), "orders.v1", "metrics.gauge.v1")
	per, totals := topicsOf(t, c, clk, all)
	slow := 0
	for _, name := range names {
		n := per[name]
		if r := n.Messages / n.Lots; math.Abs(r-1) > 1e-6 {
			t.Errorf("%s: %v messages a batch", name, r)
		}
		if n.Messages/60/float64(len(c.byName[name].parts)) < 2 {
			slow++
		}
	}
	if slow < 8 {
		t.Errorf("%d logs under 2 messages a second a partition", slow)
	}
	if n := per["orders.v1"]; math.Abs(n.Messages/n.Lots-60) > 1e-6 {
		t.Errorf("orders.v1: %v messages a batch", n.Messages/n.Lots)
	}
	if len(totals) != 12 {
		t.Errorf("%d brokers write", len(totals))
	}
	for id, n := range totals {
		if n.Lots/60 < 5 {
			t.Errorf("broker %d writes %v batches a second", id, n.Lots/60)
		}
	}
	if g := c.byGroup["logs-indexer"]; g == nil {
		t.Error("no group logs-indexer")
	}
}

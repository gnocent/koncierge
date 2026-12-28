package sim

import (
	"context"
	"testing"
	"time"
)

// crossings follows a group of the preset retention, on a cluster of its own, minute by minute for
// 30 hours and says, for each partition, when the start of the log passed the position of the group:
// 0 for a partition that it never did. Before that date the position is in the corridor
// [start, end], after it under the start, and it does not come back.
func crossings(t *testing.T, group string, topics []string) map[string][]time.Duration {
	t.Helper()
	c, clk := preset(t, "retention")
	out := map[string][]time.Duration{}
	for _, tp := range topics {
		out[tp] = make([]time.Duration, 2)
	}
	for step := 0; step <= 30*60; step++ {
		now := time.Duration(step) * time.Minute
		clk.Set(t0.Add(now))
		s, err := c.Offsets(context.Background(), topics, []string{group})
		if err != nil {
			t.Fatal(err)
		}
		for _, tp := range topics {
			for p := int32(0); p < 2; p++ {
				start, end, commit := s.Start[tp][p], s.End[tp][p], s.Commits[group][tp][p]
				switch cross := out[tp][p]; {
				case cross == 0 && commit < start:
					out[tp][p] = now
				case cross == 0 && (commit > end || start > end):
					t.Errorf("%s/%s/%d at %s: start %d, commit %d, end %d: out of the corridor above", group, tp, p, now, start, commit, end)
				case cross > 0 && commit >= start:
					t.Errorf("%s/%s/%d at %s: back in the corridor after %s (start %d, commit %d)", group, tp, p, now, cross, start, commit)
				}
			}
		}
	}
	return out
}

// The groups of the preset retention are caught up by the retention at the dates that its comment
// says, counted from the start of the cluster (24 h before what the demo shows): the position of a
// stopped group stays in the corridor until the start of the log meets it, then falls under it.
func TestRetentionPresetStoppedGroupIsCaughtUpAtTheExpectedDates(t *testing.T) {
	topics := []string{"sessions.brutes", "sessions.enrichies", "sessions.agregees", "sessions.archive"}
	got := crossings(t, "export-sessions", topics)
	const day = 24 * time.Hour
	// The window of each topic, as the crossing date: overrun since 2 h 30 to 4 h 30, in less than an
	// hour, in 1 h to 6 h, in more than 6 h (never within the 30 h followed).
	windows := []struct {
		topic    string
		from, to time.Duration // zero to: never
	}{
		{"sessions.brutes", day - 270*time.Minute, day - 150*time.Minute},
		{"sessions.enrichies", day, day + time.Hour},
		{"sessions.agregees", day + time.Hour, day + 6*time.Hour},
		{"sessions.archive", 0, 0},
	}
	for _, w := range windows {
		for p, at := range got[w.topic] {
			switch {
			case w.to == 0 && at != 0:
				t.Errorf("%s/%d: caught up at %s, expected to stay in the corridor for 30 h", w.topic, p, at)
			case w.to != 0 && (at < w.from || at > w.to):
				t.Errorf("%s/%d: caught up at %s, expected between %s and %s", w.topic, p, at, w.from, w.to)
			}
		}
	}
	// The healthy group never leaves the corridor.
	if healthy := crossings(t, "sessions-temps-reel", []string{"sessions.brutes"}); healthy["sessions.brutes"][0] != 0 || healthy["sessions.brutes"][1] != 0 {
		t.Errorf("sessions-temps-reel is caught up: %v", healthy)
	}
}

// rapprochement-sessions reads: its position rises, but less quickly than the start of its log, which
// catches it between 24 h and 30 h after the start of the cluster.
func TestRetentionPresetSlowReaderIsCaughtUpWhileReading(t *testing.T) {
	c, clk := preset(t, "retention")
	const topic = "sessions.rapprochees"
	ctx := context.Background()
	first, err := c.Offsets(ctx, []string{topic}, []string{"rapprochement-sessions"})
	if err != nil {
		t.Fatal(err)
	}
	clk.Set(t0.Add(24 * time.Hour))
	later, err := c.Offsets(ctx, []string{topic}, []string{"rapprochement-sessions"})
	if err != nil {
		t.Fatal(err)
	}
	for p := int32(0); p < 2; p++ {
		moved := later.Commits["rapprochement-sessions"][topic][p] - first.Commits["rapprochement-sessions"][topic][p]
		pushed := later.Start[topic][p] - first.Start[topic][p]
		if moved <= 0 || moved >= pushed {
			t.Errorf("partition %d: the position moved by %d, the start by %d: it must rise, but less than the start", p, moved, pushed)
		}
	}
	got := crossings(t, "rapprochement-sessions", []string{topic})
	caught := false
	for p, at := range got[topic] {
		if at >= 24*time.Hour && at <= 30*time.Hour {
			caught = true
		} else if at != 0 && at < 24*time.Hour {
			t.Errorf("partition %d caught up too early, at %s", p, at)
		}
	}
	if !caught {
		t.Errorf("no partition caught up between 24 h and 30 h: %v", got[topic])
	}
}

// The clusters of the demo say the retention in force of every topic, as a real cluster does; without it the settings
// compared within a family are not all read, and no family is judged.
func TestTheClustersOfTheDemoGiveTheRetentionInForce(t *testing.T) {
	names := []string{"crowd", "dense"}
	for name := range videoPresets {
		names = append(names, name)
	}
	for _, name := range names {
		c, _ := preset(t, name)
		topo, err := c.Topology(context.Background())
		if err != nil {
			t.Fatal(name, err)
		}
		for _, tp := range topo.Topics {
			if !tp.Undescribable && (!tp.RetentionRead || tp.RetentionMs == 0) {
				t.Errorf("%s: the retention of %s is not read", name, tp.Name)
				break
			}
		}
	}
}

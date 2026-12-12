package collector

import (
	"context"
	"testing"
	"time"

	"koncierge/internal/config"
	"koncierge/internal/sim"
	"koncierge/internal/store"
)

func activityRig(t *testing.T) *rig {
	t.Helper()
	r := newRig(t)
	r.sim = sim.NewSpec(sim.Spec{Seed: 9, Topics: []sim.TopicSpec{
		{Name: "busy", Partitions: 3, RateMsgsPerSec: 100},
		{Name: "stops", Partitions: 3, RateMsgsPerSec: 100},
		{Name: "never", Partitions: 2, RateMsgsPerSec: 0},
	}}, r.clk)
	r.coll = New(r.cfg, r.sim, r.hist, Options{Clock: r.clk})
	return r
}

// A topic that stops being written keeps the date of its last write, past the purge of the series and a restart of
// Koncierge; one that was never written has none, and the date of the beginning of the observation tells since when.
// A hour without a change writes nothing.
func TestAMuteTopicKeepsItsLastWriteAfterThePurgeAndARestart(t *testing.T) {
	r := activityRig(t)
	begin := r.clk.Now().UnixMilli()
	r.run(8)
	if since := r.coll.ObservedSince(); since < begin || since > begin+30_000 {
		t.Errorf("observed since %d, the first reading was at %d", since, begin)
	}
	if err := r.sim.SetTopicRate("stops", 0); err != nil {
		t.Fatal(err)
	}
	r.run(2) // the last reading that sees it rise is within these cycles
	if err := r.sim.SetTopicRate("stops", 0); err != nil {
		t.Fatal(err)
	}
	r.run(16)
	stopped, ok := r.coll.LastActivity(ActivityTopic, "stops", ActivityWrite)
	busy, _ := r.coll.LastActivity(ActivityTopic, "busy", ActivityWrite)
	if !ok || busy-stopped < 60_000 {
		t.Fatalf("last write: stops %d (%v), busy %d", stopped, ok, busy)
	}
	if _, ok := r.coll.LastActivity(ActivityTopic, "never", ActivityWrite); ok {
		t.Error("a topic that was never written has a date")
	}

	var writes [][]store.Activity
	r.coll.putActivity = func(ctx context.Context, rows []store.Activity) error {
		writes = append(writes, rows)
		return r.hist.PutLastActivity(ctx, rows)
	}
	r.coll.flush(r.ctx)
	if len(writes) != 1 {
		t.Fatalf("%d writes at the first flush", len(writes))
	}
	// An hour on, nothing read and nothing changed: nothing is written.
	r.clk.Advance(time.Hour + time.Minute)
	r.coll.flush(r.ctx)
	if len(writes) != 1 {
		t.Errorf("an hour without a change wrote %v", writes[1:])
	}

	// Forty days later the series of the sizes and of the ends are purged; the dates stay.
	r.clk.Advance(40 * 24 * time.Hour)
	r.coll.prune(r.ctx, r.clk.Now())
	r.coll.flush(r.ctx)
	r.open()
	if got, ok := r.coll.LastActivity(ActivityTopic, "stops", ActivityWrite); !ok || got != stopped {
		t.Errorf("after the purge and a restart: %d (%v), was %d", got, ok, stopped)
	}
	if got := r.coll.ObservedSince(); got == 0 || got > begin+30_000 {
		t.Errorf("observed since %d after a restart", got)
	}
	if _, ok := r.coll.LastActivity(ActivityTopic, "never", ActivityWrite); ok {
		t.Error("a topic that was never written has a date after a restart")
	}
}

// The rows of the stop: the dates that changed since the last write are written when Koncierge stops cleanly.
func TestTheLastActivityIsWrittenAtAStop(t *testing.T) {
	r := activityRig(t)
	r.run(6)
	ctx, cancel := context.WithCancel(r.ctx)
	cancel()
	r.coll.Run(ctx) // a context that is over: Run reads once, and stops with a flush that writes the marks
	rows, err := r.hist.LastActivity(r.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) == 0 {
		t.Fatal("nothing written at the stop")
	}
}

// A group that moves its position or has members is dated, from the captures; one that is stopped, with no member,
// has no date (nothing seen since the observation began); the dates outlive a restart.
func TestAGroupKeepsItsLastCommitAndItsLastMember(t *testing.T) {
	r := newRig(t)
	r.run(10)
	// clickstream-agg moves on a topic that is written to; billing has members and commits the same position.
	commit, ok := r.coll.LastActivity(ActivityGroup, "clickstream-agg", ActivityCommit)
	member, okm := r.coll.LastActivity(ActivityGroup, "billing", ActivityMember)
	if !ok || !okm || commit < start.UnixMilli()+60_000 || member < start.UnixMilli() {
		t.Fatalf("commit %d (%v), member %d (%v)", commit, ok, member, okm)
	}
	if at, ok := r.coll.LastActivity(ActivityGroup, "billing", ActivityCommit); ok {
		t.Errorf("a group that commits the same position has a commit date: %d", at)
	}
	for _, what := range []string{ActivityCommit, ActivityMember} {
		if at, ok := r.coll.LastActivity(ActivityGroup, "analytics", what); ok {
			t.Errorf("a group stopped, with no member, has a %s date: %d", what, at)
		}
	}
	r.coll.flush(r.ctx)
	r.open()
	if got, ok := r.coll.LastActivity(ActivityGroup, "clickstream-agg", ActivityCommit); !ok || got != commit {
		t.Errorf("commit after a restart: %d (%v), was %d", got, ok, commit)
	}
	if got, ok := r.coll.LastActivity(ActivityGroup, "billing", ActivityMember); !ok || got != member {
		t.Errorf("member after a restart: %d (%v), was %d", got, ok, member)
	}
}

// The stream, when it is read, gives the time of the last commit, even before the observation began.
func TestTheStreamGivesTheTimeOfTheLastCommitOfAGroup(t *testing.T) {
	r := newCommitsRig(t)
	committed := start.Add(-3 * 24 * time.Hour) // before the observation began: the stream knows it from its own window
	r.fs.mu.Lock()
	gi := r.fs.groups["analytics"]
	gi.Name, gi.CommitsTotal, gi.LastCommit = "analytics", 12, committed
	r.fs.groups["analytics"] = gi
	r.fs.mu.Unlock()
	r.tick(nil)
	if got, ok := r.coll.LastActivity(ActivityGroup, "analytics", ActivityCommit); !ok || got != committed.UnixMilli() {
		t.Errorf("last commit: %d (%v), want %d", got, ok, committed.UnixMilli())
	}
	// A later commit of the captures does not take it back: the later date wins.
	r.tick(nil)
	if got, _ := r.coll.LastActivity(ActivityGroup, "analytics", ActivityCommit); got != committed.UnixMilli() {
		t.Errorf("last commit after a second boundary: %d", got)
	}
}

// The dates of an object that is gone are forgotten once retention.events has passed since the first reading that did not
// list it: not before, and not for an object that is back, which only loses the mark of its absence. A reading that may be
// short says nothing.
func TestTheLastActivityOfAnObjectGoneIsPurged(t *testing.T) {
	r := activityRig(t)
	day := 24 * time.Hour
	old := r.clk.Now().Add(-10 * day).UnixMilli()
	if err := r.hist.PutLastActivity(r.ctx, []store.Activity{
		{Kind: ActivityTopic, Name: "ghost", What: ActivityWrite, At: old},
		{Kind: ActivityGroup, Name: "ghost-group", What: ActivityCommit, At: old},
		{Kind: ActivityGroup, Name: "ghost-group", What: ActivityMember, At: old},
		{Kind: ActivityTopic, Name: "never", What: ActivityWrite, At: old},                        // listed by the simulator: it is back
		{Kind: ActivityTopic, Name: "never", What: ActivityGone, At: r.clk.Now().UnixMilli() - 1}, // and was said gone
	}); err != nil {
		t.Fatal(err)
	}
	r.open() // a restart that reads the rows
	r.run(4)
	rows := func() map[actKey]int64 {
		got, err := r.hist.LastActivity(r.ctx)
		if err != nil {
			t.Fatal(err)
		}
		out := map[actKey]int64{}
		for _, a := range got {
			out[actKey{a.Kind, a.Name, a.What}] = a.At
		}
		return out
	}

	r.coll.prune(r.ctx, r.clk.Now())
	r.coll.flush(r.ctx)
	got := rows()
	if _, ok := got[actKey{ActivityTopic, "ghost", ActivityGone}]; !ok {
		t.Errorf("the first reading without the topic does not date its absence: %v", got)
	}
	if _, ok := got[actKey{ActivityTopic, "never", ActivityGone}]; ok {
		t.Error("a topic that is back keeps the mark of its absence")
	}
	if _, ok := got[actKey{ActivityTopic, "never", ActivityWrite}]; !ok {
		t.Error("a topic that is back lost its date")
	}

	// A day before the end of retention.events: nothing goes.
	r.clk.Advance(config.DefaultEventsRetention - day)
	r.run(2)
	r.coll.prune(r.ctx, r.clk.Now())
	if _, ok := r.coll.LastActivity(ActivityTopic, "ghost", ActivityWrite); !ok {
		t.Error("purged before retention.events")
	}
	// A reading that may be short says nothing, past the time as well.
	r.clk.Advance(2 * day)
	r.run(2)
	r.coll.Latest().Topology.GroupsIncomplete = true
	r.coll.prune(r.ctx, r.clk.Now())
	if _, ok := r.coll.LastActivity(ActivityGroup, "ghost-group", ActivityCommit); !ok {
		t.Error("purged on an incomplete reading")
	}
	r.coll.Latest().Topology.GroupsIncomplete = false
	r.coll.prune(r.ctx, r.clk.Now())
	for _, k := range []actKey{{ActivityTopic, "ghost", ActivityWrite}, {ActivityTopic, "ghost", ActivityGone}, {ActivityGroup, "ghost-group", ActivityCommit}, {ActivityGroup, "ghost-group", ActivityMember}} {
		if _, ok := r.coll.LastActivity(k.kind, k.name, k.what); ok {
			t.Errorf("%v is still in memory", k)
		}
		if _, ok := rows()[k]; ok {
			t.Errorf("%v is still kept", k)
		}
	}
	if _, ok := r.coll.LastActivity(ActivityTopic, "busy", ActivityWrite); !ok {
		t.Error("a topic that exists lost its date")
	}
}

package clusters

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"koncierge/internal/config"
	"koncierge/internal/sim"
)

// replayItem is a rule as the route of the rules lists it, thresholds and events together.
type replayItem struct {
	Name     string        `json:"name"`
	Kind     string        `json:"kind"`
	Types    []string      `json:"types"`
	Active   bool          `json:"active"`
	StateNow *ruleStateOut `json:"state_now"`
	Replay   *replayOut    `json:"replay"`
}

// rulesNow reads the route of the rules, by name.
func (r *rig) rulesNow() map[string]replayItem {
	r.t.Helper()
	var out struct {
		Items []replayItem `json:"items"`
	}
	if status := r.get("/api/v1/clusters/demo/rules", &out); status != 200 {
		r.t.Fatalf("rules: %d", status)
	}
	got := map[string]replayItem{}
	for _, it := range out.Items {
		got[it.Name] = it
	}
	return got
}

// replayed asks for the rules until none is pending: the cluster makes the replays in the background.
func (r *rig) replayed() map[string]replayItem {
	r.t.Helper()
	deadline := time.Now().Add(90 * time.Second)
	for {
		got, pending := r.rulesNow(), false
		for _, it := range got {
			pending = pending || it.Replay == nil || it.Replay.State == replayPending
		}
		if !pending {
			return got
		}
		if time.Now().After(deadline) {
			r.t.Fatalf("still pending: %+v", got)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// playSlices collects the cluster a slice of 5 minutes at a time, as the rig of the preset does, for a
// time `until` after its start.
func (r *rig) playSlices(until time.Duration) {
	r.t.Helper()
	for after := time.Duration(0); after <= until; after += 5 * time.Minute {
		r.c.coll.CollectTopology(r.ctx)
		r.c.coll.CollectOffsets(r.ctx)
		r.c.coll.Flush(r.ctx)
		r.clk.Advance(5 * time.Minute)
	}
}

// replayNear says whether a date (ms) is within a slice and a half of the start of the cluster plus d.
func replayNear(at int64, d time.Duration) bool {
	want := t0.Add(d).UnixMilli()
	return at >= want-450_000 && at <= want+450_000
}

// The replay of the preset kafka4 finds the episodes that the simulator planned: the drops of
// production that chute-production would have told, and the peak of web.pages, with the object
// that fell, and nothing else (a drop under the floor, the hole of a series). Only three days of
// history exist: the window says it.
func TestTheReplayOfTheRulesFindsTheEpisodesOfThePresetKafka4(t *testing.T) {
	r := rigRules(t, kafka4Rules)
	const until = 79 * time.Hour
	r.playSlices(until)

	// The first request starts the replays and does not wait for them.
	first := r.rulesNow()
	if first["chute-production"].Replay == nil || first["chute-production"].Replay.State != replayPending {
		t.Fatalf("the first request: %+v", first["chute-production"].Replay)
	}
	got := r.replayed()
	chute, pic := got["chute-production"].Replay, got["pic-trafic"].Replay
	if chute.State != replayOK || chute.Count != 3 || len(chute.Episodes) != 3 || chute.Capped {
		t.Fatalf("chute-production: %+v", chute)
	}
	// Most recent first: prod.stocks (66h to 78h), prod.paiements (46h), prod.commandes (30h). The
	// problem comes 20 minutes after the start of a drop, and goes 15 minutes after its end (the
	// duration of the rule and a slice that is read late); prod.audit falls under the floor.
	for i, want := range []struct {
		top      string
		from, to time.Duration
	}{{"prod.stocks", 66 * time.Hour, 78 * time.Hour}, {"prod.paiements", 46 * time.Hour, 47 * time.Hour}, {"prod.commandes", 30 * time.Hour, 31 * time.Hour}} {
		e := chute.Episodes[i]
		if e.Top != want.top || e.Objects != 1 || e.End == nil || !replayNear(e.Start, want.from+20*time.Minute) || !replayNear(*e.End, want.to+15*time.Minute) || e.DurationMs != *e.End-e.Start {
			t.Errorf("episode %d, want %s from %v to %v: %+v", i, want.top, want.from, want.to, e)
		}
	}
	if sum := chute.Episodes[0].DurationMs + chute.Episodes[1].DurationMs + chute.Episodes[2].DurationMs; chute.TotalMs != sum {
		t.Errorf("total %d, episodes %d", chute.TotalMs, sum)
	}
	if pic.State != replayOK || pic.Count != 1 || pic.Episodes[0].Top != "web.pages" || !replayNear(pic.Episodes[0].Start, 40*time.Hour+15*time.Minute) {
		t.Errorf("pic-trafic: %+v", pic)
	}
	// The window is what the series hold: three days, not the 15 days of the retention.
	if span := time.Duration(chute.To-chute.From) * time.Millisecond; span < until-time.Hour || span > until+time.Hour {
		t.Errorf("window of %v, from %d to %d", span, chute.From, chute.To)
	}
	if chute.From < t0.UnixMilli() {
		t.Errorf("from %d is before the start", chute.From)
	}
	// 1 minute and 5 minutes of the test server are played at 5.
	if chute.Coarse || pic.Coarse {
		t.Errorf("coarse: %v %v", chute.Coarse, pic.Coarse)
	}
	// And a kept replay is not made twice.
	runs := r.c.replay.runs.Load()
	r.replayed()
	if after := r.c.replay.runs.Load(); after != runs || runs != 2 {
		t.Errorf("computations: %d then %d, want 2", runs, after)
	}
	// After the delay the old replay is served while a new one is made.
	r.clk.Advance(replayKeep + time.Minute)
	if again := r.rulesNow()["chute-production"].Replay; again.State != replayOK || again.Count != 3 {
		t.Errorf("after the delay: %+v", again)
	}
	deadline := time.Now().Add(60 * time.Second)
	for r.c.replay.runs.Load() < 4 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if n := r.c.replay.runs.Load(); n != 4 {
		t.Errorf("computations after the delay: %d, want 4", n)
	}
}

// A rule of the file that is not relative is replayed on the series too, and a rule that is
// crossed now says so: the tracker of the live view tells since when and by how many.
func TestTheReplayOfAnAbsoluteRuleAndItsStateNow(t *testing.T) {
	r := rigRules(t, ruleAgentsYAML)
	for range 130 { // 2 h 10 min: broker 4 is over 40 % of a CPU all along, and the live view follows the rule
		r.runAgents(1)
		if _, _, err := r.c.liveIssues(r.ctx); err != nil {
			t.Fatal(err)
		}
	}
	r.c.coll.Flush(r.ctx)
	hot := r.replayed()["cpu-hot"]
	rep := hot.Replay
	if rep.State != replayOK || rep.Count != 1 || len(rep.Episodes) != 1 {
		t.Fatalf("%+v", rep)
	}
	e := rep.Episodes[0]
	if e.End != nil || e.Top != "4" || e.Objects != 1 || e.DurationMs < int64(time.Hour/time.Millisecond) {
		t.Errorf("an episode still on: %+v", e)
	}
	if span := time.Duration(rep.To-rep.From) * time.Millisecond; span < time.Hour || span > 3*time.Hour {
		t.Errorf("window %v", span)
	}
	if hot.Kind != "threshold" || hot.StateNow == nil || hot.StateNow.State != "crossed" || hot.StateNow.Objects != 1 || hot.StateNow.Since == 0 {
		t.Errorf("state now: %+v", hot.StateNow)
	}
}

// A rule already crossed when Koncierge reads it for the first time is dated from that reading, and says
// that it began before.
func TestARuleAlreadyCrossedAtTheFirstReadingSaysItBeganBefore(t *testing.T) {
	r := rigRules(t, ruleAgentsYAML)
	for range 8 { // 5 min of `for`, then the rule has an object in
		r.runAgents(1)
		if _, _, err := r.c.liveIssues(r.ctx); err != nil {
			t.Fatal(err)
		}
	}
	got := r.rulesNow()["cpu-hot"].StateNow
	if got == nil || got.State != "crossed" || got.Since == 0 || !got.SinceBefore {
		t.Errorf("%+v", got)
	}
}

// A rule that is not crossed is calm.
func TestARuleThatIsNotCrossedIsCalm(t *testing.T) {
	r := rigRules(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\nalerts:\n  rules:\n"+
		`    - {name: huge, metric: topic.bytes, op: ">", value: 1000000000000000}`+"\n")
	r.playSlices(time.Hour)
	if _, _, err := r.c.liveIssues(r.ctx); err != nil {
		t.Fatal(err)
	}
	got := r.replayed()["huge"]
	if got.StateNow == nil || got.StateNow.State != "calm" || got.StateNow.Objects != 0 || got.StateNow.Since != 0 {
		t.Errorf("%+v", got.StateNow)
	}
	if rep := got.Replay; rep.State != replayOK || rep.Count != 0 || len(rep.Episodes) != 0 || rep.From == 0 {
		t.Errorf("%+v", rep)
	}
}

// A metric that keeps no series cannot be replayed: it is said, and it is not an error.
func TestARuleWithoutSeriesIsUnreplayable(t *testing.T) {
	r := rigRules(t, agentsYAML+"alerts:\n  rules:\n"+`    - {name: net-in, metric: host.net_receive_bytes, op: ">", value: 1000000}`+"\n")
	r.runAgents(3)
	status, body := r.rawGet("/api/v1/clusters/demo/rules")
	if status != 200 || !strings.Contains(string(body), `"replay":{"state":"unreplayable","reason":"no_series"}`) {
		t.Errorf("%d %s", status, body)
	}
}

// Past 500 objects only those that are closest to the threshold at the last slice are replayed,
// and the answer says so.
func TestTheReplayKeepsTheObjectsClosestToTheThreshold(t *testing.T) {
	r := rigRules(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\nalerts:\n  rules:\n"+
		`    - {name: busy, metric: topic.produced, op: ">", value: 50, for: 5m, match: '^t[0-9]'}`+"\n")
	for i := 0; i < replayMaxObjects+100; i++ {
		if err := r.sim.CreateTopic(sim.TopicSpec{Name: fmt.Sprintf("t%03d", i), Partitions: 1, RF: 1, RateMsgsPerSec: float64(i + 1)}); err != nil {
			t.Fatal(err)
		}
	}
	r.playSlices(40 * time.Minute)
	rep := r.replayed()["busy"].Replay
	// Rates of 51 to 600 cross the threshold: 550 objects, of which the 500 that cross by the most are replayed
	// (t100 to t599, rates 101 to 600).
	if rep.State != replayOK || !rep.Capped || rep.Count != 1 || rep.Episodes[0].Objects != replayMaxObjects || rep.Episodes[0].Top != "t599" {
		t.Errorf("%+v", rep)
	}
	if got := r.rulesNow()["busy"].Replay; !got.Capped || got.Count != 1 {
		t.Errorf("the kept replay: %+v", got)
	}
}

// A rule on events counts the batches it would have notified in the journal, whenever it was added.
func TestTheReplayOfARuleOnEventsReadsTheJournal(t *testing.T) {
	yaml := "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n  - id: other\n    name: Other\n    sim: small\nalerts:\n  events:\n" +
		`    - {name: topics-crees, types: [topic_created], match: '^prod\.', severity: info}` + "\n" +
		`    - {name: ailleurs, types: [topic_created], clusters: [other]}` + "\n" +
		"  rules:\n" + `    - {name: huge, metric: topic.bytes, op: ">", value: 1000000000000000}` + "\n"
	r := rigRules(t, yaml)
	cfg, err := config.Parse([]byte(yaml))
	if err != nil {
		t.Fatal(err)
	}
	r.reg.SetEventRules(r.server.Store(), cfg.Alerts.Events)
	r.run(2)
	record := func(typ, prefix string, n int) {
		for i := range n {
			if _, err := r.c.hist.RecordEvent(r.ctx, typ, "info", fmt.Sprintf("%s%d", prefix, i), 0, nil); err != nil {
				t.Fatal(err)
			}
		}
	}
	// A batch of three, then an event that is not watched, then, two hours later, two more; the
	// rule is a day old, the journal is not.
	record("topic_created", "prod.a", 3)
	record("topic_created", "dev.b", 4) // another object
	record("topic_deleted", "prod.a", 1)
	r.clk.Advance(2 * time.Hour)
	r.run(2)
	record("topic_created", "prod.c", 2)

	got := r.replayed()
	if _, listed := got["ailleurs"]; len(got) != 2 || listed {
		t.Fatalf("a rule of another cluster is listed: %+v", got)
	}
	ev := got["topics-crees"]
	if ev.Kind != "event" || !slices.Equal(ev.Types, []string{"topic_created"}) {
		t.Errorf("%+v", ev)
	}
	rep := ev.Replay
	if rep.State != replayOK || rep.Count != 2 || len(rep.Episodes) != 2 || rep.Capped || rep.Coarse {
		t.Fatalf("%+v", rep)
	}
	late, early := rep.Episodes[0], rep.Episodes[1]
	if early.Events != 3 || early.Objects != 3 || late.Events != 2 || late.Objects != 2 || late.Start-early.Start < int64(time.Hour/time.Millisecond) {
		t.Errorf("early %+v, late %+v", early, late)
	}
	if early.End == nil || *early.End != early.Start+early.DurationMs || rep.From == 0 || rep.To < late.Start {
		t.Errorf("dates: %+v %+v", early, rep)
	}
	// The threshold of the same file is listed first, with no event field.
	if got["huge"].Kind != "threshold" || got["huge"].Replay == nil {
		t.Errorf("%+v", got["huge"])
	}
}

// Two events of a rule a minute apart are two batches, as the follower of the journal tells them.
func TestEventsAMinuteApartAreTwoBatches(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n")
	r.run(2)
	var rules []config.EventRule
	rule := config.EventRule{Name: "any", Types: []string{"topic_created"}}
	rules = append(rules, rule)
	r.reg.SetEventRules(r.server.Store(), rules)
	for range 2 {
		if _, err := r.c.hist.RecordEvent(r.ctx, "topic_created", "info", "x", 0, nil); err != nil {
			t.Fatal(err)
		}
		r.clk.Advance(eventWindow)
		r.run(2)
	}
	rep := r.replayed()["any"].Replay
	if rep.Count != 2 {
		t.Errorf("%+v", rep)
	}
}

// An episode says how far its top went: the variation in % of a relative rule (a fall is negative and goes
// beyond the threshold of -50), and the highest variation for a rise.
func TestTheEpisodesOfARelativeRuleSayTheirWorstVariation(t *testing.T) {
	r := rigRules(t, kafka4Rules)
	r.playSlices(79 * time.Hour)
	r.rulesNow()
	got := r.replayed()
	chute, pic := got["chute-production"].Replay, got["pic-trafic"].Replay
	if len(chute.Episodes) == 0 || len(pic.Episodes) == 0 {
		t.Fatalf("no episode: %+v %+v", chute, pic)
	}
	for _, e := range chute.Episodes {
		if e.Worst == nil || *e.Worst >= -50 || *e.Worst < -100 {
			t.Errorf("a fall of more than 50%%, not %v: %+v", e.Worst, e)
		}
	}
	if e := pic.Episodes[0]; e.Worst == nil || *e.Worst <= 100 {
		t.Errorf("a rise of more than 100%%, not %v: %+v", e.Worst, e)
	}
}

// A rule on events is replayed by what it watches: the same types, match and except under two names are one computation,
// and other types are another one ("pending", then another count).
func TestReplayEventsIsKeptByTheDefinition(t *testing.T) {
	yaml := "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n"
	r := rigRules(t, yaml)
	set := func(rules ...config.EventRule) { r.reg.SetEventRules(r.server.Store(), rules) }
	set(config.EventRule{Name: "a", Types: []string{"topic_created", "topic_deleted"}, Match: "^prod"},
		config.EventRule{Name: "b", Types: []string{"topic_deleted", "topic_created"}, Match: "^prod", Severity: "severe"})
	r.run(2)
	for i := range 3 {
		if _, err := r.c.hist.RecordEvent(r.ctx, "topic_created", "info", fmt.Sprintf("prod.%d", i), 0, nil); err != nil {
			t.Fatal(err)
		}
	}
	r.clk.Advance(time.Hour)
	r.run(2)
	got := r.replayed()
	if got["a"].Replay.Count != 1 || got["b"].Replay.Count != 1 {
		t.Fatalf("%+v %+v", got["a"].Replay, got["b"].Replay)
	}
	if n := r.c.replay.runs.Load(); n != 1 {
		t.Errorf("two rules that watch the same: %d computations", n)
	}
	// Other types: a new computation, then another count (nothing was deleted).
	set(config.EventRule{Name: "a", Types: []string{"topic_deleted"}, Match: "^prod"})
	if first := r.rulesNow()["a"].Replay; first == nil || first.State != replayPending {
		t.Errorf("after the change: %+v", first)
	}
	if rep := r.replayed()["a"].Replay; rep.Count != 0 {
		t.Errorf("topic_deleted: %+v", rep)
	}
	if n := r.c.replay.runs.Load(); n != 2 {
		t.Errorf("%d computations", n)
	}
}

// A rule that adds a condition every object meets replays as the rule without it; one no object meets has no episode; one
// whose added metric has no series cannot be replayed.
func TestAndReplayHasOneSeriesForEachCondition(t *testing.T) {
	r := rigRules(t, agentsYAML+`alerts:
  rules:
    - {name: cpu-hot, metric: broker.process_cpu, op: ">", value: 0.4}
    - {name: same, metric: broker.process_cpu, op: ">", value: 0.4, and: [{metric: broker.network_idle, op: ">", value: -1}]}
    - {name: never, metric: broker.process_cpu, op: ">", value: 0.4, and: [{metric: broker.process_cpu, op: "<", value: 0.2}]}
`)
	for range 130 {
		r.runAgents(1)
		if _, _, err := r.c.liveIssues(r.ctx); err != nil {
			t.Fatal(err)
		}
	}
	r.c.coll.Flush(r.ctx)
	got := r.replayed()
	hot, same, never := got["cpu-hot"].Replay, got["same"].Replay, got["never"].Replay
	if hot.State != replayOK || hot.Count != 1 || same.State != replayOK || same.Count != hot.Count || same.TotalMs != hot.TotalMs {
		t.Errorf("hot %+v, same %+v", hot, same)
	}
	if never.State != replayOK || never.Count != 0 {
		t.Errorf("never %+v", never)
	}
}

func TestAndReplayIsUnreplayableWhenAConditionHasNoSeries(t *testing.T) {
	r := rigRules(t, agentsYAML+"alerts:\n  rules:\n"+`    - {name: cpu-net, metric: host.cpu_busy, op: ">", value: 0.1, and: [{metric: host.net_receive_bytes, op: ">", value: 1}]}`+"\n")
	r.runAgents(3)
	status, body := r.rawGet("/api/v1/clusters/demo/rules")
	if status != 200 || !strings.Contains(string(body), `"replay":{"state":"unreplayable","reason":"no_series","metric":"host.net_receive_bytes"}`) {
		t.Errorf("%d %s", status, body)
	}
}

//go:build bench

package recette

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
)

// The gestures on a group of the lot B2a of the v29 (steps 0 and 8 to 10 of its plan), on a real Kafka, by the API alone: the
// jump of one or N messages, up to a chosen message, the relative reset (back, bounded at the start, forward), a reset to a
// date, positions given by partition, partitions of two topics, the refusals (beyond the end, a group that reads, a commit from
// elsewhere between the preview and the launch), the journal and its restoration. The bench is banc-consoles/offsets
// (recette/pass-gestes-groupe.sh plays 3.9.2 and 4.4.0). The oracle is Kafka itself (kafka-consumer-groups --describe, a
// commit of the tool of the bench). Four checks in each test: the preview writes nothing; each partition of the plan stands at
// its `new` once run and the others have not moved; a commit from elsewhere makes the plan stale; the journal restores.
//
// The facts that the run finds out are logged as "fact: ..." lines.

const gstParts = 3

type gestesRun struct {
	b *offsBench
	c *client
	t *testing.T
}

// gestesStart is the bench, a topic of gstParts partitions with 20 records each, a Koncierge open to actions, and its first reading.
func gestesStart(t *testing.T, topics ...string) *gestesRun {
	t.Helper()
	b := offsUp(t)
	for _, name := range topics {
		b.topic(name, gstParts)
		b.produce(name, 20*gstParts, gstParts)
	}
	s := start(t, "auth:\n  mode: none\n", offsCluster("banc", offsPlain, offsFastNoStream, "    actions: {enabled: true}\n"))
	return &gestesRun{b: b, c: s.client(), t: t}
}

// ready waits until Koncierge has read the groups.
func (r *gestesRun) ready(groups ...string) {
	r.t.Helper()
	waitFor(r.t, "the groups to be read", 90*time.Second, func() bool {
		var list struct {
			Items []struct {
				Name string `json:"name"`
			} `json:"items"`
		}
		if r.c.get("/api/v1/clusters/banc/groups?limit=100", &list) != 200 {
			return false
		}
		n := 0
		for _, g := range list.Items {
			if slices.Contains(groups, g.Name) {
				n++
			}
		}
		return n == len(groups)
	})
}

// held is what Kafka says the group holds on the topic.
func (r *gestesRun) held(group, topic string) map[int32]int64 {
	r.t.Helper()
	return r.b.waitPositions(topic, gstParts, group)[group]
}

// same fails unless the two sets of positions are the same.
func (r *gestesRun) same(what string, got, want map[int32]int64) {
	r.t.Helper()
	if fmt.Sprint(got) != fmt.Sprint(want) {
		r.t.Errorf("%s: Kafka holds %v, want %v", what, got, want)
	}
}

// arrivalsShown is what the plan says each partition arrives at, over the positions held.
func arrivalsShown(topic string, held map[int32]int64, p actionPlan) map[int32]int64 {
	out := map[int32]int64{}
	for k, v := range held {
		out[k] = v
	}
	for _, ch := range p.Changes {
		if ch.Topic == topic {
			out[ch.Partition] = ch.New
		}
	}
	return out
}

// run previews a gesture, checks that the preview wrote nothing and says what Kafka then holds, runs it and
// compares what Kafka holds with the preview.
func (r *gestesRun) run(group, topic string, a action) actionPlan {
	r.t.Helper()
	before := r.held(group, topic)
	p := r.c.plan(a)
	if len(p.Blockers) != 0 {
		r.t.Fatalf("%v blocked: %+v", a, p.Blockers)
	}
	r.same("after the preview, which writes nothing", r.held(group, topic), before)
	if status, body := r.c.execute(a, p, p.Confirm); status != 200 {
		r.t.Fatalf("execute %v: %d %s", a, status, body)
	}
	r.same(fmt.Sprintf("after %v, the plan said", a["to"]), r.held(group, topic), arrivalsShown(topic, before, p))
	return p
}

func TestGesteSaut(t *testing.T) {
	r := gestesStart(t, "gst-saut")
	const g, topic = "gst-saut-g", "gst-saut"
	r.b.commitAt(g, topic, map[int32]int64{0: 2, 1: 5, 2: 8})
	r.ready(g)
	part := func(ids ...int32) []map[string]any { return []map[string]any{{"topic": topic, "partitions": ids}} }

	// One message, on two partitions: the third does not move.
	r.run(g, topic, action{"kind": "offsets.skip", "group": g, "to": "shift:+1", "parts": part(0, 1)})
	r.same("one message on two partitions", r.held(g, topic), map[int32]int64{0: 3, 1: 6, 2: 8})
	// N messages on the three.
	r.run(g, topic, action{"kind": "offsets.skip", "group": g, "to": "shift:+4", "parts": part(0, 1, 2)})
	r.same("four messages", r.held(g, topic), map[int32]int64{0: 7, 1: 10, 2: 12})
	// Up to a chosen message, included: the group arrives right after it.
	r.run(g, topic, action{"kind": "offsets.skip", "group": g, "to": "positions", "parts": part(1), "positions": []map[string]any{{"topic": topic, "partition": 1, "offset": 15}}})
	r.same("up to the message 15", r.held(g, topic), map[int32]int64{0: 7, 1: 16, 2: 12})

	// Beyond the end of the log: refused at the preview, and at the launch.
	beyond := action{"kind": "offsets.skip", "group": g, "to": "shift:+100", "parts": part(0)}
	p := r.c.plan(beyond)
	if !p.blockedBy("offsets_refused") {
		t.Errorf("beyond the end: %+v", p.Blockers)
	}
	if status, body := r.c.execute(beyond, p, ""); status != 409 {
		t.Errorf("beyond the end, executed: %d %s", status, body)
	}
	r.same("after the refusals", r.held(g, topic), map[int32]int64{0: 7, 1: 16, 2: 12})

	// The journal holds the last jump, and its restoration gives the positions of before back.
	var journal []struct {
		ID     int64  `json:"id"`
		Action string `json:"action"`
	}
	if r.c.get("/api/v1/audit?cluster=banc", &journal) != 200 {
		t.Fatal("the journal is not readable")
	}
	var last int64
	for _, e := range journal {
		if e.Action == "action.offsets.skip" && e.ID > last {
			last = e.ID
		}
	}
	if last == 0 {
		t.Fatalf("no entry action.offsets.skip in the journal: %+v", journal)
	}
	r.run(g, topic, action{"kind": "offsets.restore", "audit_id": last})
	r.same("after the restoration of the last jump", r.held(g, topic), map[int32]int64{0: 7, 1: 10, 2: 12})
}

func TestGesteRelatif(t *testing.T) {
	r := gestesStart(t, "gst-rel", "gst-rel-b")
	const g, topic = "gst-rel-g", "gst-rel"
	r.b.commitAt(g, topic, map[int32]int64{0: 10, 1: 10, 2: 3})
	r.b.commitAt(g, "gst-rel-b", map[int32]int64{0: 4, 1: 4, 2: 4})
	r.ready(g)

	// Back by 5: a partition with fewer than 5 messages before it goes to the start of the log, and the plan says it.
	back := action{"kind": "offsets.reset", "group": g, "to": "shift:-5", "force": true, "topics": []string{topic}}
	p := r.c.plan(back)
	warned := false
	for _, w := range p.Warnings {
		warned = warned || w.Code == "shift_bounded"
	}
	if !warned {
		t.Errorf("a step back past the start without the warning: %+v", p.Warnings)
	}
	r.run(g, topic, back)
	r.same("back by 5, bounded at the start", r.held(g, topic), map[int32]int64{0: 5, 1: 5, 2: 0})
	// Forward by 3, then by a number that passes the end.
	r.run(g, topic, action{"kind": "offsets.reset", "group": g, "to": "shift:+3", "topics": []string{topic}})
	r.same("forward by 3", r.held(g, topic), map[int32]int64{0: 8, 1: 8, 2: 3})
	if p := r.c.plan(action{"kind": "offsets.reset", "group": g, "to": "shift:+50", "topics": []string{topic}}); !p.blockedBy("offsets_refused") {
		t.Errorf("forward past the end: %+v", p.Blockers)
	}
	// A date: the first message from that instant, here before all of them, so the start of the log.
	r.run(g, topic, action{"kind": "offsets.reset", "group": g, "to": fmt.Sprintf("date:%d", time.Now().Add(-time.Hour).UnixMilli()), "force": true, "topics": []string{topic}})
	r.same("a date before the log", r.held(g, topic), map[int32]int64{0: 0, 1: 0, 2: 0})
	// Positions: only those partitions move.
	r.run(g, topic, action{"kind": "offsets.reset", "group": g, "to": "positions", "topics": []string{topic},
		"positions": []map[string]any{{"topic": topic, "partition": 1, "offset": 12}}})
	r.same("positions alone", r.held(g, topic), map[int32]int64{0: 0, 1: 12, 2: 0})
	// Positions out of the log: a blocker that lists the line, nothing written.
	out := r.c.plan(action{"kind": "offsets.reset", "group": g, "to": "positions", "topics": []string{topic},
		"positions": []map[string]any{{"topic": topic, "partition": 1, "offset": 99}}})
	if !out.blockedBy("offsets_refused") {
		t.Errorf("positions outside the log: %+v", out.Blockers)
	}
	// A plan modified by hand: the target's lines, and one line replaced.
	r.run(g, topic, action{"kind": "offsets.reset", "group": g, "to": "latest", "topics": []string{topic},
		"positions": []map[string]any{{"topic": topic, "partition": 0, "offset": 9}}})
	r.same("latest with a line modified", r.held(g, topic), map[int32]int64{0: 9, 1: 20, 2: 20})
	// Partitions of two topics, and no others.
	b0 := r.held(g, "gst-rel-b")
	parts := []map[string]any{{"topic": topic, "partitions": []int32{2}}, {"topic": "gst-rel-b", "partitions": []int32{0, 1}}}
	r.run(g, topic, action{"kind": "offsets.reset", "group": g, "to": "shift:-2", "force": true, "parts": parts})
	r.same("parts, first topic", r.held(g, topic), map[int32]int64{0: 9, 1: 20, 2: 18})
	r.same("parts, second topic", r.held(g, "gst-rel-b"), map[int32]int64{0: b0[0] - 2, 1: b0[1] - 2, 2: b0[2]})
}

func TestGesteGardes(t *testing.T) {
	r := gestesStart(t, "gst-gar")
	const topic = "gst-gar"
	part := []map[string]any{{"topic": topic, "partitions": []int32{0}}}

	// A group that reads: refused at the preview and at the launch, and Kafka says what it says of a commit by an admin.
	// Its positions are on the topic of the gesture; its member reads another, empty one, so that it holds the group (Stable)
	// without moving what the gesture would write.
	r.b.commitAt("gst-act-g", topic, map[int32]int64{0: 1, 1: 1, 2: 1})
	r.b.topic("gst-gar-idle", gstParts)
	r.b.committingMember("gst-act-g", "gst-gar-idle", "recette-gestes-member")
	r.ready("gst-act-g")
	waitFor(t, "the member to join", 60*time.Second, func() bool {
		return strings.Contains(r.b.tool("kafka-consumer-groups.sh", "--describe", "--group", "gst-act-g", "--state"), "Stable")
	})
	skip := action{"kind": "offsets.skip", "group": "gst-act-g", "to": "shift:+1", "parts": part}
	p := r.c.plan(skip)
	if !p.blockedBy("group_active") {
		t.Errorf("a group that reads: %+v", p.Blockers)
	}
	if status, body := r.c.execute(skip, p, ""); status != 409 {
		t.Errorf("a group that reads, executed: %d %s", status, body)
	}
	os := kadm.Offsets{}
	os.AddOffset(topic, 0, 3, -1)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	rs, err := r.b.adm.CommitOffsets(ctx, "gst-act-g", os)
	cancel()
	if err == nil {
		err = rs.Error()
	}
	t.Logf("fact: %s, an administration commit on a classic group with a member gives: %v", r.b.image, err)

	// A commit from elsewhere between the preview and the launch: the plan is stale, nothing is written.
	const g = "gst-stale-g"
	r.b.commitAt(g, topic, map[int32]int64{0: 2, 1: 2, 2: 2})
	r.ready(g)
	shift := action{"kind": "offsets.skip", "group": g, "to": "shift:+2", "parts": part}
	p = r.c.plan(shift)
	r.b.commitAt(g, topic, map[int32]int64{0: 6, 1: 2, 2: 2}) // the tool of Kafka, in the meantime
	status, body := r.c.execute(shift, p, "")
	if status != 409 || !strings.Contains(string(body), "plan_stale") {
		t.Errorf("a commit from elsewhere: %d %s", status, body)
	}
	r.same("after the refusal, what the other commit wrote stays", r.held(g, topic), map[int32]int64{0: 6, 1: 2, 2: 2})
	// The same for a relative reset.
	rel := action{"kind": "offsets.reset", "group": g, "to": "shift:-1", "force": true, "topics": []string{topic}}
	p = r.c.plan(rel)
	r.b.commitAt(g, topic, map[int32]int64{1: 9})
	if status, body := r.c.execute(rel, p, ""); status != 409 || !strings.Contains(string(body), "plan_stale") {
		t.Errorf("relative reset after a commit from elsewhere: %d %s", status, body)
	}
	raw, _ := json.Marshal(r.held(g, topic))
	t.Logf("fact: positions after the two refusals: %s", raw)
}

package clusters

import (
	"fmt"
	"strings"
	"testing"

	"koncierge/internal/source"
)

func freshBody(group string, positions []positionIn) actionBody {
	return actionBody{Kind: actOffsetsReset, Group: group, Fresh: true, Topics: []string{"orders"}, To: "positions", Positions: positions, Source: "analytics"}
}

// A group made new is written exactly as its preview said, and nothing before: the preview writes nothing, the group appears at
// the positions shown, the group of origin is not changed, and the journal holds it.
func TestAFreshGroupIsWrittenAsItsPreviewSaid(t *testing.T) {
	r := rigWith(t, openCluster)
	r.run(4)
	srcBefore := r.commitsOf("analytics")
	body := freshBody("brand-new", []positionIn{{"orders", 0, 3}, {"orders", 2, 7}})
	p := r.plan(body)
	if len(p.Blockers) != 0 || len(p.Changes) != 2 {
		t.Fatalf("plan: %+v", p)
	}
	if got := r.commitsOf("brand-new"); len(got) != 0 {
		t.Fatalf("the preview wrote: %v", got)
	}
	for _, ch := range p.Changes {
		if ch.Old != -1 {
			t.Errorf("a new group has no position before: %+v", ch)
		}
	}
	r.apply(body)
	got := r.commitsOf("brand-new")
	if len(got["orders"]) != 2 || got["orders"][0] != 3 || got["orders"][2] != 7 {
		t.Errorf("written: %v, the preview said 0 -> 3 and 2 -> 7", got)
	}
	if after := r.commitsOf("analytics"); !equalCommits(after, srcBefore) {
		t.Errorf("the group of origin moved: %v then %v", srcBefore, after)
	}
	if e := r.lastAudit(); e.Action != "action.offsets.reset" || !strings.Contains(string(e.Details), `"brand-new"`) {
		t.Errorf("journal: %s %s", e.Action, e.Details)
	}
}

// What changed between the preview and the launch is refused, and nothing is written: the name was taken meanwhile; the
// start of the log went past a position.
func TestAFreshGroupIsRefusedWhenTheStateChanged(t *testing.T) {
	r := rigWith(t, openCluster)
	r.run(4)
	taken := freshBody("taken-meanwhile", []positionIn{{"orders", 1, 5}})
	p := r.plan(taken)
	r.commitOn("taken-meanwhile", map[string]map[int32]int64{"orders": {0: 1}})
	status, out := r.execute(taken, p.Fingerprint, "")
	if status != 409 || !(strings.Contains(string(out), "plan_stale") || strings.Contains(string(out), "plan_blocked")) {
		t.Errorf("a group made meanwhile: %d %s", status, out)
	}
	if got := r.commitsOf("taken-meanwhile"); len(got["orders"]) != 1 || got["orders"][0] != 1 {
		t.Errorf("what the other commit wrote must stay alone: %v", got)
	}
	// The name is taken at the preview.
	if p := r.plan(freshBody("taken-meanwhile", []positionIn{{"orders", 1, 5}})); !p.blockedBy("group_exists") {
		t.Errorf("a group that exists: %+v", p.Blockers)
	}

	// The start of the log goes past a position between the preview and the launch.
	gone := freshBody("gone-meanwhile", []positionIn{{"orders", 0, 5}})
	p = r.plan(gone)
	if len(p.Blockers) != 0 {
		t.Fatalf("plan: %+v", p.Blockers)
	}
	if err := r.c.src.RecordsDelete(r.ctx, "orders", map[int32]int64{0: 40}); err != nil {
		t.Fatal(err)
	}
	status, out = r.execute(gone, p.Fingerprint, "")
	if status != 409 || !strings.Contains(string(out), "plan_blocked") || !strings.Contains(string(out), "offsets_refused") {
		t.Errorf("a position that the start of the log has passed: %d %s", status, out)
	}
	if got := r.commitsOf("gone-meanwhile"); len(got) != 0 {
		t.Errorf("written despite the refusal: %v", got)
	}
	// And at the preview, the line is named.
	out2 := r.plan(freshBody("gone-meanwhile", []positionIn{{"orders", 0, 5}}))
	if !out2.blockedBy("offsets_refused") || out2.Blockers[0].Reason != "positions_outside_log" {
		t.Errorf("preview of a position outside the log: %+v", out2.Blockers)
	}
}

// earliest and latest are refused, a date only resolves, topics are required, and a streams or share group named is refused.
func TestAFreshGroupTakesPositionsOnly(t *testing.T) {
	r := rigWith(t, gestesCluster)
	r.run(4)
	for _, to := range []string{"earliest", "latest", "12", "shift:+1"} {
		status, out := r.post("/api/v1/clusters/demo/actions/plan", actionBody{Kind: actOffsetsReset, Group: "g-new", Fresh: true, Topics: []string{"orders"}, To: to})
		if status != 400 || !strings.Contains(string(out), "fresh_bounds") {
			t.Errorf("to %s: %d %s", to, status, out)
		}
	}
	if status, _ := r.post("/api/v1/clusters/demo/actions/plan", actionBody{Kind: actOffsetsReset, Group: "g-new", Fresh: true, To: "positions", Positions: []positionIn{{"orders", 0, 1}}}); status != 400 {
		t.Errorf("without topics: %d", status)
	}
	if status, _ := r.post("/api/v1/clusters/demo/actions/plan", actionBody{Kind: actOffsetsSkip, Group: "g-new", Fresh: true, Topics: []string{"orders"}}); status != 400 {
		t.Errorf("fresh on a jump: %d", status)
	}
	// A date resolves the positions, and is never run.
	date := actionBody{Kind: actOffsetsReset, Group: "g-dated", Fresh: true, Topics: []string{"orders.retry"}, To: fmt.Sprintf("date:%d", t0.UnixMilli())}
	p := r.plan(date)
	if !p.blockedBy("fresh_positions_only") || len(p.Changes) != 6 {
		t.Errorf("a date: %+v, %d changes", p.Blockers, len(p.Changes))
	}
	if status, _ := r.execute(date, p.Fingerprint, ""); status != 409 {
		t.Errorf("a date was run: %d", status)
	}
	// The name of a streams group, and of a share group of the preset: refused, not "taken".
	r.withShare(source.Group{Name: "kstreams", State: "Empty", Type: "streams", ProtocolType: "streams"})
	r.refusedAs("streams_group", "a new group named like a streams group", freshBody("kstreams", []positionIn{{"orders", 0, 1}}))
	r.refusedAs("share_group", "a new group named like a share group", freshBody("share-g", []positionIn{{"orders", 0, 1}}))
	// The source that reads is said.
	body := freshBody("g-copy", []positionIn{{"orders.retry", 0, 1}})
	body.Topics, body.Source = []string{"orders.retry"}, "billing-sink"
	if p := r.plan(body); !p.warns("fresh_source_active") {
		t.Errorf("a source that reads: %+v", p.Warnings)
	}
	body.Source = "orders-archive"
	if p := r.plan(body); p.warns("fresh_source_active") {
		t.Errorf("a source that does not read: %+v", p.Warnings)
	}
}

// A date resolves every partition of the topics or none: a partition that the cluster gave no position for (or that gives no change)
// blocks the preview and is named, never set aside in silence. And the positions that the date gave, sent as positions, are written
// exactly as the preview of the date listed them.
func TestAFreshGroupAtADateIsWholeOrBlocked(t *testing.T) {
	r := rigWith(t, openCluster)
	r.run(4)
	at := fmt.Sprintf("date:%d", t0.UnixMilli())
	date := actionBody{Kind: actOffsetsReset, Group: "g-dated", Fresh: true, Topics: []string{"orders"}, To: at}
	whole := r.plan(date)
	if whole.blockedBy("fresh_date_unresolved") || len(whole.Changes) == 0 {
		t.Fatalf("a date that every partition answers: %+v, %d changes", whole.Blockers, len(whole.Changes))
	}
	// Same preview and same result: the positions of the date, sent as positions, are written as listed.
	var given []positionIn
	for _, ch := range whole.Changes {
		given = append(given, positionIn{ch.Topic, ch.Partition, ch.New})
	}
	body := freshBody("g-dated", given)
	r.apply(body)
	got := r.commitsOf("g-dated")
	for _, ch := range whole.Changes {
		if got[ch.Topic][ch.Partition] != ch.New {
			t.Errorf("%s/%d: written %d, the preview of the date said %d", ch.Topic, ch.Partition, got[ch.Topic][ch.Partition], ch.New)
		}
	}
	if n := len(got["orders"]); n != len(whole.Changes) {
		t.Errorf("%d partitions written, %d in the preview", n, len(whole.Changes))
	}
	// A listing that answers one partition only: the others block the preview, named.
	r2 := rigWith(t, openCluster)
	r2.run(4)
	r2.c.src = halfListed{r2.c.src}
	p := r2.plan(actionBody{Kind: actOffsetsReset, Group: "g-half", Fresh: true, Topics: []string{"orders"}, To: at})
	if !p.blockedBy("fresh_date_unresolved") || !p.blockedBy("offsets_unread") {
		t.Fatalf("a partition without an answer: %+v", p.Blockers)
	}
	for _, b := range p.Blockers {
		if b.Code == "fresh_date_unresolved" && (strings.Contains(b.Detail, "orders/0,") || !strings.Contains(b.Detail, "orders/1")) {
			t.Errorf("the partitions left out are named: %q", b.Detail)
		}
	}
}

package clusters

import (
	"strings"
	"testing"

	"koncierge/internal/diag"
)

// The preset partial is the cluster that web/e2e/serve.sh serves for the problem reading_incomplete: its reading is
// complete at the start (the collector takes its reference), then lacks a part of the topics for good, and its other
// brokers, which know the whole cluster, say so. Mounted by the real path of the server (collector and clusters): the
// problem is raised with its figures, the previews of the placements and of the cleaning of offsets are refused with
// 409 reading_incomplete, an action that names a topic that is still read is not, and it lasts.
func TestThePresetPartialServesAnIncompleteReading(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: partial\n    actions: {enabled: true}\n")
	r.run(1) // the first reading, made at the start: complete
	if _, found := r.readingIssues(t); found != nil {
		t.Fatalf("the problem on the first reading: %+v", found)
	}
	if ri := r.c.coll.Health().ReadingIncomplete; ri != nil {
		t.Fatalf("the collector: %+v", ri)
	}

	r.run(2) // the reading that follows lacks topics
	all, found := r.readingIssues(t)
	if len(found) != 1 {
		t.Fatalf("problems: %+v", all.Items)
	}
	is := found[0]
	if is.Severity != diag.Warn || is.Since == 0 || is.Reading == nil || is.Reading.Topics != 4 || is.Reading.Partitions != 16 || is.Reading.Broker == nil {
		t.Fatalf("the problem: %+v (%+v)", is, is.Reading)
	}

	one := int32(1)
	for name, body := range map[string]actionBody{
		"drain":         {Kind: actDrain, Broker: &one},
		"rebalance":     {Kind: actRebalance},
		"offsets.clean": {Kind: actOffsetsClean, Topics: []string{"orders"}},
	} {
		status, out := r.post("/api/v1/clusters/demo/actions/plan", body)
		wantIncomplete(t, "preview of "+name, status, out)
		if !strings.Contains(string(out), "it lacks 16 partitions of 4 topics") {
			t.Errorf("preview of %s: the message does not say what the reading lacks: %s", name, out)
		}
	}
	// What names a topic that the reading kept is not refused.
	if status, out := r.post("/api/v1/clusters/demo/actions/plan", actionBody{Kind: actLeaders, Topic: "orders"}); status != 200 {
		t.Errorf("the election of a named topic: %d %s", status, out)
	}

	// For good: the state is the one of the server for its whole life, not a window.
	r.run(80)
	if _, found = r.readingIssues(t); len(found) != 1 || found[0].Reading.Topics != 4 || found[0].Reading.Partitions != 16 {
		t.Errorf("the problem an hour later: %+v", found)
	}
	if status, out := r.post("/api/v1/clusters/demo/actions/plan", actionBody{Kind: actRebalance}); status != 409 {
		t.Errorf("preview an hour later: %d %s", status, out)
	}
}

// The simulator that is not wrapped has no second opinion: small is never said to read incompletely.
func TestThePresetSmallNeverRaisesTheProblemReadingIncomplete(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n    actions: {enabled: true}\n")
	r.run(8)
	if _, found := r.readingIssues(t); found != nil {
		t.Fatalf("the problem: %+v", found)
	}
	one := int32(1)
	if p := r.plan(actionBody{Kind: actDrain, Broker: &one}); p.Fingerprint == "" {
		t.Errorf("the plan: %+v", p)
	}
}

package clusters

import (
	"testing"
)

// The page of a group says, for each partition, when its position last moved forward, as the stream of
// __consumer_offsets saw it; the captures cannot say it, and the field is left out.
func TestThePageOfAGroupGivesTheLastAdvanceOfEachPartitionFromTheStream(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: manual\n    collect: {consumer_offsets: true}\n")
	r.run(50)
	type pageOut struct {
		Summary   groupOut      `json:"summary"`
		Positions []positionOut `json:"positions"`
	}
	for _, group := range []string{"fraud-feed", "billing"} {
		var page pageOut
		r.get("/api/v1/clusters/demo/groups/"+group, &page)
		if len(page.Positions) == 0 {
			t.Fatalf("%s: no position", group)
		}
		for _, p := range page.Positions {
			if p.LastAdvance == nil || *p.LastAdvance <= 0 {
				t.Errorf("%s: partition %s/%d has no last advance", group, p.Topic, p.Partition)
			}
		}
		if group == "billing" && (page.Summary.Coordination != "" || len(page.Summary.Stalled) != 0) {
			t.Errorf("a coordinated group that runs: %+v stalled %+v", page.Summary.Judgement, page.Summary.Stalled)
		}
	}

	r = rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: manual\n")
	r.run(50)
	var page pageOut
	r.get("/api/v1/clusters/demo/groups/fraud-feed", &page)
	for _, p := range page.Positions {
		if p.LastAdvance != nil {
			t.Errorf("without the stream, partition %d says %d", p.Partition, *p.LastAdvance)
		}
	}
}

// The judgement of a group that does not run reaches the page whatever how it is coordinated: a group
// with members whose commits stopped lists its assigned partitions that lag, and a group that stopped
// altogether (the simulated one does not keep its members) none.
func TestAGroupThatStoppedCommittingListsItsStalledPartitionsOnItsPage(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: manual\n    collect: {consumer_offsets: true}\n")
	r.run(50) // nightly-export stopped at 3 minutes: no advance for 8 minutes, window 5
	type summaryOut struct {
		Summary groupOut `json:"summary"`
	}
	var night, ledger summaryOut
	r.get("/api/v1/clusters/demo/groups/nightly-export", &night)
	if night.Summary.Active != "inactive" || night.Summary.StalledTotal != 4 || len(night.Summary.Stalled) != 4 {
		t.Errorf("nightly-export: %+v, stalled %d", night.Summary.Judgement, night.Summary.StalledTotal)
	}
	r.get("/api/v1/clusters/demo/groups/ledger-sink", &ledger)
	if ledger.Summary.StalledTotal != 0 {
		t.Errorf("ledger-sink runs: %+v", ledger.Summary.Stalled)
	}
}

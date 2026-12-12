package collector

import "testing"

// G6: a row that changed between the snapshot and the end of the write is not cleared by it: it is written at the next write.
func TestClientsWrittenKeepsWhatChangedMeanwhile(t *testing.T) {
	t0 := int64(1_800_000_000_000)
	tr := NewClientTracker(t0 - 30*dMs)
	tr.Observe(t0, read("g", "a-1"))
	snapshot := tr.Dirty()
	if len(snapshot) == 0 {
		t.Fatal("nothing to write")
	}
	tr.Observe(t0+hMs, []GroupSeen{{Name: "g", Read: false}}) // while the write runs: judged dates move
	tr.Written(snapshot)
	var row, since bool
	for _, r := range tr.Dirty() {
		row = row || (r.Kind == "client" && r.JudgedMs == t0+hMs)
		since = since || (r.Kind == "since" && r.JudgedMs == t0+hMs)
	}
	if !row || !since {
		t.Errorf("the change made during the write is lost: row %v since %v", row, since)
	}
}

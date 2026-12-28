package operations

import "testing"

// A broker whose ISR has been whole for long does not stay « catching up »: what cannot be read is to review.
func TestCheckStopsWaitingLongAfterTheFullISR(t *testing.T) {
	u := UnitDef{ID: "1", Kind: "broker", Brokers: []int32{1}}
	before := Snapshot{
		Config: map[int32]map[string]string{1: {"a": "1"}},
		Agents: map[int32]bool{1: true},
	}
	const back, synced = 1000, 2000
	now := Snapshot{
		At:       synced + seenLeadersFor,
		Config:   map[int32]map[string]string{1: {"a": "1"}},
		ConfigAt: map[int32]int64{1: back - 1}, // not read since the return
		Agents:   map[int32]bool{},             // silent since
	}
	if c := Check(before, now, u, back, synced); c.Verdict != VerdictWait {
		t.Fatalf("at the delay: %+v", c)
	}
	now.At++
	if c := Check(before, now, u, back, synced); c.Verdict != VerdictWorse {
		t.Fatalf("past the delay: %+v", c)
	}
	now.OutOfISR = map[int32]int{1: 1} // copies out again: it really catches up
	if c := Check(before, now, u, back, synced); c.Verdict != VerdictWait {
		t.Fatalf("out of the ISR: %+v", c)
	}
}

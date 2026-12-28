package moves

import "testing"

func TestEndIsTheLastReceiver(t *testing.T) {
	e := ETA{EndMs: 100, EndLowMs: 90, EndHighMs: 120}
	e.upTo([]Receiver{{Moving: 1, EndMs: 80}, {Pending: 1, EndMs: 150}, {Done: 1}})
	if e.EndMs != 150 || e.EndHighMs != 150 || e.EndLowMs != 90 || e.AtLeast {
		t.Errorf("end: %+v", e)
	}
}

func TestEndIsAtLeastWhenOneWaits(t *testing.T) {
	e := ETA{EndMs: 100, EndLowMs: 90, EndHighMs: 120}
	e.upTo([]Receiver{{Moving: 1, EndMs: 130}, {Pending: 1, State: ETAWaiting}})
	if e.EndMs != 130 || e.EndLowMs != 0 || e.EndHighMs != 0 || !e.AtLeast {
		t.Errorf("end: %+v", e)
	}
}

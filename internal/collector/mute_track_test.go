package collector

import (
	"testing"

	"koncierge/internal/source"
)

// The date of the values shown of a silent broker is that of the last topology cycle that heard
// it: its replicas, leaders, configurations and disks come from the topology, not from the
// offsets cycles that came in between.
func TestTheValuesOfAMuteBrokerAreThoseOfTheLastTopologyCycle(t *testing.T) {
	var m muteTrack
	m.note(100, true, nil)
	m.note(130, false, nil)
	m.note(160, false, nil)
	got := m.note(170, false, []int32{7}) // an offsets cycle is the first not to hear broker 7
	if want := (source.Stale{Since: 170, ValuesAt: 100}); got[7] != want {
		t.Errorf("stale %+v, want %+v", got[7], want)
	}
	// It stays so, with the same dates, whichever cycle counts it next.
	got = m.note(200, true, []int32{7})
	if want := (source.Stale{Since: 170, ValuesAt: 100}); got[7] != want {
		t.Errorf("the series goes on: %+v, want %+v", got[7], want)
	}
}

// A topology cycle that begins the silence dates the values from the topology cycle before it,
// not from an offsets cycle that came later.
func TestASilenceBegunByATopologyCycleDatesFromTheTopologyBefore(t *testing.T) {
	var m muteTrack
	m.note(100, true, nil)
	m.note(190, false, nil)
	got := m.note(200, true, []int32{7})
	if want := (source.Stale{Since: 200, ValuesAt: 100}); got[7] != want {
		t.Errorf("stale %+v, want %+v", got[7], want)
	}
}

// No topology cycle before: no date, as before.
func TestNoTopologyCycleBeforeNoDateOfValues(t *testing.T) {
	var m muteTrack
	m.note(50, false, nil) // offsets cycle only
	got := m.note(60, false, []int32{7})
	if want := (source.Stale{Since: 60}); got[7] != want {
		t.Errorf("stale %+v, want %+v", got[7], want)
	}
}

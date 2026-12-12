package clusters

import (
	"testing"
	"time"

	"koncierge/internal/config"
	"koncierge/internal/masking"
)

func (m *maskRig) kept(topic, account string, exempt bool) bool {
	_, ok := m.c.analyses.get(analysisKey{topic: topic, account: account, exempt: exempt})
	return ok
}

// A reading of a partition and a reading of all keep their summary for the account that read, under its exemption.
func TestAnalysisWatchKeepsWhatTheTwoReadingsSaw(t *testing.T) {
	m := newMaskRig(t)
	at := m.produce("hot-events", "k", []byte(`{"id":1}`))
	m.structure(m.alice, "hot-events", at, "")
	if !m.kept("hot-events", "alice", false) || m.kept("hot-events", "carol", true) {
		t.Fatal("a reading of a partition keeps the summary of its account")
	}
	if status, out := m.carol.do("GET", "/api/v1/clusters/demo/topics/hot-events/messages?from=0&limit=5", nil); status != 200 {
		t.Fatalf("%d %s", status, out)
	}
	if !m.kept("hot-events", "carol", true) || m.kept("hot-events", "carol", false) {
		t.Error("a reading of all keeps it, under the exemption of the account")
	}
}

// The masking changed while a reading was on: nothing of it is kept, whatever the new rule.
func TestAnalysisWatchMaskingChangedDuringTheReadKeepsNothing(t *testing.T) {
	m := newMaskRig(t)
	gone := m.clusters.MaskingWatch()
	m.clusters.SetMasking([]config.MaskRule{}, masking.HashKey([]byte("k")))
	st := &structureOut{Fields: []fieldOut{}}
	k := analysisKey{topic: "hot-events", account: "alice"}
	m.c.keep(gone, k, st, time.Unix(1, 0), 1)
	if _, ok := m.c.analyses.get(k); ok {
		t.Fatal("a reading that began under the rules of before keeps nothing")
	}
	m.c.keep(m.clusters.MaskingWatch(), k, st, time.Unix(1, 0), 1)
	if _, ok := m.c.analyses.get(k); !ok {
		t.Error("a reading that began under the rules in force is kept")
	}
}

// The masking changes between the look at the channel and the storing: nothing is kept after the clear of SetMasking.
func TestAnalysisWatchMaskingChangedBeforeTheStoreKeepsNothing(t *testing.T) {
	m := newMaskRig(t)
	gone := m.clusters.MaskingWatch()
	k := analysisKey{topic: "hot-events", account: "alice"}
	m.c.analyses.beforeStore = func() { m.clusters.SetMasking([]config.MaskRule{}) }
	m.c.keep(gone, k, &structureOut{Fields: []fieldOut{}}, time.Unix(1, 0), 1)
	if _, ok := m.c.analyses.get(k); ok {
		t.Fatal("kept after the masking changed")
	}
}

// The masking changes while a GET reads (at the first read of the log, not by a direct call of keep): nothing is kept, on the route of a
// partition and on the route of all of them. The channel is taken before the reading by each route.
func TestAnalysisWatchMaskingChangedDuringAGetKeepsNothing(t *testing.T) {
	for _, route := range []string{"messages?partition=0&offset=0&limit=5", "messages?from=0&limit=5"} {
		m := newMaskRig(t)
		m.produce("hot-events", "k", []byte(`{"id":1}`))
		fired := false
		m.c.src = &probeSource{Source: m.c.src, first: func() { fired = true; m.clusters.SetMasking(nil) }}
		m.alice.do("GET", "/api/v1/clusters/demo/topics/hot-events/"+route, nil)
		if !fired {
			t.Fatalf("%s: the log was not read through Scan, the test proves nothing", route)
		}
		if m.kept("hot-events", "alice", false) {
			t.Errorf("%s: kept after the masking changed during the read", route)
		}
	}
}

package clusters

import (
	"testing"
	"time"
)

// A reading without any message leaves no structure: the one kept before is forgotten, not presented as the last reading.
func TestAnEmptyReadingForgetsTheOlderAnalysis(t *testing.T) {
	m := keysRouteRig(t)
	k := analysisKey{topic: "hot-events", account: "alice"}
	m.c.analyses.putUnlessGone(nil, k, summaryOf(&structureOut{}, time.Unix(1, 0), 3))
	if _, ok := m.c.analyses.get(k); !ok {
		t.Fatal("the analysis was not kept")
	}
	m.c.keep(nil, k, nil, time.Unix(2, 0), 0)
	if _, ok := m.c.analyses.get(k); ok {
		t.Error("the analysis of an older reading is still given as the last one")
	}
}

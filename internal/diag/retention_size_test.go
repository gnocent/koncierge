package diag

import (
	"testing"

	"koncierge/internal/source"
)

const sizeHour = int64(3_600_000)

// sizeRow is a pair that keeps a limit in bytes and whose purge is projected to come `in` ms after the reading.
func sizeRow(topic string, retention, age, in int64) GroupLag {
	r := lagRow(topic, retention, age)
	r.BytesToo, r.Projected = true, true
	r.Next, r.NextFrom = &Deadline{Topic: topic, At: 5_000_000 + in, BySize: true}, 5_000_000
	return r
}

func TestRetentionLeftTakesTheNearerPurgeBySize(t *testing.T) {
	// Nearer than the age: the size decides, and drops what only the age said.
	got := RetentionLeft([]GroupLag{sizeRow("orders", 30*sizeHour, 6*sizeHour, 2*sizeHour)})
	if got.Basis != BasisSize || leftMs(t, got) != 2*sizeHour || got.Topic != "orders" || !got.BytesToo || got.RetentionMs != 0 || got.Open || got.Reason != "" {
		t.Errorf("size nearer: %+v", got)
	}
	// Further: the age stays.
	got = RetentionLeft([]GroupLag{sizeRow("orders", 30*sizeHour, 6*sizeHour, 40*sizeHour)})
	if got.Basis != BasisTime || leftMs(t, got) != 24*sizeHour {
		t.Errorf("size further: %+v", got)
	}
	// On another topic than the one nearest by age.
	got = RetentionLeft([]GroupLag{lagRow("a", 4*sizeHour, 1*sizeHour), sizeRow("b", 30*sizeHour, 6*sizeHour, sizeHour)})
	if got.Basis != BasisSize || got.Topic != "b" || leftMs(t, got) != sizeHour {
		t.Errorf("size on another topic: %+v", got)
	}
	// The nearest of several.
	got = RetentionLeft([]GroupLag{sizeRow("a", 30*sizeHour, 6*sizeHour, 3*sizeHour), sizeRow("b", 30*sizeHour, 6*sizeHour, sizeHour)})
	if got.Topic != "b" || leftMs(t, got) != sizeHour {
		t.Errorf("nearest: %+v", got)
	}
}

func TestRetentionLeftBySizeWhenTheTopicKeepsItsMessagesByTime(t *testing.T) {
	row := sizeRow("orders", -1, -1, 90*60_000)
	row.Retention, row.Behind = 0, nil
	got := RetentionLeft([]GroupLag{row})
	if got.Basis != BasisSize || leftMs(t, got) != 90*60_000 || got.Reason != "" {
		t.Errorf("no retention by time: %+v", got)
	}
	// Without a projection the reason stays.
	row.Next = nil
	if got := RetentionLeft([]GroupLag{row}); got.Ms != nil || got.Reason != RetentionNoRetention {
		t.Errorf("no projection: %+v", got)
	}
}

func TestRetentionLeftIgnoresACompactedPairAndKeepsAgeUnknown(t *testing.T) {
	row := sizeRow("orders", 30*sizeHour, 6*sizeHour, sizeHour)
	row.Compacted = true
	if got := RetentionLeft([]GroupLag{row}); got.Basis != BasisTime {
		t.Errorf("compacted: %+v", got)
	}
	unknown := sizeRow("orders", 30*sizeHour, -1, sizeHour)
	if got := RetentionLeft([]GroupLag{unknown}); got.Reason != RetentionAgeUnknown || got.Ms != nil {
		t.Errorf("age unknown stays: %+v", got)
	}
}

func severeOf(t *testing.T, rows ...GroupLag) string {
	t.Helper()
	topo := &source.Topology{Groups: []source.Group{{Name: "app", Members: []source.Member{{ID: "m"}}}}}
	topo.Sort()
	iss, ok := retentionRisk(Input{Topology: topo, Lags: rows})
	if !ok {
		t.Fatal("no problem")
	}
	return iss.Severity
}

func TestRetentionRiskIsSevereBelowFifteenMinutesOfProjection(t *testing.T) {
	// Age far from its retention: only the deadline can say it.
	if got := severeOf(t, sizeRow("t", 100*sizeHour, sizeHour, 14*60_000)); got != Severe {
		t.Errorf("14 min: %v", got)
	}
	if got := severeOf(t, sizeRow("t", 100*sizeHour, sizeHour, 16*60_000)); got == Severe {
		t.Errorf("16 min: %v", got)
	}
}

func TestRetentionRiskGivesTheNearestDeadlineToTheItem(t *testing.T) {
	topo := &source.Topology{Groups: []source.Group{{Name: "app", Members: []source.Member{{ID: "m"}}}}}
	topo.Sort()
	iss, ok := retentionRisk(Input{Topology: topo, Lags: []GroupLag{sizeRow("a", 100*sizeHour, sizeHour, 3*sizeHour), sizeRow("b", 100*sizeHour, sizeHour, sizeHour)}})
	if !ok || len(iss.Items) != 1 || iss.Items[0].Next == nil || iss.Items[0].Next.Topic != "b" {
		t.Errorf("%+v", iss.Items)
	}
}

func TestVerdictGivesOneDeadlineProofAndOnlyWithoutAnAgeAtRisk(t *testing.T) {
	proofs := retentionProofs([]GroupLag{sizeRow("a", 100*sizeHour, -1, 3*sizeHour), sizeRow("b", 100*sizeHour, -1, sizeHour)}, 10)
	if len(proofs) != 1 || proofs[0].Code != "retention_deadline" || proofs[0].Values["topic"] != "b" || proofs[0].num("remaining_ms") != sizeHour {
		t.Errorf("one proof, the nearest: %+v", proofs)
	}
	// A pair at risk by age keeps its proof alone.
	byAge := lagRow("c", 10*sizeHour, 9*sizeHour)
	proofs = retentionProofs([]GroupLag{sizeRow("a", 100*sizeHour, -1, sizeHour), byAge}, 10)
	if len(proofs) != 1 || proofs[0].Code != "retention_close" {
		t.Errorf("by age: %+v", proofs)
	}
	// Projected without a deadline: no proof, as before.
	row := sizeRow("a", 100*sizeHour, -1, sizeHour)
	row.Next = nil
	if got := retentionProofs([]GroupLag{row}, 10); len(got) != 0 {
		t.Errorf("no deadline: %+v", got)
	}
}

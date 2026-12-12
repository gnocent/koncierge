package diag

import "testing"

// The problem is a warning, one per cluster, and names no object a team could own: no items, no teams.
func TestReadingIncompleteIsAWarningOfTheCluster(t *testing.T) {
	broker := int32(2)
	is := ReadingIncompleteIssue(3, 12, &broker, 1_700_000_000_000)
	if is.ID != KindReadingIncomplete || is.Kind != "reading_incomplete" || is.Severity != Warn || is.Since != 1_700_000_000_000 {
		t.Fatalf("the problem: %+v", is)
	}
	if is.Reading == nil || is.Reading.Topics != 3 || is.Reading.Partitions != 12 || is.Reading.Broker == nil || *is.Reading.Broker != 2 {
		t.Errorf("the facts: %+v", is.Reading)
	}
	if len(is.Items) != 0 || is.Subject != "" || len(is.Teams) != 0 || ItemsOf(KindReadingIncomplete) != "" {
		t.Errorf("it owns objects: items %v, subject %q, teams %v, kind of items %q", is.Items, is.Subject, is.Teams, ItemsOf(KindReadingIncomplete))
	}
	// The doubt carries no broker.
	if d := ReadingIncompleteIssue(0, 0, nil, 1); d.Reading == nil || d.Reading.Broker != nil {
		t.Errorf("the doubt: %+v", d.Reading)
	}
}

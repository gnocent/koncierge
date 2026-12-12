package diag

import (
	"testing"
	"time"
)

// The start of a mixture counts the stops: 9 to 11 come back on 4.0 while the twelfth is away, it comes back on 3.9 (no new row for it):
// the mixture is from its return, not from « now » and not from the date of the others.
func TestMixedSinceCountsTheStops(t *testing.T) {
	b1 := BrokerTimeline{Spans: []SpanAt{{From: 100, To: 300, Line: "3.9"}, {From: 300, Line: "4.0"}}, Stops: []Stretch{{From: 200, To: 300}}}
	b2 := BrokerTimeline{Spans: []SpanAt{{From: 100, Line: "3.9"}}, Stops: []Stretch{{From: 200, To: 350}}}
	if got := MixedSince([]BrokerTimeline{b1, b2}, 1000); got != (MixStart{Mixed: true, Since: 350}) {
		t.Errorf("stops: %+v", got)
	}
}

// A rollback yesterday dates the mixture from the rollback; with no moment without it read, the first date is given as « at least »;
// two fixes of a line are a mixture dated from the later row.
func TestMixedSinceRollbackAtLeastAndFixes(t *testing.T) {
	back := []BrokerTimeline{
		{Spans: []SpanAt{{From: 100, To: 300, Line: "3.9"}, {From: 300, Line: "4.0"}}},
		{Spans: []SpanAt{{From: 100, To: 200, Line: "3.9"}, {From: 200, To: 400, Line: "4.0"}, {From: 400, Line: "3.9"}}},
	}
	if got := MixedSince(back, 1000); got != (MixStart{Mixed: true, Since: 400}) {
		t.Errorf("rollback: %+v", got)
	}
	first := []BrokerTimeline{{Spans: []SpanAt{{From: 100, Line: "3.9"}}}, {Spans: []SpanAt{{From: 100, Line: "4.0"}}}}
	if got := MixedSince(first, 1000); got != (MixStart{Mixed: true, Since: 100, AtLeast: true}) {
		t.Errorf("first reading: %+v", got)
	}
	if got := MixedSince([]BrokerTimeline{{Spans: []SpanAt{{From: 100, Line: "3.9"}}}, {Spans: []SpanAt{{From: 200, Line: "3.9", Patch: "3.9.2"}}}}, 1000); got.Mixed {
		t.Errorf("a line and its fix: %+v", got)
	}
	// The alert dates the two fixes by the same rule.
	now := time.UnixMilli(100 * 3600 * 1000)
	iss, ok := MixedIssue([]BrokerRelease{{1, "3.9", "3.9.1", 100}, {2, "3.9", "3.9.2", 200}}, now)
	if !ok || iss.Since != 200 {
		t.Errorf("alert: %+v %v", iss, ok)
	}
}

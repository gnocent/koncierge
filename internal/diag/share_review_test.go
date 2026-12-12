package diag

import "testing"

// A share group that no reading holds (not sampled yet, no series at the date of the view) is unknown,
// not idle: nothing says that nothing waits. It does not make a topic that nobody reads either. One
// that was read (with no topic) stays idle, and a row, at a date, serves.
func TestAShareGroupNoReadingHoldsIsUnknown(t *testing.T) {
	in := shareInput(0)
	in.ShareNotRead = map[string]bool{"app": true}
	want(t, verdictOf(t, in), VerdictUnknown, "positions_unknown")
	if iss := byKind(Issues(in), KindNoReader); iss != nil {
		t.Errorf("no_reader while a share group of unknown lag may read the topics: %+v", iss)
	}

	// A row of lag says more than the flag: the lag is known.
	in = shareInput(0, GroupLag{Lag: 509})
	in.ShareNotRead = map[string]bool{"app": true}
	want(t, verdictOf(t, in), VerdictStopped, "no_member")

	// Not flagged: read, nothing on it.
	want(t, verdictOf(t, shareInput(0)), VerdictIdle, "no_member_no_lag")
}

// A share group with members whose lag grows has no speed (no commit): its health is not "ok" for the
// verdict "unknown" and the problem growing_lag that say it is not. A group that was not measured yet
// is still given the benefit of the doubt.
func TestTheHealthOfAShareGroupWhoseLagGrows(t *testing.T) {
	in := shareInput(2, GroupLag{Lag: 5000, Growing: true, RateUnknown: true})
	if st := GroupStates(in)["app"]; st != StateWarn {
		t.Errorf("health %q, want warn", st)
	}
	if iss := byKind(Issues(in), KindGrowingLag); iss == nil || !itemNames(iss)["app"] {
		t.Errorf("growing_lag: %+v", iss)
	}
	in = shareInput(2, GroupLag{Lag: 5000, RateUnknown: true})
	if st := GroupStates(in)["app"]; st != StateOK {
		t.Errorf("health %q, want ok (not measured, not growing)", st)
	}
}

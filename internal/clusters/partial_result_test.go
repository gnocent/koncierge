package clusters

import "testing"

type cutShort struct{ end *partialEnd }

func (c cutShort) Partial() *partialEnd { return c.end }

func TestAResultThatIsNotPartialSaysNothing(t *testing.T) {
	for _, res := range []any{nil, "x", &producedOutcome{Status: "written"}, cutShort{}} {
		if partialOf(res) != nil || partialWarning(res) != nil {
			t.Errorf("%#v is said partial", res)
		}
	}
}

func TestAPartialResultKeepsItsStateItsWarningAndItsError(t *testing.T) {
	w := &note{Code: "partial_cancel", Detail: "1 of 3 lots sent"}
	res := cutShort{&partialEnd{State: "unknown", Warning: w, Error: "EOF"}}
	if e := partialOf(res); e == nil || e.State != "unknown" || partialWarning(res) != w {
		t.Fatalf("%+v", e)
	}
	if got := partialOf(res).kept(); got != "1 of 3 lots sent | EOF" {
		t.Errorf("kept %q", got)
	}
	if got := (&partialEnd{State: "partial", Warning: w}).kept(); got != w.Detail {
		t.Errorf("without an error: %q", got)
	}
	// A message gesture taken in part stays partial, with the warning it always had.
	o := &producedOutcome{Status: "partial", Total: 5, Written: 3, Refused: 1, Unknown: 1}
	if e := partialOf(o); e == nil || e.State != "partial" || e.Warning.Code != "partial_write" || e.kept() != e.Warning.Detail {
		t.Errorf("%+v", e)
	}
}

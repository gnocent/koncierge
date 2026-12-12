package clusters

import (
	"encoding/json"
	"testing"
)

// The names of a note are a list in the API, and a note stays comparable: the plans and their tests compare them.
func TestTheNamesOfANoteAreAListInTheAPI(t *testing.T) {
	n := note{Code: "offsets_refused", Detail: "x", Reason: "clean_identical", Names: namesOf([]string{"orders", "a", "b"})}
	got, err := json.Marshal(n)
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"code":"offsets_refused","detail":"x","reason":"clean_identical","names":["orders","a","b"]}`; string(got) != want {
		t.Errorf("%s, want %s", got, want)
	}
	var back note
	if err := json.Unmarshal(got, &back); err != nil || back != n {
		t.Errorf("back %+v %v", back, err)
	}
	if got, _ := json.Marshal(note{Code: "no_change"}); string(got) != `{"code":"no_change"}` {
		t.Errorf("without names: %s", got)
	}
}

// A transfer of a group onto itself is refused with its cause and the group it names.
func TestAnOffsetsRefusalNamesItsGroup(t *testing.T) {
	r := rigWith(t, openCluster)
	r.run(4)
	p := r.plan(actionBody{Kind: actOffsetsTransfer, Group: "analytics", Source: "analytics", Topic: "orders"})
	for _, b := range p.Blockers {
		if b.Code == "offsets_refused" {
			if b.Reason != "same_group" || b.Names != namesOf([]string{"analytics"}) {
				t.Errorf("%+v", b)
			}
			return
		}
	}
	t.Errorf("no refusal: %+v", p.Blockers)
}

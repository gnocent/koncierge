package clusters

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"koncierge/internal/diag"
)

type verdictList struct {
	Total  int        `json:"total"`
	Items  []groupOut `json:"items"`
	Counts struct {
		Verdict map[string]int `json:"verdict"`
	} `json:"counts"`
}

var verdictOfGroup = map[string]string{
	"archivage-sessions":    diag.VerdictRetention,
	"commandes-facturation": diag.VerdictStuck,
	"reporting-mensuel":     diag.VerdictStopped,
	"signaux-fraude":        diag.VerdictHotPartition,
	"notifications-push":    diag.VerdictSlow,
	"suivi-livraisons":      diag.VerdictUnsettled,
	"paiements-svc":         diag.VerdictHealthy,
	"referentiel-clients":   diag.VerdictIdle,
	"ancien-chargeur":       diag.VerdictUnknown,
}

func verdictRig(t *testing.T) *rig {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: verdicts\n    collect: {consumer_offsets: true}\n")
	r.run(40) // ten minutes: the window of 5 minutes of the stuck group has passed
	return r
}

// Each group of the list and of its page carries its verdict with its proofs, the same on both.
func TestEveryGroupHasItsVerdictInTheListAndOnItsPage(t *testing.T) {
	r := verdictRig(t)
	var list verdictList
	if status := r.get("/api/v1/clusters/demo/groups?limit=1000", &list); status != 200 {
		t.Fatalf("list: %d", status)
	}
	if list.Total != len(verdictOfGroup) {
		t.Fatalf("%d groups", list.Total)
	}
	for _, g := range list.Items {
		if g.Verdict == nil || g.Verdict.Name != verdictOfGroup[g.Name] || len(g.Verdict.Proofs) == 0 {
			t.Errorf("%s: %+v, want %s", g.Name, g.Verdict, verdictOfGroup[g.Name])
			continue
		}
		var page struct {
			Summary groupOut `json:"summary"`
		}
		if status := r.get("/api/v1/clusters/demo/groups/"+g.Name, &page); status != 200 {
			t.Fatalf("%s: %d", g.Name, status)
		}
		if page.Summary.Verdict == nil || page.Summary.Verdict.Name != g.Verdict.Name || len(page.Summary.Verdict.Proofs) != len(g.Verdict.Proofs) {
			t.Errorf("%s: the page says %+v, the list %+v", g.Name, page.Summary.Verdict, g.Verdict)
		}
	}
	// A view at a date has verdicts too, of what the history holds: none is stuck (not judged then).
	var past verdictList
	at := t0.Add(8 * time.Minute).UnixMilli()
	if status := r.get(fmt.Sprintf("/api/v1/clusters/demo/groups?limit=1000&at=%d", at), &past); status != 200 {
		t.Fatalf("at a date: %d", status)
	}
	for _, g := range past.Items {
		if g.Verdict == nil || g.Verdict.Name == "" || g.Verdict.Name == diag.VerdictStuck {
			t.Errorf("%s at a date: %+v", g.Name, g.Verdict)
		}
	}
}

// The list is filtered by verdict, one value or several (separated by commas, or repeated), and counts the
// groups by verdict with the other filters on and its own off.
func TestTheGroupsAreFilteredByVerdict(t *testing.T) {
	r := verdictRig(t)
	const route = "/api/v1/clusters/demo/groups"
	get := func(query string) verdictList {
		t.Helper()
		var p verdictList
		if status := r.get(route+"?limit=1000&"+query, &p); status != 200 {
			t.Fatalf("GET %s?%s: %d", route, query, status)
		}
		return p
	}
	names := func(p verdictList) []string {
		var out []string
		for _, g := range p.Items {
			out = append(out, g.Name)
		}
		slices.Sort(out)
		return out
	}
	if got := names(get("verdict=stuck")); !slices.Equal(got, []string{"commandes-facturation"}) {
		t.Errorf("verdict=stuck: %v", got)
	}
	both := []string{"commandes-facturation", "reporting-mensuel"}
	for _, q := range []string{"verdict=stuck,stopped", "verdict=stuck&verdict=stopped", "verdict=Stuck,%20stopped"} {
		if got := names(get(q)); !slices.Equal(got, both) {
			t.Errorf("%s: %v, want %v", q, got, both)
		}
	}
	if got := names(get("verdict=")); len(got) != len(verdictOfGroup) {
		t.Errorf("an empty filter keeps all: %v", got)
	}
	for _, q := range []string{"verdict=lazy", "verdict=stuck,lazy"} {
		if status := r.get(route+"?"+q, nil); status != 400 {
			t.Errorf("%s: %d, want 400", q, status)
		}
	}

	// The counts: every verdict present, the others filters on and its own off.
	all := get("")
	for _, name := range diag.VerdictNames {
		if all.Counts.Verdict[name] != 1 {
			t.Errorf("counts of %s: %v", name, all.Counts.Verdict)
		}
	}
	one := get("verdict=stuck&state=Stable")
	if one.Total != 1 || one.Counts.Verdict[diag.VerdictStuck] != 1 || one.Counts.Verdict[diag.VerdictSlow] != 1 || one.Counts.Verdict[diag.VerdictStopped] != 0 {
		t.Errorf("with verdict=stuck&state=Stable: %d groups, counts %v", one.Total, one.Counts.Verdict)
	}
	// The counts of the other blocks do not take the verdict as a filter off: Activity counts what the verdict leaves.
	if a := get("verdict=stuck").Counts; a.Verdict[diag.VerdictStopped] != 1 {
		t.Errorf("counts with verdict=stuck (own off): %v", a.Verdict)
	}
}

// The list sorts by verdict, from the worst to the best, ties by name; desc reverses it.
func TestTheGroupsAreSortedByVerdict(t *testing.T) {
	r := verdictRig(t)
	var asc, desc verdictList
	if status := r.get("/api/v1/clusters/demo/groups?limit=1000&sort=verdict", &asc); status != 200 {
		t.Fatalf("sort=verdict: %d", status)
	}
	if status := r.get("/api/v1/clusters/demo/groups?limit=1000&sort=verdict&desc=1", &desc); status != 200 {
		t.Fatalf("desc: %d", status)
	}
	var got, back []string
	for _, g := range asc.Items {
		got = append(got, g.Verdict.Name)
	}
	for _, g := range desc.Items {
		back = append(back, g.Verdict.Name)
	}
	if !slices.Equal(got, diag.VerdictNames) {
		t.Errorf("worst to best: %v", got)
	}
	slices.Reverse(back)
	if !slices.Equal(back, diag.VerdictNames) {
		t.Errorf("desc: %v", back)
	}
}

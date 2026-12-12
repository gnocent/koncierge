package alerts

import (
	"fmt"
	"strings"
	"testing"

	"koncierge/internal/store"
)

// A digest of 30 alerts says its kinds and five names; no body, of any type, holds the list of the others.
func TestDigestBodyHoldsNoList(t *testing.T) {
	r := newRig(t)
	var lines []store.Outgoing
	for i := 1; i <= 30; i++ {
		lines = append(lines, lineOf(t, Notification{Cluster: "c1", ID: fmt.Sprintf("zz-list-%02d", i), Kind: fmt.Sprintf("kind%d", i%5), Severity: "warn", Phase: PhaseStart, Episode: int64(100 + i)}))
	}
	n := r.e.buildDigest(r.ctx, "webhook", "c1", lines, 99)
	n.Digest.List[0].Ended = true
	n.Digest.summarize()
	text := n.Text()
	for _, want := range []string{"[warn] c1: 30 alerts kept by the cap", "By kind: kind0 6, kind1 6, kind2 6 and 2 more kinds", "and 25 more", "Over: 1"} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q in:\n%s", want, text)
		}
	}
	bodies := map[string][]byte{}
	for _, kind := range []string{"", "teams", "mattermost", "template"} {
		b, err := webhookBodyOf(kind, `{"titre": "{{.Titre}}"}`, n)
		if err != nil {
			t.Fatal(kind, err)
		}
		bodies[kind] = b
	}
	bodies["mail"] = message("a@x", []string{"b@x"}, n)
	for kind, b := range bodies {
		if strings.Contains(string(b), "zz-list-") && kind != "" || strings.Contains(string(b), `"list"`) || strings.Contains(string(b), "zz-list-30") {
			t.Fatalf("%q body holds the list: %s", kind, b)
		}
	}
	if !strings.Contains(string(bodies[""]), `"types"`) || !strings.Contains(string(bodies["mail"]), "kept by the cap") {
		t.Fatalf("what is told is missing: %s", bodies[""])
	}
}

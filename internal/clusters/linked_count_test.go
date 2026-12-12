package clusters

import (
	"fmt"
	"sort"
	"strings"
	"testing"

	"koncierge/internal/diag"
)

const racineYAML = "clusters:\n  - id: demo\n    name: Demo\n    sim: racine\n    metrics: {sim: true, source: jolokia}\n    hosts: {sim: true}\n    connect: [{name: main, sim: true}]\n"

// racineMessages plays the loss of the rack dc-b of the preset racine for forty minutes, a pass of the alerts every minute, and counts
// what a webhook receives: the starts by kind. With cut, the links that diag judges are taken off the problems before the engine sees
// them (the product has no switch for them): every alert is then sent as it was before the lot, which is the control.
func racineMessages(t *testing.T, cut bool) (total int, byKind map[string]int) {
	t.Helper()
	r := rigRules(t, racineYAML)
	eng, h := r.alerting()
	r.run(4) // one minute, the rack is still there
	for range 40 {
		r.run(4)
		issues, known, err := r.c.liveIssues(r.ctx)
		if err != nil || !known {
			t.Fatalf("issues: %v %v", known, err)
		}
		if cut {
			for i := range issues {
				issues[i].Link = nil
			}
		}
		if err := eng.Observe(r.ctx, "demo", issues, known); err != nil {
			t.Fatal(err)
		}
		eng.Deliver(r.ctx)
	}
	byKind = map[string]int{}
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, n := range h.got {
		if n.Phase == "start" {
			byKind[n.Kind]++
			total++
		}
	}
	return total, byKind
}

func racineKinds(m map[string]int) string {
	var out []string
	for k, n := range m {
		out = append(out, fmt.Sprintf("%s=%d", k, n))
	}
	sort.Strings(out)
	return strings.Join(out, " ")
}

// On the preset racine, a channel that received the root receives fewer messages with the links than without them: the two counts are
// measured (the plan of D3b writes them), and the links never send more than the control.
func TestRacineTheWebhookReceivesFewerMessagesWithTheLinks(t *testing.T) {
	with, kw := racineMessages(t, false)
	without, ko := racineMessages(t, true)
	t.Logf("with the links: %d starts (%s)", with, racineKinds(kw))
	t.Logf("without the links: %d starts (%s)", without, racineKinds(ko))
	if kw["rack_lost"] != 1 || ko["rack_lost"] != 1 {
		t.Errorf("the root is sent once in each: %d and %d", kw["rack_lost"], ko["rack_lost"])
	}
	if without <= 1 {
		t.Fatalf("the control sends %d message: the scenario holds nothing to group", without)
	}
	if with >= without {
		t.Errorf("the links do not lower the count: %d with, %d without", with, without)
	}
}

// The live problems of a cluster say, on the root, what is linked to it: the links are those of the last diagnosis.
func TestRacineTheLiveProblemsSayTheLinks(t *testing.T) {
	r := rigRules(t, racineYAML)
	eng, _ := r.alerting()
	for range 12 {
		r.run(4)
		issues, known, err := r.c.liveIssues(r.ctx)
		if err != nil {
			t.Fatal(err)
		}
		if err := eng.Observe(r.ctx, "demo", issues, known); err != nil {
			t.Fatal(err)
		}
	}
	var out struct {
		Items []struct {
			ID     string `json:"id"`
			Kind   string `json:"kind"`
			Linked []struct {
				ID string `json:"id"`
			} `json:"linked"`
		} `json:"items"`
	}
	if s := r.get("/api/v1/clusters/demo/issues", &out); s != 200 {
		t.Fatal(s)
	}
	for _, is := range out.Items {
		if is.Kind == "rack_lost" && len(is.Linked) > 0 {
			return
		}
	}
	t.Errorf("no root lists what is linked to it: %+v", out.Items)
}

// The page of the problems ranks under a root only what the engine tied to it (D7): the diagnosis alone ignores the window, and a
// problem opened ten days after the root would sit under it. A problem not announced yet keeps the link of the diagnosis; one tied to
// another root, or to none, has none.
func TestWithLinksKeepsOnlyWhatTheEngineTiedToThatRoot(t *testing.T) {
	c := &Cluster{}
	link := &diag.LinkTo{Root: "rack_lost:dc-b"}
	memo := &fleetMemo{}
	for _, id := range []string{"tied", "late", "other", "fresh"} {
		memo.Issues = append(memo.Issues, FleetIssue{Issue: diag.Issue{ID: id, Link: link}})
	}
	c.fleet.Store(memo)
	items := []diag.Issue{{ID: "tied"}, {ID: "late"}, {ID: "other"}, {ID: "fresh"}}
	got := c.withLinks(&view{Live: true}, items, map[string]string{"tied": "rack_lost:dc-b", "late": "", "other": "broker_lost:3"})
	for _, is := range got {
		if want := is.ID == "tied" || is.ID == "fresh"; (is.Link != nil) != want {
			t.Errorf("%s: link %+v", is.ID, is.Link)
		}
	}
}

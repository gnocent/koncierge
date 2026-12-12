//go:build bench

package recette

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
)

// Step 12 of the lot C3a of the v31: the purge up to the positions of a group, from end to end on a real Kafka
// (recette/pass-topics.sh plays 3.9.2 and 4.4.0, with KC_PASS_RUN='^TestTopicsC3Purge$'). The oracle is Kafka itself:
//   - the preview writes nothing, names the group that the purge catches up and what it loses, and does not name the group it follows;
//   - the purge leaves the start of each partition at the position of the group, and the positions of the group where they were;
//   - a group moved back after the preview, or deleted, blocks the purge at its start: nothing is deleted, and the answer says why.
const (
	c3Parts   = 3
	c3Records = 30 // by partition
)

func TestTopicsC3Purge(t *testing.T) {
	b := tvUp(t)
	topics := []string{"c3-follow", "c3-back", "c3-gone"}
	for _, name := range topics {
		b.topic(name, c3Parts)
		b.produce(name, c3Records*c3Parts, c3Parts)
	}
	for _, g := range []struct {
		name, topic string
		at          int64
	}{{"c3-g1", topics[0], 12}, {"c3-slow", topics[0], 5}, {"c3-fast", topics[0], 25}, {"c3-g2", topics[1], 15}, {"c3-g3", topics[2], 15}} {
		if err := b.commitAdmin(g.name, g.topic, c3Parts, g.at); err != nil {
			t.Fatalf("commit %s: %v", g.name, err)
		}
	}
	s := start(t, "auth:\n  mode: none\n", offsCluster("banc", offsPlain, offsFastNoStream, "    actions: {enabled: true}\n"))
	c := s.client()
	waitFor(t, "the groups to be read", 90*time.Second, func() bool {
		var list struct {
			Items []struct {
				Name string `json:"name"`
			} `json:"items"`
		}
		if c.get("/api/v1/clusters/banc/groups?limit=100", &list) != 200 {
			return false
		}
		n := 0
		for _, g := range list.Items {
			if strings.HasPrefix(g.Name, "c3-") {
				n++
			}
		}
		return n >= 5
	})

	starts := func(topic string) map[int32]int64 {
		t.Helper()
		out := map[int32]int64{}
		so, err := b.adm.ListStartOffsets(context.Background(), topic)
		if err != nil {
			t.Fatal(err)
		}
		so.Each(func(o kadm.ListedOffset) { out[o.Partition] = o.Offset })
		return out
	}
	positions := func(topic string, at int64) []map[string]any {
		var out []map[string]any
		for p := 0; p < c3Parts; p++ {
			out = append(out, map[string]any{"topic": topic, "partition": p, "offset": at})
		}
		return out
	}
	purge := func(topic, group string, at int64) action {
		return action{"kind": "topic.purge", "topic": topic, "to": "positions", "group": group, "positions": positions(topic, at)}
	}
	same := func(what string, got map[int32]int64, want int64) {
		t.Helper()
		for p := int32(0); p < c3Parts; p++ {
			if got[p] != want {
				t.Errorf("%s: partition %d starts at %d, want %d (%v)", what, p, got[p], want, got)
			}
		}
	}

	// 1. The purge follows the group, catches up the slow one, leaves the fast one, and moves nothing in the preview.
	a := purge(topics[0], "c3-g1", 12)
	p := c.plan(a)
	if len(p.Blockers) != 0 {
		t.Fatalf("blocked: %+v", p.Blockers)
	}
	same("after the preview, which writes nothing", starts(topics[0]), 0)
	var view struct {
		Removed int64  `json:"removed"`
		Group   string `json:"group"`
		Caught  []struct {
			Group string `json:"group"`
			Lost  int64  `json:"lost"`
		} `json:"caught"`
	}
	if err := json.Unmarshal(p.After, &view); err != nil {
		t.Fatal(err)
	}
	t.Logf("fact: the preview of the purge of %s up to c3-g1 (12): removes %d, catches up %+v", topics[0], view.Removed, view.Caught)
	if view.Removed != 12*c3Parts || view.Group != "c3-g1" {
		t.Errorf("preview: %+v", view)
	}
	if len(view.Caught) != 1 || view.Caught[0].Group != "c3-slow" || view.Caught[0].Lost != (12-5)*c3Parts {
		t.Errorf("caught: %+v (the slow group loses 7 by partition; the fast one, and the group followed, are not caught)", view.Caught)
	}
	if status, body := c.execute(a, p, p.Confirm); status != 200 {
		t.Fatalf("execute: %d %s", status, body)
	}
	same("after the purge", starts(topics[0]), 12)
	if got := b.committed("c3-g1")[topics[0]]; !slices.Equal(flat(got), []int64{12, 12, 12}) {
		t.Errorf("the group followed has moved: %v", got)
	}

	// 2. A group moved back between the preview and the start: nothing is deleted.
	a = purge(topics[1], "c3-g2", 15)
	p = c.plan(a)
	if len(p.Blockers) != 0 {
		t.Fatalf("blocked: %+v", p.Blockers)
	}
	if err := b.commitAdmin("c3-g2", topics[1], c3Parts, 10); err != nil {
		t.Fatal(err)
	}
	status, body := c.execute(a, p, p.Confirm)
	t.Logf("fact: purge of %s after its group was moved back (15 to 10): %d %s", topics[1], status, strings.TrimSpace(string(body)))
	if status < 400 || !strings.Contains(string(body), "purge_past_group") {
		t.Errorf("moved back: %d %s", status, body)
	}
	same("after the group moved back", starts(topics[1]), 0)

	// 3. A group that is gone between the preview and the start: nothing is deleted, the reason is said.
	a = purge(topics[2], "c3-g3", 15)
	p = c.plan(a)
	if len(p.Blockers) != 0 {
		t.Fatalf("blocked: %+v", p.Blockers)
	}
	if rs, err := b.adm.DeleteGroups(context.Background(), "c3-g3"); err != nil || rs["c3-g3"].Err != nil {
		t.Fatalf("delete group: %v %v", err, rs)
	}
	status, body = c.execute(a, p, p.Confirm)
	t.Logf("fact: purge of %s after its group was deleted: %d %s", topics[2], status, strings.TrimSpace(string(body)))
	if status < 400 || !strings.Contains(string(body), "purge_group_unread") {
		t.Errorf("group gone: %d %s", status, body)
	}
	same("after the group was deleted", starts(topics[2]), 0)
}

func flat(m map[int32]int64) []int64 {
	var out []int64
	for p := int32(0); p < int32(len(m)); p++ {
		out = append(out, m[p])
	}
	return out
}

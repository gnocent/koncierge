package clusters

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"koncierge/internal/sim"
)

type proposalAnswer struct {
	Blocks   []json.RawMessage `json:"blocks"`
	Proposal []struct {
		Block struct {
			ID, Form, Object, Measure, Window, Title string
			Selection                                struct {
				Mode, By string
				N        int
			}
		}
		Data dataAnswer
	} `json:"proposal"`
}

func (r *rig) proposal(path string) (proposalAnswer, map[string]json.RawMessage) {
	r.t.Helper()
	code, raw, err := r.server.Call(context.Background(), dashAlice, "GET", path, nil)
	if err != nil || code != 200 {
		r.t.Fatalf("%s: %d %v", path, code, err)
	}
	var a proposalAnswer
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &a); err != nil {
		r.t.Fatal(err)
	}
	json.Unmarshal(raw, &m)
	return a, m
}

func TestDashboardProposalOnAnEmptyBoard(t *testing.T) {
	r := newRig(t)
	r.run(4 * 40)
	a, _ := r.proposal(dashPath)
	if len(a.Proposal) != 3 {
		t.Fatalf("proposal: %+v", a.Proposal)
	}
	want := []struct{ id, form, object, measure, window string }{
		{"proposal-lag", "bars", "group", "group_lag", "now"},
		{"proposal-disk", "indicator", "broker", "broker_disk", "now"},
		{"proposal-growth", "bars", "topic", "topic_growth", "24h"},
	}
	for i, w := range want {
		b := a.Proposal[i].Block
		if b.ID != w.id || b.Form != w.form || b.Object != w.object || b.Measure != w.measure || b.Window != w.window ||
			b.Title != "" || b.Selection.Mode != "top" || b.Selection.By != w.measure {
			t.Errorf("block %d: %+v", i, b)
		}
		if d := a.Proposal[i].Data; d.Form != w.form || len(d.Objects) == 0 || d.Objects[0].Value == nil {
			t.Errorf("data %d: %+v", i, d)
		}
	}
	if n := len(a.Proposal[1].Data.Objects); n != 1 {
		t.Errorf("disk indicator draws %d objects", n)
	}
}

func TestDashboardProposalSkipsBarsOfOneGroup(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: manual\n")
	r.run(4)
	for _, g := range r.c.coll.Latest().Topology.Groups {
		if g.Name == "ledger-sink" {
			continue
		}
		if err := r.sim.SetGroupBehaviour(g.Name, sim.Stopped); err != nil {
			t.Fatal(err)
		}
		if err := r.sim.GroupDelete(r.ctx, g.Name); err != nil {
			t.Fatal(err)
		}
	}
	r.run(4 * 40)
	a, _ := r.proposal(dashPath)
	var ids []string
	for _, p := range a.Proposal {
		ids = append(ids, p.Block.ID)
	}
	if len(ids) == 0 {
		t.Fatalf("nothing proposed")
	}
	if strings.Contains(strings.Join(ids, ","), "proposal-lag") {
		t.Errorf("proposed: %v %+v", ids, a.Proposal[0].Data.Objects)
	}
}

func TestDashboardProposalGoneOnceABlockExists(t *testing.T) {
	r := newRig(t)
	r.run(4 * 40)
	if code := r.putBlock(dashAlice, "b1", dashBlock("demo")); code != 200 {
		t.Fatalf("put: %d", code)
	}
	a, m := r.proposal(dashPath)
	if _, there := m["proposal"]; there || len(a.Blocks) != 1 {
		t.Errorf("proposal with a block: %s", m["proposal"])
	}
	// The global board never proposes, empty or not.
	if _, m := r.proposal(globalPath); m["proposal"] != nil {
		t.Errorf("global: %s", m["proposal"])
	}
}

func TestDashboardProposalWritesNothing(t *testing.T) {
	r := newRig(t)
	r.run(4 * 40)
	r.proposal(dashPath)
	if a, _ := r.proposal(dashPath); len(a.Proposal) == 0 {
		t.Fatal("no proposal")
	}
	_, a, _ := r.dash(context.Background(), dashAlice, "GET", "", nil)
	if a.Version != 0 || len(a.Blocks) != 0 {
		t.Errorf("a version was written: %+v", a)
	}
}

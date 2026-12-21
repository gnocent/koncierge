package clusters

import (
	"context"
	"sort"
	"strconv"
	"strings"
	"testing"

	"koncierge/internal/dashboard"
)

func selBlock(object string, sel dashboard.Selection) dashboard.Block {
	return dashboard.Block{Clusters: []string{"demo"}, Object: object, Select: sel}
}

func (r *rig) resolved(h *handlers, b dashboard.Block) ([]string, bool, error) {
	return h.resolveBlock(context.Background(), b)
}

func newResolveRig(t *testing.T) (*rig, *handlers) {
	r := newRig(t)
	r.run(4)
	return r, &handlers{reg: r.reg}
}

func TestResolveUnknownNamesAreRefusedWithSuggestions(t *testing.T) {
	r, h := newResolveRig(t)
	_, known, err := r.resolved(h, selBlock("topic", dashboard.Selection{Mode: "names", Names: []string{"orders", "ordres", "zzz"}}))
	if !known || err == nil || !strings.Contains(err.Error(), `"ordres" (did you mean orders`) || !strings.Contains(err.Error(), `"zzz"`) || strings.Contains(err.Error(), `"orders"`) {
		t.Errorf("known=%v err=%v", known, err)
	}
	names, _, err := r.resolved(h, selBlock("topic", dashboard.Selection{Mode: "names", Names: []string{"payments", "orders"}}))
	if err != nil || strings.Join(names, ",") != "payments,orders" {
		t.Errorf("names: %v %v", names, err)
	}
	if _, _, err := r.resolved(h, selBlock("broker", dashboard.Selection{Mode: "names", Names: []string{"1", "99"}})); err == nil || !strings.Contains(err.Error(), `"99"`) {
		t.Errorf("broker 99: %v", err)
	}
	if names, _, err := r.resolved(h, selBlock("rack", dashboard.Selection{Mode: "names", Names: []string{"dc-a"}})); err != nil || len(names) != 1 {
		t.Errorf("rack: %v %v", names, err)
	}
}

func TestResolvePatternIsAPrefixSorted(t *testing.T) {
	r, h := newResolveRig(t)
	names, known, err := r.resolved(h, selBlock("topic", dashboard.Selection{Mode: "pattern", Pattern: "__*"}))
	if err != nil || !known || strings.Join(names, ",") != "__consumer_offsets,__transaction_state" {
		t.Errorf("pattern: %v %v %v", names, known, err)
	}
}

func TestResolveReadersOfTopicsAreTheirGroups(t *testing.T) {
	r, h := newResolveRig(t)
	of := dashboard.Selection{Mode: "names", Names: []string{"orders", "payments"}}
	names, _, err := r.resolved(h, selBlock("group", dashboard.Selection{Mode: "readers", Of: &of}))
	if err != nil || len(names) < 2 {
		t.Fatalf("readers: %v %v", names, err)
	}
	for i := 1; i < len(names); i++ {
		if names[i-1] >= names[i] {
			t.Errorf("not sorted or duplicated: %v", names)
		}
	}
	pat := dashboard.Selection{Mode: "pattern", Pattern: "order*"}
	one, _, err := r.resolved(h, selBlock("group", dashboard.Selection{Mode: "readers", Of: &pat}))
	if err != nil || len(one) == 0 || len(one) > len(names) {
		t.Errorf("readers of a pattern: %v %v", one, err)
	}
}

func TestResolveEmptySelectionIsRefused(t *testing.T) {
	r, h := newResolveRig(t)
	if _, _, err := r.resolved(h, selBlock("topic", dashboard.Selection{Mode: "pattern", Pattern: "nothing*"})); err == nil || !strings.Contains(err.Error(), "no object matches") {
		t.Errorf("pattern: %v", err)
	}
	of := dashboard.Selection{Mode: "names", Names: []string{"audit-log"}} // nobody reads it
	if _, _, err := r.resolved(h, selBlock("group", dashboard.Selection{Mode: "readers", Of: &of})); err == nil {
		t.Errorf("readers of an unread topic: no refusal")
	}
	if code, _, body := r.dash(context.Background(), dashAlice, "PUT", "/blocks/e", blockOn("nothing*")); code != 400 || !strings.Contains(body, "no object matches") {
		t.Errorf("through the route: %d %s", code, body)
	}
}

func blockOn(pattern string) map[string]any {
	b := dashBlock("demo")
	b["selection"] = map[string]any{"mode": "pattern", "pattern": pattern}
	return b
}

func TestResolveFromTheGlobalDashboardUsesTheClusterOfTheBlock(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n")
	r.run(4)
	if code, body := r.global(dashAlice, "PUT", "/blocks/g", blockOn("__*")); code != 200 {
		t.Errorf("global, existing: %d %s", code, body)
	}
	if code, body := r.global(dashAlice, "PUT", "/blocks/h", blockOn("nothing*")); code != 400 || !strings.Contains(body, "no object matches") {
		t.Errorf("global, empty: %d %s", code, body)
	}
}

func TestResolveOfAClusterNotStartedIsUnknown(t *testing.T) {
	r, h := newResolveRig(t)
	r.c.coll = nil
	names, known, err := r.resolved(h, selBlock("topic", dashboard.Selection{Mode: "names", Names: []string{"nothing"}}))
	if known || err != nil || names != nil {
		t.Errorf("not started: %v %v %v", names, known, err)
	}
}

func TestResolveAllIsEveryBrokerByIdOrEveryRackByName(t *testing.T) {
	r, h := newResolveRig(t)
	all := dashboard.Selection{Mode: "all"}
	ids, known, err := r.resolved(h, selBlock("broker", all))
	if err != nil || !known || len(ids) < 2 {
		t.Fatalf("brokers: %v %v %v", ids, known, err)
	}
	for i := 1; i < len(ids); i++ {
		a, _ := strconv.Atoi(ids[i-1])
		b, _ := strconv.Atoi(ids[i])
		if a >= b {
			t.Errorf("brokers not in increasing id order: %v", ids)
		}
	}
	racks, _, err := r.resolved(h, selBlock("rack", all))
	if err != nil || len(racks) == 0 || !sort.StringsAreSorted(racks) {
		t.Errorf("racks: %v %v", racks, err)
	}
	// the same source as rackMembers: every broker is the member of one of the racks
	c, _ := r.reg.Get("demo")
	n := 0
	for _, m := range rackMembers(c, racks) {
		n += len(m)
	}
	if n != len(ids) {
		t.Errorf("rackMembers has %d brokers, all has %d", n, len(ids))
	}
}

func TestResolveHostsAreTheNamesOfTheAgents(t *testing.T) {
	r := rigWith(t, agentsYAML)
	r.runAgents(3)
	h := &handlers{reg: r.reg}
	hosts := r.c.coll.Agents().Hosts
	if len(hosts) < 2 {
		t.Fatalf("the rig has %d hosts", len(hosts))
	}
	all, known, err := r.resolved(h, selBlock("host", dashboard.Selection{Mode: "all"}))
	if err != nil || !known || len(all) != len(hosts) || !sort.StringsAreSorted(all) {
		t.Fatalf("all: %v %v %v", all, known, err)
	}
	if got, _, err := r.resolved(h, selBlock("host", dashboard.Selection{Mode: "names", Names: []string{all[1]}})); err != nil || len(got) != 1 || got[0] != all[1] {
		t.Errorf("names: %v %v", got, err)
	}
	if got, _, err := r.resolved(h, selBlock("host", dashboard.Selection{Mode: "pattern", Pattern: all[0][:1] + "*"})); err != nil || len(got) == 0 {
		t.Errorf("pattern: %v %v", got, err)
	}
	if _, _, err := r.resolved(h, selBlock("host", dashboard.Selection{Mode: "names", Names: []string{"nowhere"}})); err == nil || !strings.Contains(err.Error(), `"nowhere"`) {
		t.Errorf("unknown host: %v", err)
	}
	if names, gone, _, err := h.resolveRender(r.ctx, selBlock("host", dashboard.Selection{Mode: "names", Names: []string{"nowhere"}})); err != nil || len(names) != 1 || !gone["nowhere"] {
		t.Errorf("gone host: %v %v %v", names, gone, err)
	}
}

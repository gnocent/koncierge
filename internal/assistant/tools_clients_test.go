package assistant

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// The option holders of group_detail adds who holds each partition; without it the answer has none.
func TestGroupDetailHolders(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: demo\n")
	b.collect(3)
	if g := b.run("group_detail", `{"group":"clickstream-agg"}`); g["holders"] != nil {
		t.Errorf("holders without the option: %v", g["holders"])
	}
	g := b.run("group_detail", `{"group":"clickstream-agg","holders":true}`)
	hs, ok := g["holders"].([]any)
	if !ok {
		t.Fatalf("holders: %v (total %v)", g["holders"], g["holders_total"])
	}
	if total, _ := g["holders_total"].(float64); int(total) < len(hs) || len(hs) > 100 {
		t.Errorf("holders %d of %v", len(hs), g["holders_total"])
	}
	for _, h := range hs {
		m := h.(map[string]any)
		if m["member"] == "" || m["since"] == "" || m["topic"] == "" {
			t.Errorf("a holder without its member, topic or date: %v", m)
		}
	}
}

// playClients makes hours pass, a reading of the topology every 10 minutes (a longer silence is time not observed for the follow).
func (b *bench) playClients(hours int) {
	ctx := context.Background()
	for i := 0; i < hours*6; i++ {
		for _, c := range b.reg.List() {
			c.Collector().CollectTopology(ctx)
		}
		b.clk.Advance(10 * time.Minute)
	}
	for _, c := range b.reg.List() {
		c.Collector().CollectTopology(ctx)
	}
}

// group_detail tells the client names new and gone with their whole totals, says when the follow is not ready, and tells no cause.
func TestGroupDetailClients(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: clients\n")
	b.playClients(3)
	g := b.run("group_detail", `{"group":"checkout-api"}`)
	c, ok := g["clients"].(map[string]any)
	if !ok || c["new_told_from"] == nil || c["followed_since"] == "" || c["new_total"] != float64(0) {
		t.Fatalf("before the first day: %v", g["clients"])
	}
	b.playClients(235) // two hours after sim.ClientsGrow
	c, _ = b.run("group_detail", `{"group":"checkout-api"}`)["clients"].(map[string]any)
	if c == nil || c["new_total"] != float64(2) || len(c["new"].([]any)) != 2 || c["gone_total"] != float64(0) || c["unread"] != nil || c["new_told_from"] != nil {
		t.Fatalf("checkout-api: %v", c)
	}
	if c["gone"] == nil {
		t.Errorf("gone is an empty list, not absent: %v", c)
	}
	c, _ = b.run("group_detail", `{"group":"report-builder"}`)["clients"].(map[string]any)
	if c == nil || c["gone_total"] != float64(2) || len(c["gone"].([]any)) != 2 {
		t.Fatalf("report-builder: %v", c)
	}
	if n, _ := c["note"].(string); !strings.Contains(n, "never a cause") || strings.Contains(strings.ToLower(n), "caused by") {
		t.Errorf("the note: %q", n)
	}
	c, _ = b.run("group_detail", `{"group":"event-fanout"}`)["clients"].(map[string]any)
	if c == nil || c["churning"] != true || c["new"] != nil {
		t.Errorf("event-fanout: %v", c)
	}
}

// A group not read at the last reading says so (outClients is the shape of the answer, the route is tested in clusters).
func TestClientsOutUnread(t *testing.T) {
	x := &exec{env: Env{Loc: time.UTC}}
	out := x.clientsOut([]string{"a"}, 1, nil, 0, false, true, 1_700_000_000_000, 0, 0)
	if out["unread"] != true || out["new"] != nil || out["gone"] != nil || out["unread_note"] == nil {
		t.Errorf("unread: %v", out)
	}
}

// A group the route says unread has no holder said: "not read", not an empty list that would read as "nobody".
func TestHoldersOutUnread(t *testing.T) {
	x := &exec{env: Env{Loc: time.UTC}}
	list, total := x.holdersOut(holdersAnswer{Unread: true})
	if s, ok := list.(string); !ok || !strings.HasPrefix(s, "not read") || total != nil {
		t.Errorf("unread: %v, %v", list, total)
	}
	list, total = x.holdersOut(holdersAnswer{})
	if b, _ := json.Marshal(list); string(b) != "[]" || total != 0 {
		t.Errorf("read, nobody: %s, %v", b, total)
	}
}

// consumer_topology gives the follow of the addresses as the route says it, and tells none when it was not read or changes too fast.
func TestFollowOut(t *testing.T) {
	x := &exec{env: Env{Loc: time.UTC}}
	gone := `[{"host":"10.0.0.9","net":"10.0.0.0/24","last_ms":1700000000000,"span_ms":7200000}]`
	read := func(js string) map[string]any {
		var f hostsFollowIn
		if err := json.Unmarshal([]byte(js), &f); err != nil {
			t.Fatal(err)
		}
		ans := map[string]any{}
		x.followOut(ans, f)
		return ans
	}
	if a := read(`{}`); len(a) != 0 {
		t.Errorf("no follow yet: %v", a)
	}
	a := read(`{"since_ms":1699000000000,"ready_ms":1699086400000,"gone_from_ms":1699090000000,"gone_hosts":` + gone + `,"gone_hosts_total":3}`)
	g, _ := a["gone_hosts"].([]map[string]any)
	if a["followed_since"] == nil || a["new_told_from"] == nil || a["gone_told_from"] == nil || a["gone_hosts_total"] != 3 || len(g) != 1 || g[0]["host"] != "10.0.0.9" || g[0]["seen_for_s"] != int64(7200) {
		t.Errorf("follow: %v", a)
	}
	for key, js := range map[string]string{"unread": `{"since_ms":1,"unread":true,"gone_hosts":` + gone + `}`, "churning": `{"since_ms":1,"churning":true,"gone_hosts":` + gone + `}`} {
		if a := read(js); a[key] != true || a["gone_hosts"] != nil || a[key+"_note"] == nil {
			t.Errorf("%s: %v", key, a)
		}
	}
}

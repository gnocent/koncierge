package sim

import (
	"slices"
	"testing"
	"time"
)

// The preset clients: the names of the clients at the start, after the two changes of the ninth day, and the names that change.
func TestClientsPreset(t *testing.T) {
	c, clk := preset(t, "clients")
	ids := func(group string) []string {
		var out []string
		for _, g := range read(t, c).Groups {
			if g.Name == group {
				for _, m := range g.Members {
					out = append(out, m.ClientID+"@"+m.ClientHost)
				}
			}
		}
		return out
	}
	hosts := func(list []string) int {
		seen := map[string]bool{}
		for _, s := range list {
			seen[s[slices.Index([]byte(s), '@')+1:]] = true
		}
		return len(seen)
	}
	if n, h := len(ids("checkout-api")), hosts(ids("report-builder")); n != 3 || h != 3 || len(ids("report-builder")) != 4 {
		t.Fatalf("start: checkout-api %d members, report-builder %d machines over %d members", n, h, len(ids("report-builder")))
	}
	first := ids("event-fanout")
	clk.Advance(2 * time.Hour)
	if next := ids("event-fanout"); slices.Equal(first, next) || len(next) != len(first) {
		t.Fatalf("event-fanout: the names must change with the time: %v then %v", first, next)
	}
	clk.Advance(ClientsShrink - 2*time.Hour + time.Minute)
	if rb := ids("report-builder"); len(rb) != 2 || hosts(rb) != 2 {
		t.Fatalf("report-builder after its shrink: %v", rb)
	}
	if n := len(ids("checkout-api")); n != 3 {
		t.Fatalf("checkout-api before its growth: %d members, want 3", n)
	}
	clk.Advance(ClientsGrow - ClientsShrink)
	if n, h := len(ids("checkout-api")), hosts(ids("checkout-api")); n != 5 || h != 4 {
		t.Fatalf("checkout-api after its growth: %d members on %d machines, want 5 on 4", n, h)
	}
}

// The preset clients-end, built when the preset clients has played its ten days, is in the same state: the same members, hosts and names.
func TestClientsEndIsTheStateAfterTenDays(t *testing.T) {
	played, clk := preset(t, "clients")
	clk.Advance(ClientsHistory)
	started, err := New("clients-end", clk)
	if err != nil {
		t.Fatal(err)
	}
	members := func(c *Cluster) map[string][]string {
		out := map[string][]string{}
		for _, g := range read(t, c).Groups {
			for _, m := range g.Members {
				out[g.Name] = append(out[g.Name], m.ClientID+"@"+m.ClientHost+"/"+m.InstanceID)
			}
			slices.Sort(out[g.Name])
		}
		return out
	}
	want, got := members(played), members(started)
	for name, list := range want {
		if !slices.Equal(list, got[name]) {
			t.Errorf("%s: %v after ten days, %v at the start of clients-end", name, list, got[name])
		}
	}
	// The names that change go on after the last hour: the next hour has other names, the same ones as in the played preset.
	clk.Advance(time.Hour)
	if a, b := members(played)["event-fanout"], members(started)["event-fanout"]; !slices.Equal(a, b) {
		t.Errorf("event-fanout an hour later: %v then %v", a, b)
	}
}

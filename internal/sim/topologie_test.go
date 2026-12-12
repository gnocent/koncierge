package sim

import (
	"strings"
	"testing"
	"time"
)

func TestTheTopologiePresetIsWhatTheScreensNeed(t *testing.T) {
	c, clk := preset(t, "topologie")
	topo := read(t, c)
	var led, parts int
	for _, tp := range topo.Topics {
		if tp.Name != offsetsTopic {
			continue
		}
		parts = len(tp.Partitions)
		for _, p := range tp.Partitions {
			if p.Leader == TopologieBusyBroker {
				led++
			}
		}
	}
	if parts != 50 || led != TopologieBusyLed {
		t.Errorf("__consumer_offsets: %d partitions, %d led by broker %d", parts, led, TopologieBusyBroker)
	}
	for name, want := range map[string]int32{TopologieBusy: TopologieBusyBroker, TopologieAsideGroup: TopologieAside} {
		if g := topo.Group(name); g == nil || g.Coordinator != want {
			t.Errorf("%s: %+v, want coordinator %d", name, g, want)
		}
	}
	hosts := map[string]bool{}
	nets := map[string]bool{}
	for _, name := range []string{"orders-enricher", "notifications-dispatcher", TopologieBusy, "livraisons-sync", "edge-gateway", "inventory-sync", "delivery-streams", "report-builder"} {
		g := topo.Group(name)
		if g == nil {
			t.Fatalf("no group %s", name)
		}
		for _, m := range g.Members {
			hosts[m.ClientHost] = true
			if m.ClientHost == "" || m.ClientHost[0] == '/' {
				t.Errorf("%s: host %q", name, m.ClientHost)
			}
		}
	}
	for h := range hosts {
		switch {
		case strings.HasPrefix(h, "fd00:"):
			nets["v6"] = true
		default:
			nets[h[:strings.LastIndexByte(h, '.')]] = true
		}
	}
	if g := topo.Group("livraisons-sync"); g == nil || len(g.Members) != 37 {
		t.Errorf("livraisons-sync: %+v", g)
	} else {
		for _, m := range g.Members {
			if m.ClientHost != TopologieSharedHost {
				t.Errorf("livraisons-sync member on %q", m.ClientHost)
			}
		}
	}
	if g := topo.Group("notifications-dispatcher"); g == nil || len(g.Members) != 12 {
		t.Errorf("notifications-dispatcher: %+v", g)
	}
	stream := c.OffsetStream()
	clk.Advance(time.Minute)
	gi, ok := stream.Group("orders-enricher")
	if !ok || gi.Leader != gi.Members[1].ID || gi.AssignMs != 14000 {
		t.Errorf("orders-enricher: %+v", gi)
	}
	gi, _ = stream.Group("report-builder")
	if gi.Members[0].RebalanceTimeoutMs != 1800000 {
		t.Errorf("report-builder: %+v", gi.Members)
	}
	if len(nets) < 5 {
		t.Errorf("subnets: %v", nets)
	}
}

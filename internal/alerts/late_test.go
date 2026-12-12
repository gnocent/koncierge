package alerts

import (
	"fmt"
	"testing"
	"time"

	"koncierge/internal/diag"
	"koncierge/internal/source"
)

// lateRack gives the problems of a cluster of a hundred brokers in dc-a and a
// witness in dc-b, when the brokers 1 to n of dc-a lag.
func lateRack(n int32) []diag.Issue {
	topo := &source.Topology{}
	tp := source.Topic{Name: "t", MinISR: 1}
	for id := int32(1); id <= 100; id++ {
		topo.Brokers = append(topo.Brokers, source.Broker{ID: id, Host: fmt.Sprintf("h%d", (id+3)/4), Port: 9092, Rack: "dc-a"})
		if id <= n {
			tp.Partitions = append(tp.Partitions, source.Partition{ID: id, Leader: 200, Replicas: []int32{200, id}, ISR: []int32{200}})
		}
	}
	topo.Brokers = append(topo.Brokers, source.Broker{ID: 200, Host: "hz", Port: 9092, Rack: "dc-b"})
	topo.Topics = []source.Topic{tp}
	known := map[int32]source.Broker{}
	for _, b := range topo.Brokers {
		known[b.ID] = b
	}
	var out []diag.Issue
	for _, iss := range diag.Issues(diag.Input{Topology: topo, Known: known}) {
		if iss.Kind == diag.KindOutOfISR {
			out = append(out, iss)
		}
	}
	return out
}

// A rack back with its hundred brokers late is one alert, started once and
// ended once, whatever the brokers that catch up on the way.
func TestARackBackIsOneAlert(t *testing.T) {
	r := newRig(t)
	if issues := lateRack(100); len(issues) != 1 {
		t.Fatalf("a hundred late brokers of a rack: %d issues", len(issues))
	}
	r.tick(lateRack(100)...)
	r.clk.Advance(3 * time.Minute)
	r.tick(lateRack(100)...)
	if alerts, _ := r.st.Alerts(r.ctx, "c"); len(alerts) != 1 {
		t.Errorf("alerts: %+v", alerts)
	}
	// Most of them catch up, then all but a few: the rack is still the cause.
	for _, left := range []int32{40, 5} {
		r.clk.Advance(3 * time.Minute)
		r.tick(lateRack(left)...)
	}
	if got := r.phases(); got != "replicas_out_of_isr:rack:dc-a:start" {
		t.Fatalf("started once: %s", got)
	}
	for range 3 {
		r.clk.Advance(3 * time.Minute)
		r.tick()
	}
	if got := r.phases(); got != "replicas_out_of_isr:rack:dc-a:start replicas_out_of_isr:rack:dc-a:end" {
		t.Errorf("ended once: %s", got)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if n := r.got[0]; n.Subject != "dc-a" || n.Kind != diag.KindOutOfISR || n.Severity != diag.Warn {
		t.Errorf("notification: %+v", n)
	}
}

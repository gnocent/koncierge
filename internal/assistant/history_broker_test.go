package assistant

import (
	"strings"
	"testing"
)

// The history of a broker: its leaders, and what it takes in and gives out, a rate read from the counters of broker_est.
func TestHistoryOfABroker(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n  - id: racks\n    sim: demo\n")
	b.collect(200)
	if h := b.run("history", `{"cluster":"demo","measure":"broker_leaders","object":"1","from":"-40m"}`); len(h["points"].([]any)) == 0 {
		t.Fatalf("broker_leaders: %v", h)
	}
	if h := b.run("history", `{"cluster":"demo","measure":"broker_out_of_isr","object":"1","from":"-40m"}`); len(h["points"].([]any)) == 0 || h["unit"] != "replicas out of the ISR" {
		t.Errorf("broker_out_of_isr: %v", h)
	}
	for _, m := range []string{"broker_in", "broker_out"} {
		h := b.run("history", `{"cluster":"demo","measure":"`+m+`","object":"1","from":"-40m"}`)
		if len(h["points"].([]any)) == 0 || h["unit"] != "bytes per second" || h["max"].(float64) <= 0 {
			t.Errorf("%s: %v", m, h)
		}
	}
	// Its consumers read the copy of their rack: what it gives out is not told, and the answer says so instead of zeros.
	if h := b.run("history", `{"cluster":"racks","measure":"broker_in","object":"1","from":"-40m"}`); len(h["points"].([]any)) == 0 {
		t.Fatalf("broker_in of the cluster with racks: %v", h)
	}
	out := b.run("history", `{"cluster":"racks","measure":"broker_out","object":"1","from":"-40m"}`)
	if note, _ := out["note"].(string); len(out["points"].([]any)) != 0 || !strings.Contains(note, "not told") {
		t.Errorf("broker_out of the cluster with racks: %v", out)
	}
}

// What a broker takes in as a follower is read like the rest of broker_est.
func TestHistoryOfWhatABrokerReplicates(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n")
	b.collect(200)
	h := b.run("history", `{"cluster":"demo","measure":"broker_replicated","object":"1","from":"-40m"}`)
	if len(h["points"].([]any)) == 0 || h["unit"] != "bytes per second (estimated)" || h["max"].(float64) <= 0 {
		t.Errorf("broker_replicated: %v", h)
	}
}

// What a broker sends to its followers is read the same way, and drawn with its unit.
func TestHistoryOfWhatABrokerServes(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n")
	b.collect(200)
	h := b.run("history", `{"cluster":"demo","measure":"broker_served","object":"1","from":"-40m"}`)
	if len(h["points"].([]any)) == 0 || h["unit"] != "bytes per second (estimated)" || h["max"].(float64) <= 0 {
		t.Errorf("broker_served: %v", h)
	}
	if chartUnits["broker_served"] != "bytes/s" {
		t.Errorf("unit of the chart: %q", chartUnits["broker_served"])
	}
}

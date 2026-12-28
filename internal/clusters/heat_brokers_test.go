package clusters

import (
	"fmt"
	"testing"
	"time"

	"koncierge/internal/series"
)

func TestHourMeans(t *testing.T) {
	first := heatFirst(100 * 3600)
	got := hourMeans([]series.Point{{T: first + 10, V: 1000}, {T: first + 310, V: 3000}, {T: first + 3*3600, V: 500}, {T: first - 5, V: 9}}, first, 1000)
	if got[0] == nil || *got[0] != 2 || got[3] == nil || *got[3] != 0.5 || got[1] != nil {
		t.Errorf("%v %v %v", got[0], got[1], got[3])
	}
}

type bytesInAnswer struct {
	At      int64 `json:"at"`
	Live    bool  `json:"live"`
	From    int64 `json:"from"`
	Step    int   `json:"step"`
	Hours   int   `json:"hours"`
	On      bool  `json:"on"`
	With    int   `json:"with"`
	Brokers int   `json:"brokers"`
	Racks   []struct {
		Rack    string `json:"rack"`
		Brokers []struct {
			ID    int32      `json:"id"`
			Agent bool       `json:"agent"`
			Cells []*float64 `json:"cells"`
			Now   *float64   `json:"now"`
		} `json:"brokers"`
	} `json:"racks"`
}

func TestBytesInGridRoute(t *testing.T) {
	r := rigWith(t, agentsYAML)
	r.runAgents(90) // 90 minutes from an hour sharp: the last two hours
	var out bytesInAnswer
	if status := r.get("/api/v1/clusters/demo/brokers/bytes-in-grid", &out); status != 200 {
		t.Fatalf("status %d", status)
	}
	if !out.On || out.Hours != 72 || out.Step != 3600 || out.From != heatFirst(r.clk.Now().Unix()) {
		t.Fatalf("answer: %+v", out)
	}
	total := 0
	for i, rack := range out.Racks {
		if rack.Rack == "" || (i > 0 && rack.Rack < out.Racks[i-1].Rack) {
			t.Errorf("racks by name: %q", rack.Rack)
		}
		for j, b := range rack.Brokers {
			total++
			if j > 0 && b.ID < rack.Brokers[j-1].ID {
				t.Errorf("brokers by id in %s", rack.Rack)
			}
			if b.ID == 3 { // its agent never answers
				if b.Agent || b.Cells != nil || b.Now != nil {
					t.Errorf("broker 3 has no agent, not a value: %+v", b)
				}
				continue
			}
			if !b.Agent || len(b.Cells) != 72 {
				t.Errorf("broker %d: %+v", b.ID, b)
				continue
			}
			if b.Now == nil || *b.Now <= 0 {
				t.Errorf("broker %d: now %v", b.ID, deref(b.Now))
			}
			for h := 0; h < 70; h++ {
				if b.Cells[h] != nil {
					t.Fatalf("broker %d, hour %d has no measure", b.ID, h)
				}
			}
			if b.Cells[70] == nil || b.Cells[71] == nil || *b.Cells[70] <= 0 {
				t.Errorf("broker %d: %v %v", b.ID, b.Cells[70], b.Cells[71])
			}
		}
	}
	if total != out.Brokers || out.With != out.Brokers-1 {
		t.Errorf("%d brokers listed, %d said, %d with an agent", total, out.Brokers, out.With)
	}
}

func TestBytesInGridWithoutAnyAgent(t *testing.T) {
	r := newRig(t) // no metrics section
	r.run(4 * 10)
	var out bytesInAnswer
	if status := r.get("/api/v1/clusters/demo/brokers/bytes-in-grid", &out); status != 200 {
		t.Fatalf("status %d", status)
	}
	if out.On || out.With != 0 || out.Brokers == 0 {
		t.Fatalf("no agent, said: %+v", out)
	}
	for _, rack := range out.Racks {
		for _, b := range rack.Brokers {
			if b.Agent || b.Cells != nil {
				t.Errorf("broker %d: no value without an agent: %+v", b.ID, b)
			}
		}
	}
}

// A date in the past ends the grid at its hour.
func TestBytesInGridAtADate(t *testing.T) {
	r := rigWith(t, agentsYAML)
	r.runAgents(150)
	at := t0.Add(70 * time.Minute)
	var out bytesInAnswer
	if status := r.get(fmt.Sprintf("/api/v1/clusters/demo/brokers/bytes-in-grid?at=%d", at.UnixMilli()), &out); status != 200 {
		t.Fatalf("status %d", status)
	}
	if out.Live || out.From != heatFirst(at.Unix()) {
		t.Errorf("past: live=%v from=%d, want %d", out.Live, out.From, heatFirst(at.Unix()))
	}
	for _, rack := range out.Racks {
		for _, b := range rack.Brokers {
			if b.Agent && (b.Cells[71] == nil || b.Cells[70] == nil || b.Cells[69] != nil) {
				t.Errorf("broker %d: hours 69 to 71: %v %v %v", b.ID, b.Cells[69], b.Cells[70], b.Cells[71])
			}
		}
	}
}

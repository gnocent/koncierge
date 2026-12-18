package clusters

import (
	"context"
	"testing"

	"koncierge/internal/sim"
	"koncierge/internal/source"
)

// isrShort leaves the partition 0 of a topic with two of its three replicas in the ISR.
type isrShort struct {
	source.Source
	topic string
}

func (f *isrShort) Topology(ctx context.Context) (*source.Topology, error) {
	t, err := f.Source.Topology(ctx)
	if err == nil {
		topics := append([]source.Topic(nil), t.Topics...)
		for i := range topics {
			if topics[i].Name != f.topic {
				continue
			}
			ps := append([]source.Partition(nil), topics[i].Partitions...)
			ps[0].ISR = append([]int32(nil), ps[0].Replicas[:2]...)
			topics[i].Partitions = ps
		}
		t.Topics = topics
	}
	return t, err
}

type objLevelOut struct {
	Level *struct {
		State string `json:"state"`
		Cause string `json:"cause"`
	} `json:"level"`
}

type levelRows struct {
	Items []struct {
		Name string `json:"name"`
		objLevelOut
	} `json:"items"`
}

func (l levelRows) of(t *testing.T, name string) string {
	t.Helper()
	for _, it := range l.Items {
		if it.Name == name {
			if it.Level == nil {
				t.Fatalf("%s: no level", name)
			}
			return it.Level.State
		}
	}
	t.Fatalf("%s: not listed", name)
	return ""
}

// A topic with a partition out of the ISR is warn, in the list and in its detail; a topic exposed to a loss only
// is ok.
func TestATopicCarriesItsLevel(t *testing.T) {
	r := newRig(t)
	r.c.coll.CollectTopology(r.ctx)
	// The demo holds legacy-events, exposed to the loss of a broker (the machines are one a rack, so a rack alone is not
	// reachable): an exposure colors nothing.
	if err := r.sim.CreateTopic(sim.TopicSpec{Name: "short", Partitions: 1, RF: 3, Messages: 100}); err != nil {
		t.Fatal(err)
	}
	r.c.coll.SetSource(&isrShort{Source: r.c.src, topic: "short"})
	r.c.coll.CollectTopology(r.ctx)
	r.c.coll.CollectOffsets(r.ctx)
	if _, _, err := r.c.liveIssues(r.ctx); err != nil {
		t.Fatal(err)
	}
	var list levelRows
	if status := r.get("/api/v1/clusters/demo/topics?internal=true&limit=500", &list); status != 200 {
		t.Fatalf("topics: %d", status)
	}
	if got := list.of(t, "short"); got != "warn" {
		t.Errorf("a partition out of the ISR, in the list: %q, want warn", got)
	}
	if got := list.of(t, "legacy-events"); got != "ok" {
		t.Errorf("exposed to a loss only, in the list: %q, want ok", got)
	}
	for name, want := range map[string]string{"short": "warn", "legacy-events": "ok"} {
		var d struct {
			Summary objLevelOut `json:"summary"`
		}
		if status := r.get("/api/v1/clusters/demo/topics/"+name, &d); status != 200 || d.Summary.Level == nil || d.Summary.Level.State != want {
			t.Errorf("detail of %s: %d %+v, want %s", name, status, d.Summary.Level, want)
		}
	}
}

// A stopped group with a lag is warn; with a risk for its retention, bad. The list and the detail say it.
func TestAGroupCarriesItsLevel(t *testing.T) {
	r, to := retRig(t, 1, false)
	group := func() (string, string) {
		var list levelRows
		if status := r.get("/api/v1/clusters/demo/groups", &list); status != 200 {
			t.Fatalf("groups: %d", status)
		}
		var d struct {
			Summary objLevelOut `json:"summary"`
		}
		if status := r.get("/api/v1/clusters/demo/groups/rg", &d); status != 200 || d.Summary.Level == nil {
			t.Fatalf("detail: %d %+v", status, d.Summary.Level)
		}
		return list.of(t, "rg"), d.Summary.Level.State
	}
	r.c.coll.CollectOffsets(r.ctx)
	if _, _, err := r.c.liveIssues(r.ctx); err != nil {
		t.Fatal(err)
	}
	if a, b := group(); a != "warn" || b != "warn" {
		t.Errorf("stopped with a lag: list %q, detail %q, want warn (a stopped group with a lag is to watch)", a, b)
	}
	r.seedRetention("rt", "rg", 0, to-24*3600, to, retDanger)
	r.c.retention.mu.Lock()
	r.c.retention.by = nil // the corridor of the first reading is not kept
	r.c.retention.mu.Unlock()
	if _, _, err := r.c.liveIssues(r.ctx); err != nil {
		t.Fatal(err)
	}
	if a, b := group(); a != "bad" || b != "bad" {
		t.Errorf("with a risk for its retention: list %q, detail %q, want bad", a, b)
	}
}

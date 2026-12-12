package clusters

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"testing"
	"time"

	"koncierge/internal/placement"
	"koncierge/internal/source"
)

// isolating plays a cluster whose stopped brokers still answer: the topology says them isolated
// (source.Fenced) as the source does after two probes that were answered.
type isolating struct {
	source.Source
	ids []int32
}

func (s *isolating) Topology(ctx context.Context) (*source.Topology, error) {
	t, err := s.Source.Topology(ctx)
	if err == nil {
		for _, id := range s.ids {
			t.Fenced = append(t.Fenced, source.Fenced{ID: id, Host: "isolated", Port: 9092, Since: t.At})
		}
	}
	return t, err
}

// shape keeps of the moves of a plan what they say: where each partition goes.
func shape(moves []placement.Move) []string {
	out := make([]string, len(moves))
	for i, m := range moves {
		out[i] = fmt.Sprintf("%s/%d %v>%v", m.Topic, m.Partition, m.From, m.To)
	}
	return out
}

// A broker isolated from its controller is broker_fenced and not broker_lost, on the map and among the
// problems; and for the placement it stays a broker out of the cluster: a plan treats it as it treats a
// lost one, and never moves a replica onto it.
func TestAFencedBrokerIsNeverAPlacementTarget(t *testing.T) {
	r := rigWith(t, openCluster)
	r.c.coll.CollectTopology(r.ctx)
	topo := r.topology()
	drained := topo.Brokers[0].ID
	down := topo.Brokers[len(topo.Brokers)-1].ID
	if err := r.sim.BrokerDown(down); err != nil {
		t.Fatal(err)
	}
	r.clk.Advance(time.Minute)
	r.c.coll.CollectTopology(r.ctx)

	body := actionBody{Kind: actDrain, Broker: &drained}
	asLost := r.plan(body).view(t).Moves
	if len(asLost) == 0 {
		t.Fatal("the drain moves nothing")
	}
	for _, m := range asLost {
		if slices.Contains(m.To, down) {
			t.Fatalf("a move onto the lost broker %d: %+v", down, m)
		}
	}

	r.c.coll.SetSource(&isolating{Source: r.c.src, ids: []int32{down}})
	r.clk.Advance(time.Minute)
	r.c.coll.CollectTopology(r.ctx)

	var m struct {
		Racks []struct {
			Machines []struct {
				Brokers []struct {
					ID     int32 `json:"id"`
					Lost   bool  `json:"lost"`
					Fenced bool  `json:"fenced"`
				} `json:"brokers"`
			} `json:"machines"`
		} `json:"racks"`
	}
	if status := r.get("/api/v1/clusters/demo/map", &m); status != 200 {
		t.Fatalf("map: %d", status)
	}
	seen := false
	for _, rk := range m.Racks {
		for _, mc := range rk.Machines {
			for _, b := range mc.Brokers {
				if b.ID == down {
					seen = true
					if !b.Fenced || !b.Lost {
						t.Errorf("broker %d on the map: %+v", down, b)
					}
				} else if b.Fenced {
					t.Errorf("broker %d is not isolated", b.ID)
				}
			}
		}
	}
	if !seen {
		t.Fatalf("broker %d is not on the map", down)
	}

	var is struct {
		Items []struct {
			ID       string `json:"id"`
			Kind     string `json:"kind"`
			Severity string `json:"severity"`
		} `json:"items"`
	}
	if status := r.get("/api/v1/clusters/demo/issues", &is); status != 200 {
		t.Fatalf("issues: %d", status)
	}
	fenced := false
	for _, it := range is.Items {
		switch it.Kind {
		case "broker_fenced":
			fenced = it.Severity == "warn"
		case "broker_lost":
			t.Errorf("broker_lost for an isolated broker: %+v", it)
		}
	}
	if !fenced {
		t.Errorf("no broker_fenced among %+v", is.Items)
	}

	asFenced := r.plan(body).view(t).Moves
	if !reflect.DeepEqual(shape(asFenced), shape(asLost)) { // the sizes grow with the clock: the moves are what counts
		t.Errorf("the plan of an isolated broker is not that of a lost one:\n%v\n%v", shape(asFenced), shape(asLost))
	}
	for _, m := range asFenced {
		if slices.Contains(m.To, down) {
			t.Errorf("a move onto the isolated broker %d: %+v", down, m)
		}
	}
}

// The preset fenced has broker 4 isolated and broker 9 stopped: the API says broker_fenced for the
// first and broker_lost for the second, and the map shows both states side by side.
func TestThePresetFencedShowsAnIsolatedAndALostBroker(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: fenced\n")
	r.run(4)
	r.clk.Advance(6 * time.Minute) // the preset sets the two brokers aside after five
	r.c.coll.CollectTopology(r.ctx)

	var is struct {
		Items []struct {
			ID       string `json:"id"`
			Kind     string `json:"kind"`
			Severity string `json:"severity"`
		} `json:"items"`
	}
	if status := r.get("/api/v1/clusters/demo/issues", &is); status != 200 {
		t.Fatalf("issues: %d", status)
	}
	var ids []string
	for _, it := range is.Items {
		ids = append(ids, it.ID)
	}
	for _, want := range []string{"broker_fenced:4", "broker_lost:9"} {
		if !slices.Contains(ids, want) {
			t.Errorf("no %s among %v", want, ids)
		}
	}
	for _, not := range []string{"broker_lost:4", "broker_fenced:9"} {
		if slices.Contains(ids, not) {
			t.Errorf("%s among %v", not, ids)
		}
	}

	var m struct {
		Racks []struct {
			Machines []struct {
				Brokers []struct {
					ID     int32 `json:"id"`
					Lost   bool  `json:"lost"`
					Fenced bool  `json:"fenced"`
				} `json:"brokers"`
			} `json:"machines"`
		} `json:"racks"`
	}
	if status := r.get("/api/v1/clusters/demo/map", &m); status != 200 {
		t.Fatalf("map: %d", status)
	}
	got := map[int32][2]bool{}
	for _, rk := range m.Racks {
		for _, mc := range rk.Machines {
			for _, b := range mc.Brokers {
				got[b.ID] = [2]bool{b.Lost, b.Fenced}
			}
		}
	}
	if got[4] != [2]bool{true, true} || got[9] != [2]bool{true, false} {
		t.Errorf("broker 4 (lost, fenced) %v, want [true true]; broker 9 %v, want [true false]", got[4], got[9])
	}
	for id, st := range got {
		if id != 4 && id != 9 && (st[0] || st[1]) {
			t.Errorf("broker %d is neither isolated nor lost: %v", id, st)
		}
	}
}

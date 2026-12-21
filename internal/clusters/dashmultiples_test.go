package clusters

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"testing"
	"time"

	"koncierge/internal/sim"
)

type multiplesAnswer struct {
	More    int `json:"more"`
	Objects []struct {
		Name   string        `json:"name"`
		Value  *float64      `json:"value"`
		Points *[]CurvePoint `json:"points"`
		Gone   bool          `json:"gone"`
		Group  string        `json:"group"`
		LastAt int64         `json:"last_at"`
	} `json:"objects"`
}

func (r *rig) multiples(id string, b map[string]any) multiplesAnswer {
	r.t.Helper()
	code, _, body := r.data(dashAlice, id, b)
	if code != 200 {
		r.t.Fatalf("%s: %d %s", id, code, body)
	}
	var a multiplesAnswer
	if err := json.Unmarshal([]byte(body), &a); err != nil {
		r.t.Fatal(err)
	}
	return a
}

func multiplesBlock(object, measure, window string, sel map[string]any) map[string]any {
	return map[string]any{"form": "multiples", "clusters": []string{"demo"}, "object": object,
		"selection": sel, "measure": measure, "reduce": "each", "window": window}
}

// All the brokers: one object each, a rack on each, ranged by rack then by id, a thinned series and a present value.
func TestMultiplesAllBrokersByRack(t *testing.T) {
	r := newRig(t)
	r.run(4 * 40)
	a := r.multiples("m", multiplesBlock("broker", "broker_disk", "1h", map[string]any{"mode": "all"}))
	if len(a.Objects) != 12 || a.More != 0 {
		t.Fatalf("objects %d more %d", len(a.Objects), a.More)
	}
	racks := map[string]bool{}
	prev := ""
	var ids []int
	for _, o := range a.Objects {
		id, _ := strconv.Atoi(o.Name)
		if o.Group == "" || o.Value == nil || o.Points == nil || len(*o.Points) == 0 || len(*o.Points) > multiplesPoints || o.Gone {
			t.Errorf("broker %s: %+v", o.Name, o)
		}
		if o.Group != prev && racks[o.Group] {
			t.Errorf("rack %s comes twice", o.Group)
		}
		if o.Group == prev {
			if id < ids[len(ids)-1] {
				t.Errorf("ids out of order in %s: %v then %d", o.Group, ids, id)
			}
		}
		racks[o.Group], prev = true, o.Group
		ids = append(ids, id)
	}
	if len(racks) != 3 {
		t.Errorf("racks %v", racks)
	}
}

// With the selection all, a stopped broker stays in the small curves: gone, in its rack, after the others, without a present value.
func TestMultiplesAllKeepsAStoppedBroker(t *testing.T) {
	r := newRig(t)
	r.run(4 * 40)
	if err := r.sim.BrokerDown(2); err != nil {
		t.Fatal(err)
	}
	r.clk.Advance(time.Minute)
	r.run(4 * 4)
	a := r.multiples("m", multiplesBlock("broker", "broker_disk", "1h", map[string]any{"mode": "all"}))
	if len(a.Objects) != 12 {
		t.Fatalf("objects %d", len(a.Objects))
	}
	last := a.Objects[len(a.Objects)-1]
	if last.Name != "2" || !last.Gone || last.Group == "" || last.Value != nil {
		t.Errorf("the stopped broker comes last, gone, with its rack and no present value: %+v", last)
	}
	for _, o := range a.Objects[:len(a.Objects)-1] {
		if o.Gone {
			t.Errorf("broker %s is not gone", o.Name)
		}
	}
}

// Topics by pattern keep the order of the selection and carry no group.
func TestMultiplesTopicsByPattern(t *testing.T) {
	r := newRig(t)
	mk := func(from, to int) {
		for i := from; i < to; i++ {
			if err := r.sim.CreateTopic(sim.TopicSpec{Name: fmt.Sprintf("ev.%02d", i), Partitions: 1, RF: 3, RateMsgsPerSec: 10}); err != nil {
				t.Fatal(err)
			}
		}
	}
	mk(0, 3)
	r.run(4 * 40)
	b := multiplesBlock("topic", "topic_size", "1h", map[string]any{"mode": "pattern", "pattern": "ev.*"})
	if code := r.putBlock(dashAlice, "m", b); code != 200 {
		t.Fatal(code)
	}
	mk(3, 33) // the pattern now matches 33, the form draws 30
	r.run(4 * 40)
	_, _, body := r.readData(dashAlice, dashPath, "m")
	var a multiplesAnswer
	if err := json.Unmarshal([]byte(body), &a); err != nil {
		t.Fatal(err)
	}
	if len(a.Objects) != multiplesMax || a.More != 3 {
		t.Fatalf("objects %d more %d", len(a.Objects), a.More)
	}
	names := make([]string, len(a.Objects))
	for i, o := range a.Objects {
		names[i] = o.Name
		if o.Group != "" || o.Value == nil || o.Points == nil {
			t.Errorf("topic %s: %+v", o.Name, o)
		}
	}
	if !slices.IsSorted(names) {
		t.Errorf("the order of the selection is lost: %v", names)
	}
}

// A rack is the sum of its brokers; a topic that has left stays, last point dated, with no value.
func TestMultiplesRackAndGoneObject(t *testing.T) {
	r := newRig(t)
	r.run(4 * 40)
	a := r.multiples("r", multiplesBlock("rack", "rack_disk", "1h", map[string]any{"mode": "names", "names": []string{"dc-a", "dc-b"}}))
	if len(a.Objects) != 2 || a.Objects[0].Value == nil || a.Objects[0].Points == nil || len(*a.Objects[0].Points) == 0 || a.Objects[0].Group != "" {
		t.Fatalf("rack: %+v", a.Objects)
	}
	if code := r.putBlock(dashAlice, "g", multiplesBlock("topic", "topic_size", "1h", map[string]any{"mode": "names", "names": []string{"orders", "payments"}})); code != 200 {
		t.Fatal(code)
	}
	if err := r.sim.DeleteTopic("payments"); err != nil {
		t.Fatal(err)
	}
	r.run(4)
	_, _, body := r.readData(dashAlice, dashPath, "g")
	var g multiplesAnswer
	if err := json.Unmarshal([]byte(body), &g); err != nil {
		t.Fatal(err)
	}
	if len(g.Objects) != 2 || !g.Objects[1].Gone || g.Objects[1].Value != nil || g.Objects[1].LastAt <= 0 || g.Objects[0].Gone {
		t.Errorf("gone: %s", body)
	}
}

func TestMultiplesOrderThinAndCap(t *testing.T) {
	rack := map[string]string{"1": "dc-b", "2": "dc-a", "3": "dc-a", "10": "dc-a", "4": "", "5": "dc-b"}
	ids := []string{"5", "4", "10", "1", "3", "9", "2"}
	slices.SortStableFunc(ids, func(x, y string) int { return compareBrokers(x, y, rack, map[string]bool{"9": true}) })
	if want := []string{"2", "3", "10", "1", "5", "4", "9"}; !slices.Equal(ids, want) {
		t.Errorf("order %v, want %v", ids, want)
	}
	p := make([]CurvePoint, 200)
	for i := range p {
		p[i] = CurvePoint{T: int64(i), V: float64(i)}
	}
	got := thinTo(multiplesPoints, p)
	if len(got) > multiplesPoints || got[len(got)-1].T != 199 {
		t.Errorf("thin: %d points, last %d", len(got), got[len(got)-1].T)
	}
}

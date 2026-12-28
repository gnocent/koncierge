package clusters

import (
	"encoding/json"

	"koncierge/internal/collector"
	"koncierge/internal/sim"
	"strconv"
	"testing"
	"time"
)

// The same reading is of now or it is not, whatever asks: 1 minute old it is, 3, 6 and 16 minutes old it is not.
func TestAReadingOfAnAgentIsOfNowWithinTwoMinutesOnly(t *testing.T) {
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC).UnixMilli()
	for _, c := range []struct {
		age  time.Duration
		ok   bool
		want bool
	}{{time.Minute, true, true}, {2 * time.Minute, true, true}, {3 * time.Minute, true, false}, {6 * time.Minute, true, false}, {16 * time.Minute, true, false}, {0, false, false}} {
		if got := presentValue(c.ok, now-c.age.Milliseconds(), now); got != c.want {
			t.Errorf("age %v ok %v: %v, want %v", c.age, c.ok, got, c.want)
		}
		if got := presentAt(now)(c.ok, now-c.age.Milliseconds()); got != c.want {
			t.Errorf("presentAt, age %v: %v, want %v", c.age, got, c.want)
		}
		at := (now - c.age.Milliseconds()) / 1000
		if got := presentAgentPoint([]CurvePoint{{T: at, V: 5}}, now/1000, int64(collector.StepCoarse)) != nil; got != (c.age < 2*time.Minute) {
			t.Errorf("point of an agent, age %v: %v", c.age, got)
		}
	}
}

// An agent that goes silent is no more a volume measured, from the first minute it says nothing.
func TestASilentAgentIsNotAVolumeMeasuredWhateverItsAge(t *testing.T) {
	r := rigWith(t, ceilingYAML)
	r.runAgents(3)
	sourceOf := func() string {
		snap := r.c.coll.Latest()
		for _, v := range r.c.brokerVolumes(r.ctx, snap.Topology, snap.Offsets, &snap) {
			if v.ID == 4 {
				return v.Source
			}
		}
		return ""
	}
	if got := sourceOf(); got != volumeAgent {
		t.Fatalf("control: %q", got)
	}
	r.sim.SetAgentSilent(4, true)
	for _, minutes := range []int{1, 2, 3, 10} {
		r.runAgents(minutes)
		if got := sourceOf(); got != volumeAgentDown {
			t.Errorf("silent for %d min more: %q", minutes, got)
		}
	}
}

// The now of a grid of an agent is its last minute within two minutes of the date: a silent agent says nothing of now at 3
// minutes, where the estimate of a topic still does at 3.
func TestGridNowOfAnAgentFailsAfterTwoMinutes(t *testing.T) {
	r := rigWith(t, ceilingYAML)
	r.runAgents(4)
	path := func() string {
		to := r.clk.Now().UnixMilli()
		return "/api/v1/clusters/demo/grid?kind=broker_metric&key=4|process_cpu&cols=4&from=" + strconv.FormatInt(to-20*60*1000, 10) + "&to=" + strconv.FormatInt(to, 10)
	}
	nowOf := func() *float64 {
		var g gridOut
		if status := r.get(path(), &g); status != 200 || len(g.Rows) != 1 {
			t.Fatalf("%d %+v", status, g)
		}
		return g.Rows[0].Now
	}
	if nowOf() == nil {
		t.Fatal("control: an agent that speaks has a now")
	}
	r.sim.SetAgentSilent(4, true)
	r.runAgents(5)
	if n := nowOf(); n != nil {
		t.Errorf("agent silent for 5 minutes, now %v", *n)
	}
}

// The value of a broker estimated from the offsets is a floor while messages of unknown size are counted in it.
func TestTheBytesInOfTheDashboardAreAFloorWhileMessagesHaveNoSize(t *testing.T) {
	r := newRig(t)
	// A compacted topic says no size of a message: broker 1 leads it, broker 2 only holds a copy.
	if err := r.sim.CreateTopic(sim.TopicSpec{Name: "state", Compact: true, RateMsgsPerSec: 100, Assignment: [][]int32{{1, 2, 3}}}); err != nil {
		t.Fatal(err)
	}
	r.run(40)
	raw := r.rawData("u1", map[string]any{"form": "bars", "clusters": []string{"demo"}, "object": "broker",
		"selection": map[string]any{"mode": "names", "names": []string{"1", "2"}}, "measure": "broker_in", "reduce": "each", "window": "now"})
	var d blockData
	if err := json.Unmarshal([]byte(raw), &d); err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, o := range d.Objects {
		got[o.Name] = o.AtLeast
	}
	if len(got) != 2 || !got["1"] || got["2"] {
		t.Errorf("at_least by broker: %v in %s", got, raw)
	}
}

// A point of a series of five minutes is dated at the start of its slice: it is of the date within the step and two minutes (as a point of a minute is, within two).
func TestAPointOfFiveMinutesIsOfTheDateWithinItsStepAndTwoMinutes(t *testing.T) {
	step := int64(collector.StepAgg)
	for _, c := range []struct {
		age  int64
		want bool
	}{{60, true}, {step + 119, true}, {step + 120, false}} {
		if got := presentAgentPoint([]CurvePoint{{T: 10000 - c.age, V: 5}}, 10000, step) != nil; got != c.want {
			t.Errorf("age %d s: %v, want %v", c.age, got, c.want)
		}
	}
}

// On a window of a week the grid of an agent is cut from its series of five minutes, yet its "now" is its last minute: a
// healthy agent has one at every minute of the slice, not three in five.
func TestGridNowOfAnAgentOnAWeekIsItsLastMinute(t *testing.T) {
	r := rigWith(t, ceilingYAML)
	r.runAgents(2)
	for i := 0; i < 12; i++ {
		to := r.clk.Now().UnixMilli()
		var g gridOut
		path := "/api/v1/clusters/demo/grid?kind=broker_metric&key=4|process_cpu&cols=7&from=" + strconv.FormatInt(to-8*24*3600*1000, 10) + "&to=" + strconv.FormatInt(to, 10)
		if status := r.get(path, &g); status != 200 || len(g.Rows) != 1 {
			t.Fatalf("%d %+v", status, g)
		}
		if g.Rows[0].Now == nil {
			t.Errorf("minute %d: a healthy agent has no now on a week", i)
		}
		r.runAgents(1)
	}
}

// The dashboard keeps no value of an agent that has gone silent: the last point is older than two minutes by the clock.
func TestTheLatestOfASilentAgentIsNotMeasured(t *testing.T) {
	r := rigWith(t, ceilingYAML)
	r.runAgents(4)
	h := &handlers{s: r.server, reg: r.reg}
	m := measureOf(t, "broker_process_cpu")
	key := "4|process_cpu"
	latest := func() bool {
		got, err := h.latestOf(r.ctx, r.c, m, []string{key})
		if err != nil {
			t.Fatal(err)
		}
		_, ok := got[key]
		return ok
	}
	if !latest() {
		t.Fatal("control: an agent that speaks has a value")
	}
	r.sim.SetAgentSilent(4, true)
	r.runAgents(1)
	r.c.coll.CollectTopology(r.ctx)
	r.clk.Advance(4 * time.Minute)
	if latest() {
		t.Error("an agent silent for five minutes has a current value")
	}
}

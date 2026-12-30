package clusters

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"koncierge/internal/source"
	"koncierge/internal/store"
)

const ceilingYAML = agentsYAML + "    actions: {enabled: true}\n"

type loadAnswer struct {
	FreshMs int64 `json:"fresh_ms"`
	Items   []struct {
		Broker int32       `json:"broker"`
		Host   string      `json:"host"`
		CPU    *measureOut `json:"cpu"`
		Net    *measureOut `json:"net"`
	} `json:"items"`
}

func (r *rig) load() loadAnswer {
	r.t.Helper()
	var out loadAnswer
	if status := r.get("/api/v1/clusters/demo/load", &out); status != 200 {
		r.t.Fatalf("load: %d", status)
	}
	return out
}

// cappedOf gives the brokers that a plan leaves out of its destinations.
func (p planIn) cappedOf(t *testing.T) []cappedBroker {
	t.Helper()
	return p.view(t).Capped
}

func brokersOf(list []cappedBroker) []int32 {
	var out []int32
	for _, c := range list {
		out = append(out, c.Broker)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// receivers are the brokers that gain a copy in the moves of a preview.
func receivers(v placementView) map[int32]bool {
	out := map[int32]bool{}
	for _, m := range v.Moves {
		for _, id := range m.To {
			if !slices.Contains(m.From, id) {
				out[id] = true
			}
		}
	}
	return out
}

// The measures a ceiling reads are served as they stand: the CPU of the process, else that of the
// host; the network of the host. A measure that is not recent is not served.
func TestTheLoadOfTheBrokersAsTheCeilingsReadIt(t *testing.T) {
	r := rigWith(t, ceilingYAML)
	r.runAgents(3)
	got := r.load()
	if got.FreshMs != 120_000 || len(got.Items) != 12 {
		t.Fatalf("%+v", got)
	}
	byID := map[int32]int{}
	for i, it := range got.Items {
		byID[it.Broker] = i
	}
	at := func(id int32) (cpu, net *measureOut) {
		it := got.Items[byID[id]]
		return it.CPU, it.Net
	}
	// Broker 4 is saturated: its process answers; its host is kafka-a.
	if cpu, net := at(4); cpu == nil || cpu.Metric != "process_cpu" || cpu.Value < 0.4 || cpu.AgeMs != 60_000 || net == nil || got.Items[byID[4]].Host != "kafka-a" {
		t.Errorf("broker 4: %+v %+v", cpu, net)
	}
	// Brokers 2 (no CPU metric) and 3 (silent) fall back on the CPU of their host.
	for _, id := range []int32{2, 3} {
		if cpu, _ := at(id); cpu == nil || cpu.Metric != "host.cpu_busy" || cpu.Value <= 0 || cpu.Value > 1 {
			t.Errorf("broker %d: %+v", id, cpu)
		}
	}
	// The host of 9 to 12 is silent: no network, but the process of each answers.
	for _, id := range []int32{9, 12} {
		if cpu, net := at(id); cpu == nil || cpu.Metric != "process_cpu" || net != nil {
			t.Errorf("broker %d: %+v %+v", id, cpu, net)
		}
	}
	// The network is the sum of the interfaces but lo, the greater of the two ways.
	if _, net := at(1); net == nil || net.Metric != "host.net_bytes" || net.Value <= 0 {
		t.Errorf("net: %+v", net)
	}

	// Past two minutes, a measure is not one.
	r.clk.Advance(90 * time.Second)
	for _, it := range r.load().Items {
		if it.CPU != nil || it.Net != nil {
			t.Fatalf("a measure of 2.5 minutes: %+v", it)
		}
	}
}

// A broker over the ceiling of CPU is never a destination, the plan says which and by how much, and
// the others are used as before.
func TestARebalanceLeavesTheBrokersOverTheCpuCeilingOutOfItsDestinations(t *testing.T) {
	r := rigWith(t, ceilingYAML)
	r.runAgents(3)
	body := actionBody{Kind: actRebalance, CapCPU: 0.4}
	p := r.plan(body)
	capped := p.cappedOf(t)
	// Broker 4 over its own process; 2 (no CPU metric) and 3 (silent) over their host, which they fall back on.
	if got := brokersOf(capped); !slices.Equal(got, []int32{2, 3, 4}) {
		t.Fatalf("capped: %+v", capped)
	}
	c := capped[2]
	if c.Broker != 4 || c.Metric != "process_cpu" || c.Cap != 0.4 || c.Value < 0.4 || c.AgeMs != 60_000 {
		t.Errorf("%+v", c)
	}
	if !slices.Contains(p.Warnings, note{Code: "cap_excluded", Detail: "2, 3, 4"}) || p.warns("cap_inactive") {
		t.Errorf("warnings %+v", p.Warnings)
	}
	for id := range receivers(p.view(t)) {
		if id >= 2 && id <= 4 {
			t.Errorf("broker %d receives a copy: %+v", id, p.view(t).Moves)
		}
	}
	if p.blockedBy("plan_refused") {
		t.Errorf("a ceiling that leaves places refuses: %+v", p.Blockers)
	}
}

// The ceiling of the network reads the host: the brokers of a host that does not answer have no
// measure, and are not left out. A drain whose destinations are all over the ceiling is refused
// as a plan that no place keeps the rule for, not made up.
func TestTheNetworkCeilingAndAPlanItLeavesNoPlaceFor(t *testing.T) {
	r := rigWith(t, ceilingYAML)
	r.runAgents(3)
	one := int32(1)
	body := actionBody{Kind: actDrain, Broker: &one, CapNet: 1}
	p := r.plan(body)
	capped := p.cappedOf(t)
	// Brokers 2, 3 and 4 share the host of the one that is drained; the drained one is not a destination.
	for _, c := range capped {
		if c.Metric != "host.net_bytes" || c.Cap != 1 || c.Value <= 1 {
			t.Errorf("%+v", c)
		}
	}
	if got := brokersOf(capped); !slices.Equal(got, []int32{2, 3, 4, 5, 6, 7, 8}) {
		t.Errorf("capped: %v", got)
	}
	// The brokers of the silent host have no network measure: the ceiling of the network cannot read them.
	if !slices.Contains(p.Warnings, note{Code: "cap_unmeasured", Detail: "9, 10, 11, 12"}) {
		t.Errorf("unmeasured: %+v", p.Warnings)
	}
	// What has a rack rule is refused; a topic of one copy, which has none, goes to the hosts without a measure.
	if !p.blockedBy("plan_refused") {
		t.Errorf("blockers %+v", p.Blockers)
	}
	for _, m := range p.view(t).Moves {
		if m.Topic != "legacy-events" && len(m.From) > 1 {
			t.Errorf("a move without a place: %+v", m)
		}
	}
	for id := range receivers(p.view(t)) {
		if id < 9 {
			t.Errorf("broker %d is over the ceiling and receives", id)
		}
	}
	if status, _ := r.execute(body, p.Fingerprint, p.Confirm); status != 409 {
		t.Errorf("a refused plan ran: %d", status)
	}
	// The drain of a broker of the silent host goes through: its neighbours have no measure.
	nine := int32(9)
	q := r.plan(actionBody{Kind: actDrain, Broker: &nine, CapNet: 1})
	if q.blockedBy("plan_refused") || len(q.view(t).Moves) == 0 {
		t.Errorf("blockers %+v", q.Blockers)
	}
	for id := range receivers(q.view(t)) {
		if id < 9 {
			t.Errorf("broker %d receives", id)
		}
	}
}

// A drain does not send a copy to a broker over the ceiling; the same drain without ceiling does.
func TestADrainSkipsTheBrokerOverTheCeiling(t *testing.T) {
	r := rigWith(t, ceilingYAML)
	r.runAgents(3)
	// Brokers 2 to 4 are over the ceiling: draining broker 1 would leave no place, so 5 is drained.
	one := int32(5)
	free := r.plan(actionBody{Kind: actDrain, Broker: &one})
	if len(free.view(t).Moves) == 0 || free.warns("cap_excluded") || free.warns("cap_inactive") {
		t.Fatalf("control: %+v", free.Warnings)
	}
	hot := r.plan(actionBody{Kind: actDrain, Broker: &one, CapCPU: 0.4})
	if got := brokersOf(hot.cappedOf(t)); !slices.Equal(got, []int32{2, 3, 4}) {
		t.Fatalf("capped: %v", got)
	}
	if len(hot.Blockers) != 0 {
		t.Fatalf("blockers %+v", hot.Blockers)
	}
	for id := range receivers(hot.view(t)) {
		if id >= 2 && id <= 4 {
			t.Errorf("the drain sends a copy to broker %d", id)
		}
	}
	for _, m := range hot.view(t).Moves {
		if slices.Contains(m.To, 5) {
			t.Fatalf("%+v keeps the broker drained", m)
		}
	}
}

// A measure older than two minutes is ignored: the ceiling then says what it did not read. One
// broker's measure may be recent and another's not.
func TestAStaleMeasureDoesNotCount(t *testing.T) {
	r := rigWith(t, ceilingYAML)
	r.runAgents(3)
	body := actionBody{Kind: actRebalance, CapCPU: 0.45}
	if got := brokersOf(r.plan(body).cappedOf(t)); !slices.Equal(got, []int32{2, 3, 4}) {
		t.Fatalf("control: %v", got)
	}
	// The agent of broker 4 goes silent; the others go on. After three minutes its measure is old.
	r.sim.SetAgentSilent(4, true)
	r.runAgents(3)
	p := r.plan(body)
	// Its process is old, its host is read: broker 4 falls back on the host, as 2 and 3 do.
	if got := brokersOf(p.cappedOf(t)); !slices.Equal(got, []int32{2, 3, 4}) {
		t.Errorf("broker 4 falls back on its host: %v", got)
	}
	// The host goes silent too: no measure left for 2, 3 and 4, which are not left out.
	r.sim.SetHostSilent("kafka-a", true)
	r.runAgents(3)
	p = r.plan(body)
	if len(p.cappedOf(t)) != 0 || p.warns("cap_excluded") {
		t.Errorf("a stale measure keeps broker 4 out: %+v", p.cappedOf(t))
	}
	if p.warns("cap_inactive") {
		t.Errorf("the other brokers answer: %+v", p.Warnings)
	}
	// All of them old: the ceiling is inactive, and the plan is the plan without it.
	r.clk.Advance(5 * time.Minute)
	p = r.plan(body)
	if !slices.Contains(p.Warnings, note{Code: "cap_inactive", Detail: "cap_cpu"}) || p.warns("cap_excluded") {
		t.Errorf("warnings %+v", p.Warnings)
	}
	free := r.plan(actionBody{Kind: actRebalance})
	if string(p.After) != string(free.After) || len(p.Blockers) != len(free.Blockers) {
		t.Errorf("the plan with an inactive ceiling differs:\n%s\n%s", p.After, free.After)
	}
}

// Without agents there is nothing to measure: the ceiling says it is inactive and the plan is the
// plan without it.
func TestWithoutAgentsTheCeilingIsInactive(t *testing.T) {
	r := rigWith(t, openCluster)
	r.run(4)
	free := r.plan(actionBody{Kind: actRebalance})
	for _, body := range []actionBody{{Kind: actRebalance, CapCPU: 0.5}, {Kind: actRebalance, CapNet: 1 << 20}, {Kind: actRebalance, CapCPU: 0.5, CapNet: 1 << 20}} {
		p := r.plan(body)
		want := map[bool]string{true: "cap_cpu", false: ""}[body.CapCPU > 0]
		if body.CapNet > 0 {
			want = strings.Trim(want+",cap_net", ",")
		}
		if !slices.Contains(p.Warnings, note{Code: "cap_inactive", Detail: want}) || p.warns("cap_excluded") || p.warns("cap_unmeasured") {
			t.Errorf("%+v: warnings %+v", body, p.Warnings)
		}
		if string(p.After) != string(free.After) {
			t.Errorf("%+v: another plan", body)
		}
	}
	if got := r.load(); len(got.Items) != 0 {
		t.Errorf("load: %+v", got)
	}
}

// A request without ceilings, or with zero, is the request of before: no word of them in the answer.
func TestWithoutCeilingsThePlanIsThatOfBefore(t *testing.T) {
	r := rigWith(t, ceilingYAML)
	r.runAgents(3)
	status, plain := r.post("/api/v1/clusters/demo/actions/plan", actionBody{Kind: actRebalance})
	if status != 200 {
		t.Fatalf("%d %s", status, plain)
	}
	status, zero := r.post("/api/v1/clusters/demo/actions/plan", map[string]any{"kind": actRebalance, "cap_cpu": 0, "cap_net": 0})
	if status != 200 || string(plain) != string(zero) {
		t.Errorf("zero is not absent:\n%s\n%s", plain, zero)
	}
	if strings.Contains(string(plain), "cap_") || strings.Contains(string(plain), "capped") {
		t.Errorf("%s", plain)
	}
	var p planIn
	if err := json.Unmarshal(plain, &p); err != nil || p.warns("cap_inactive") {
		t.Errorf("%v", err)
	}
}

func TestACeilingMustBeAShareOrAnAmount(t *testing.T) {
	r := rigWith(t, ceilingYAML)
	for name, body := range map[string]map[string]any{
		"cpu above 1":     {"kind": actRebalance, "cap_cpu": 1.5},
		"cpu negative":    {"kind": actRebalance, "cap_cpu": -0.1},
		"net negative":    {"kind": actRebalance, "cap_net": -5},
		"net as a string": {"kind": actRebalance, "cap_net": "fast"},
	} {
		if status, _ := r.post("/api/v1/clusters/demo/actions/plan", body); status != 400 {
			t.Errorf("%s: %d", name, status)
		}
	}
}

// The plan seen is the plan that runs, ceilings included: the execution takes the plan kept.
func TestAPlanWithACeilingRuns(t *testing.T) {
	r := rigWith(t, ceilingYAML)
	r.runAgents(3)
	one := int32(5)
	body := actionBody{Kind: actDrain, Broker: &one, CapCPU: 0.4}
	p := r.plan(body)
	before := map[source.PartitionRef][]int32{}
	for _, tp := range r.topology().Topics {
		for _, x := range tp.Partitions {
			before[source.PartitionRef{Topic: tp.Name, Partition: x.ID}] = x.Replicas
		}
	}
	status, out := r.execute(body, p.Fingerprint, p.Confirm)
	if status != 200 {
		t.Fatalf("%d %s (%+v)", status, out, p.Blockers)
	}
	if j := r.finish(r.jobOf(out)); j.State != store.MoveDone || j.Counts[store.ItemDone] != p.view(t).Partitions {
		t.Fatalf("job: %+v", j)
	}
	for _, tp := range r.topology().Topics {
		for _, x := range tp.Partitions {
			was := before[source.PartitionRef{Topic: tp.Name, Partition: x.ID}]
			if slices.ContainsFunc(x.Replicas, func(id int32) bool { return id >= 2 && id <= 4 && !slices.Contains(was, id) }) {
				t.Errorf("%s/%d went to a broker over the ceiling: %v to %v", tp.Name, x.ID, was, x.Replicas)
			}
			if slices.Contains(x.Replicas, 5) {
				t.Errorf("%s/%d stays on broker 5", tp.Name, x.ID)
			}
		}
	}
}

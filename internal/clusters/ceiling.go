package clusters

import (
	"math"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"

	"koncierge/internal/api"
	"koncierge/internal/brokermetrics"
	"koncierge/internal/hostmetrics"
	"koncierge/internal/placement"
	"koncierge/internal/rules"
)

// The ceilings of a rebalance and of a drain (cap_cpu, cap_net) read the load of the brokers as
// the agents last gave it. Only a recent measure counts: an agent that dates is not read, since a
// ceiling that rests on it would tell what the brokers were doing a while ago (presentFor).

// netMetric names the network of a host as a ceiling reads it: the greater of the bytes received
// and sent, the sum of the interfaces but lo (as the rules host.net_* do), since a link is full
// when one of its two ways is.
const netMetric = "host.net_bytes"

// measureOut is one measure of a broker: its value, the metric it is (process_cpu, host.cpu_busy or
// host.net_bytes) and its age.
type measureOut struct {
	Value  float64 `json:"value"`
	Metric string  `json:"metric"`
	AgeMs  int64   `json:"age_ms"`
}

// brokerLoad is the recent load of a broker: the CPU of its process, else of its host when its agent says none, and the
// network of its host. A measure that is missing or old is absent.
type brokerLoad struct {
	Broker int32       `json:"broker"`
	Host   string      `json:"host,omitempty"`
	CPU    *measureOut `json:"cpu,omitempty"`
	Net    *measureOut `json:"net,omitempty"`
}

// cappedBroker is a broker that a ceiling leaves out of the destinations: the measure over the
// ceiling, the ceiling and the age of the measure.
type cappedBroker struct {
	Broker int32   `json:"broker"`
	Metric string  `json:"metric"`
	Value  float64 `json:"value"`
	Cap    float64 `json:"cap"`
	AgeMs  int64   `json:"age_ms"`
}

// brokerLoads reads the recent load of the brokers the agents know, by broker. Nothing without
// agents.
func (c *Cluster) brokerLoads() []brokerLoad {
	agents := c.coll.Agents()
	now := c.clk.Now().UnixMilli()
	// age is the age of a measure of that date, ok if it is recent.
	age := func(at int64) (int64, bool) {
		return now - at, at > 0 && now-at <= presentFor.Milliseconds()
	}
	loads := map[int32]*brokerLoad{}
	of := func(id int32) *brokerLoad {
		if loads[id] == nil {
			loads[id] = &brokerLoad{Broker: id}
		}
		return loads[id]
	}
	for _, h := range agents.Hosts {
		ms, fresh := age(h.ValuesAt)
		for _, id := range h.Brokers {
			l := of(id)
			l.Host = h.Name
			if !fresh {
				continue
			}
			rx, okRx := netSum(h, hostmetrics.NetReceived)
			tx, okTx := netSum(h, hostmetrics.NetTransmitted)
			if okRx || okTx {
				l.Net = &measureOut{Value: math.Max(rx, tx), Metric: netMetric, AgeMs: ms}
			}
		}
	}
	// A ceiling compares the broker itself: the machines of the others are not needed, only the process or the host.
	for id, r := range cpuOf(agents, func(_ bool, at int64) bool { _, ok := age(at); return ok }) {
		v, at, ofMachine, ok := r.Broker()
		if !ok {
			continue
		}
		metric := string(brokermetrics.ProcessCPU)
		if ofMachine {
			metric = rules.HostCPUBusy
		}
		of(id).CPU = &measureOut{Value: v, Metric: metric, AgeMs: now - at}
	}
	out := make([]brokerLoad, 0, len(loads))
	for _, l := range loads {
		out = append(out, *l)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Broker < out[j].Broker })
	return out
}

// ceilings marks on the cluster the brokers that are over a ceiling of the request, which then
// receive no copy, and says which, with what was measured. A ceiling that no broker has a recent
// measure for is inactive, and named in inactive (cap_cpu, cap_net). A broker without a recent
// measure is not left out: nothing says it is loaded, but it is named in unmeasured when the
// ceiling it lacks is active. The broker a drain empties is not a destination whatever it
// measures, and is not listed.
func (c *Cluster) ceilings(pc *placement.Cluster, b actionBody) (capped []cappedBroker, inactive []string, unmeasured []int32) {
	if b.CapCPU <= 0 && b.CapNet <= 0 {
		return nil, nil, nil
	}
	loads := map[int32]brokerLoad{}
	var cpuSeen, netSeen bool
	for _, l := range c.brokerLoads() {
		loads[l.Broker] = l
		cpuSeen, netSeen = cpuSeen || l.CPU != nil, netSeen || l.Net != nil
	}
	if b.CapCPU > 0 && !cpuSeen {
		inactive = append(inactive, "cap_cpu")
	}
	if b.CapNet > 0 && !netSeen {
		inactive = append(inactive, "cap_net")
	}
	for i := range pc.Brokers {
		br := &pc.Brokers[i]
		if br.Lost || b.Kind == actDrain && b.Broker != nil && br.ID == *b.Broker {
			continue
		}
		l := loads[br.ID]
		if m := l.CPU; b.CapCPU > 0 && m != nil && m.Value > b.CapCPU {
			capped = append(capped, cappedBroker{Broker: br.ID, Metric: m.Metric, Value: m.Value, Cap: b.CapCPU, AgeMs: m.AgeMs})
			br.Capped = true
		}
		if m := l.Net; b.CapNet > 0 && m != nil && m.Value > float64(b.CapNet) {
			capped = append(capped, cappedBroker{Broker: br.ID, Metric: m.Metric, Value: m.Value, Cap: float64(b.CapNet), AgeMs: m.AgeMs})
			br.Capped = true
		}
		if br.Capped || slices.Contains(b.Avoid, br.ID) {
			continue
		}
		if (b.CapCPU > 0 && cpuSeen && l.CPU == nil) || (b.CapNet > 0 && netSeen && l.Net == nil) {
			unmeasured = append(unmeasured, br.ID)
		}
	}
	slices.SortStableFunc(capped, func(x, y cappedBroker) int { return int(x.Broker) - int(y.Broker) })
	slices.Sort(unmeasured)
	return capped, inactive, unmeasured
}

// ceilingNotes says what the ceilings did: the brokers they left out, the brokers they could not
// read, or that they could not be read. Nothing for a request without ceiling.
func ceilingNotes(capped []cappedBroker, inactive []string, unmeasured []int32) []note {
	var out []note
	if len(capped) > 0 {
		ids := make([]string, 0, len(capped))
		for _, c := range capped {
			if s := strconv.Itoa(int(c.Broker)); !slices.Contains(ids, s) {
				ids = append(ids, s)
			}
		}
		out = append(out, note{Code: "cap_excluded", Detail: strings.Join(ids, ", ")})
	}
	if len(inactive) > 0 {
		out = append(out, note{Code: "cap_inactive", Detail: strings.Join(inactive, ",")})
	}
	if len(unmeasured) > 0 {
		ids := make([]string, 0, len(unmeasured))
		for _, id := range unmeasured {
			ids = append(ids, strconv.Itoa(int(id)))
		}
		out = append(out, note{Code: "cap_unmeasured", Detail: strings.Join(ids, ", ")})
	}
	return out
}

// checkCeilings refuses a ceiling that is not a share of the CPU from 0 to 1, or an amount of
// bytes per second above 0.
func checkCeilings(b actionBody) error {
	if b.CapCPU < 0 || b.CapCPU > 1 {
		return api.BadRequest("cap_cpu is a share of the CPU, from 0 to 1")
	}
	if b.CapNet < 0 {
		return api.BadRequest("cap_net is a number of bytes per second")
	}
	return nil
}

// loadOut is the load of the brokers as the ceilings read it, what the form of a rebalance
// pre-fills its sliders with.
type loadOut struct {
	// FreshMs is how old a measure may be to count.
	FreshMs int64        `json:"fresh_ms"`
	Items   []brokerLoad `json:"items"`
}

// load gives the recent load of the brokers: empty without agents.
func (h *handlers) load(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	items := c.brokerLoads()
	if items == nil {
		items = []brokerLoad{}
	}
	api.WriteJSON(w, http.StatusOK, loadOut{FreshMs: presentFor.Milliseconds(), Items: items})
}

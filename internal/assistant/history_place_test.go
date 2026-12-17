package assistant

import (
	"fmt"
	"math"
	"strings"
	"testing"
)

// placeOf reads the map of the cluster and returns the first rack and the first machine with their brokers.
func (b *bench) placeOf(cluster string) (rack string, rackIDs []int32, machine string, machineIDs []int32) {
	b.t.Helper()
	var m struct {
		Racks []mapRack `json:"racks"`
	}
	b.apiGet("/clusters/"+cluster+"/map", &m)
	for _, r := range m.Racks {
		if rack == "" {
			rack = r.Name
			for _, mc := range r.Machines {
				for _, br := range mc.Brokers {
					rackIDs = append(rackIDs, br.ID)
				}
			}
		}
		for _, mc := range r.Machines {
			if machine == "" && len(mc.Brokers) > 0 {
				machine = mc.Name
				for _, br := range mc.Brokers {
					machineIDs = append(machineIDs, br.ID)
				}
			}
		}
	}
	return
}

// sumLast adds up the last value of the history of a measure of each broker.
func (b *bench) sumLast(measure string, ids []int32) float64 {
	b.t.Helper()
	sum := 0.0
	for _, id := range ids {
		h := b.run("history", fmt.Sprintf(`{"cluster":"racks","measure":%q,"object":"%d","from":"-40m"}`, measure, id))
		if l, ok := h["last"].(map[string]any); ok {
			sum += l["value"].(float64)
		}
	}
	return sum
}

// The history of a rack adds up its brokers, column by column.
func TestHistoryOfARackAddsItsBrokers(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: racks\n    sim: demo\n")
	b.collect(200)
	rack, ids, _, _ := b.placeOf("racks")
	if rack == "" || len(ids) < 2 {
		t.Fatalf("the cluster has no rack of several brokers: %q %v", rack, ids)
	}
	h := b.run("history", fmt.Sprintf(`{"cluster":"racks","measure":"broker_leaders","rack":%q,"from":"-40m"}`, strings.ToUpper(rack)))
	if h["object"] != "rack "+rack || int(h["brokers"].(float64)) != len(ids) || len(h["points"].([]any)) == 0 {
		t.Fatalf("history of the rack: %v", h)
	}
	if want, got := b.sumLast("broker_leaders", ids), h["last"].(map[string]any)["value"].(float64); got != want {
		t.Errorf("the last point of the rack is %v, the brokers add up to %v", got, want)
	}
	if !strings.HasSuffix(h["link"].(string), "/c/racks/rack/"+rack) || !strings.Contains(h["note"].(string), "measured") {
		t.Errorf("link and note: %v", h)
	}
	in := b.run("history", fmt.Sprintf(`{"cluster":"racks","measure":"broker_in","rack":%q,"from":"-40m"}`, rack))
	mx, ok := in["max"].(float64)
	if !ok {
		t.Fatalf("broker_in of the rack has no point: %v", in)
	}
	if mx <= 0 {
		t.Errorf("broker_in of the rack: %v", in)
	}
	// The columns are those of the brokers: the rack's last value is the sum of theirs on the same window.
	inRack := b.run("history", fmt.Sprintf(`{"cluster":"racks","measure":"broker_in","rack":%q,"from":"-40m"}`, rack))
	if want, got := b.sumLast("broker_in", ids), inRack["last"].(map[string]any)["value"].(float64); math.Abs(got-want) > 0.01*math.Abs(want) {
		t.Errorf("broker_in: the rack ends at %v, the brokers add up to %v", got, want)
	}
}

func TestHistoryOfAMachineAddsItsBrokers(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: racks\n    sim: demo\n")
	b.collect(200)
	_, _, machine, ids := b.placeOf("racks")
	if machine == "" {
		t.Fatal("the cluster has no machine")
	}
	h := b.run("history", fmt.Sprintf(`{"cluster":"racks","measure":"broker_leaders","machine":%q,"from":"-40m"}`, machine))
	if h["object"] != "machine "+machine || int(h["brokers"].(float64)) != len(ids) {
		t.Fatalf("history of the machine: %v", h)
	}
	if want, got := b.sumLast("broker_leaders", ids), h["last"].(map[string]any)["value"].(float64); got != want {
		t.Errorf("the last point of the machine is %v, the brokers add up to %v", got, want)
	}
	if !strings.HasSuffix(h["link"].(string), "/c/racks/m/"+machine) {
		t.Errorf("link: %v", h["link"])
	}
}

// What is refused: an unknown name, several objects, a measure that is not a broker's, a compare without object.
func TestHistoryOfAPlaceRefuses(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: racks\n    sim: demo\n")
	b.collect(50)
	rack, _, machine, _ := b.placeOf("racks")
	for name, c := range map[string]struct{ tool, args, want string }{
		"unknown rack":       {"history", `{"cluster":"racks","measure":"broker_disk","rack":"nowhere"}`, "unknown rack"},
		"unknown machine":    {"history", `{"cluster":"racks","measure":"broker_disk","machine":"nowhere"}`, "unknown machine"},
		"rack and object":    {"history", `{"cluster":"racks","measure":"broker_disk","rack":"` + rack + `","object":"1"}`, "not several"},
		"rack and machine":   {"history", `{"cluster":"racks","measure":"broker_disk","rack":"` + rack + `","machine":"` + machine + `"}`, "not both"},
		"not a broker":       {"history", `{"cluster":"racks","measure":"topic_size","rack":"` + rack + `"}`, "measures of a broker"},
		"nothing to look at": {"history", `{"cluster":"racks","measure":"broker_disk"}`, "object is required"},
		"compare":            {"compare", `{"series":[{"cluster":"racks","measure":"broker_disk","rack":"` + rack + `"}]}`, "object"},
	} {
		if _, err := b.try(c.tool, c.args); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", name, err, c.want)
		}
	}
}

// The bytes produced into a topic are read as a rate: a topic that receives messages has positive points.
func TestHistoryOfTheBytesOfATopic(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: racks\n    sim: demo\n")
	b.collect(200)
	var l struct {
		Items []struct {
			Name string `json:"name"`
		} `json:"items"`
	}
	b.apiGet("/clusters/racks/topics", &l)
	found := false
	for _, it := range l.Items {
		h := b.run("history", fmt.Sprintf(`{"cluster":"racks","measure":"topic_bytes_in","object":%q,"from":"-40m"}`, it.Name))
		if mx, ok := h["max"].(float64); ok && mx > 0 {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("no topic of %d has a positive topic_bytes_in", len(l.Items))
	}
}

// Over a long window the columns stay those of 5 minutes: the peaks of wide columns would count twice a leader that
// moved from one broker to another, and the rack would lead more partitions than the cluster has.
func TestHistoryOfARackOverSixHoursDoesNotCountALeaderTwice(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: racks\n    sim: demo\n")
	b.collect(200)
	rack, _, _, _ := b.placeOf("racks")
	var m struct {
		Racks []mapRack `json:"racks"`
	}
	b.apiGet("/clusters/racks/map", &m)
	total := 0
	for _, r := range m.Racks {
		for _, mc := range r.Machines {
			for _, br := range mc.Brokers {
				total += br.Leaders
			}
		}
	}
	h := b.run("history", fmt.Sprintf(`{"cluster":"racks","measure":"broker_leaders","rack":%q,"from":"-6h"}`, rack))
	mx, ok := h["max"].(float64)
	if !ok {
		t.Fatalf("no point over six hours: %v", h)
	}
	if mx > float64(total) {
		t.Errorf("the rack leads at most %v partitions, the cluster leads %d", mx, total)
	}
	if pts, _ := h["points"].([]any); len(pts) == 0 || len(pts) > 24 {
		t.Errorf("%d points, want 1 to 24", len(pts))
	}
}

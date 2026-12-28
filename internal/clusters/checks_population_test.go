package clusters

import (
	"encoding/json"
	"fmt"
	"slices"
	"testing"
	"time"

	"koncierge/internal/checks"
	"koncierge/internal/source"
)

func populationFor(topo *source.Topology) *checksPopulation {
	c := &Cluster{}
	topo.At = checksNow
	return c.checksPopulation(topo, c.checksReport(topo))
}

func TestChecksPopulation(t *testing.T) {
	brokers := checksBrokers(4)
	brokers[0].Rack = "r2"
	brokers[1].ConfigErr = &source.ConfigFailure{Reason: source.ConfigUnreachable, At: checksNow}
	brokers[2] = source.Broker{ID: 3, Rack: "r1", ConfigErr: &source.ConfigFailure{Reason: source.ConfigDenied, At: checksNow}}
	brokers[3].Config["num.partitions"] = "9"

	topics := checksFamily("a", 5)
	topics[0].MinISR = 1
	topics[1].Partitions[0].Replicas = []int32{1, 2}
	topics[2].Partitions[0] = source.Partition{Replicas: []int32{1, 2, 3, 4}, Adding: []int32{4}}
	topics[3] = source.Topic{Name: topics[3].Name, ConfigUnread: true, MinISR: 2, Partitions: topics[3].Partitions}
	topics[4].Config = map[string]string{uncleanKey: "true"}
	dlq := checksTopic("a.x.dlq")
	topics = append(topics, dlq,
		source.Topic{Name: "__consumer_offsets", Internal: true, ConfigUnread: true},
		checksTopic("z-changelog"))

	p := populationFor(&source.Topology{Brokers: brokers, Topics: topics})
	var ids []int32
	for _, b := range p.Brokers {
		ids = append(ids, b.ID)
		if b.Apart == nil {
			t.Errorf("broker %d: apart is null", b.ID)
		}
	}
	if !slices.Equal(ids, []int32{2, 3, 4, 1}) { // by rack then id
		t.Fatalf("brokers %v", ids)
	}
	if b := p.Brokers[0]; b.Config != "old" || b.Reason != source.ConfigUnreachable || b.ConfigAt != checksNow {
		t.Errorf("old: %+v", b)
	}
	if b := p.Brokers[1]; b.Config != "unread" || b.Reason != source.ConfigDenied || b.ConfigAt != 0 {
		t.Errorf("refused: %+v", b)
	}
	if b := p.Brokers[2]; b.Config != "read" || b.Reason != "" || !slices.Contains(b.Apart, checks.CheckBrokerConfigDiffers) {
		t.Errorf("apart: %+v", b)
	}

	by := map[string]populationTopic{}
	for _, tp := range p.Topics {
		by[tp.Name] = tp
	}
	want := map[string][2]string{"a.x.00": {"weak", ""}, "a.x.01": {"few", ""}, "a.x.02": {"moving", ""}, "a.x.03": {"unread", ""},
		"a.x.04": {"", ""}, "a.x.dlq": {"", "dead_letter"}, "__consumer_offsets": {"unread", "internal"}, "z-changelog": {"", "streams"}}
	for name, w := range want {
		if tp := by[name]; tp.Copies != w[0] || tp.LeftOut != w[1] {
			t.Errorf("%s: %+v, want %v", name, tp, w)
		}
	}
	// A refused topic says neither its minimum nor the cluster's default.
	if tp := by["a.x.03"]; tp.MinISR != 0 || tp.Family == nil || p.Families[*tp.Family].Name != "a.x" {
		t.Errorf("refused topic: %+v", tp)
	}
	if !by["a.x.04"].Unclean || by["a.x.00"].MinISR != 1 || by["a.x.00"].Replicas != 3 || by["__consumer_offsets"].Family != nil {
		t.Errorf("topics %+v", p.Topics)
	}
	if p.Copies != (copiesTally{OK: 3, Weak: 1, Few: 1, Moving: 1, Unread: 2}) || p.TopicsTotal != 8 {
		t.Errorf("copies %+v of %d", p.Copies, p.TopicsTotal)
	}
}

func checksMany(topics, brokers int) *source.Topology {
	list := make([]source.Topic, topics)
	for i := range list {
		list[i] = checksTopic(fmt.Sprintf("domain%02d.service.events.%05d", i%30, i))
	}
	return &source.Topology{Brokers: checksBrokers(brokers), Topics: list}
}

func TestChecksPopulationLargeCluster(t *testing.T) {
	topo := checksMany(3001, 3)
	topo.Topics[10].MinISR = 1
	topo.Topics[3000].Config = map[string]string{uncleanKey: "true"}
	p := populationFor(topo)
	if len(p.Topics) != 2 || p.Topics[0].Name != topo.Topics[3000].Name || !p.Topics[0].Unclean || p.Topics[1].Name != topo.Topics[10].Name || p.TopicsTotal != 3001 || p.Copies.OK != 3000 {
		t.Fatalf("%d topics of %d: %+v", len(p.Topics), p.TopicsTotal, p.Copies)
	}
	// Past the bound, the weak and the unclean are kept first.
	for i := range topo.Topics {
		topo.Topics[i].Partitions[0].Replicas = []int32{1}
	}
	topo.Topics[3000].Partitions[0].Replicas = []int32{1, 2, 3}
	p = populationFor(topo)
	if len(p.Topics) != 3000 || !slices.ContainsFunc(p.Topics, func(tp populationTopic) bool { return tp.Unclean }) ||
		!slices.IsSortedFunc(p.Topics, func(a, b populationTopic) int { return compareNames(a, b) }) {
		t.Errorf("%d topics", len(p.Topics))
	}

	b, err := json.Marshal(populationFor(checksMany(3000, 12)))
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("3000 topics, 12 brokers: %d KiB", len(b)/1024)
	if len(b) > 250*1024 {
		t.Errorf("population of %d bytes", len(b))
	}

	big := checksMany(2000, 96)
	big.At = checksNow
	c := &Cluster{}
	from := time.Now()
	rep := c.checksReport(big)
	c.checkStates(big, rep)
	c.checksPopulation(big, rep)
	t.Logf("2000 topics, 96 brokers: %s", time.Since(from))
}

func TestChecksRoutePopulation(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    sim: small\n")
	r.run(2)
	var got struct {
		Population *checksPopulation `json:"population"`
	}
	if status := r.get("/api/v1/clusters/demo/checks?population=1", &got); status != 200 {
		t.Fatalf("status %d", status)
	}
	if p := got.Population; p == nil || len(p.Brokers) == 0 || len(p.Topics) != p.TopicsTotal || p.Families == nil {
		t.Errorf("population %+v", p)
	}
}

// The families are bounded, those apart, without majority or read in part first, and each topic still points at its own.
func TestChecksPopulationBoundsTheFamilies(t *testing.T) {
	var topics []source.Topic
	for i := range 230 {
		topics = append(topics, checksFamily(fmt.Sprintf("f%03d", i), 5)...)
	}
	topics[len(topics)-1].RetentionMs = 86_400_000 // in f229
	p := populationFor(&source.Topology{Brokers: checksBrokers(3), Topics: topics})
	if len(p.Families) != 200 || asMap(t, p)["families_total"] != 230.0 {
		t.Fatalf("%d families, total %v", len(p.Families), asMap(t, p)["families_total"])
	}
	if p.Families[0].Name != "f229.x" || p.Families[0].State != checks.FamilyApart {
		t.Errorf("first %+v", p.Families[0])
	}
	left := 0
	for _, tp := range p.Topics {
		if tp.Family == nil {
			left++
		} else if got := p.Families[*tp.Family].Name; got != tp.Name[:len(got)] {
			t.Errorf("%s in %s", tp.Name, got)
		}
	}
	if left != 30*5 {
		t.Errorf("%d topics without family", left)
	}
}

package operations

import (
	"slices"
	"strconv"
	"testing"

	"koncierge/internal/diag"
	"koncierge/internal/source"
)

// A cluster of eight brokers on four machines (h1: 1,2; h2: 3,4 in rack a; h3: 5,6; h4: 7,8 in rack b), a topic of 16
// partitions with three replicas and a minimum of two, replicas turning round the brokers.
type fake struct {
	at     int64
	down   map[int32]bool
	topics []source.Topic
	config map[int32]map[string]string
	cfgAt  int64
	minISR int32
	rf     int
}

func newFake(minISR int32) *fake {
	f := &fake{at: 1000, down: map[int32]bool{}, config: map[int32]map[string]string{}, minISR: minISR, rf: 3}
	for id := int32(1); id <= 8; id++ {
		f.config[id] = map[string]string{"num.io.threads": "8", KeyAutoRebalance: "true", "broker.rack": "r" + strconv.Itoa(int(id))}
	}
	var ps []source.Partition
	for p := range 16 {
		var rep []int32
		for k := range f.rf {
			rep = append(rep, int32((p+k)%8)+1)
		}
		ps = append(ps, source.Partition{ID: int32(p), Leader: rep[0], Replicas: rep, ISR: slices.Clone(rep)})
	}
	f.topics = []source.Topic{{Name: "t", Partitions: ps, MinISR: minISR}}
	return f
}

// spread puts the three copies two brokers apart: no pair of brokers holds two of them, so a stop of one leaves two.
func (f *fake) spread() {
	for i := range f.topics[0].Partitions {
		p := &f.topics[0].Partitions[i]
		p.Replicas = []int32{int32(i%8) + 1, int32((i+2)%8) + 1, int32((i+4)%8) + 1}
		p.Leader, p.ISR = p.Replicas[0], slices.Clone(p.Replicas)
	}
}

func (f *fake) stop(ids ...int32) {
	for _, id := range ids {
		f.down[id] = true
	}
	for i := range f.topics[0].Partitions {
		p := &f.topics[0].Partitions[i]
		p.ISR = slices.DeleteFunc(p.ISR, func(b int32) bool { return f.down[b] })
		if f.down[p.Leader] {
			p.Leader = -1
			if len(p.ISR) > 0 {
				p.Leader = p.ISR[0]
			}
		}
	}
}

// start brings the brokers back; inISR says whether their replicas are in the ISR again.
func (f *fake) start(inISR bool, ids ...int32) {
	for _, id := range ids {
		delete(f.down, id)
	}
	if inISR {
		for i := range f.topics[0].Partitions {
			p := &f.topics[0].Partitions[i]
			p.ISR = nil
			for _, r := range p.Replicas {
				if !f.down[r] {
					p.ISR = append(p.ISR, r)
				}
			}
		}
	}
}

// elect gives each partition back its preferred leader when it is alive and in the ISR.
func (f *fake) elect() {
	for i := range f.topics[0].Partitions {
		p := &f.topics[0].Partitions[i]
		if slices.Contains(p.ISR, p.Replicas[0]) {
			p.Leader = p.Replicas[0]
		}
	}
}

func (f *fake) input() diag.Input {
	t := &source.Topology{At: f.at, Topics: f.topics}
	for id := int32(1); id <= 8; id++ {
		if f.down[id] {
			continue
		}
		cfg := map[string]string{}
		for k, v := range f.config[id] {
			cfg[k] = v
		}
		t.Brokers = append(t.Brokers, source.Broker{ID: id, Host: "h" + strconv.Itoa(int(id+1)/2), Port: 9092, Rack: map[bool]string{true: "a", false: "b"}[id <= 4], Config: cfg, ConfigAt: f.cfgAt})
	}
	known := map[int32]source.Broker{}
	for id := int32(1); id <= 8; id++ {
		known[id] = source.Broker{ID: id, Host: "h" + strconv.Itoa(int(id+1)/2), Port: 9092, Rack: map[bool]string{true: "a", false: "b"}[id <= 4]}
	}
	return diag.Input{Topology: t, Known: known}
}

func (f *fake) snap(agents map[int32]bool) Snapshot { return TakeSnapshot(f.input(), agents) }

func must(t *testing.T, ok bool, format string, args ...any) {
	t.Helper()
	if !ok {
		t.Fatalf(format, args...)
	}
}

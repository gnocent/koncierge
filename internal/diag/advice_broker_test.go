package diag

import (
	"encoding/json"
	"testing"

	"koncierge/internal/source"
)

// brokerCase is seven brokers on two racks: broker 3 leads two partitions of "web" and broker 7 holds nothing.
type brokerCase struct {
	in Input
	f  BrokerAdviceFacts
}

func adviceBroker(id int32) brokerCase {
	topo := &source.Topology{}
	for _, b := range []struct {
		id   int32
		rack string
	}{{1, "a"}, {2, "b"}, {3, "a"}, {4, "b"}, {5, "a"}, {7, "a"}} {
		topo.Brokers = append(topo.Brokers, source.Broker{ID: b.id, Host: "h", Port: 9092, Rack: b.rack})
		topo.LogDirs = append(topo.LogDirs, source.LogDir{Broker: b.id, Total: 1000, Usable: 800})
	}
	part := func(p, leader int32, replicas ...int32) source.Partition {
		return source.Partition{ID: p, Leader: leader, Replicas: replicas, ISR: append([]int32(nil), replicas...)}
	}
	topo.Topics = []source.Topic{{Name: "web", Partitions: []source.Partition{
		part(0, 3, 3, 2), part(1, 3, 3, 4), part(2, 5, 5, 2), part(3, 5, 5, 4), part(4, 5, 5, 2), part(5, 1, 1, 4),
	}}}
	written := map[int32]float64{1: 100, 2: 100, 3: 900, 4: 100, 5: 300, 7: 500}
	return brokerCase{Input{Topology: topo}, BrokerAdviceFacts{
		ID:      id,
		Level:   Level{State: LevelOK},
		Written: func(b int32) (float64, bool) { v, ok := written[b]; return v, ok },
		Weight:  func(_ string, p int32) (float64, bool) { return [6]float64{400, 100, 100, 100, 100, 100}[p], true },
		Size:    func(string, int32) (int64, bool) { return 50, true },
	}}
}

func (c brokerCase) partition(i int) *source.Partition { return &c.in.Topology.Topics[0].Partitions[i] }

// uneven makes broker 3 stand out by what it is written.
func (c *brokerCase) uneven() {
	c.f.Level = Level{State: LevelWarn, Cause: KindDiskImbalance}
	c.f.Uneven = []string{"bytes_in"}
}

func (c *brokerCase) lose(id int32) {
	t := c.in.Topology
	c.in.Known = map[int32]source.Broker{id: {ID: id, Host: "h", Port: 9092, Rack: "a"}}
	for i, b := range t.Brokers {
		if b.ID == id {
			t.Brokers = append(t.Brokers[:i:i], t.Brokers[i+1:]...)
			break
		}
	}
	for i := range t.Topics[0].Partitions {
		p := c.partition(i)
		var isr []int32
		for _, b := range p.ISR {
			if b != id {
				isr = append(isr, b)
			}
		}
		p.ISR = isr
		if p.Leader == id {
			p.Leader = isr[0]
		}
	}
}

func brokerSaid(s ObjectState, a []Advice) string {
	out, _ := json.Marshal(struct {
		S ObjectState `json:"s"`
		A []Advice    `json:"a"`
	}{s, a})
	return string(out)
}

func TestBrokerAdvice(t *testing.T) {
	ok := `{"s":{"level":"ok","code":"ok","calm":"idle"},"a":[]}`
	warnIssue := `{"s":{"level":"warn","code":"watch"},"a":[{"code":"issue","kind":"disk_imbalance"}]}`
	moved := `{"code":"move","from":3,"to":1,"topic":"web","partition":0`
	cpuUnknown := `{"s":{"level":"ok","code":"ok","calm":"cpu_unknown"},"a":[]}`
	for _, tc := range []struct {
		name string
		id   int32
		set  func(*brokerCase)
		want string
	}{
		{"nothing to do", 1, func(*brokerCase) {}, ok},
		{"writes like its neighbours", 1, func(c *brokerCase) { c.f.Compared = true },
			`{"s":{"level":"ok","code":"ok","calm":"alike"},"a":[]}`},
		{"a threshold crossed is never calm", 1, func(c *brokerCase) { c.f.Saturated = true }, `{"s":{"level":"ok","code":"ok"},"a":null}`},
		{"an incomplete reading is to watch", 1, func(c *brokerCase) { c.f.Incomplete = true }, `{"s":{"level":"warn","code":"watch"},"a":null}`},
		{"a past date is not judged", 1, func(c *brokerCase) { c.f.Past = true }, `{"s":{"level":"ok","code":"ok"},"a":null}`},
		{"an old reading is not judged", 3, func(c *brokerCase) { c.uneven(); c.f.Stale = true }, `{"s":{"level":"warn","code":"watch"},"a":null}`},
		{"nothing measured", 1, func(c *brokerCase) { c.f.Unmeasured = true }, `{"s":{"level":"mute","code":"unmeasured"},"a":null}`},
		{"move", 3, func(c *brokerCase) { c.uneven(); times := 9.5; c.f.Times = &times },
			`{"s":{"level":"warn","code":"watch","times":9},"a":[` + moved + `,"quiet":true}]}`},
		{"no times at a past date", 3, func(c *brokerCase) { times := 9.5; c.f.Times, c.f.Past = &times, true }, `{"s":{"level":"ok","code":"ok"},"a":null}`},
		{"no times on an old reading", 3, func(c *brokerCase) { times := 9.5; c.f.Times, c.f.Stale = &times, true }, `{"s":{"level":"ok","code":"ok"},"a":null}`},
		{"the gap is answered by the move", 3, func(c *brokerCase) { c.uneven(); c.f.Level.Cause = "uneven" },
			`{"s":{"level":"warn","code":"watch"},"a":[` + moved + `,"quiet":true}]}`},
		{"under twice is not said", 1, func(c *brokerCase) { times := 1.9; c.f.Times = &times }, ok},
		{"not quiet when saturated", 3, func(c *brokerCase) { c.uneven(); c.f.Saturated = true },
			`{"s":{"level":"warn","code":"watch"},"a":[` + moved + `}]}`},
		{"no move without a quorum", 3, func(c *brokerCase) { c.uneven(); c.f.QuorumLost = true }, warnIssue},
		{"no move of a partition that moves", 3, func(c *brokerCase) {
			c.uneven()
			c.partition(0).Adding, c.partition(1).Removing = []int32{1}, []int32{4}
		}, warnIssue},
		{"no move of a partition short of a copy", 3, func(c *brokerCase) {
			c.uneven()
			c.partition(0).ISR, c.partition(1).ISR = []int32{3}, []int32{3}
		}, warnIssue},
		{"no move to a target that is silent, unread, full or in another rack", 3, func(c *brokerCase) {
			c.uneven()
			c.in.Stale = map[int32]source.Stale{1: {Since: 1}}
			c.in.Topology.LogDirs[4].Offline = true // broker 5
			c.in.Topology.LogDirs[5].Usable = 320   // broker 7: 73 % once added
		}, warnIssue},
		{"no move of an unknown rate", 3, func(c *brokerCase) { c.uneven(); c.f.Weight = func(string, int32) (float64, bool) { return 0, false } }, warnIssue},
		{"no move that only shifts the load", 3, func(c *brokerCase) { c.uneven(); c.f.Written = func(int32) (float64, bool) { return 500, true } }, warnIssue},
		{"replicas are drained on purpose", 7, func(c *brokerCase) { c.f.DrainedAt = 1 },
			`{"s":{"level":"mute","code":"empty","calm":"drained"},"a":[]}`},
		{"empty", 7, func(*brokerCase) {},
			`{"s":{"level":"mute","code":"empty"},"a":[{"code":"give_replicas","broker":7,"from":5,"replicas":3}]}`},
		{"nothing is given to unread directories", 7, func(c *brokerCase) { c.in.Topology.LogDirs[5].Err = "x" }, `{"s":{"level":"mute","code":"empty"},"a":null}`},
		{"nothing is given without a quorum", 7, func(c *brokerCase) { c.f.QuorumLost = true }, `{"s":{"level":"mute","code":"empty"},"a":null}`},
		{"nothing is given on an incomplete reading", 7, func(c *brokerCase) { c.f.Incomplete = true }, `{"s":{"level":"warn","code":"watch"},"a":null}`},
		{"nothing is calm without the processor", 1, func(c *brokerCase) { c.f.CPUUnknown = true }, cpuUnknown},
		{"no agent is told apart", 1, func(c *brokerCase) { c.f.CPUUnknown, c.f.NoAgent = true, true },
			`{"s":{"level":"ok","code":"ok","calm":"cpu_unknown","no_agent":true},"a":[]}`},
		{"not even alike", 1, func(c *brokerCase) { c.f.Compared, c.f.CPUUnknown = true, true }, cpuUnknown},
		{"no quiet without the processor", 3, func(c *brokerCase) { c.uneven(); c.f.CPUUnknown = true },
			`{"s":{"level":"warn","code":"watch"},"a":[` + moved + `}]}`},
		{"drained says nothing of the processor", 7, func(c *brokerCase) { c.f.DrainedAt, c.f.CPUUnknown = 1, true },
			`{"s":{"level":"mute","code":"empty","calm":"drained"},"a":[]}`},
		{"nothing to give, without the processor", 7, func(c *brokerCase) { c.f.QuorumLost, c.f.CPUUnknown = true, true },
			`{"s":{"level":"mute","code":"empty"},"a":null}`},
		{"no move on an incomplete reading", 3, func(c *brokerCase) { c.uneven(); c.f.Incomplete = true }, warnIssue},
		{"no election on an incomplete reading", 3, func(c *brokerCase) { c.partition(0).Leader, c.f.Incomplete = 2, true },
			`{"s":{"level":"warn","code":"watch"},"a":null}`},
		{"lost", 3, func(c *brokerCase) {
			c.lose(3)
			c.f.Level = Level{State: LevelBad, Cause: KindBrokerLost}
		}, `{"s":{"level":"bad","code":"lost"},"a":[{"code":"restart","brokers":[3],"host":"h"}]}`},
		{"fenced", 3, func(c *brokerCase) {
			c.lose(3)
			c.in.Topology.Fenced = []source.Fenced{{ID: 3, Host: "h", Port: 9092, Rack: "a"}}
			c.f.Level = Level{State: LevelWarn, Cause: KindBrokerFenced}
		}, `{"s":{"level":"bad","code":"fenced"},"a":[{"code":"network"}]}`},
		// A broker to watch for this is never told that there is nothing to do, even when its own copies read as in sync.
		{"watched for copies out of the ISR, none read late", 1, func(c *brokerCase) {
			c.f.Level = Level{State: LevelWarn, Cause: KindOutOfISR}
		}, `{"s":{"level":"warn","code":"watch"},"a":[{"code":"issue","kind":"replicas_out_of_isr"}]}`},
		{"late copies from one source", 2, func(c *brokerCase) {
			c.partition(0).ISR = []int32{3}
			c.f.Level = Level{State: LevelWarn, Cause: KindOutOfISR}
		}, `{"s":{"level":"warn","code":"watch"},"a":[{"code":"late_copies","replicas":1,"from":3}]}`},
		{"late copies from two sources", 2, func(c *brokerCase) { c.partition(0).ISR, c.partition(2).ISR = []int32{3}, []int32{5} },
			`{"s":{"level":"warn","code":"watch"},"a":[{"code":"late_copies","replicas":2}]}`},
		{"silent", 1, func(c *brokerCase) {
			c.in.Stale = map[int32]source.Stale{1: {Since: 7}}
			c.f.Level = Level{State: LevelMute, Cause: KindBrokerMute}
		}, `{"s":{"level":"mute","code":"silent"},"a":[{"code":"check_host","since":7,"host":"h","port":9092,"broker":1}]}`},
		{"silent and late", 2, func(c *brokerCase) {
			c.in.Stale = map[int32]source.Stale{2: {Since: 7}}
			c.partition(0).ISR = []int32{3}
		}, `{"s":{"level":"mute","code":"silent"},"a":[{"code":"late_copies","replicas":1,"from":3},{"code":"check_host","out_of_isr":1,"host":"h","port":9092,"broker":2,"since":7}]}`},
		{"the leaders are away", 3, func(c *brokerCase) { c.partition(0).Leader = 2 },
			`{"s":{"level":"ok","code":"ok","calm":"idle"},"a":[{"code":"leaders_away","n":1}]}`},
		{"no election without a quorum", 3, func(c *brokerCase) { c.partition(0).Leader, c.f.QuorumLost = 2, true }, ok},
		{"a problem without a code", 1, func(c *brokerCase) {
			c.f.Level = Level{State: LevelBad, Cause: "request_threads_saturated"}
			c.f.Remedy = func(string) string { return "add_threads" }
		}, `{"s":{"level":"bad","code":"treat"},"a":[{"code":"issue","kind":"request_threads_saturated","remedy":"add_threads"}]}`},
		{"no retention is shortened without a quorum", 1, func(c *brokerCase) {
			c.f.QuorumLost = true
			c.f.Disk, c.f.DiskLevel = []Advice{{Code: "cut_retention", Topic: "web"}, {Code: "free_disk"}}, LevelWarn
		}, `{"s":{"level":"warn","code":"watch"},"a":[{"code":"free_disk"}]}`},
		{"the disk, the gravest first and in the order given", 3, func(c *brokerCase) {
			c.uneven()
			c.f.Disk, c.f.DiskLevel = []Advice{{Code: "restart_group", Group: "g"}, {Code: "cut_retention", Topic: "web"}}, LevelBad
		}, `{"s":{"level":"bad","code":"treat"},"a":[{"code":"restart_group","group":"g"},{"code":"cut_retention","topic":"web"}]}`},
	} {
		c := adviceBroker(tc.id)
		tc.set(&c)
		var want, got any
		if err := json.Unmarshal([]byte(tc.want), &want); err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		s := brokerSaid(BrokerAdvice(c.in, c.f))
		_ = json.Unmarshal([]byte(s), &got)
		if a, b := brokerSaidAny(want), brokerSaidAny(got); a != b {
			t.Errorf("%s:\n got %s\nwant %s", tc.name, b, a)
		}
	}
}

func brokerSaidAny(v any) string {
	out, _ := json.Marshal(v)
	return string(out)
}

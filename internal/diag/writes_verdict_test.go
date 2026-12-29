package diag

import (
	"slices"
	"testing"
)

func queueSlow(in *WriteInput, id int32, machine *float64) {
	in.with(id, func(b *WriteBroker) {
		b.Mean, b.Mean5, b.Steps.Queue, b.CPU, b.HandlersFree, b.Machine = ptr(45.0), ptr(45.0), ptr(41.0), ptr(0.25), ptr(0.1), machine
	})
}

// The cases of the cold review of the verdict of the writes.
func TestWriteVerdictsRevised(t *testing.T) {
	for _, tc := range []struct {
		name  string
		build func() WriteInput
		check func(t *testing.T, r WriteResult)
	}{
		{"1 few Produce requests, many lots (commits of offsets): quiet", func() WriteInput {
			in := writeCluster(3)
			in.slowCopies(1)
			in.with(1, func(b *WriteBroker) { b.Calls = ptr(0.05) })
			return in
		}, func(t *testing.T, r WriteResult) {
			if b := broker(t, r, 1); b.State != WriteQuiet || b.Advice != nil {
				t.Errorf("%+v", b)
			}
		}},
		{"1 ten Produce requests a minute and over: judged", func() WriteInput {
			in := writeCluster(3)
			in.slowCopies(1)
			in.with(1, func(b *WriteBroker) { b.Calls = ptr(0.2) })
			return in
		}, func(t *testing.T, r WriteResult) {
			if b := broker(t, r, 1); b.State != WriteSlow {
				t.Errorf("%+v", b)
			}
		}},
		{"3 no mean, the lots and the P99 read, no request read: not measured", func() WriteInput {
			in := writeCluster(3)
			in.with(1, func(b *WriteBroker) { b.Mean, b.Mean5, b.Lots = nil, nil, ptr(10000.0) })
			return in
		}, func(t *testing.T, r WriteResult) {
			if b := broker(t, r, 1); b.State != WriteUnknown {
				t.Errorf("%+v", b)
			}
		}},
		{"3 no mean, the requests read at 0: few writes", func() WriteInput {
			in := writeCluster(3)
			in.with(1, func(b *WriteBroker) { b.Mean, b.Mean5, b.Calls = nil, nil, ptr(0.0) })
			return in
		}, func(t *testing.T, r WriteResult) {
			if b := broker(t, r, 1); b.State != WriteQuiet {
				t.Errorf("%+v", b)
			}
		}},
		{"2 nearly blocked: 0.133 request a second of 30 s is not quiet", func() WriteInput {
			in := writeCluster(3)
			in.with(1, func(b *WriteBroker) {
				b.Mean, b.Mean5, b.Calls, b.Lots, b.Steps.Copies = ptr(30000.0), ptr(30000.0), ptr(0.133), ptr(0.5), ptr(29000.0)
			})
			return in
		}, func(t *testing.T, r WriteResult) {
			if b := broker(t, r, 1); b.State != WriteSlow {
				t.Errorf("%+v", b)
			}
		}},
		{"2 the same few requests, short ones: still quiet", func() WriteInput {
			in := writeCluster(3)
			in.with(1, func(b *WriteBroker) { b.Calls, b.Lots = ptr(0.133), ptr(0.5) })
			return in
		}, func(t *testing.T, r WriteResult) {
			if b := broker(t, r, 1); b.State != WriteQuiet {
				t.Errorf("%+v", b)
			}
		}},
		{"4 the name kept holds for the brokers that were named, not for a new slow one", func() WriteInput {
			in := writeCluster(4)
			in.slowCopies(1, 4)
			in.Named = map[int32]int32{1: 3, 2: 3}
			return in
		}, func(t *testing.T, r WriteResult) {
			if b := broker(t, r, 1); b.WaitsFor == nil || *b.WaitsFor != 3 {
				t.Errorf("%+v", b)
			}
			if b := broker(t, r, 4); b.WaitsFor != nil || b.Advice == nil || b.Advice.Code == "follower" {
				t.Errorf("a new broker is not named by the memory: %+v", b)
			}
			if c := r.Cause; c == nil || !slices.Equal(c.Waiting, []int32{1}) {
				t.Errorf("%+v", c)
			}
		}},
		{"4 a true designation holds for all", func() WriteInput {
			in := writeCluster(6)
			in.slowCopies(1, 2, 3, 4)
			in.slowLeader(5, 25)
			in.Named = map[int32]int32{1: 5}
			return in
		}, func(t *testing.T, r WriteResult) {
			if b := broker(t, r, 4); b.WaitsFor == nil || *b.WaitsFor != 5 {
				t.Errorf("%+v", b)
			}
		}},
		{"5 fetchers differ from a broker to another: no figure", func() WriteInput {
			in := writeCluster(4)
			in.slowCopies(1, 2, 3, 4)
			in.with(2, func(b *WriteBroker) { b.Fetchers = ptr(2) })
			return in
		}, func(t *testing.T, r WriteResult) { adviceIs(t, broker(t, r, 1), "fetchers", nil, 0) }},
		{"5 one broker at 4 fetchers, the others at 1: no figure, no network", func() WriteInput {
			in := writeCluster(4)
			in.slowCopies(1, 2, 3, 4)
			in.with(1, func(b *WriteBroker) { b.Fetchers = ptr(4) })
			return in
		}, func(t *testing.T, r WriteResult) { adviceIs(t, broker(t, r, 1), "fetchers", nil, 0) }},
		{"5 one broker at 4 fetchers, another not read: no network", func() WriteInput {
			in := writeCluster(4)
			in.slowCopies(1, 2, 3, 4)
			for id := int32(1); id <= 4; id++ {
				in.with(id, func(b *WriteBroker) { b.Fetchers = ptr(4) })
			}
			in.with(2, func(b *WriteBroker) { b.Fetchers = nil })
			return in
		}, func(t *testing.T, r WriteResult) { adviceIs(t, broker(t, r, 1), "fetchers", nil, 0) }},
		{"5 a broker with no partition does not count", func() WriteInput {
			in := writeCluster(4)
			in.slowCopies(1, 2, 3)
			in.with(4, func(b *WriteBroker) { b.Empty, b.Fetchers = true, ptr(8) })
			return in
		}, func(t *testing.T, r WriteResult) { adviceIs(t, broker(t, r, 1), "fetchers", nil, 2) }},
		{"2 a follower that is quiet is not named for its time as a leader", func() WriteInput {
			in := writeCluster(6)
			in.slowCopies(1, 2)
			in.slowLeader(5, 25)
			in.with(5, func(b *WriteBroker) { b.Calls = ptr(0.01) })
			return in
		}, func(t *testing.T, r WriteResult) {
			if b := broker(t, r, 1); b.WaitsFor != nil {
				t.Errorf("%+v", b)
			}
		}},
		{"2 the brokers that are quiet do not make the median of the leaders", func() WriteInput {
			in := writeCluster(6)
			in.slowCopies(1, 2)
			in.slowLeader(5, 25)
			for _, id := range []int32{3, 4, 6} {
				in.with(id, func(b *WriteBroker) { b.Steps.Leader, b.Calls = ptr(20.0), ptr(0.01) })
			}
			return in
		}, func(t *testing.T, r WriteResult) {
			if c := r.Cause; c == nil || c.Broker == nil || *c.Broker != 5 {
				t.Errorf("%+v", c)
			}
		}},
		{"3 the brokers that are always long do not drown the slow ones", func() WriteInput {
			in := writeCluster(10)
			in.slowCopies(1, 2)
			for _, id := range []int32{3, 4, 5, 6, 7, 10} {
				in.with(id, func(b *WriteBroker) {
					b.Mean, b.Mean5, b.Usual, b.Steps.Copies = ptr(36.0), ptr(36.0), ptr(36.0), ptr(34.0)
				})
			}
			in.slowLeader(9, 25)
			in.Links = slices.DeleteFunc(in.Links, func(l WriteLink) bool { return l.Follower == 9 && slices.Contains([]int32{3, 4, 5, 6, 7}, l.Leader) })
			return in
		}, func(t *testing.T, r WriteResult) {
			c := r.Cause
			if c == nil || c.Broker == nil || *c.Broker != 9 || !slices.Equal(c.Waiting, []int32{1, 2}) {
				t.Fatalf("%+v", c)
			}
			if b := broker(t, r, 10); b.State != WriteHigh || b.WaitsFor == nil || *b.WaitsFor != 9 {
				t.Errorf("a high broker that shares a partition keeps its waits_for: %+v", b)
			}
			if b := broker(t, r, 3); b.WaitsFor != nil {
				t.Errorf("%+v", b)
			}
		}},
		{"4 the name is kept when the others come back under the limit", func() WriteInput {
			in := writeCluster(3)
			in.slowCopies(1)
			in.Named = map[int32]int32{1: 3, 2: 3}
			return in
		}, func(t *testing.T, r WriteResult) {
			if b := broker(t, r, 1); b.WaitsFor == nil || *b.WaitsFor != 3 {
				t.Errorf("%+v", b)
			}
		}},
		{"4 without the memory, one broker that waits has no name", func() WriteInput {
			in := writeCluster(3)
			in.slowCopies(1)
			return in
		}, func(t *testing.T, r WriteResult) {
			if b := broker(t, r, 1); b.WaitsFor != nil {
				t.Errorf("%+v", b)
			}
		}},
		{"4 two followers were named: none is kept", func() WriteInput {
			in := writeCluster(3)
			in.slowCopies(1, 2)
			in.slowLeader(3, 0.1) // nobody stands out, nobody is eliminated alone
			in.Named = map[int32]int32{1: 3, 2: 2}
			return in
		}, func(t *testing.T, r WriteResult) {
			if b := broker(t, r, 1); b.WaitsFor != nil && *b.WaitsFor == 2 {
				t.Errorf("%+v", b)
			}
		}},
		{"4 a follower with a copy out of the ISR is not kept", func() WriteInput {
			in := writeCluster(3)
			in.slowCopies(1)
			in.with(3, func(b *WriteBroker) { b.Unsynced = true })
			in.Named = map[int32]int32{1: 3}
			return in
		}, func(t *testing.T, r WriteResult) {
			if b := broker(t, r, 1); b.WaitsFor != nil {
				t.Errorf("%+v", b)
			}
		}},
		{"4 a follower that left the ISR of the broker is not kept", func() WriteInput {
			in := writeCluster(3)
			in.slowCopies(1)
			in.Links = slices.DeleteFunc(in.Links, func(l WriteLink) bool { return l.Leader == 1 && l.Follower == 3 })
			in.Named = map[int32]int32{1: 3}
			return in
		}, func(t *testing.T, r WriteResult) {
			if b := broker(t, r, 1); b.WaitsFor != nil {
				t.Errorf("%+v", b)
			}
		}},
		{"6 no fetchers known, no name: no figure", func() WriteInput {
			in := writeCluster(4)
			in.slowCopies(1, 2, 3, 4)
			for i := range in.Brokers {
				in.Brokers[i].Fetchers = nil
			}
			return in
		}, func(t *testing.T, r WriteResult) {
			a := broker(t, r, 1).Advice
			if a == nil || a.Code != "fetchers" || a.Value != nil {
				t.Errorf("%+v", a)
			}
		}},
		{"7 four brokers on a full machine, each at a quarter: the machine is lightened", func() WriteInput {
			in := writeCluster(4)
			queueSlow(&in, 1, ptr(0.95))
			return in
		}, func(t *testing.T, r WriteResult) {
			b := broker(t, r, 1)
			if a := b.Advice; a == nil || a.Code != "relieve" || !a.Machine || a.Broker == nil || *a.Broker != 1 || a.Key != "" || a.Value != nil {
				t.Errorf("%+v", a)
			}
			if b.MachineCPU == nil || *b.MachineCPU != 0.95 {
				t.Errorf("machine_cpu %v", b.MachineCPU)
			}
		}},
		{"7 a machine that is not full: the threads are doubled", func() WriteInput {
			in := writeCluster(4)
			queueSlow(&in, 1, ptr(0.4))
			return in
		}, func(t *testing.T, r WriteResult) { adviceIs(t, broker(t, r, 1), "handlers", ptr(int32(1)), 16) }},
		{"7 the leader step on a full machine: the machine first, not its disk", func() WriteInput {
			in := writeCluster(4)
			in.slowLeader(1, 40)
			in.with(1, func(b *WriteBroker) { b.Machine = ptr(0.95) })
			return in
		}, func(t *testing.T, r WriteResult) {
			if a := broker(t, r, 1).Advice; a == nil || a.Code != "relieve" || !a.Machine {
				t.Errorf("%+v", a)
			}
		}},
		{"7 the leader step on a machine that is not full: its disk", func() WriteInput {
			in := writeCluster(4)
			in.slowLeader(1, 40)
			in.with(1, func(b *WriteBroker) { b.Machine = ptr(0.4) })
			return in
		}, func(t *testing.T, r WriteResult) { adviceIs(t, broker(t, r, 1), "leader_disk", ptr(int32(1)), 0) }},
		{"7 the follower named on a full machine: the machine, before the follower", func() WriteInput {
			in := writeCluster(6)
			in.slowCopies(1, 2, 3, 4)
			in.slowLeader(5, 25)
			in.with(5, func(b *WriteBroker) { b.Machine = ptr(0.95) })
			return in
		}, func(t *testing.T, r WriteResult) {
			for _, id := range []int32{1, 5} {
				if a := broker(t, r, id).Advice; a == nil || a.Code != "relieve" || !a.Machine || a.Broker == nil || *a.Broker != 5 {
					t.Errorf("broker %d: %+v", id, a)
				}
			}
		}},
		{"7 a processor that is the machine's, for want of a measure of the process: said so", func() WriteInput {
			in := writeCluster(4)
			queueSlow(&in, 1, nil)
			in.with(1, func(b *WriteBroker) { b.CPU, b.CPUOfMachine = ptr(0.9), true })
			return in
		}, func(t *testing.T, r WriteResult) {
			if a := broker(t, r, 1).Advice; a == nil || a.Code != "relieve" || !a.Machine {
				t.Errorf("%+v", a)
			}
		}},
		{"7 the processor of the process itself: not the machine", func() WriteInput {
			in := writeCluster(4)
			queueSlow(&in, 1, nil)
			in.with(1, func(b *WriteBroker) { b.CPU = ptr(0.9) })
			return in
		}, func(t *testing.T, r WriteResult) {
			if a := broker(t, r, 1).Advice; a == nil || a.Code != "relieve" || a.Machine {
				t.Errorf("%+v", a)
			}
		}},
		{"6 handlers: a machine shared and not read, the processor of the machine is looked at first, then the threads", func() WriteInput {
			in := writeCluster(4)
			queueSlow(&in, 1, nil)
			in.with(1, func(b *WriteBroker) { b.SharesMachine = true })
			return in
		}, func(t *testing.T, r WriteResult) {
			adviceIs(t, broker(t, r, 1), "check_cpu", ptr(int32(1)), 0)
			if a := broker(t, r, 1).Advice; !a.Machine || a.Key != "num.io.threads" {
				t.Errorf("%+v", a)
			}
		}},
		{"6 handlers: alone on its machine, they are doubled", func() WriteInput {
			in := writeCluster(4)
			queueSlow(&in, 1, nil)
			return in
		}, func(t *testing.T, r WriteResult) { adviceIs(t, broker(t, r, 1), "handlers", ptr(int32(1)), 16) }},
		{"6 handlers: a machine shared but read and not full, they are doubled", func() WriteInput {
			in := writeCluster(4)
			queueSlow(&in, 1, ptr(0.4))
			in.with(1, func(b *WriteBroker) { b.SharesMachine = true })
			return in
		}, func(t *testing.T, r WriteResult) { adviceIs(t, broker(t, r, 1), "handlers", ptr(int32(1)), 16) }},
		{"6 networks: a machine shared and not read, the processor of the machine is looked at first, then the threads", func() WriteInput {
			in := writeCluster(4)
			in.with(1, func(b *WriteBroker) {
				b.Mean, b.Mean5, b.Steps.ResponseQueue, b.NetworksFree, b.SharesMachine = ptr(45.0), ptr(45.0), ptr(41.0), ptr(0.1), true
			})
			return in
		}, func(t *testing.T, r WriteResult) {
			adviceIs(t, broker(t, r, 1), "check_cpu", ptr(int32(1)), 0)
			if a := broker(t, r, 1).Advice; !a.Machine || a.Key != "num.network.threads" {
				t.Errorf("%+v", a)
			}
		}},
		{"6 networks: alone on its machine, they are doubled", func() WriteInput {
			in := writeCluster(4)
			in.with(1, func(b *WriteBroker) {
				b.Mean, b.Mean5, b.Steps.ResponseQueue, b.NetworksFree = ptr(45.0), ptr(45.0), ptr(41.0), ptr(0.1)
			})
			return in
		}, func(t *testing.T, r WriteResult) { adviceIs(t, broker(t, r, 1), "networks", ptr(int32(1)), 6) }},
	} {
		t.Run(tc.name, func(t *testing.T) { tc.check(t, Writes(tc.build())) })
	}
}

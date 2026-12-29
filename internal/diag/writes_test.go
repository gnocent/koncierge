package diag

import (
	"encoding/json"
	"fmt"
	"math"
	"math/rand"
	"slices"
	"testing"
)

// writeCluster is n quiet brokers, every one the follower of every other, at 1.3 ms as usual.
func writeCluster(n int) WriteInput {
	in := WriteInput{LimitMs: 20}
	for i := int32(1); i <= int32(n); i++ {
		in.Brokers = append(in.Brokers, WriteBroker{ID: i, Rack: "r", Mean: ptr(1.3), Mean5: ptr(1.3), Usual: ptr(1.3), P99: ptr(4.0),
			Steps: WriteSteps{Queue: ptr(0.1), Leader: ptr(0.2), Copies: ptr(0.9), ResponseQueue: ptr(0.05), ResponseSend: ptr(0.05)},
			Lots:  ptr(100.0), Messages: ptr(2000.0), Bytes: ptr(2e6), PartitionsRead: ptr(300.0),
			HandlersFree: ptr(0.8), NetworksFree: ptr(0.9), Handlers: ptr(8), Networks: ptr(3), CPU: ptr(0.2), Fetchers: ptr(1), Led: 10})
		for j := int32(1); j <= int32(n); j++ {
			if i != j {
				in.Links = append(in.Links, WriteLink{Leader: i, Follower: j, Partitions: 10})
			}
		}
	}
	return in
}

// with changes the broker id of the input.
func (in *WriteInput) with(id int32, f func(b *WriteBroker)) {
	for i := range in.Brokers {
		if in.Brokers[i].ID == id {
			f(&in.Brokers[i])
		}
	}
}

// slowCopies makes the brokers wait for their copies: 36 ms against 1.3 usual.
func (in *WriteInput) slowCopies(ids ...int32) {
	for _, id := range ids {
		in.with(id, func(b *WriteBroker) { b.Mean, b.Mean5, b.Steps.Copies = ptr(36.0), ptr(36.0), ptr(34.0) })
	}
}

func (in *WriteInput) slowLeader(id int32, ms float64) {
	in.with(id, func(b *WriteBroker) { b.Mean, b.Mean5, b.Steps.Leader = ptr(ms+2), ptr(ms+2), ptr(ms) })
}

func broker(t *testing.T, r WriteResult, id int32) WriteBrokerOut {
	t.Helper()
	for _, b := range r.Brokers {
		if b.ID == id {
			return b
		}
	}
	t.Fatalf("no broker %d", id)
	return WriteBrokerOut{}
}

func adviceIs(t *testing.T, b WriteBrokerOut, code string, who *int32, value int) {
	t.Helper()
	a := b.Advice
	if a == nil || a.Code != code {
		t.Fatalf("broker %d: advice %+v, want %s", b.ID, a, code)
	}
	if (who == nil) != (a.Broker == nil) || who != nil && *who != *a.Broker {
		t.Errorf("broker %d: advice broker %v, want %v", b.ID, a.Broker, who)
	}
	if value == 0 && a.Value != nil || value != 0 && (a.Value == nil || *a.Value != value) {
		t.Errorf("broker %d: advice value %v, want %d", b.ID, a.Value, value)
	}
}

func TestWriteVerdicts(t *testing.T) {
	id := func(n int32) *int32 { return &n }
	for _, tc := range []struct {
		name  string
		build func() WriteInput
		check func(t *testing.T, r WriteResult)
	}{
		{"all is well", func() WriteInput { return writeCluster(4) }, func(t *testing.T, r WriteResult) {
			b := broker(t, r, 1)
			if r.State != WriteOK || b.State != WriteOK || b.Advice != nil || r.Cause != nil || b.Step != StepCopies {
				t.Errorf("%+v", r)
			}
			if b.AcksAll == nil || !*b.AcksAll || *b.MessagesPerLot != 20 || *b.BytesPerLot != 2e4 {
				t.Errorf("acks_all or lots: %+v", b)
			}
		}},
		{"a follower slow by its leader time", func() WriteInput {
			in := writeCluster(6)
			in.slowCopies(1, 2, 3, 4)
			in.slowLeader(5, 25)
			return in
		}, func(t *testing.T, r WriteResult) {
			b := broker(t, r, 1)
			adviceIs(t, b, "follower", id(5), 0)
			if b.WaitsFor == nil || *b.WaitsFor != 5 || r.State != WriteSlow {
				t.Errorf("%+v", b)
			}
			if a := b.Advice; a.LeaderMs == nil || *a.LeaderMs != 25 || a.OthersMs == nil || *a.OthersMs <= 0 || *a.OthersMs >= 5 {
				t.Errorf("why it is named: %+v", a)
			}
			c := r.Cause
			if c == nil || c.Broker == nil || *c.Broker != 5 || c.Step != StepCopies || !slices.Equal(c.Waiting, []int32{1, 2, 3, 4}) {
				t.Errorf("cause %+v", c)
			}
			adviceIs(t, broker(t, r, 5), "leader_disk", id(5), 0)
		}},
		{"three brokers, the 3 late by its network: named by elimination", func() WriteInput {
			in := writeCluster(3)
			in.slowCopies(1, 2)
			return in
		}, func(t *testing.T, r WriteResult) {
			adviceIs(t, broker(t, r, 1), "follower", id(3), 0)
			if a := broker(t, r, 1).Advice; a.LeaderMs != nil || a.OthersMs != nil {
				t.Errorf("named by elimination, its time as a leader is not why: %+v", a)
			}
			if w := broker(t, r, 2).WaitsFor; w == nil || *w != 3 {
				t.Errorf("waits_for %v", w)
			}
			adviceIs(t, broker(t, r, 2), "follower", id(3), 0)
			if a := broker(t, r, 3).Advice; a != nil {
				t.Errorf("the 3 is ok and has no advice: %+v", a)
			}
			if c := r.Cause; c == nil || c.Broker == nil || *c.Broker != 3 || c.Step != StepCopies || !slices.Equal(c.Waiting, []int32{1, 2}) {
				t.Errorf("cause %+v", c)
			}
		}},
		{"the same with a fourth fast broker that the 3 follows: no name", func() WriteInput {
			in := writeCluster(4)
			in.Links = []WriteLink{{1, 2, 10}, {1, 3, 10}, {2, 1, 10}, {2, 3, 10}, {4, 3, 10}}
			in.slowCopies(1, 2)
			return in
		}, func(t *testing.T, r WriteResult) {
			adviceIs(t, broker(t, r, 1), "fetchers", nil, 2)
			if r.Cause == nil || r.Cause.Broker != nil {
				t.Errorf("cause %+v", r.Cause)
			}
		}},
		{"the 3 holds no partition: no name", func() WriteInput {
			in := writeCluster(3)
			in.slowCopies(1, 2)
			in.with(3, func(b *WriteBroker) { b.Empty = true })
			return in
		}, func(t *testing.T, r WriteResult) {
			adviceIs(t, broker(t, r, 1), "fetchers", nil, 2)
			if r.Cause == nil || r.Cause.Broker != nil {
				t.Errorf("cause %+v", r.Cause)
			}
		}},
		{"twelve brokers, three racks, copies spread evenly: no name", func() WriteInput {
			in := writeCluster(12)
			in.Links = nil
			for i := range in.Brokers {
				in.Brokers[i].Rack = []string{"r1", "r2", "r3"}[i%3]
				in.Brokers[i].Led = 20
			}
			for _, l := range in.Brokers {
				for _, f := range in.Brokers {
					if l.Rack != f.Rack {
						in.Links = append(in.Links, WriteLink{Leader: l.ID, Follower: f.ID, Partitions: 5})
					}
				}
			}
			in.slowCopies(1, 2, 3)
			return in
		}, func(t *testing.T, r WriteResult) {
			adviceIs(t, broker(t, r, 1), "fetchers", nil, 2)
			if r.Cause == nil || r.Cause.Broker != nil {
				t.Errorf("cause %+v", r.Cause)
			}
		}},
		{"twelve brokers at random, the 5 slow: named", func() WriteInput {
			in := writeCluster(12)
			in.Links = nil
			rnd := rand.New(rand.NewSource(9))
			for _, l := range in.Brokers {
				per := map[int32]int{}
				with5 := rnd.Intn(2) == 0 // the 5 is in the ISR of the partitions of half of the leaders only
				for p := 0; p < 20; p++ {
					for _, f := range rnd.Perm(12)[:3] {
						if f+1 != int(l.ID) && (f != 4 || with5) {
							per[int32(f+1)]++
						}
					}
				}
				for f, n := range per {
					in.Links = append(in.Links, WriteLink{Leader: l.ID, Follower: f, Partitions: n})
				}
				if per[5] >= 2 && l.ID != 5 {
					in.slowCopies(l.ID)
				}
			}
			return in
		}, func(t *testing.T, r WriteResult) {
			if c := r.Cause; c == nil || c.Broker == nil || *c.Broker != 5 || len(c.Waiting) < 3 {
				t.Errorf("cause %+v", c)
			}
		}},
		{"all wait: no name", func() WriteInput {
			in := writeCluster(4)
			in.slowCopies(1, 2, 3, 4)
			return in
		}, func(t *testing.T, r WriteResult) {
			if r.Cause == nil || r.Cause.Broker != nil || len(r.Cause.Waiting) != 4 {
				t.Errorf("cause %+v", r.Cause)
			}
		}},
		{"a fast broker in acks=1 clears no one", func() WriteInput {
			in := writeCluster(5)
			in.Links = []WriteLink{{1, 3, 10}, {1, 4, 10}, {1, 5, 10}, {2, 3, 10}, {2, 4, 10}, {2, 5, 10}, {5, 4, 10}, {3, 5, 10}}
			in.slowCopies(1, 2)
			in.with(5, func(b *WriteBroker) { b.Steps.Copies = ptr(0.0) })
			return in
		}, func(t *testing.T, r WriteResult) {
			// the 3 and the 4 follow both that wait; the 4 also follows the 5, which proves nothing
			adviceIs(t, broker(t, r, 1), "fetchers", nil, 2)
			if r.Cause == nil || r.Cause.Broker != nil {
				t.Errorf("cause %+v", r.Cause)
			}
		}},
		{"the same, the 5 copies for real: the 4 is cleared, the 3 named", func() WriteInput {
			in := writeCluster(5)
			in.Links = []WriteLink{{1, 3, 10}, {1, 4, 10}, {1, 5, 10}, {2, 3, 10}, {2, 4, 10}, {2, 5, 10}, {5, 4, 10}, {3, 5, 10}}
			in.slowCopies(1, 2)
			return in
		}, func(t *testing.T, r WriteResult) { adviceIs(t, broker(t, r, 1), "follower", id(3), 0) }},
		{"only one waits: no name", func() WriteInput {
			in := writeCluster(4)
			in.slowCopies(1)
			return in
		}, func(t *testing.T, r WriteResult) {
			adviceIs(t, broker(t, r, 1), "fetchers", nil, 2)
			if broker(t, r, 1).WaitsFor != nil {
				t.Error("waits_for")
			}
		}},
		{"the suspect has a copy out of the ISR: no name", func() WriteInput {
			in := writeCluster(3)
			in.slowCopies(1, 2)
			in.with(3, func(b *WriteBroker) { b.Unsynced = true })
			return in
		}, func(t *testing.T, r WriteResult) { adviceIs(t, broker(t, r, 1), "fetchers", nil, 2) }},
		{"the follower named has a full processor: relieve for the three, one cause", func() WriteInput {
			in := writeCluster(3)
			in.slowCopies(1, 2)
			in.with(3, func(b *WriteBroker) {
				b.Mean, b.Mean5, b.Steps.Queue, b.CPU, b.Lots = ptr(45.0), ptr(45.0), ptr(41.0), ptr(1.0), ptr(300.0)
			})
			return in
		}, func(t *testing.T, r WriteResult) {
			for _, n := range []int32{1, 2, 3} {
				adviceIs(t, broker(t, r, n), "relieve", id(3), 0)
			}
			if a := broker(t, r, 1).Advice; a.Times == nil || *a.Times != 3 {
				t.Errorf("times %v", a.Times)
			}
			if c := r.Cause; c == nil || c.Broker == nil || *c.Broker != 3 || !slices.Equal(c.Waiting, []int32{1, 2}) {
				t.Errorf("one cause only: %+v", c)
			}
		}},
		{"the follower named is slow by its leader time, processor free: leader_disk for it, follower for the others", func() WriteInput {
			in := writeCluster(6)
			in.slowCopies(1, 2, 3, 4)
			in.slowLeader(5, 25)
			in.with(5, func(b *WriteBroker) { b.Steps.Queue = ptr(30.0); b.Mean, b.Mean5 = ptr(60.0), ptr(60.0) })
			return in
		}, func(t *testing.T, r WriteResult) {
			adviceIs(t, broker(t, r, 1), "follower", id(5), 0)
			adviceIs(t, broker(t, r, 5), "leader_disk", id(5), 0)
			if r.Cause == nil || *r.Cause.Broker != 5 || len(r.Cause.Waiting) != 4 {
				t.Errorf("cause %+v", r.Cause)
			}
		}},
		{"two suspects, no name", func() WriteInput {
			in := writeCluster(6)
			in.slowCopies(1, 2, 3, 4)
			in.with(5, func(b *WriteBroker) { b.Steps.Leader = ptr(25.0) })
			in.with(6, func(b *WriteBroker) { b.Steps.Leader = ptr(25.0) })
			return in
		}, func(t *testing.T, r WriteResult) {
			adviceIs(t, broker(t, r, 1), "fetchers", nil, 2)
			if r.Cause == nil || r.Cause.Broker != nil || r.Cause.Step != StepCopies {
				t.Errorf("cause %+v", r.Cause)
			}
		}},
		{"a follower in reassignment is not accused", func() WriteInput {
			in := writeCluster(6)
			in.slowCopies(1, 2, 3, 4)
			in.with(5, func(b *WriteBroker) { b.Steps.Leader = ptr(25.0); b.Unsynced = true })
			return in
		}, func(t *testing.T, r WriteResult) {
			adviceIs(t, broker(t, r, 1), "fetchers", nil, 2)
			if broker(t, r, 1).WaitsFor != nil {
				t.Error("waits_for")
			}
		}},
		{"a follower that few leaders hold is not accused", func() WriteInput {
			in := writeCluster(6)
			in.slowCopies(1, 2, 3, 4)
			in.with(5, func(b *WriteBroker) { b.Steps.Leader = ptr(25.0) })
			in.Links = slices.DeleteFunc(in.Links, func(l WriteLink) bool { return l.Follower == 5 && l.Leader != 1 })
			return in
		}, func(t *testing.T, r WriteResult) { adviceIs(t, broker(t, r, 1), "fetchers", nil, 2) }},
		{"no name, fetchers unknown", func() WriteInput {
			in := writeCluster(4)
			in.slowCopies(1, 2, 3, 4)
			in.with(1, func(b *WriteBroker) { b.Fetchers = nil })
			return in
		}, func(t *testing.T, r WriteResult) { adviceIs(t, broker(t, r, 1), "fetchers", nil, 0) }}, // unknown: no figure (it could lower a setting)
		{"no name, every broker at 1 fetcher: 2", func() WriteInput {
			in := writeCluster(4)
			in.slowCopies(1, 2, 3, 4)
			return in
		}, func(t *testing.T, r WriteResult) { adviceIs(t, broker(t, r, 1), "fetchers", nil, 2) }},
		{"no name, every broker at 2 fetchers: 4", func() WriteInput {
			in := writeCluster(4)
			in.slowCopies(1, 2, 3, 4)
			for id := int32(1); id <= 4; id++ {
				in.with(id, func(b *WriteBroker) { b.Fetchers = ptr(2) })
			}
			return in
		}, func(t *testing.T, r WriteResult) {
			if a := broker(t, r, 1).Advice; a.Code != "fetchers" || *a.Value != 4 || a.Key != "num.replica.fetchers" {
				t.Errorf("%+v", a)
			}
		}},
		{"no name, every broker at 4 fetchers: the network between the racks", func() WriteInput {
			in := writeCluster(4)
			in.slowCopies(1, 2, 3, 4)
			for id := int32(1); id <= 4; id++ {
				in.with(id, func(b *WriteBroker) { b.Fetchers = ptr(4) })
			}
			return in
		}, func(t *testing.T, r WriteResult) { adviceIs(t, broker(t, r, 1), "network_racks", nil, 0) }},
		{"three datacenters: 30 ms of copies, 30 ms as usual", func() WriteInput {
			in := writeCluster(4)
			for i := range in.Brokers {
				b := &in.Brokers[i]
				b.Mean, b.Mean5, b.Usual, b.Steps.Copies = ptr(31.0), ptr(31.0), ptr(30.0), ptr(30.0)
			}
			return in
		}, func(t *testing.T, r WriteResult) {
			b := broker(t, r, 1)
			if r.State != WriteHigh || b.State != WriteHigh || b.Step != StepCopies || r.Cause != nil {
				t.Errorf("%+v", r)
			}
			adviceIs(t, b, "fetchers", nil, 2)
		}},
		{"queue, processor free, threads busy", func() WriteInput {
			in := writeCluster(4)
			in.with(1, func(b *WriteBroker) {
				b.Mean, b.Mean5, b.Steps.Queue, b.CPU, b.HandlersFree = ptr(45.0), ptr(45.0), ptr(41.0), ptr(0.38), ptr(0.1)
			})
			return in
		}, func(t *testing.T, r WriteResult) {
			b := broker(t, r, 1)
			adviceIs(t, b, "handlers", id(1), 16)
			if b.Advice.Key != "num.io.threads" || r.Cause == nil || *r.Cause.Broker != 1 || r.Cause.Step != StepQueue {
				t.Errorf("%+v %+v", b.Advice, r.Cause)
			}
		}},
		{"queue, processor free, threads free, machine not read: look at the machine", func() WriteInput {
			in := writeCluster(4)
			in.with(1, func(b *WriteBroker) {
				b.Mean, b.Mean5, b.Steps.Queue, b.CPU = ptr(45.0), ptr(45.0), ptr(41.0), ptr(0.38)
			})
			return in
		}, func(t *testing.T, r WriteResult) {
			adviceIs(t, broker(t, r, 1), "check_cpu", id(1), 0)
			if a := broker(t, r, 1).Advice; !a.Machine || a.Key != "" {
				t.Errorf("%+v", a)
			}
		}},
		{"queue, processor free, threads free, machine read: the pauses", func() WriteInput {
			in := writeCluster(4)
			in.with(1, func(b *WriteBroker) {
				b.Mean, b.Mean5, b.Steps.Queue, b.CPU, b.Machine = ptr(45.0), ptr(45.0), ptr(41.0), ptr(0.38), ptr(0.4)
			})
			return in
		}, func(t *testing.T, r WriteResult) {
			adviceIs(t, broker(t, r, 1), "check_gc", id(1), 0)
			if a := broker(t, r, 1).Advice; a.Machine || a.Key != "" {
				t.Errorf("%+v", a)
			}
		}},
		{"response, processor at 0.2, threads free, machine not read: look at the machine", func() WriteInput {
			in := writeCluster(4)
			in.with(1, func(b *WriteBroker) {
				b.Mean, b.Mean5, b.Steps.ResponseQueue, b.CPU, b.NetworksFree = ptr(45.0), ptr(45.0), ptr(41.0), ptr(0.2), ptr(0.9)
			})
			return in
		}, func(t *testing.T, r WriteResult) {
			adviceIs(t, broker(t, r, 1), "check_cpu", id(1), 0)
			if a := broker(t, r, 1).Advice; !a.Machine || a.Key != "" {
				t.Errorf("%+v", a)
			}
		}},
		{"response, processor at 0.2, threads free, machine read: the pauses", func() WriteInput {
			in := writeCluster(4)
			in.with(1, func(b *WriteBroker) {
				b.Mean, b.Mean5, b.Steps.ResponseQueue, b.CPU, b.NetworksFree, b.Machine = ptr(45.0), ptr(45.0), ptr(41.0), ptr(0.2), ptr(0.9), ptr(0.4)
			})
			return in
		}, func(t *testing.T, r WriteResult) { adviceIs(t, broker(t, r, 1), "check_gc", id(1), 0) }},
		{"response, processor at 0.2, threads not read, machine read: the pauses", func() WriteInput {
			in := writeCluster(4)
			in.with(1, func(b *WriteBroker) {
				b.Mean, b.Mean5, b.Steps.ResponseQueue, b.CPU, b.NetworksFree, b.Machine = ptr(45.0), ptr(45.0), ptr(41.0), ptr(0.2), nil, ptr(0.4)
			})
			return in
		}, func(t *testing.T, r WriteResult) { adviceIs(t, broker(t, r, 1), "check_gc", id(1), 0) }},
		{"long response, processor full: relieve; unknown: check_cpu", func() WriteInput {
			in := writeCluster(4)
			in.with(1, func(b *WriteBroker) {
				b.Mean, b.Mean5, b.Steps.ResponseQueue, b.CPU, b.NetworksFree = ptr(31.0), ptr(31.0), ptr(25.0), ptr(0.97), ptr(0.04)
			})
			in.with(2, func(b *WriteBroker) {
				b.Mean, b.Mean5, b.Steps.ResponseQueue, b.CPU, b.NetworksFree = ptr(31.0), ptr(31.0), ptr(25.0), nil, ptr(0.04)
			})
			return in
		}, func(t *testing.T, r WriteResult) {
			adviceIs(t, broker(t, r, 1), "relieve", id(1), 0)
			adviceIs(t, broker(t, r, 2), "check_cpu", id(2), 0)
		}},
		{"queue, processor full", func() WriteInput {
			in := writeCluster(4)
			in.with(1, func(b *WriteBroker) {
				b.Mean, b.Mean5, b.Steps.Queue, b.CPU = ptr(45.0), ptr(45.0), ptr(41.0), ptr(0.97)
			})
			return in
		}, func(t *testing.T, r WriteResult) { adviceIs(t, broker(t, r, 1), "relieve", id(1), 0) }},
		{"times: the follower carries twice the replicas, the relieved broker twice the lots", func() WriteInput {
			in := writeCluster(6)
			in.slowCopies(1, 2, 3, 4)
			in.slowLeader(5, 25)
			for i := range in.Brokers {
				in.Brokers[i].Replicas = 30
			}
			in.with(5, func(b *WriteBroker) { b.Replicas = 60 })
			in.with(6, func(b *WriteBroker) {
				b.Mean, b.Mean5, b.Steps.Queue, b.CPU, b.Lots = ptr(45.0), ptr(45.0), ptr(41.0), ptr(0.97), ptr(250.0)
			})
			return in
		}, func(t *testing.T, r WriteResult) {
			if a := broker(t, r, 1).Advice; a == nil || a.Times == nil || *a.Times != 2 {
				t.Errorf("follower: %+v", a)
			}
			// 250 against the mean of the others, 100 each
			if a := broker(t, r, 6).Advice; a == nil || a.Code != "relieve" || a.Times == nil || *a.Times != 2.5 {
				t.Errorf("relieve: %+v", a)
			}
		}},
		{"times: absent under 1.5", func() WriteInput {
			in := writeCluster(6)
			in.slowCopies(1, 2, 3, 4)
			in.slowLeader(5, 25)
			for i := range in.Brokers {
				in.Brokers[i].Replicas = 30
			}
			in.with(5, func(b *WriteBroker) { b.Replicas = 44 })
			return in
		}, func(t *testing.T, r WriteResult) {
			if a := broker(t, r, 1).Advice; a == nil || a.Code != "follower" || a.Times != nil {
				t.Errorf("follower: %+v", a)
			}
		}},
		{"queue, processor unknown", func() WriteInput {
			in := writeCluster(4)
			in.with(1, func(b *WriteBroker) { b.Mean, b.Mean5, b.Steps.Queue, b.CPU = ptr(45.0), ptr(45.0), ptr(41.0), nil })
			return in
		}, func(t *testing.T, r WriteResult) {
			adviceIs(t, broker(t, r, 1), "check_cpu", id(1), 0)
			if broker(t, r, 1).CPU != nil {
				t.Error("cpu must be absent")
			}
		}},
		{"leader disk, acks=1", func() WriteInput {
			in := writeCluster(4)
			in.slowLeader(1, 33)
			in.with(1, func(b *WriteBroker) { b.Steps.Copies = ptr(0.0) })
			return in
		}, func(t *testing.T, r WriteResult) {
			b := broker(t, r, 1)
			adviceIs(t, b, "leader_disk", id(1), 0)
			if b.AcksAll == nil || *b.AcksAll {
				t.Errorf("acks_all %v", b.AcksAll)
			}
		}},
		{"response", func() WriteInput {
			in := writeCluster(4)
			in.with(1, func(b *WriteBroker) {
				b.Mean, b.Mean5, b.Steps.ResponseQueue, b.Steps.ResponseSend, b.NetworksFree = ptr(31.0), ptr(31.0), ptr(25.0), ptr(4.0), ptr(0.04)
			})
			return in
		}, func(t *testing.T, r WriteResult) {
			b := broker(t, r, 1)
			adviceIs(t, b, "networks", id(1), 6)
			if *b.Steps.Response != 29 || r.Busiest == nil || r.Busiest.Pool != "network" || r.Busiest.Broker != 1 {
				t.Errorf("%+v %+v", b.Steps, r.Busiest)
			}
		}},
		{"throttling alone", func() WriteInput {
			in := writeCluster(4)
			in.with(1, func(b *WriteBroker) { b.ThrottleMs = ptr(240.0) })
			return in
		}, func(t *testing.T, r WriteResult) {
			adviceIs(t, broker(t, r, 1), "quota", id(1), 0)
			if r.State != WriteOK {
				t.Error(r.State)
			}
		}},
		{"little traffic: no verdict", func() WriteInput {
			in := writeCluster(4)
			in.with(1, func(b *WriteBroker) {
				b.Mean, b.Mean5, b.Lots, b.Steps.Copies = ptr(90.0), ptr(90.0), ptr(0.4), ptr(0.0)
			})
			return in
		}, func(t *testing.T, r WriteResult) {
			b := broker(t, r, 1)
			if b.State != WriteQuiet || b.Advice != nil || b.AcksAll != nil || r.Cause != nil {
				t.Errorf("%+v", b)
			}
		}},
		{"nothing written to a broker that is measured: no mean, and not unknown", func() WriteInput {
			in := writeCluster(4)
			in.with(1, func(b *WriteBroker) {
				b.Mean, b.Mean5, b.Lots, b.Steps = nil, nil, ptr(0.0), WriteSteps{}
			})
			return in
		}, func(t *testing.T, r WriteResult) {
			if b := broker(t, r, 1); b.State != WriteQuiet || b.Advice != nil {
				t.Errorf("%+v", b)
			}
		}},
		{"copies without a name make one cause", func() WriteInput {
			in := writeCluster(5)
			in.slowCopies(1, 2, 3)
			return in
		}, func(t *testing.T, r WriteResult) {
			c := r.Cause
			if c == nil || c.Broker != nil || c.Step != StepCopies || !slices.Equal(c.Waiting, []int32{1, 2, 3}) {
				t.Errorf("%+v", c)
			}
		}},
		{"under the limit but waiting for the follower", func() WriteInput {
			in := writeCluster(6)
			in.slowCopies(1, 2, 3, 4)
			in.slowLeader(5, 25)
			in.with(6, func(b *WriteBroker) { b.Mean, b.Mean5, b.Steps.Copies = ptr(9.0), ptr(9.0), ptr(8.0) })
			return in
		}, func(t *testing.T, r WriteResult) {
			b := broker(t, r, 6)
			if b.State != WriteOK || b.Advice != nil || b.WaitsFor == nil || *b.WaitsFor != 5 || !slices.Equal(r.Cause.Waiting, []int32{1, 2, 3, 4, 6}) {
				t.Errorf("%+v %+v", b, r.Cause)
			}
		}},
		{"the last minute is back under the limit", func() WriteInput {
			in := writeCluster(4)
			in.with(1, func(b *WriteBroker) { b.Mean = ptr(2.0); b.Mean5 = ptr(36.0) })
			return in
		}, func(t *testing.T, r WriteResult) {
			if b := broker(t, r, 1); b.State != WriteOK || b.Advice != nil {
				t.Errorf("%+v", b)
			}
		}},
		{"the first minutes of a slowdown are high", func() WriteInput {
			in := writeCluster(4)
			in.with(1, func(b *WriteBroker) { b.Mean = ptr(36.0); b.Mean5 = ptr(10.0); b.Steps.Copies = ptr(34.0) })
			return in
		}, func(t *testing.T, r WriteResult) {
			if b := broker(t, r, 1); b.State != WriteHigh || b.Advice == nil {
				t.Errorf("%+v", b)
			}
		}},
		{"habit unknown", func() WriteInput {
			in := writeCluster(4)
			in.slowCopies(1)
			in.with(1, func(b *WriteBroker) { b.Usual = nil })
			return in
		}, func(t *testing.T, r WriteResult) {
			b := broker(t, r, 1)
			if b.State != WriteHigh || b.UsualMs != nil || b.Step != StepCopies || r.Cause != nil {
				t.Errorf("%+v", b)
			}
			adviceIs(t, b, "fetchers", nil, 2)
		}},
		{"slow since always", func() WriteInput {
			in := writeCluster(4)
			in.slowCopies(1)
			in.with(1, func(b *WriteBroker) { b.Usual = ptr(35.0) })
			return in
		}, func(t *testing.T, r WriteResult) {
			if b := broker(t, r, 1); b.State != WriteHigh || b.Advice == nil || r.State != WriteHigh {
				t.Errorf("%+v", b)
			}
		}},
		{"mute agent, empty broker, unmeasured broker", func() WriteInput {
			in := writeCluster(4)
			in.with(1, func(b *WriteBroker) { b.Silent = true })
			in.with(2, func(b *WriteBroker) { b.Empty = true })
			in.with(3, func(b *WriteBroker) { b.Mean, b.Mean5, b.P99 = nil, nil, nil }) // nothing of the durations is read (with the P99 and the lots read it would be quiet)
			return in
		}, func(t *testing.T, r WriteResult) {
			for id, want := range map[int32]string{1: WriteSilent, 2: WriteEmpty, 3: WriteUnknown, 4: WriteOK} {
				if b := broker(t, r, id); b.State != want || (want != WriteOK && b.Advice != nil) {
					t.Errorf("broker %d: %+v, want %s", id, b, want)
				}
			}
			if *r.Lots != 200 {
				t.Errorf("lots %v: the mute and the empty are not counted", *r.Lots)
			}
		}},
		{"two causes at once", func() WriteInput {
			in := writeCluster(8)
			in.slowCopies(1, 2, 3)
			in.with(4, func(b *WriteBroker) {
				b.Mean, b.Mean5, b.Steps.Queue, b.CPU, b.HandlersFree = ptr(45.0), ptr(45.0), ptr(41.0), ptr(0.3), ptr(0.1)
			})
			in.slowLeader(5, 25)
			return in
		}, func(t *testing.T, r WriteResult) {
			c := r.Cause
			if c == nil || *c.Broker != 5 || c.Step != StepCopies || !slices.Equal(c.Waiting, []int32{1, 2, 3}) {
				t.Errorf("the bar says the cause that makes most wait: %+v", c)
			}
			adviceIs(t, broker(t, r, 4), "handlers", id(4), 16)
		}},
		{"the mean of the cluster weighs the lots", func() WriteInput {
			in := writeCluster(2)
			in.with(1, func(b *WriteBroker) { b.Mean, b.Usual, b.Lots = ptr(10.0), ptr(10.0), ptr(100.0) })
			in.with(2, func(b *WriteBroker) { b.Mean, b.Usual, b.Lots = ptr(20.0), ptr(20.0), ptr(300.0) })
			return in
		}, func(t *testing.T, r WriteResult) {
			if math.Abs(*r.MeanMs-17.5) > 1e-9 || math.Abs(*r.UsualMs-17.5) > 1e-9 || *r.Lots != 400 {
				t.Errorf("%v %v", *r.MeanMs, *r.UsualMs)
			}
		}},
		{"a measured broker without its lots: a simple mean for all", func() WriteInput {
			in := writeCluster(2)
			in.with(1, func(b *WriteBroker) { b.Mean, b.Usual, b.Lots = ptr(10.0), ptr(10.0), ptr(100.0) })
			in.with(2, func(b *WriteBroker) { b.Mean, b.Usual, b.Lots = ptr(20.0), ptr(20.0), nil })
			return in
		}, func(t *testing.T, r WriteResult) {
			if math.Abs(*r.MeanMs-15) > 1e-9 || math.Abs(*r.UsualMs-15) > 1e-9 {
				t.Errorf("%v %v", *r.MeanMs, *r.UsualMs)
			}
		}},
		{"the partitions led and the followers, the largest first", func() WriteInput {
			in := writeCluster(4)
			in.with(1, func(b *WriteBroker) { b.Led = 26 })
			in.Links = slices.DeleteFunc(in.Links, func(l WriteLink) bool { return l.Leader == 1 })
			in.Links = append(in.Links, WriteLink{Leader: 1, Follower: 4, Partitions: 13}, WriteLink{Leader: 1, Follower: 2, Partitions: 13}, WriteLink{Leader: 1, Follower: 3, Partitions: 20})
			return in
		}, func(t *testing.T, r WriteResult) {
			b := broker(t, r, 1)
			want := []WriteFollower{{3, 20}, {2, 13}, {4, 13}}
			if b.Led == nil || *b.Led != 26 || !slices.Equal(b.Followers, want) {
				t.Errorf("led %v, followers %+v", b.Led, b.Followers)
			}
		}},
		{"nothing measured", func() WriteInput {
			in := writeCluster(2)
			for i := range in.Brokers {
				in.Brokers[i] = WriteBroker{ID: in.Brokers[i].ID}
			}
			return in
		}, func(t *testing.T, r WriteResult) {
			raw, _ := json.Marshal(r)
			if r.State != WriteUnknown || r.MeanMs != nil || r.Lots != nil {
				t.Errorf("%s", raw)
			}
			var m map[string]any
			_ = json.Unmarshal(raw, &m)
			for _, k := range []string{"mean_ms", "usual_ms", "lots", "busiest", "cause"} {
				if _, ok := m[k]; ok {
					t.Errorf("%s must be absent: %s", k, raw)
				}
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) { tc.check(t, Writes(tc.build())) })
	}
}

// A broker nearly blocked completes few requests, each one long: a request under way half the time is not "few writes".
func TestQuietWritesBusyHalfTheTime(t *testing.T) {
	for _, c := range []struct {
		name         string
		perMin, mean float64 // Produce requests a minute, their mean in ms
		quiet        bool
	}{
		{"29 requests a minute of 2 s", 29, 2000, false},
		{"6 requests a minute of 9 s", 6, 9000, false},
		{"6 requests a minute of 50 ms", 6, 50, true},
	} {
		b := WriteBroker{Mean: ptr(c.mean), Calls: ptr(c.perMin / 60), Lots: ptr(0.5)}
		if got := quietWrites(b); got != c.quiet {
			t.Errorf("%s: quiet = %v, want %v", c.name, got, c.quiet)
		}
	}
}

// Every combination of step, processor, machine and threads gets an advice; the processor of the machine is looked at, never the
// broker's alone, when the broker's own is read; no threads are advised on a machine that is shared and not read.
func TestThreadsAdviceTable(t *testing.T) {
	for _, step := range []string{StepQueue, StepResponse} {
		for _, cpu := range []*float64{nil, ptr(0.2), ptr(0.9)} {
			for _, machine := range []*float64{nil, ptr(0.4), ptr(0.95)} {
				for _, shared := range []bool{false, true} {
					for _, free := range []*float64{nil, ptr(0.9), ptr(0.1)} {
						b := WriteBroker{ID: 1, SharesMachine: shared, CPU: cpu, Machine: machine, Handlers: ptr(8), Networks: ptr(3)}
						if step == StepQueue {
							b.HandlersFree = free
						} else {
							b.NetworksFree = free
						}
						a := adviceOf(b, step, nil, []WriteBroker{b})
						name := fmt.Sprintf("%s cpu=%v machine=%v shared=%v free=%v", step, cpu != nil, machine != nil, shared, free)
						if a == nil {
							t.Errorf("%s: no advice", name)
							continue
						}
						if a.Code == "check_cpu" && !a.Machine && cpu != nil {
							t.Errorf("%s: check_cpu without machine, with the processor read: %+v", name, a)
						}
						if (a.Code == "handlers" || a.Code == "networks") && shared && machine == nil {
							t.Errorf("%s: threads advised on a machine shared and not read: %+v", name, a)
						}
					}
				}
			}
		}
	}
}

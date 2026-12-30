package clusters

import (
	"context"
	"fmt"
	"runtime"
	"slices"
	"sync"
	"syscall"
	"testing"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/collector"
	"koncierge/internal/diag"
	"koncierge/internal/source"
)

// largeTopology has 96 brokers on 3 racks and 24 machines, and 2 000 topics of 50 partitions, their sizes read, every
// disk full. The first half of the topics is read by 100 stopped groups.
func largeTopology(at int64) *source.Topology {
	t := &source.Topology{At: at}
	for id := range int32(96) {
		t.Brokers = append(t.Brokers, source.Broker{ID: id + 1, Host: fmt.Sprint("h", id/4), Port: 9092 + id%4, Rack: fmt.Sprint("r", id%3)})
	}
	n := int32(0)
	for i := range 2000 {
		tp := source.Topic{Name: fmt.Sprint("topic-", i), MinISR: 2, RetentionMs: 10 * 24 * 3_600_000}
		for p := range int32(50) {
			ids := []int32{n%96 + 1, (n+1)%96 + 1, (n+2)%96 + 1}
			leader := ids[0]
			if p == 0 {
				leader = ids[1]
			}
			tp.Partitions = append(tp.Partitions, source.Partition{ID: p, Leader: leader, Replicas: ids, ISR: ids})
			for _, b := range ids {
				t.ReplicaSizes = append(t.ReplicaSizes, source.ReplicaSize{Broker: b, Topic: tp.Name, Partition: p, Size: int64(n%1000) + 1})
			}
			n++
		}
		t.Topics = append(t.Topics, tp)
	}
	for _, b := range t.Brokers {
		t.LogDirs = append(t.LogDirs, source.LogDir{Broker: b.ID, Dir: "/d", Total: 10_000_000, Usable: 100_000})
	}
	for g := range 100 {
		t.Groups = append(t.Groups, source.Group{Name: fmt.Sprint("group-", g), State: "Empty"})
	}
	return t
}

// largeSource serves largeTopology, its end offsets climbing and its groups not moving.
type largeSource struct {
	source.Source
	topo *source.Topology
	clk  clock.Clock
	end  int64
}

func (s *largeSource) Topology(context.Context) (*source.Topology, error) {
	t := *s.topo
	t.At = s.clk.Now().UnixMilli()
	return &t, nil
}

func (s *largeSource) Offsets(context.Context, []string, []string) (*source.OffsetsSample, error) {
	s.end += 100
	o := &source.OffsetsSample{At: s.clk.Now().UnixMilli(), End: map[string]map[int32]int64{}, Start: map[string]map[int32]int64{},
		Commits: map[string]map[string]map[int32]int64{}}
	for i, tp := range s.topo.Topics {
		end, start := map[int32]int64{}, map[int32]int64{}
		for _, p := range tp.Partitions {
			end[p.ID], start[p.ID] = s.end, 0
		}
		o.End[tp.Name], o.Start[tp.Name] = end, start
		if i < 1000 {
			group := fmt.Sprint("group-", i%100)
			if o.Commits[group] == nil {
				o.Commits[group] = map[string]map[int32]int64{}
			}
			at := map[int32]int64{}
			for _, p := range tp.Partitions {
				at[p.ID] = 50
			}
			o.Commits[group][tp.Name] = at
		}
	}
	return o, nil
}

// processorTime is what the process has used of the processor, which a loaded machine does not stretch as it does the clock.
func processorTime(t *testing.T) time.Duration {
	var u syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &u); err != nil {
		t.Fatal(err)
	}
	return time.Duration(u.Utime.Nano() + u.Stime.Nano())
}

func TestAdviceIndex(t *testing.T) {
	r := newRig(t)
	r.run(2)
	h := &handlers{s: r.server, reg: r.reg}
	large := largeTopology(0)
	large.ClusterID = r.c.coll.Latest().Topology.ClusterID
	r.c.coll = collector.New(r.c.Cfg, &largeSource{Source: r.c.src, topo: large, clk: r.clk}, r.c.hist, collector.Options{Clock: r.clk})
	r.run(2)
	snap := r.c.coll.Latest()
	topo := snap.Topology
	v := &view{Live: true, At: topo.At, Topology: topo, Snapshot: snap}

	const askers = 100
	got := make([]*adviceIndex, askers)
	var wg sync.WaitGroup
	// The pass of the alerts, every 30 s, leaves what it computed of the reading: a page does not pay it again.
	if _, _, _, err := r.c.issuesNow(r.ctx); err != nil {
		t.Fatal(err)
	}
	runtime.GC() // the collection of what the setup left is not the cost of the index
	start, cpu := time.Now(), processorTime(t)
	for i := range askers {
		wg.Go(func() {
			x, err := h.adviceIndex(context.Background(), r.c, v)
			if err != nil {
				t.Error(err)
			}
			got[i] = x
		})
	}
	wg.Wait()
	spent := processorTime(t) - cpu
	t.Logf("built for %d askers in %v, %v of processor", askers, time.Since(start), spent)
	// A guard, not a budget: it takes about 0.6 s here, and a hundred times that if each asker built its own.
	if spent > 3*time.Second*time.Duration(slowdown) {
		t.Errorf("%v of processor to build the index", spent)
	}
	start = time.Now()
	again, err := h.adviceIndex(context.Background(), r.c, v)
	t.Logf("next reading in %v", time.Since(start))
	if err != nil || again == nil {
		t.Fatal(again, err)
	}
	for i, x := range got {
		if x != again {
			t.Fatalf("asker %d got an index of its own: built more than once", i)
		}
	}

	if len(again.in.Lags) != 1000 || len(again.says) != 96 || !slices.ContainsFunc(again.says[1].advice, func(a diag.Advice) bool { return a.Code == "cut_retention" }) {
		t.Errorf("late readers and full disks: %d lags, %d brokers, %+v", len(again.in.Lags), len(again.says), again.says[1].advice)
	}
	if led := partitionOf(again.partitions["topic-0"], 1); led == nil || led.size == 0 {
		t.Errorf("a led partition and its size: %+v", led)
	}
	if len(again.exposures.Racks) != 3 || len(again.exposures.Machines) != 24 {
		t.Errorf("exposures: %d racks, %d machines", len(again.exposures.Racks), len(again.exposures.Machines))
	}

	past := *v
	past.Live = false
	if x, err := h.adviceIndex(context.Background(), r.c, &past); x != nil || err != nil {
		t.Errorf("a past date has no index: %v %v", x, err)
	}
}

func adviceCodes(all []diag.Advice) (out []string) {
	for _, a := range all {
		out = append(out, a.Code)
	}
	return out
}

// The disk that the trend fills within the delay is advised on by the route, under its objective as it is.
func TestAdviceOfADiskProjectedFull(t *testing.T) {
	r := newRig(t)
	r.run(4)
	now, days := r.clk.Now(), 3.0
	topics := r.c.coll.Latest().Topology.Topics
	for i := range topics {
		topics[i].RetentionMs = 10 * 24 * 3_600_000
	}
	full := now.Add(3 * 24 * time.Hour).UnixMilli()
	r.c.sat.mu.Lock()
	r.c.sat.ok, r.c.sat.at = true, now
	r.c.sat.sig = satSig{brokers: len(r.c.coll.Latest().Topology.Brokers), target: r.c.DiskTarget()}
	r.c.sat.items = []satItem{{Scope: scopeBroker, Name: "1", DaysLeft: &days, FullAt: full, FullOn: full, rate: 0.1, at: r.clk.Now().UnixMilli()}}
	r.c.sat.mu.Unlock()

	var b struct {
		Advice []diag.Advice `json:"advice"`
	}
	r.get("/api/v1/clusters/demo/brokers/1", &b)
	if !slices.Contains(adviceCodes(b.Advice), "cut_retention") {
		t.Errorf("advice of the broker: %+v", b.Advice)
	}
	// The gestures of the problems are built on the same input.
	_, in, _, err := r.c.issuesNow(r.ctx)
	if err != nil || in.DiskWarn != r.c.DiskTarget() || len(in.DiskFills) != 1 {
		t.Errorf("input of the gestures: %v %d %+v", err, in.DiskWarn, in.DiskFills)
	}
}

// What the corridor of retention projects is told to the index and to the page of the topic, as to the problems.
func TestAdviceKnowsWhatTheRetentionIsAboutToCatch(t *testing.T) {
	r, to := retRig(t, 1, false)
	r.seedRetention("rt", "rg", 0, to-24*3600, to, retDanger)
	h := &handlers{s: r.server, reg: r.reg}
	if _, _, _, err := r.c.issuesNow(r.ctx); err != nil { // the cycle of the alerts calculates; the index reads
		t.Fatal(err)
	}
	snap := r.c.coll.Latest()
	x, err := h.adviceIndex(r.ctx, r.c, &view{Live: true, At: snap.Topology.At, Topology: snap.Topology, Snapshot: snap})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(x.in.Lags, func(l diag.GroupLag) bool { return l.Group == "rg" && l.Projected }) {
		t.Error("index: the pair is not said projected")
	}
	var page struct {
		Advice []diag.Advice `json:"advice"`
	}
	r.get("/api/v1/clusters/demo/topics/rt", &page)
	if !slices.ContainsFunc(page.Advice, func(a diag.Advice) bool { return a.Group == "rg" && a.Erased }) {
		t.Errorf("page of the topic: %+v", page.Advice)
	}
}

func TestNothingErasedOnOldPositions(t *testing.T) {
	r := newRig(t)
	r.run(4)
	snap := r.c.coll.Latest()
	said := objectSays{advice: []diag.Advice{{Code: "restart_group"}, {Code: "cut_retention"}}}
	v := &view{Live: true, At: snap.Topology.At, Topology: snap.Topology, Snapshot: snap}
	if got := r.c.served(v, said).advice; len(got) != 2 {
		t.Errorf("recent positions: %v", adviceCodes(got))
	}
	old := *snap.Offsets
	old.At -= (6 * time.Minute).Milliseconds()
	for name, o := range map[string]*source.OffsetsSample{"old": &old, "missing": nil} {
		v.Snapshot.Offsets = o
		if got := adviceCodes(r.c.served(v, said).advice); !slices.Equal(got, []string{"restart_group"}) {
			t.Errorf("%s: %v", name, got)
		}
		if got := r.c.served(v, objectSays{advice: []diag.Advice{{Code: "free_disk"}}}).advice; got != nil {
			t.Errorf("%s, nothing left: %v", name, adviceCodes(got))
		}
	}
	if len(said.advice) != 2 {
		t.Error("the advice of the index was changed")
	}
}

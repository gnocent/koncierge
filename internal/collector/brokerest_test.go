package collector

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"koncierge/internal/series"
	"koncierge/internal/sim"
	"koncierge/internal/source"
)

// endsTotal adds up the end offsets of a reading.
func endsTotal(s *source.OffsetsSample) int64 {
	var n int64
	for _, parts := range s.End {
		for _, v := range parts {
			n += v
		}
	}
	return n
}

// estimated is the counter name of each broker, now, by broker (absent: nothing written).
func (r *rig) estimated(name string) map[int32]int64 {
	out := map[int32]int64{}
	for _, b := range r.coll.Latest().Topology.Brokers {
		if v, ok := lastOf(r.coll.aggBrokerEst, strconv.Itoa(int(b.ID))+"|"+name); ok {
			out[b.ID] = v
		}
	}
	return out
}

func sum(m map[int32]int64) (n int64) {
	for _, v := range m {
		n += v
	}
	return n
}

// The messages taken in are the rise of the ends of the partitions, counted at their leaders: what the brokers say
// adds up to what the topics say.
func TestTheMessagesInAddUpToTheRiseOfTheEnds(t *testing.T) {
	r := newRig(t)
	r.run(1)
	first := endsTotal(r.coll.Latest().Offsets)
	r.run(40)
	rise := endsTotal(r.coll.Latest().Offsets) - first
	in := r.estimated("messages_in")
	if got := sum(in); rise == 0 || got != rise {
		t.Errorf("messages_in add up to %d, the ends rose by %d", got, rise)
	}
	if len(in) != 12 {
		t.Errorf("%d brokers have a counter, want 12 (those that lead nothing are at 0)", len(in))
	}
	// Bytes follow the messages by the size of a message of the biggest replica; the groups read what is produced.
	bytes := sum(r.estimated("bytes_in"))
	if per := float64(bytes) / float64(sum(in)); per < 100 || per > 5000 {
		t.Errorf("%.0f bytes a message", per)
	}
	if sum(r.estimated("messages_out")) == 0 || sum(r.estimated("bytes_out")) == 0 {
		t.Error("the groups read, and nothing is counted out")
	}
}

// The rise goes to the leader of the moment: once a machine is down, its brokers (5 to 8) take in nothing more, and
// what the others take in is all that the topics receive.
func TestTheRiseGoesToTheNewLeaderAfterAMachineDown(t *testing.T) {
	r := newRig(t)
	r.run(21)
	if err := r.sim.MachineDown("kafka-b"); err != nil {
		t.Fatal(err)
	}
	r.run(4) // two captures of the topology: the leaders have moved
	now := func() (in map[int32]int64) {
		in = map[int32]int64{}
		for id := int32(1); id <= 12; id++ {
			v, ok := lastOf(r.coll.aggBrokerEst, strconv.Itoa(int(id))+"|messages_in")
			if !ok {
				t.Fatalf("broker %d has no counter", id)
			}
			in[id] = v
		}
		return in
	}
	before, ends := now(), endsTotal(r.coll.Latest().Offsets)
	r.run(20)
	after := now()
	var rise, down int64
	for id, v := range after {
		rise += v - before[id]
		if id >= 5 && id <= 8 {
			down += v - before[id]
		}
	}
	if want := endsTotal(r.coll.Latest().Offsets) - ends; rise != want || want == 0 {
		t.Errorf("the brokers took in %d, the topics %d", rise, want)
	}
	if down != 0 {
		t.Errorf("the brokers of the machine that is down took in %d more", down)
	}
}

// A compacted topic counts its messages, not its bytes: its offsets go on counting what compaction removed.
func TestACompactedTopicCountsMessagesNotBytes(t *testing.T) {
	r := newRig(t)
	spec := sim.Spec{Seed: 3,
		Topics: []sim.TopicSpec{{Name: "state", Partitions: 3, RF: 3, Compact: true, RateMsgsPerSec: 90, Messages: 5000}},
		Groups: []sim.GroupSpec{{Name: "loader", Topics: []string{"state"}}},
	}
	r.coll = New(r.cfg, sim.NewSpec(spec, r.clk), r.hist, Options{Clock: r.clk})
	r.run(40)
	if sum(r.estimated("messages_in")) == 0 || sum(r.estimated("messages_out")) == 0 {
		t.Fatal("the messages of the compacted topic are not counted")
	}
	if b, o := sum(r.estimated("bytes_in")), sum(r.estimated("bytes_out")); b != 0 || o != 0 {
		t.Errorf("bytes %d in and %d out for a compacted topic", b, o)
	}
}

// Where consumers may read a copy of their rack, the leader is not the one they read: nothing is said of what is
// given out, and the bytes and messages taken in are still counted.
func TestNothingIsGivenOutWhereConsumersReadTheirRack(t *testing.T) {
	r := newRig(t)
	demo, err := sim.New("demo", r.clk)
	if err != nil {
		t.Fatal(err)
	}
	r.coll = New(r.cfg, demo, r.hist, Options{Clock: r.clk})
	r.run(6) // before the machine of the script goes down
	if sum(r.estimated("messages_in")) == 0 {
		t.Fatal("nothing taken in")
	}
	for _, name := range []string{"messages_out", "bytes_out"} {
		if got := r.estimated(name); len(got) != 0 {
			t.Errorf("%s written for %d brokers", name, len(got))
		}
	}
}

// A configuration that is not there says nothing: the last one known stands, and while none was ever read nothing is
// said of what is given out.
func TestTheRackReadingOfABrokerIsKnownFromItsConfiguration(t *testing.T) {
	r := newRig(t)
	src := &shaped{Source: r.sim, rebalancing: map[string]bool{}, undescribed: map[string]bool{}, noConfig: true}
	r.coll = New(r.cfg, src, r.hist, Options{Clock: r.clk})
	r.run(20)
	if len(r.estimated("messages_out")) != 0 || sum(r.estimated("messages_in")) == 0 {
		t.Fatalf("nothing is told of what is given out before a configuration is read: %v", r.estimated("messages_out"))
	}
	src.noConfig = false // read: these brokers let consumers read their leaders
	r.run(20)
	out := sum(r.estimated("messages_out"))
	if out == 0 {
		t.Fatal("what is given out is told once the configuration says so")
	}
	src.noConfig = true // not in this capture: what was known stands
	r.run(20)
	if sum(r.estimated("messages_out")) <= out {
		t.Error("the configuration that is not there made the broker forget what it had said")
	}
}

// A broker that has been read as one whose consumers read their rack stays so while its configuration is not there.
func TestAnAwareBrokerStaysAwareWithoutItsConfiguration(t *testing.T) {
	r := newRig(t)
	demo, err := sim.New("demo", r.clk)
	if err != nil {
		t.Fatal(err)
	}
	src := &shaped{Source: demo, rebalancing: map[string]bool{}, undescribed: map[string]bool{}}
	r.coll = New(r.cfg, src, r.hist, Options{Clock: r.clk})
	r.run(6)
	src.noConfig = true
	r.run(6)
	if got := r.estimated("messages_out"); len(got) != 0 {
		t.Errorf("messages_out written for %d brokers", len(got))
	}
}

// The counters are taken up where the last run left them: a run that lasted less than a slice must not leave the next
// one a speed that is not true in its first slice (without it, the slice after a stop of three minutes read half of the
// rate: the counters of the new run, from 0, against the value of the short one).
func TestTheCountersOfTheBrokersAreTakenUpAfterARestart(t *testing.T) {
	r := newRig(t)
	r.run(8) // two minutes, less than a slice
	r.coll.flush(r.ctx)
	before := sum(r.estimated("messages_in"))
	r.clk.Advance(3 * time.Minute)
	r.open()
	r.run(120) // thirty minutes
	// What the brokers took in, slice by slice, as a curve draws it: the speed of a counter is the rise of the sum of the
	// brokers over the slice.
	from := start.Unix()
	sums := map[int64]int64{}
	for id := int32(1); id <= 12; id++ {
		for _, p := range r.points(KindBrokerEst, strconv.Itoa(int(id))+"|messages_in", StepAgg, from, from+2400) {
			sums[p.T] += p.V
		}
	}
	var speeds []float64
	for ts := from; sums[ts+300] > 0 && ts < from+1500; ts += 300 {
		speeds = append(speeds, float64(sums[ts+300]-sums[ts])/300)
	}
	if len(speeds) < 4 || before == 0 {
		t.Fatalf("speeds %v, counters before the stop %d", speeds, before)
	}
	// The first is the slice that follows the stop: the rate, less the quarter of a minute that the new run lacked.
	for i, v := range speeds {
		if v < speeds[len(speeds)-1]*0.85 || v > speeds[len(speeds)-1]*1.15 {
			t.Errorf("speeds %v: the one of the slice %d is not the rate of the others", speeds, i)
			break
		}
	}
}

// The followers of a partition take in what its leader takes in: the replicas that are not the leader and not offline,
// in the ISR or not (the rule of diag.ReplicaLinks); a replication factor of 1 has none.
func TestTheFollowersTakeInWhatTheLeaderTakesIn(t *testing.T) {
	c := &Cluster{est: map[int32]*brokerEst{}}
	for id := int32(1); id <= 5; id++ {
		c.est[id] = newBrokerEst(id)
	}
	r := &route{
		leader:    []int32{1, 4},
		followers: [][]int32{{2, 3, 5}, nil}, // 2 in the ISR, 3 out of it or being added, 5 offline would not be listed
		perMsg:    []float64{10, 10},
	}
	c.estimate(r, 0, 100, false)
	c.estimate(r, 1, 7, false) // RF 1: nobody copies it
	for id, want := range map[int32]float64{1: 0, 2: 100, 3: 100, 4: 0, 5: 100} {
		if got := c.est[id].n[estMsgsRepl]; got != want {
			t.Errorf("broker %d replicates %v messages, want %v", id, got, want)
		}
	}
	if got := c.est[2].n[estBytesRepl]; got != 1000 {
		t.Errorf("bytes replicated %v, want 1000", got)
	}
	if c.est[1].n[estMsgsIn] != 100 || c.est[4].n[estMsgsIn] != 7 {
		t.Error("the leaders take in what the ends rose by")
	}
	c.estimate(r, 0, 50, true) // a reading by a group is not replication
	if c.est[2].n[estMsgsRepl] != 100 {
		t.Error("a read counts as replicated")
	}
}

// A plan lists as followers the replicas that are neither the leader nor offline, whether in the ISR or not.
func TestThePlanListsTheFollowersWhoAreNotOffline(t *testing.T) {
	r := newRig(t)
	r.run(1)
	tp := r.coll.Latest().Topology
	plan := planPartitions(tp, true, r.coll.Latest().Offsets)
	for _, topic := range tp.Topics {
		for _, part := range topic.Partitions {
			got := plan.routes[topic.Name].followers[part.ID]
			want := 0
			for _, f := range part.Replicas {
				if f != part.Leader && !slices.Contains(part.Offline, f) {
					want++
				}
			}
			if part.Leader < 0 {
				want = 0
			}
			if len(got) != want {
				t.Fatalf("%s/%d: followers %v, replicas %v leader %d offline %v", topic.Name, part.ID, got, part.Replicas, part.Leader, part.Offline)
			}
		}
	}
}

// The replication is counted at the followers, adds up to the rise of the ends times the followers, stops at a broker
// that is down, and the counters are taken up after a restart.
func TestTheReplicationIsCountedAtTheFollowers(t *testing.T) {
	r := newRig(t)
	r.run(21)
	in, rep := sum(r.estimated("messages_in")), sum(r.estimated("messages_replicated"))
	if in == 0 || rep == 0 || rep > 2*in {
		t.Fatalf("messages in %d, replicated %d (at most two followers a message)", in, rep)
	}
	if b := sum(r.estimated("bytes_replicated")); b == 0 {
		t.Error("no bytes replicated")
	}
	if err := r.sim.MachineDown("kafka-b"); err != nil {
		t.Fatal(err)
	}
	r.run(4)
	before := r.estimated("messages_replicated")
	r.run(20)
	after := r.estimated("messages_replicated")
	for id := int32(5); id <= 8; id++ {
		if after[id] != before[id] {
			t.Errorf("broker %d, down, took in %d replicated messages more", id, after[id]-before[id])
		}
	}
	r.coll.flush(r.ctx)
	kept := sum(after)
	r.clk.Advance(3 * time.Minute)
	r.open()
	r.run(8)
	if now := sum(r.estimated("messages_replicated")); now < kept {
		t.Errorf("replicated messages %d after the restart, %d before", now, kept)
	}
}

// deaf plays a broker that says nothing: the readings name it in their Mute, and the ends of the partitions it leads are
// not read.
type deaf struct {
	source.Source
	broker int32 // 0 while every broker answers
	topo   *source.Topology
}

func (d *deaf) Topology(ctx context.Context) (*source.Topology, error) {
	t, err := d.Source.Topology(ctx)
	if err == nil {
		d.topo = t
		if d.broker != 0 {
			t.Mute = []int32{d.broker}
		}
	}
	return t, err
}

func (d *deaf) Offsets(ctx context.Context, topics, groups []string) (*source.OffsetsSample, error) {
	s, err := d.Source.Offsets(ctx, topics, groups)
	if err != nil || d.broker == 0 {
		return s, err
	}
	s.Mute = []int32{d.broker}
	for _, tp := range d.topo.Topics {
		for _, p := range tp.Partitions {
			if p.Leader == d.broker {
				delete(s.End[tp.Name], p.ID)
				delete(s.Start[tp.Name], p.ID)
			}
		}
	}
	return s, nil
}

// Nothing is written of what a silent broker takes in or gives out: a flat counter would read as 0 bytes a second. What
// it copies is counted at the other leaders and goes on. Once it answers again, the rise is spread over the silence.
func TestASilentBrokerIsNotWrittenAsZero(t *testing.T) {
	r := newRig(t)
	src := &deaf{Source: r.sim}
	r.coll = New(r.cfg, src, r.hist, Options{Clock: r.clk})
	const broker = 7
	at := func(name string) (int64, int64) {
		last, v, ok := r.coll.aggBrokerEst.Last(strconv.Itoa(broker) + "|" + name)
		if !ok {
			t.Fatalf("no counter %s", name)
		}
		return last, v
	}
	r.run(81)
	silentFrom := r.clk.Now().Unix()
	before := map[string]int64{}
	for _, name := range estNames {
		before[name], _ = at(name)
	}
	src.broker = broker
	r.run(120)
	for _, name := range estNames {
		last, _ := at(name)
		if copied := strings.Contains(name, "replicated"); copied && last <= before[name] {
			t.Errorf("%s of the silent broker is no longer written", name)
		} else if !copied && last != before[name] {
			t.Errorf("%s of the silent broker was written at %d, after %d", name, last, before[name])
		}
	}
	// The others are written as before.
	if last, _, _ := r.coll.aggBrokerEst.Last("1|bytes_in"); last <= before["bytes_in"] {
		t.Error("broker 1 is no longer written")
	}

	src.broker = 0
	r.run(60)
	speeds := func(from, to int64) (out []float64) {
		pts := r.points(KindBrokerEst, "7|messages_in", StepAgg, silentFrom-1200, r.clk.Now().Unix())
		for i := 1; i < len(pts); i++ {
			if pts[i].T >= from && pts[i].T < to {
				out = append(out, float64(pts[i].V-pts[i-1].V)/float64(pts[i].T-pts[i-1].T))
			}
		}
		return out
	}
	usual, after := speeds(silentFrom-900, silentFrom-300), speeds(silentFrom, r.clk.Now().Unix()-int64(StepAgg))
	if len(usual) == 0 || usual[0] == 0 || len(after) == 0 {
		t.Fatalf("speeds before %v, after %v", usual, after)
	}
	if top := slices.Max(after); top > 1.3*slices.Max(usual) {
		t.Errorf("a peak of %.1f msg/s after the silence, %.1f before", top, slices.Max(usual))
	}
}

// A broker that answers and takes in nothing keeps its 0.
func TestABrokerThatTakesInNothingIsWrittenAsZero(t *testing.T) {
	c := &Cluster{est: map[int32]*brokerEst{1: newBrokerEst(1), 2: newBrokerEst(2)}, aggBrokerEst: series.NewBuffer(StepAgg, spanDay)}
	c.writeEstimates(600, []int32{2})
	if v, ok := lastOf(c.aggBrokerEst, "1|bytes_in"); !ok || v != 0 {
		t.Errorf("broker 1: %d, %v", v, ok)
	}
	if _, ok := lastOf(c.aggBrokerEst, "2|bytes_in"); ok {
		t.Error("broker 2 is silent and written")
	}
}

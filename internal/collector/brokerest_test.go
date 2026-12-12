package collector

import (
	"strconv"
	"testing"
	"time"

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

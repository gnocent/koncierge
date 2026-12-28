package diag

import (
	"strconv"
	"strings"
	"testing"

	"koncierge/internal/source"
)

// chargeInput is brokers 1 and 2 in racks a and b, and 3 and 4 in racks a and b too; broker 1 leads partitions 0 and 1.
func chargeInput() Input {
	topo := &source.Topology{}
	for id, rack := range []string{"a", "b", "a", "b"} {
		topo.Brokers = append(topo.Brokers, source.Broker{ID: int32(id + 1), Host: "h" + strconv.Itoa(id+1), Rack: rack})
		topo.LogDirs = append(topo.LogDirs, source.LogDir{Broker: int32(id + 1), Dir: "/d", Total: 1000, Usable: 900})
	}
	tp := source.Topic{Name: "x"}
	for i, leader := range []int32{1, 1, 2} {
		tp.Partitions = append(tp.Partitions, source.Partition{ID: int32(i), Leader: leader, Replicas: []int32{leader, 3 - leader}, ISR: []int32{leader, 3 - leader}})
	}
	topo.Topics = []source.Topic{tp}
	return Input{Topology: topo}
}

// chargeFacts is the machine of broker 1, everything read and nothing wrong.
func chargeFacts() PlaceAdviceFacts {
	written := map[int32]float64{1: 200, 2: 100, 3: 0, 4: 100}
	return PlaceAdviceFacts{
		PlaceStopFacts: PlaceStopFacts{Brokers: []MapBroker{{ID: 1, Host: "h1", Replicas: 3}}, Exposure: &Exposure{}},
		Level:          Level{State: LevelOK},
		Written:        func(b int32) (float64, bool) { return written[b], true },
		Weight:         func(string, int32) (float64, bool) { return 80, true },
		Size:           func(string, int32) (int64, bool) { return 10, true },
	}
}

// chargeSaid writes the state and the codes: "warn/watch give_leaders quiet".
func chargeSaid(s ObjectState, a []Advice) string {
	out := []string{s.Level + "/" + s.Code}
	if s.Calm != "" {
		out = append(out, "calm="+s.Calm)
	}
	if a == nil {
		out = append(out, "unjudged")
	}
	for _, x := range a {
		out = append(out, x.Code)
		if x.Quiet {
			out = append(out, "quiet")
		}
	}
	return strings.Join(out, " ")
}

func TestPlaceAdvice(t *testing.T) {
	odd := func(f *PlaceAdviceFacts, measure string) {
		f.BrokerUneven = map[int32]map[string]float64{1: {measure: 2}}
	}
	disk := []Advice{{Code: "restart_group", Group: "g"}, {Code: "cut_retention", Topic: "x"}}
	for _, c := range []struct {
		name, want string
		change     func(*Input, *PlaceAdviceFacts)
	}{
		{"sound", "ok/ok calm=can_stop", func(*Input, *PlaceAdviceFacts) {}},
		{"the place stands out", "warn/watch give_leaders quiet", func(_ *Input, f *PlaceAdviceFacts) {
			f.Uneven = []string{"bytes_in"}
			odd(f, "bytes_in")
		}},
		{"a broker of it stands out", "warn/watch move quiet", func(_ *Input, f *PlaceAdviceFacts) { odd(f, "bytes_in") }},
		{"saturated", "warn/watch move", func(_ *Input, f *PlaceAdviceFacts) { odd(f, "leaders"); f.Saturated = true }},
		{"disk alone says nothing", "ok/ok calm=can_stop", func(_ *Input, f *PlaceAdviceFacts) {
			f.Uneven, f.Level = []string{"disk"}, Level{State: LevelWarn, Cause: KindDiskImbalance}
			odd(f, "disk")
		}},
		{"a mute broker", "warn/watch check_host", func(_ *Input, f *PlaceAdviceFacts) {
			f.Brokers[0].StaleSince, f.Level = 5, Level{State: LevelMute, Cause: KindBrokerMute}
		}},
		{"an issue without a code", "bad/treat issue", func(_ *Input, f *PlaceAdviceFacts) { f.Level = Level{State: LevelBad, Cause: "other"} }},
		{"disk", "warn/watch restart_group cut_retention", func(_ *Input, f *PlaceAdviceFacts) { f.Disk, f.DiskLevel = disk, StateWarn }},
		{"disk without a quorum", "warn/watch restart_group", func(_ *Input, f *PlaceAdviceFacts) {
			f.Disk, f.DiskLevel, f.QuorumLost = disk, StateWarn, true
		}},
		{"quorum lost, nothing else", "ok/ok unjudged", func(_ *Input, f *PlaceAdviceFacts) { f.QuorumLost = true; odd(f, "bytes_in") }},
		{"incomplete", "warn/watch calm=unknown_stop", func(_ *Input, f *PlaceAdviceFacts) { f.Incomplete = true }},
		{"past", "warn/watch unjudged", func(_ *Input, f *PlaceAdviceFacts) { f.Past, f.Level = true, Level{State: LevelWarn, Cause: "other"} }},
		{"old reading", "ok/ok unjudged", func(_ *Input, f *PlaceAdviceFacts) { f.Stale = true }},
		{"unmeasured", "mute/unmeasured unjudged", func(_ *Input, f *PlaceAdviceFacts) { f.Unmeasured = true }},
		{"an empty broker", "mute/empty calm=can_stop give_replicas quiet", func(_ *Input, f *PlaceAdviceFacts) {
			f.Brokers = []MapBroker{{ID: 3}}
		}},
		{"emptied on purpose", "mute/empty calm=can_stop", func(_ *Input, f *PlaceAdviceFacts) {
			f.Brokers, f.Drained = []MapBroker{{ID: 3}}, map[int32]int64{3: 9}
		}},
		{"leaders away", "ok/ok calm=can_stop leaders_away", func(in *Input, _ *PlaceAdviceFacts) {
			in.Topology.Topics[0].Partitions[0].Leader = 2
		}},
	} {
		in, f := chargeInput(), chargeFacts()
		c.change(&in, &f)
		s, a := PlaceAdvice(in, f)
		if got := chargeSaid(s, a); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestPlaceAdviceParameters(t *testing.T) {
	in, f := chargeInput(), chargeFacts()
	f.Uneven, f.ToMachines = []string{"leaders"}, true
	times := 9.7
	f.Times = &times
	s, a := PlaceAdvice(in, f)
	if len(a) != 1 || a[0].Topic != "x" || a[0].Leaders != 2 || *a[0].Broker != 1 || a[0].To != "machine" || s.Times == nil || *s.Times != 9 {
		t.Fatalf("give_leaders: %+v %+v", s, a)
	}
	// Two brokers as far off to one decimal: the lower number is relieved.
	f.Uneven = nil
	f.Brokers = []MapBroker{{ID: 1}, {ID: 2}}
	f.BrokerUneven = map[int32]map[string]float64{2: {"bytes_in": 3.04}, 1: {"bytes_in": 3}}
	if _, a = PlaceAdvice(in, f); len(a) != 1 || a[0].Code != "move" || *a[0].From != 1 || a[0].To != int32(3) {
		t.Fatalf("move: %+v", a)
	}
}

// The disk advice reaches a place as it was judged, in its order.
func TestPlaceAdviceTakesTheDisk(t *testing.T) {
	in, f := chargeInput(), chargeFacts()
	in.Topology.LogDirs[0].Usable = 20
	f.DiskLevel, f.Disk = DiskAdvice(in, DiskFacts{Broker: 1})
	if got := chargeSaid(PlaceAdvice(in, f)); got != "bad/treat free_disk" {
		t.Errorf("%q", got)
	}
}

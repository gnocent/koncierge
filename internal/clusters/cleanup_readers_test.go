package clusters

import (
	"slices"
	"testing"
	"time"

	"koncierge/internal/cleanup"
	"koncierge/internal/collector"
	"koncierge/internal/diag"
	"koncierge/internal/source"
)

// Every group that shows on a topic is one of its readers, and one cause of doubt is enough to say they are not all known.
func TestCleanupReaders(t *testing.T) {
	input := func() (diag.Input, *source.OffsetsSample) {
		topo := &source.Topology{Groups: []source.Group{
			{Name: "assigned", Members: []source.Member{{Assigned: map[string][]int32{"t": {0}}}}},
			{Name: "committed"},
		}}
		off := &source.OffsetsSample{Commits: map[string]map[string]map[int32]int64{"committed": {"t": {0: 1}}}}
		return diag.Input{Topology: topo, Lags: []diag.GroupLag{{Group: "lagging", Topic: "t"}, {Group: "committed", Topic: "t"}}}, off
	}
	din, off := input()
	got, known := cleanupReaders(din, off)
	if want := []string{"assigned", "committed", "lagging"}; !known || !slices.Equal(got["t"], want) {
		t.Errorf("readers %v (known %v), want %v", got["t"], known, want)
	}

	for name, doubt := range map[string]func(*diag.Input, **source.OffsetsSample){
		"offsets not read":           func(_ *diag.Input, o **source.OffsetsSample) { *o = nil },
		"lags not read":              func(in *diag.Input, _ **source.OffsetsSample) { in.Lags = nil },
		"commits of a group refused": func(_ *diag.Input, o **source.OffsetsSample) { (*o).GroupErrors = map[string]string{"x": "refused"} },
		"the coordinators not found": func(_ *diag.Input, o **source.OffsetsSample) {
			(*o).Commits, (*o).Errors = nil, []string{"commits: coordinators not found"}
		},
		"a coordinator silent": func(in *diag.Input, _ **source.OffsetsSample) { in.Topology.GroupsIncomplete = true },
		"a streams group not described": func(in *diag.Input, _ **source.OffsetsSample) {
			in.Topology.Groups = append(in.Topology.Groups, source.Group{Name: "s", Type: "streams", Undescribed: true})
		},
		"a share group not described": func(in *diag.Input, _ **source.OffsetsSample) {
			in.Topology.Groups = append(in.Topology.Groups, source.Group{Name: "s", Type: "share", Undescribed: true})
		},
		"a share group unreadable": func(in *diag.Input, _ **source.OffsetsSample) {
			in.Topology.Groups = append(in.Topology.Groups, source.Group{Name: "s", Type: "share"})
			in.ShareUnreadable = map[string]string{"s": "refused"}
		},
		"a share group not read": func(in *diag.Input, _ **source.OffsetsSample) {
			in.Topology.Groups = append(in.Topology.Groups, source.Group{Name: "s", Type: "share"})
			in.ShareNotRead = map[string]bool{"s": true}
		},
	} {
		din, off := input()
		doubt(&din, &off)
		if _, known := cleanupReaders(din, off); known {
			t.Errorf("%s: the readers are said known", name)
		}
	}
}

func TestCleanupInputReaders(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: cleanup\n")
	r.run(12)
	in, err := r.c.cleanupInput(r.ctx, r.c.coll.Latest())
	if err != nil {
		t.Fatal(err)
	}
	read := 0
	for _, tp := range in.Topics {
		if !tp.ReadersKnown || tp.PolicyUnread {
			t.Errorf("%s: %+v", tp.Name, tp)
		}
		if tp.Name == "geo.vehicle-positions" && len(tp.Readers) != 0 {
			t.Errorf("%s has no reader: %v", tp.Name, tp.Readers)
		}
		read += len(tp.Readers)
	}
	if read == 0 {
		t.Error("no topic has a reader")
	}
}

// With no coordinator found, nothing says that a topic is unread: none is proposed.
func TestCleanupHoldsWhenTheCoordinatorsAreNotFound(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: cleanup\n")
	r.run(12)
	r.clk.Advance(40 * 24 * time.Hour)
	r.run(2)
	snap := r.c.coll.Latest()
	topics := func(s collector.Snapshot) (n int) {
		in, err := r.c.cleanupInput(r.ctx, s)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range cleanup.Find(in, cleanup.Options{IdleDays: 30}).Candidates {
			if c.Kind == cleanup.KindTopic {
				n++
			}
		}
		return n
	}
	if topics(snap) == 0 {
		t.Fatal("no candidate to hold")
	}
	off := *snap.Offsets
	off.Commits, off.Errors = nil, []string{"commits: coordinators not found"}
	snap.Offsets = &off
	if n := topics(snap); n != 0 {
		t.Errorf("%d topics proposed with no commit read", n)
	}
}

// A partition of __consumer_offsets without a leader hides the groups it holds: no topic is then said unread.
func TestCleanupReadersOfALostOffsetsPartition(t *testing.T) {
	topo := &source.Topology{
		Brokers: []source.Broker{{ID: 1}},
		Topics:  []source.Topic{{Name: source.OffsetsTopic, Partitions: []source.Partition{{ID: 0, Leader: 1}, {ID: 1, Leader: -1}}}},
	}
	if _, known := cleanupReaders(diag.Input{Topology: topo, Lags: []diag.GroupLag{}}, &source.OffsetsSample{}); known {
		t.Error("the readers are said known")
	}
	topo.Topics[0].Partitions[1].Leader = 1
	if _, known := cleanupReaders(diag.Input{Topology: topo, Lags: []diag.GroupLag{}}, &source.OffsetsSample{}); !known {
		t.Error("with all its leaders, the readers are known")
	}
}

// A live consumer group that nothing ties to a topic (positions kept elsewhere, read while it rebalances) may read any.
func TestCleanupReadersOfAMuteGroup(t *testing.T) {
	for protocol, want := range map[string]bool{"consumer": false, "": false, "connect": true} {
		topo := &source.Topology{Groups: []source.Group{{Name: "g", ProtocolType: protocol, Members: []source.Member{{ID: "m"}}}}}
		if _, known := cleanupReaders(diag.Input{Topology: topo, Lags: []diag.GroupLag{}}, &source.OffsetsSample{}); known != want {
			t.Errorf("protocol %q: known %v, want %v", protocol, known, want)
		}
	}
}

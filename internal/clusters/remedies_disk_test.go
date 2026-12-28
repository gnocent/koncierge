package clusters

import (
	"fmt"
	"testing"

	"koncierge/internal/diag"
	"koncierge/internal/source"
)

// diskTopo: three brokers; broker 1 holds 900 of 1000, the topic "big" (10 days) takes 400 of it, "log" is compacted and takes 300.
func diskTopo(freeOthers int64) *source.Topology {
	return &source.Topology{
		Brokers: []source.Broker{{ID: 1}, {ID: 2}, {ID: 3}},
		Topics: []source.Topic{
			{Name: "big", RetentionMs: 10 * oneDayMs},
			{Name: "log", RetentionMs: 10 * oneDayMs, Config: map[string]string{"cleanup.policy": "compact"}},
			{Name: "small", RetentionMs: 10 * oneDayMs},
		},
		LogDirs:      []source.LogDir{{Broker: 1, Dir: "/d", Total: 1000, Usable: 100}, {Broker: 2, Dir: "/d", Total: 1000, Usable: freeOthers}, {Broker: 3, Dir: "/d", Total: 1000, Usable: freeOthers}},
		ReplicaSizes: []source.ReplicaSize{{Topic: "log", Broker: 1, Size: 450}, {Topic: "big", Broker: 1, Size: 400}, {Topic: "small", Broker: 1, Size: 50}},
	}
}

func TestRemedDiskShortensTheRetentionOfTheBiggestTopicBackUnderTheTarget(t *testing.T) {
	for _, c := range []struct {
		warn int
		days int64
	}{{0, 8}, {80, 7}} {
		in := diag.Input{Topology: diskTopo(900), DiskWarn: c.warn, Lags: []diag.GroupLag{}}
		for _, kind := range []string{diag.KindDiskFull, diag.KindDiskSaturation} {
			r := remedyOf(t, ClassProblem, kind, in, diag.Item{Name: "1"})
			e := remedEntry(r, kind+".retention")
			if e == nil || len(e.Gestures) != 1 {
				t.Fatalf("%s: %+v", kind, r.Entries)
			}
			g := e.Gestures[0]
			if g.Body.Topic != "big" || *g.Body.Config["retention.ms"] != fmt.Sprint(c.days*oneDayMs) {
				t.Errorf("warn %d: %+v %v", c.warn, g.Body, *g.Body.Config["retention.ms"])
			}
			// Rounded up to the day, the cut frees a little less than the excess (100 and 150 bytes): the figure says so.
			if g.Params["enough"] != false || g.Params["excess_bytes"].(int64) != 100+int64(c.warn/80*50) {
				t.Errorf("warn %d: %v", c.warn, g.Params)
			}
		}
	}
}

func TestRemedDiskBiggestTopicNotEnoughGoesDownToOneDay(t *testing.T) {
	topo := diskTopo(900)
	topo.LogDirs[0].Usable = 0 // the excess (200) is above what "big" holds (150)
	topo.ReplicaSizes[1].Size = 150
	g := remedEntry(remedyOf(t, ClassProblem, diag.KindDiskFull, diag.Input{Topology: topo, Lags: []diag.GroupLag{}}, diag.Item{Name: "1"}), "disk_full.retention").Gestures[0]
	if *g.Body.Config["retention.ms"] != fmt.Sprint(oneDayMs) || g.Params["enough"] != false {
		t.Errorf("%+v %v", g.Body, g.Params)
	}
}

func TestRemedDiskTieredStorageShortensTheLocalRetention(t *testing.T) {
	topo := diskTopo(900)
	topo.Topics[0].RemoteStorage = true
	topo.Topics[0].Config = map[string]string{"local.retention.ms": "-2"}
	e := remedEntry(remedyOf(t, ClassProblem, diag.KindDiskFull, diag.Input{Topology: topo, Lags: []diag.GroupLag{}}, diag.Item{Name: "1"}), "disk_full.retention")
	cfg := e.Gestures[0].Body.Config
	if cfg["local.retention.ms"] == nil || cfg["retention.ms"] != nil || *cfg["local.retention.ms"] == "-2" {
		t.Errorf("%v", cfg)
	}
}

// What the biggest topic keeps for its readers: the slowest one is covered, a stopped one is started first, and an
// unknown delay proposes no duration there.
func TestRemedDiskNeverErasesWhatAReaderHasNotRead(t *testing.T) {
	gesture := func(lag diag.GroupLag, members []source.Member) *Prepared {
		topo := diskTopo(900)
		topo.Topics[2].RetentionMs = oneDayMs // only "big" can be shortened
		if members != nil {
			topo.Groups = []source.Group{{Name: lag.Group, Members: members}}
		}
		e := remedEntry(remedyOf(t, ClassProblem, diag.KindDiskFull, diag.Input{Topology: topo, Lags: []diag.GroupLag{lag}, Offsets: &source.OffsetsSample{}}, diag.Item{Name: "1"}), "disk_full.retention")
		if e == nil {
			return nil
		}
		return &e.Gestures[0]
	}
	reading := []source.Member{{Assigned: map[string][]int32{"big": {0}}}}
	behind := &diag.Behind{Lo: 6 * oneDayMs, Hi: 6 * oneDayMs, Est: 6 * oneDayMs}
	if g := gesture(diag.GroupLag{Group: "g", Topic: "big", Lag: 5, Behind: behind}, reading); g == nil || *g.Body.Config["retention.ms"] != fmt.Sprint(9*oneDayMs) {
		t.Errorf("6 days behind: %+v", g)
	}
	for name, g := range map[string]*Prepared{
		"a stopped reader": gesture(diag.GroupLag{Group: "g", Topic: "big", Lag: 5, Behind: behind}, nil),
		"an unknown delay": gesture(diag.GroupLag{Group: "g", Topic: "big", Lag: 5}, reading),
	} {
		if g != nil {
			t.Errorf("%s: %+v", name, g.Body)
		}
	}
}

func TestRemedDiskSizesNotReadAndNoRoom(t *testing.T) {
	topo := diskTopo(900)
	topo.ReplicaSizes = nil
	r := remedyOf(t, ClassProblem, diag.KindDiskFull, diag.Input{Topology: topo, Lags: []diag.GroupLag{}}, diag.Item{Name: "1"})
	if g := remedEntry(r, "disk_full.retention").Gestures[0]; g.Reason != reasonSizes || g.Body != nil {
		t.Errorf("%+v", g)
	}
	// The others have 100 each free, the broker holds 900: no room.
	r = remedyOf(t, ClassProblem, diag.KindDiskFull, diag.Input{Topology: diskTopo(100)}, diag.Item{Name: "1"})
	if g := remedEntry(r, "disk_full.drain").Gestures[0]; g.Reason != reasonNoRoom || g.Body != nil {
		t.Errorf("%+v", g)
	}
	// 1000 free on each other broker: 2000 >= 1.1 x 900.
	r = remedyOf(t, ClassProblem, diag.KindDiskFull, diag.Input{Topology: diskTopo(1000)}, diag.Item{Name: "1"})
	if g := remedEntry(r, "disk_full.drain").Gestures[0]; g.Body == nil || g.Body.Kind != "placement.drain" || *g.Body.Broker != 1 {
		t.Errorf("%+v", g)
	}
}

func TestRemedDiskImbalanceIsOneRebalanceByDisk(t *testing.T) {
	r := remedyOf(t, ClassProblem, diag.KindDiskImbalance, diag.Input{Topology: diskTopo(900)}, diag.Item{Name: "1"}, diag.Item{Name: "2"})
	e := remedEntry(r, "disk_imbalance.rebalance")
	if len(e.Gestures) != 1 || e.Gestures[0].Body.Criteria[0].Name != "disk" {
		t.Errorf("%+v", e)
	}
}

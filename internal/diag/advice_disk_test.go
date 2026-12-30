package diag

import (
	"testing"

	"koncierge/internal/source"
)

// diskInput: broker 1 holds 900 of 1000; "events" (10 days) takes 400 of it, "orders" (10 days) 200.
func diskInput(lags ...GroupLag) Input {
	topic := func(name string) source.Topic {
		return source.Topic{Name: name, RetentionMs: 10 * diskDayMs, Partitions: []source.Partition{{Leader: 1, Replicas: []int32{1}, ISR: []int32{1}}}}
	}
	if lags == nil {
		lags = []GroupLag{}
	}
	return Input{
		Topology: &source.Topology{
			Brokers:      []source.Broker{{ID: 1}},
			Topics:       []source.Topic{topic("events"), topic("orders")},
			LogDirs:      []source.LogDir{{Broker: 1, Dir: "/d", Total: 1000, Usable: 100}},
			ReplicaSizes: []source.ReplicaSize{{Topic: "events", Broker: 1, Size: 400}, {Topic: "orders", Broker: 1, Size: 200}},
		},
		Lags: lags,
		// No message anywhere: a group needs no commit.
		Offsets: &source.OffsetsSample{End: ends(), Start: ends()},
	}
}

func ends() map[string]map[int32]int64 {
	return map[string]map[int32]int64{"events": {0: 0}, "orders": {0: 0}}
}

func anyTopic(*source.Topic) bool { return true }

func late(group, topic string, age int64) GroupLag {
	return GroupLag{Group: group, Topic: topic, Lag: 5, Behind: &Behind{Lo: age, Hi: age, Est: age}}
}

func TestShorterRetentionNeverOnAnUnknownAge(t *testing.T) {
	unknown := GroupLag{Group: "g", Topic: "events", Lag: 5}
	for name, change := range map[string]func(*Input){
		"behind not known": func(in *Input) { in.Lags = []GroupLag{unknown} },
		"open behind": func(in *Input) {
			in.Lags = []GroupLag{{Group: "g", Topic: "events", Lag: 5, Behind: &Behind{Lo: diskDayMs, Open: true}}}
		},
		"unreadable": func(in *Input) { in.Lags = []GroupLag{{Group: "g", Topic: "events", Unreadable: "denied"}} },
		"projected": func(in *Input) {
			l := late("g", "events", 1000)
			l.Projected = true
			in.Lags = []GroupLag{l}
		},
		"assigned without position": func(in *Input) {
			in.Topology.Groups = []source.Group{{Name: "g", Members: []source.Member{{Assigned: map[string][]int32{"events": {0}}}}}}
		},
		"one of two readers": func(in *Input) { in.Lags = []GroupLag{late("a", "events", 1000), unknown} },
	} {
		in := diskInput()
		change(&in)
		got, ok := ShorterRetention(in, 1, anyTopic)
		if !ok || got.Topic != "orders" {
			t.Errorf("%s: %v %+v", name, ok, got)
		}
	}
	for name, change := range map[string]func(*Input){
		"positions not read": func(in *Input) { in.Lags = nil },
		"a group not read":   func(in *Input) { in.GroupsMissing = true },
		"a coordinator lost": func(in *Input) { in.CoordLost = []CoordLost{{Group: "g"}} },
		"a date in the past": func(in *Input) { in.Past = true },
		"an undescribed one": func(in *Input) { in.Topology.Groups = []source.Group{{Name: "s", Type: "streams", Undescribed: true}} },
		"a share group unsaid": func(in *Input) {
			in.Topology.Groups = []source.Group{{Name: "s", Type: "share"}}
			in.ShareNotRead = map[string]bool{"s": true}
		},
	} {
		in := diskInput()
		change(&in)
		if got, ok := ShorterRetention(in, 1, anyTopic); ok {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

func TestShorterRetentionNeverOnAnIncompleteReading(t *testing.T) {
	in := diskInput()
	in.Incomplete = true
	if got, ok := ShorterRetention(in, 1, anyTopic); ok {
		t.Errorf("%+v", got)
	}
	all := diskAdvice(diskInput(), DiskFacts{Broker: 1, MayCut: anyTopic, Incomplete: true})
	if len(all) != 1 || all[0].Code != "free_disk" {
		t.Errorf("%+v", all)
	}
}

// A partition that holds messages and on which a group of the topic has committed nothing: how late it reads is unknown.
func TestShorterRetentionNeverOnAPartitionWithoutCommit(t *testing.T) {
	input := func(commits map[int32]int64) Input {
		in := diskInput(late("g", "events", 1000))
		in.Offsets.End["events"] = map[int32]int64{0: 10}
		in.Offsets.Commits = map[string]map[string]map[int32]int64{"g": {"events": commits}}
		return in
	}
	if got, ok := ShorterRetention(input(map[int32]int64{0: 5}), 1, anyTopic); !ok || got.Topic != "events" {
		t.Errorf("committed: %v %+v", ok, got)
	}
	noOffsets, unknownEnd := input(map[int32]int64{0: 5}), input(nil)
	noOffsets.Offsets = nil
	delete(unknownEnd.Offsets.End, "events")
	for name, in := range map[string]Input{"no commit": input(nil), "no offsets read": noOffsets, "end not known": unknownEnd} {
		if got, ok := ShorterRetention(in, 1, anyTopic); !ok || got.Topic != "orders" {
			t.Errorf("%s: %v %+v", name, ok, got)
		}
	}
	// A share group never commits: its lag says what it is.
	share := input(nil)
	share.Topology.Groups = []source.Group{{Name: "g", Type: "share"}}
	if got, ok := ShorterRetention(share, 1, anyTopic); !ok || got.Topic != "events" {
		t.Errorf("share: %v %+v", ok, got)
	}
}

func TestShorterRetentionLeavesAloneWhatItMustNotCut(t *testing.T) {
	for name, change := range map[string]func(*source.Topic){
		"internal":          func(tp *source.Topic) { tp.Internal = true },
		"compact":           func(tp *source.Topic) { tp.Config = map[string]string{"cleanup.policy": "compact"} },
		"compact,delete":    func(tp *source.Topic) { tp.Config = map[string]string{"cleanup.policy": "compact,delete"} },
		"one day":           func(tp *source.Topic) { tp.RetentionMs = diskDayMs },
		"no limit":          func(tp *source.Topic) { tp.RetentionMs = -1 },
		"changelog, delete": func(tp *source.Topic) { tp.Name = "app-store-changelog" },
	} {
		in := diskInput()
		change(&in.Topology.Topics[0])
		in.Topology.ReplicaSizes[0].Topic = in.Topology.Topics[0].Name
		got, ok := ShorterRetention(in, 1, func(tp *source.Topic) bool { return tp.Name != "app-store-changelog" })
		if !ok || got.Topic != "orders" {
			t.Errorf("%s: %v %+v", name, ok, got)
		}
	}
	if got, ok := ShorterRetention(diskInput(), 1, nil); ok {
		t.Errorf("nobody says what may be cut: %+v", got)
	}
}

func TestShorterRetentionCoversTheSlowestReader(t *testing.T) {
	// 100 bytes over 80 %: 400 → 300, 8 days of 10.
	got, _ := ShorterRetention(diskInput(), 1, anyTopic)
	if got.Topic != "events" || got.ToMs != 8*diskDayMs || got.MinMs != 0 || got.Free != 80 || got.Excess != 100 || got.Share < 0.66 || got.Share > 0.67 {
		t.Errorf("%+v", got)
	}
	// 5,7 days behind: at least 9 days.
	got, _ = ShorterRetention(diskInput(late("fast", "events", diskDayMs/10), late("slow", "events", 57*diskDayMs/10)), 1, anyTopic)
	if got.ToMs != 9*diskDayMs || got.MinMs != 9*diskDayMs || got.Group != "slow" || got.AgeMs != 57*diskDayMs/10 {
		t.Errorf("%+v", got)
	}
	// 7 days behind: the floor is not shorter than what is kept, the next topic.
	got, _ = ShorterRetention(diskInput(late("slow", "events", 7*diskDayMs)), 1, anyTopic)
	if got.Topic != "orders" {
		t.Errorf("%+v", got)
	}
	in := diskInput()
	in.Topology.LogDirs[0].Usable = 500
	if got, ok := ShorterRetention(in, 1, anyTopic); !ok || got.ToMs != 0 || got.Excess != 0 {
		t.Errorf("under the target: %v %+v", ok, got)
	}
}

// The sizes of a broker that is silent, or kept from before a silence, say nothing of its disk now.
func TestNoDiskAdviceOnOldSizes(t *testing.T) {
	for name, change := range map[string]func(*Input){
		"silent":     func(in *Input) { in.Stale = map[int32]source.Stale{1: {Since: 1}} },
		"kept sizes": func(in *Input) { in.Topology.LogDirsKept = []int32{1} },
	} {
		in := diskInput(late("g", "events", diskDayMs))
		change(&in)
		if got, ok := ShorterRetention(in, 1, anyTopic); ok {
			t.Errorf("%s: %+v", name, got)
		}
		if all := diskAdvice(in, DiskFacts{Broker: 1, MayCut: anyTopic, Stopped: []string{"g"}}); all != nil {
			t.Errorf("%s: %+v", name, all)
		}
	}
}

func TestDiskAdvice(t *testing.T) {
	codes := func(all []judged) string {
		s := ""
		for _, j := range all {
			s += j.Code + ":" + j.level + " "
		}
		return s
	}
	facts := DiskFacts{Broker: 1, MayCut: anyTopic, FullAt: 42}

	// A stopped reader of the topic to cut: it is named, just before the cut.
	in := diskInput(late("legacy-archiver", "events", diskDayMs))
	in.Activity = map[string]Activity{"legacy-archiver": {LastAdvance: 7}}
	all := diskAdvice(in, facts)
	if codes(all) != "restart_group:warn cut_retention:warn " {
		t.Fatal(codes(all))
	}
	restart, cut := all[0], all[1]
	if restart.Group != "legacy-archiver" || restart.Since != 7 || restart.rank+1 != cut.rank {
		t.Errorf("%+v", restart)
	}
	if cut.Topic != "events" || cut.After != "legacy-archiver" || cut.MinMs != 2*diskDayMs || cut.FullAt != 42 || *cut.Broker != 1 {
		t.Errorf("%+v", cut)
	}

	// The same for a connector, on a disk about to be full.
	in.Topology.LogDirs[0].Usable = 40
	facts.Connectors = map[string]string{"legacy-archiver": "par1/s3-sink"}
	all = diskAdvice(in, facts)
	if codes(all) != "repair_connector:bad cut_retention:bad " || all[0].Connector != "s3-sink" || all[0].Connect != "par1" {
		t.Errorf("%s %+v", codes(all), all)
	}

	// Nothing to shorten: the disk is freed, and a stopped group of the partitions it leads still started.
	in = diskInput(late("g", "events", diskDayMs), GroupLag{Group: "u", Topic: "events", Lag: 1}, GroupLag{Group: "u", Topic: "orders", Lag: 1})
	all = diskAdvice(in, DiskFacts{Broker: 1, MayCut: anyTopic, Stopped: []string{"g"}})
	if codes(all) != "restart_group:warn free_disk:warn " || *all[1].Broker != 1 {
		t.Error(codes(all))
	}
	if all = diskAdvice(diskInput(), DiskFacts{Broker: 1, MayCut: anyTopic, QuorumLost: true}); codes(all) != "free_disk:warn " {
		t.Error(codes(all))
	}

	// Under the objective: nothing, unless the trend fills the disk.
	in = diskInput()
	in.Topology.LogDirs[0].Usable = 500
	if all = diskAdvice(in, DiskFacts{Broker: 1, MayCut: anyTopic}); all != nil {
		t.Error(codes(all))
	}
	in.DiskFills, in.SaturationDays = []DiskFill{{Broker: 1, Days: 3}}, 7
	if all = diskAdvice(in, DiskFacts{Broker: 1, MayCut: anyTopic}); codes(all) != "cut_retention:warn " {
		t.Error(codes(all))
	}
}

// Positions that are not those of now (not read, or older than five minutes): the cut is computed on how late the readers are,
// so the retention is not shortened and the disk problem keeps no such gesture.
func TestShorterRetentionNeverOnOldPositions(t *testing.T) {
	in := diskInput(late("g", "events", 2*diskDayMs))
	if _, ok := ShorterRetention(in, 1, anyTopic); !ok {
		t.Fatal("fresh positions: the retention is shortened")
	}
	in.PositionsOld = true
	if got, ok := ShorterRetention(in, 1, anyTopic); ok {
		t.Errorf("%+v", got)
	}
}

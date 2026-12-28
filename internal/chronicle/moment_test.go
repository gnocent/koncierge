package chronicle

import (
	"slices"
	"strconv"
	"testing"
)

const (
	mn = int64(60_000)
	hr = 60 * mn
	// noon is now in these tests.
	noon = 1000 * hr
)

func day() Window { return Window{From: noon - 24*hr, To: noon} }

func left(at int64, broker int32, machine, rack string) Happening {
	return Happening{At: at, Type: "broker_left", Level: "warn", Broker: broker, Machine: machine, Rack: rack}
}

func back(at int64, broker int32) Happening {
	return Happening{At: at, Type: "broker_joined", Level: "info", Broker: broker}
}

func check(t *testing.T, name string, got Window, from, to int64) {
	t.Helper()
	if got != (Window{from, to}) {
		t.Errorf("%s: window -%d min to -%d min, want -%d to -%d", name, (noon-got.From)/mn, (noon-got.To)/mn, (noon-from)/mn, (noon-to)/mn)
	}
}

func TestMomentCauses(t *testing.T) {
	at := noon - 10*hr
	one := Causes([]Happening{left(at, 7, "m1", "r1"), back(at+46*mn, 7), {At: at, Type: "partition_offline", Broker: -1, Subject: "o/0"}}, nil)
	if len(one) != 1 || one[0].Kind != CauseBrokers || one[0].End != at+46*mn || one[0].Machine != "m1" {
		t.Fatalf("one broker: %+v", one)
	}
	var hs []Happening
	for i := range int32(4) {
		hs = append(hs, left(at+int64(i)*20_000, i+1, "m1", "r1"))
	}
	hs = append(hs, back(at+10*mn, 1), left(at, 9, "m9", "r2"))
	four := Causes(hs, nil)
	if len(four) != 2 || !slices.Equal(four[0].Brokers, []int32{1, 2, 3, 4}) || four[0].Machine != "m1" || four[0].End != 0 {
		t.Fatalf("a machine of four, one broker elsewhere: %+v", four)
	}
	rack := Causes([]Happening{left(at, 1, "m1", "r1"), left(at+mn, 2, "m2", "r1")}, nil)
	if len(rack) != 1 || rack[0].Machine != "" || rack[0].Rack != "r1" {
		t.Errorf("a rack: %+v", rack)
	}
	if apart := Causes([]Happening{left(at, 1, "m1", "r1"), left(at+3*mn, 2, "m1", "r1")}, nil); len(apart) != 2 {
		t.Errorf("three minutes apart: %+v", apart)
	}
	disk := Causes([]Happening{
		{At: at, Type: "log_dir_offline", Level: "severe", Broker: 3, Dir: "/d1"},
		{At: at + 1000, Type: "partition_offline", Level: "severe", Broker: -1, Subject: "o/0"},
		{At: at + 5*mn, Type: "log_dir_online", Broker: 3, Dir: "/d1"},
	}, nil)
	if len(disk) != 1 || disk[0].Kind != CauseDisk || disk[0].Dir != "/d1" || disk[0].End != at+5*mn {
		t.Errorf("disk: %+v", disk)
	}
	off := Causes([]Happening{
		{At: at, Type: "partition_offline", Level: "severe", Broker: -1, Subject: "o/0"},
		{At: at + 1000, Type: "partition_offline", Level: "severe", Broker: -1, Subject: "o/1"},
		{At: at + mn, Type: "partition_online", Broker: -1, Subject: "o/0"},
		{At: at + 2*mn, Type: "partition_online", Broker: -1, Subject: "o/1"},
	}, nil)
	if len(off) != 1 || off[0].Kind != CausePartitions || off[0].End != at+2*mn {
		t.Errorf("partitions: %+v", off)
	}
	expected := left(at, 1, "m1", "r1")
	expected.Expected = true
	if got := Causes([]Happening{expected}, nil); len(got) != 0 {
		t.Errorf("an expected departure: %+v", got)
	}
	alone := Causes(nil, []Alert{{ID: 5, Level: "severe", From: at, To: at + 20*mn}, {ID: 6, Root: 5, Level: "severe", From: at}, {ID: 7, Level: "warn", From: at}})
	if len(alone) != 1 || alone[0].Kind != CauseAlert || !slices.Equal(alone[0].Episodes, []int64{5}) || alone[0].Alerts != 1 || alone[0].End != at+20*mn {
		t.Errorf("an alert alone: %+v", alone)
	}
	if got := Causes(nil, nil); len(got) != 0 {
		t.Errorf("nothing: %+v", got)
	}
}

func TestMomentChoose(t *testing.T) {
	at := noon - 10*hr
	causes := []Cause{
		{Kind: CauseBrokers, At: at, End: at + 46*mn, Level: "severe", Alerts: 2},
		{Kind: CauseBrokers, At: at + 2*hr, End: at + 2*hr + mn, Level: "warn", Alerts: 9},
		{Kind: CauseBrokers, At: at + 4*hr, End: at + 4*hr + mn, Level: "severe", Alerts: 1},
	}
	c, w, ok := Choose(causes, day(), noon, 0)
	if !ok || c == nil || c.At != at {
		t.Fatalf("the worst: %+v %v", c, ok)
	}
	// 35 min before, 90 min at least, taken before.
	check(t, "46 min down", w, at-35*mn, at+78*mn)

	if c, _, _ = Choose(causes, day(), noon, at+2*hr+10*mn); c == nil || c.At != at+2*hr {
		t.Errorf("asked at 10 min: %+v", c)
	}
	c, w, ok = Choose(causes, day(), noon, at+2*hr+20*mn)
	if !ok || c != nil {
		t.Errorf("asked at 20 min: %+v %v", c, ok)
	}
	check(t, "asked, no cause", w, at+2*hr+52*mn-90*mn, at+2*hr+52*mn)

	if _, _, ok = Choose(nil, day(), noon, 0); ok {
		t.Error("nothing to show")
	}
	_, w, _ = Choose([]Cause{{At: noon - 3*mn}}, day(), noon, 0)
	check(t, "down for 3 min", w, noon-90*mn, noon)
	_, w, _ = Choose([]Cause{{At: at, End: at + 5*hr}}, day(), noon, 0)
	check(t, "back after 5 h", w, at-35*mn, at+115*mn)
	hour := Window{noon - hr, noon}
	_, w, _ = Choose([]Cause{{At: noon - 20*mn}}, hour, noon, 0)
	check(t, "period of 1 h", w, hour.From, hour.To)
	four := Window{noon - 4*hr, noon}
	_, w, _ = Choose([]Cause{{At: noon - 3*hr}}, four, noon, 0)
	check(t, "period of 4 h", w, noon-215*mn, noon-119*mn)
}

// An expected departure is no cause, so it does not explain a partition offline either: that one is never expected.
func TestMomentExpectedDepartureHidesNothing(t *testing.T) {
	at := noon - 10*hr
	gone := left(at, 3, "m3", "r1")
	gone.Expected = true
	disk := Happening{At: at, Type: "log_dir_offline", Broker: 4, Dir: "/d1", Expected: true}
	got := Causes([]Happening{gone, disk, {At: at + mn, Type: "partition_offline", Level: "severe", Broker: -1, Subject: "o/0"}}, nil)
	if len(got) != 1 || got[0].Kind != CausePartitions {
		t.Errorf("behind an expected departure: %+v", got)
	}
}

// A rack is grouped before the two minutes cut it: another rack that left first does not split it.
func TestMomentPlaceBeforeTime(t *testing.T) {
	at := noon - 10*hr
	hs := []Happening{left(at, 1, "m1", "ra")}
	for i := range int32(4) {
		hs = append(hs, left(at+110_000+int64(i)*7_000, 11+i, "m11", "rb"))
	}
	got := Causes(hs, nil)
	if len(got) != 2 || got[0].Rack != "ra" || got[1].Rack != "rb" || len(got[1].Brokers) != 4 {
		t.Errorf("two racks: %+v", got)
	}
}

// manyOffline is 100 000 partitions offline without a broker to explain it, then back.
func manyOffline() []Happening {
	const n = 100_000
	at := noon - 10*hr
	hs := make([]Happening, 0, 2*n)
	for i := range n {
		hs = append(hs, Happening{At: at, Type: "partition_offline", Level: "severe", Broker: -1, Subject: "o/" + strconv.Itoa(i)})
	}
	for i := range n {
		hs = append(hs, Happening{At: at + mn, Type: "partition_online", Broker: -1, Subject: "o/" + strconv.Itoa(i)})
	}
	return hs
}

// The returns are indexed once: a search of the whole list for each partition would not end here.
func TestMomentManyPartitions(t *testing.T) {
	got := Causes(manyOffline(), nil)
	if len(got) != 1 || len(got[0].Subjects) != 100_000 || got[0].End != noon-10*hr+mn {
		t.Errorf("%d causes", len(got))
	}
}

func BenchmarkMomentCauses200k(b *testing.B) {
	hs := manyOffline()
	for b.Loop() {
		Causes(hs, nil)
	}
}

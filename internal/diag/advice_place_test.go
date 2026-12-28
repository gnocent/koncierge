package diag

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"koncierge/internal/source"
)

// placeSaid writes the codes and the answer to "can it stop?": "only_copy read_only | unknown_stop:1".
func placeSaid(f PlaceStopFacts) string {
	all, calm, n := placeStop(f)
	_, said := keep(all)
	out := []string{}
	for _, a := range said {
		out = append(out, a.Code)
	}
	if calm != "" {
		if n != nil {
			calm += ":" + strconv.Itoa(*n)
		}
		out = append(out, "| "+calm)
	}
	return strings.Join(out, " ")
}

func TestPlaceStopCalm(t *testing.T) {
	sound := func() PlaceStopFacts {
		return PlaceStopFacts{Brokers: []MapBroker{{ID: 1, Host: "h1"}, {ID: 2, Host: "h2"}},
			Exposure: &Exposure{Quorum: &QuorumLeft{Voters: 3, Kept: 2, Need: 2}}}
	}
	for _, c := range []struct {
		name, want string
		change     func(*PlaceStopFacts)
	}{
		{"everything read", "| can_stop", func(*PlaceStopFacts) {}},
		{"no quorum", "| can_stop", func(f *PlaceStopFacts) { f.Exposure.Quorum = nil }},
		{"offline before", "| no_more:3", func(f *PlaceStopFacts) { f.Exposure.OfflineBefore = 3 }},
		{"offline added", "only_copy", func(f *PlaceStopFacts) { f.Exposure.OfflineAdded = 1 }},
		{"read only", "read_only", func(f *PlaceStopFacts) { f.Exposure.UnderMinISRAdded = 2 }},
		{"quorum lost by the stop", "quorum", func(f *PlaceStopFacts) { f.Exposure.Quorum.Kept = 1 }},
		{"voters of unknown place", "| unknown_stop", func(f *PlaceStopFacts) { f.Exposure.Quorum.Kept, f.Exposure.Quorum.Unknown = 1, 1 }},
		{"quorum unread", "| unknown_stop", func(f *PlaceStopFacts) { f.Exposure.QuorumUnread = true }},
		{"minimum unread", "| unknown_stop", func(f *PlaceStopFacts) { f.Exposure.MinUnknown = 1 }},
		{"topics unread", "| unknown_stop", func(f *PlaceStopFacts) { f.Exposure.TopicsUnread = 1 }},
		{"effect not read", "| unknown_stop", func(f *PlaceStopFacts) { f.Exposure = nil }},
		{"reading incomplete", "| unknown_stop", func(f *PlaceStopFacts) { f.Incomplete, f.Exposure.OfflineBefore = true, 3 }},
		{"a broker unread", "check_host | unknown_stop:1", func(f *PlaceStopFacts) { f.Brokers[1].StaleSince = 5 }},
		{"a broker lost", "restart", func(f *PlaceStopFacts) { f.Brokers[1].Lost = true }},
		{"copies late", "late_copies", func(f *PlaceStopFacts) { f.Brokers[1].OutOfISR = 4 }},
		{"quorum of the cluster lost", "", func(f *PlaceStopFacts) { f.QuorumLost = true }},
	} {
		f := sound()
		c.change(&f)
		if got := placeSaid(f); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestPlaceStopParameters(t *testing.T) {
	f := PlaceStopFacts{
		Brokers: []MapBroker{{ID: 1, Host: "h1", Lost: true}, {ID: 2, Host: "h2", Port: 9092, StaleSince: 7, OutOfISR: 1},
			{ID: 3, Host: "h3", OutOfISR: 2}},
		Away:     &AwayBroker{ID: 5, Rack: "c"},
		Exposure: &Exposure{OfflineAdded: 4, UnderMinISRAdded: 2},
		Stop:     StopDetail{Topic: "x", Partitions: 3, Topics: 2, Alone: true},
	}
	all, _, _ := placeStop(f)
	want := []string{
		`{"code":"restart","brokers":[1],"host":"h1"}`,
		`{"code":"late_copies","replicas":3}`,
		`{"code":"only_copy","topic":"x","topics":2,"alone":true,"wait":5,"rack":"c","n":3}`,
		`{"code":"read_only","wait":5,"rack":"c","n":2}`,
		`{"code":"check_host","since":7,"host":"h2","port":9092,"broker":2,"out_of_isr":1}`,
	}
	if len(all) != len(want) {
		t.Fatalf("%+v", all)
	}
	for i, j := range all {
		if got, _ := json.Marshal(j.Advice); string(got) != want[i] {
			t.Errorf("%s\nwant %s", got, want[i])
		}
	}
	if all[len(all)-1].level != StateWarn || all[0].level != StateBad {
		t.Errorf("levels: %+v", all)
	}
}

func TestExposeAllStops(t *testing.T) {
	in := exposureInput(
		source.Partition{ID: 0, Leader: 0, Replicas: []int32{0}, ISR: []int32{0}},
		source.Partition{ID: 1, Leader: 0, Replicas: []int32{0}, ISR: []int32{0}},
		source.Partition{ID: 2, Leader: 1, Replicas: []int32{1, 2}, ISR: []int32{1}},
	)
	in.Topology.Topics = append(in.Topology.Topics,
		source.Topic{Name: "s", MinISR: 1, Partitions: []source.Partition{{ID: 0, Leader: 0, Replicas: []int32{0, 1}, ISR: []int32{0}}}})
	stops := ExposeAll(in).Stops
	a := stops[PlaceKey{ScopeRack, "a"}]
	if a.Topic != "t" || a.Partitions != 2 || a.Topics != 2 || !a.Alone || a.LateFrom != nil {
		t.Errorf("rack a: %+v", a)
	}
	if b := stops[PlaceKey{ScopeRack, "b"}]; b.LateFrom == nil || *b.LateFrom != 0 {
		t.Errorf("rack b: %+v", b)
	}
	if c := stops[PlaceKey{ScopeRack, "c"}]; c.LateFrom == nil || *c.LateFrom != 1 {
		t.Errorf("rack c: %+v", c)
	}
	in.Topology.Topics = in.Topology.Topics[1:]
	if a := ExposeAll(in).Stops[PlaceKey{ScopeRack, "a"}]; a.Topic != "s" || a.Alone {
		t.Errorf("a copy elsewhere: %+v", a)
	}
}

// A place whose broker stands out: its move is quiet only with the processor read, and nothing is moved or elected on an
// incomplete reading.
func TestPlaceAdviceReserves(t *testing.T) {
	said := func(set func(*PlaceAdviceFacts)) string {
		c := adviceBroker(3)
		c.partition(2).Leader = 2 // broker 5 should lead it
		f := PlaceAdviceFacts{
			PlaceStopFacts: PlaceStopFacts{Brokers: []MapBroker{{ID: 3, Replicas: 2}, {ID: 5, Replicas: 3}}},
			Level:          Level{State: LevelOK}, BrokerUneven: map[int32]map[string]float64{3: {"bytes_in": 9}},
			Written: c.f.Written, Weight: c.f.Weight, Size: c.f.Size,
		}
		set(&f)
		_, a := PlaceAdvice(c.in, f)
		out, _ := json.Marshal(a)
		return string(out)
	}
	for _, tc := range []struct {
		name       string
		set        func(*PlaceAdviceFacts)
		move, away bool
	}{
		{"read", func(*PlaceAdviceFacts) {}, true, true},
		{"incomplete", func(f *PlaceAdviceFacts) { f.Incomplete = true }, false, false},
	} {
		got := said(tc.set)
		if strings.Contains(got, `"move"`) != tc.move || strings.Contains(got, `"leaders_away"`) != tc.away {
			t.Errorf("%s: %s", tc.name, got)
		}
	}
	alone := func(f *PlaceAdviceFacts) { f.Brokers = f.Brokers[:1] }
	c := said(alone)
	if !strings.Contains(c, `"quiet":true`) {
		t.Errorf("a move alone is quiet: %s", c)
	}
	if got := said(func(f *PlaceAdviceFacts) { alone(f); f.CPUUnknown = true }); !strings.Contains(got, `"move"`) || strings.Contains(got, `"quiet"`) {
		t.Errorf("processor unknown: %s", got)
	}
}

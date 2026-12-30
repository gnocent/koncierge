package diag

import (
	"fmt"
	"slices"
	"testing"

	"koncierge/internal/source"
)

func TestTopicStateOf(t *testing.T) {
	age := func(s int64) *Behind { return &Behind{Lo: s * 1000, Hi: s * 1000, Est: s * 1000} }
	row := func(group string, lag, secs int64) GroupLag {
		l := GroupLag{Group: group, Topic: "t", Lag: lag, Rate: 10}
		if secs >= 0 {
			l.Behind = age(secs)
		}
		return l
	}
	live := func(l GroupLag) TopicPair { return TopicPair{GroupLag: l, Live: true, Positioned: true} }
	dead := func(l GroupLag) TopicPair { return TopicPair{GroupLag: l, Positioned: true} }
	deadKnown := func(l GroupLag) TopicPair { return TopicPair{GroupLag: l, Positioned: true, KnownStopped: true} }
	growing := row("g", 100, 30)
	growing.Growing = true
	abandoned := row("old", 100, 12*86400)
	abandoned.Abandoned = true
	share := row("s", 100, 400)
	share.Rate, share.RateUnknown = 0, true
	young := row("y", 100, -1)
	young.Rate, young.RateUnknown = 0, true
	unread := row("s", 0, -1)
	unread.Unreadable, unread.RateUnknown = "refused", true
	assigned := TopicPair{GroupLag: GroupLag{Group: "new", Topic: "t"}, Live: true}
	yes, no := true, false
	for _, c := range []struct {
		name  string
		f     TopicFacts
		state string
		late  bool
		who   string
	}{
		{"offline", TopicFacts{Offline: 1, UnderReplicated: 1}, TopicOffline, false, ""},
		{"under min ISR", TopicFacts{UnderMinISR: 1, UnderReplicated: 1}, TopicUnderMinISR, false, ""},
		{"under replicated", TopicFacts{UnderReplicated: 1}, TopicUnderReplicated, false, ""},
		{"under replicated and late", TopicFacts{UnderReplicated: 1, Pairs: []TopicPair{live(row("g", 100, 300))}}, TopicUnderReplicated, true, "g"},
		{"late", TopicFacts{Pairs: []TopicPair{live(row("a", 0, -1)), live(row("g", 100, 300))}}, TopicLate, true, "g"},
		{"stopped beside a living reader", TopicFacts{Pairs: []TopicPair{live(row("a", 0, -1)), dead(row("g", 100, 9000))}}, TopicOK, false, "a"},
		{"abandoned", TopicFacts{Pairs: []TopicPair{dead(abandoned)}}, TopicAbandoned, true, "old"},
		{"stopped under 5 min", TopicFacts{Pairs: []TopicPair{dead(row("g", 100, 100))}}, TopicWatch, false, "g"},
		{"a minute behind", TopicFacts{Pairs: []TopicPair{live(row("g", 100, 60))}}, TopicWatch, false, "g"},
		{"growing under 5 min", TopicFacts{Pairs: []TopicPair{live(growing)}}, TopicWatch, false, "g"},
		{"share group", TopicFacts{Pairs: []TopicPair{live(share)}}, TopicLate, true, "s"},
		{"silent", TopicFacts{Silent: true, NoReader: &yes}, TopicWatch, false, ""},
		{"readers not all known", TopicFacts{}, TopicUnmeasured, false, ""},
		{"undescribable", TopicFacts{Undescribable: true, NoReader: &no}, TopicUnmeasured, false, ""},
		{"no reader", TopicFacts{NoReader: &yes}, TopicNoReader, false, ""},
		{"nothing wrong", TopicFacts{NoReader: &no}, TopicOK, false, ""},
		{"past, age and members", TopicFacts{Past: true, Pairs: []TopicPair{live(row("g", 100, 300))}}, TopicLate, true, "g"},
		{"past, no members", TopicFacts{Past: true, Pairs: []TopicPair{dead(row("g", 100, 9000))}}, TopicOK, false, ""},
		{"past, known stopped", TopicFacts{Past: true, Pairs: []TopicPair{deadKnown(row("g", 100, 9000))}}, TopicAbandoned, true, "g"},
		{"past, known stopped beside a living reader", TopicFacts{Past: true, Pairs: []TopicPair{live(row("a", 0, -1)), deadKnown(row("g", 100, 9000))}}, TopicOK, false, ""},
		{"past, known stopped, no age", TopicFacts{Past: true, Pairs: []TopicPair{deadKnown(row("g", 100, -1))}}, TopicUnmeasured, false, "g"},
		{"living reader, lag not read", TopicFacts{NoReader: &no, Pairs: []TopicPair{live(unread)}}, TopicUnmeasured, false, ""},
		{"living reader without a position", TopicFacts{NoReader: &no, Pairs: []TopicPair{assigned}}, TopicUnmeasured, false, ""},
		{"an unmeasured reader beside a late one", TopicFacts{Pairs: []TopicPair{assigned, live(row("g", 100, 300))}}, TopicLate, true, "g"},
		{"unread, neither age nor rate", TopicFacts{NoReader: &no, Pairs: []TopicPair{live(young)}}, TopicUnmeasured, false, "y"},
		{"past, unread without age", TopicFacts{Past: true, Pairs: []TopicPair{live(row("g", 100, -1))}}, TopicUnmeasured, false, "g"},
	} {
		got := TopicStateOf(c.f)
		who := ""
		if got.Reader != nil {
			who = got.Reader.Group
		}
		if got.State != c.state || got.Late != c.late || who != c.who {
			t.Errorf("%s: %s late=%v reader=%q, want %s late=%v reader=%q", c.name, got.State, got.Late, who, c.state, c.late, c.who)
		}
	}
}

// A group that assigns its partitions itself and runs is a living reader, as one with members or with an assignment only.
func TestTopicPairs(t *testing.T) {
	in := Input{
		Topology: &source.Topology{Groups: []source.Group{
			{Name: "manual", State: "Empty"},
			{Name: "stopped", State: "Empty"},
			{Name: "new", State: "Stable", Members: []source.Member{{Assigned: map[string][]int32{"t": {0}}}}},
		}},
		Manual: map[string]Activity{"manual": {State: ActivityActive}},
		Lags:   []GroupLag{{Group: "manual", Topic: "t"}, {Group: "stopped", Topic: "t"}},
	}
	var live []string
	for _, p := range TopicPairs(in)["t"] {
		if p.Live {
			live = append(live, p.Group)
		}
	}
	slices.Sort(live)
	if want := []string{"manual", "new"}; !slices.Equal(live, want) {
		t.Errorf("living readers %v, want %v", live, want)
	}
}

// At a past date, a group without member is stopped only when its protocol type was recorded.
func TestTopicPairsInThePast(t *testing.T) {
	in := Input{
		Past: true,
		Topology: &source.Topology{Groups: []source.Group{
			{Name: "bare", State: "Empty"},
			{Name: "typed", State: "Empty", ProtocolType: "consumer"},
		}},
		Lags: []GroupLag{{Group: "typed", Topic: "t"}, {Group: "bare", Topic: "t"}},
	}
	got := map[string]bool{}
	for _, p := range TopicPairs(in)["t"] {
		got[p.Group] = p.KnownStopped
	}
	if !got["typed"] || got["bare"] {
		t.Errorf("known stopped: %v", got)
	}
}

func TestFamilyFactsOfAKnownStoppedGroupInThePast(t *testing.T) {
	stopped := FamilyTopic{Pairs: []TopicPair{{GroupLag: GroupLag{Group: "g"}, Positioned: true, KnownStopped: true}}}
	if r := FamilyFactsOf([]FamilyTopic{stopped}, true).Readers[0]; !r.Stopped {
		t.Errorf("known stopped: %+v", r)
	}
	stopped.Pairs[0].KnownStopped = false
	if r := FamilyFactsOf([]FamilyTopic{stopped}, true).Readers[0]; r.Stopped {
		t.Errorf("not known: %+v", r)
	}
}

func TestFamilyStateIsItsWorstTopic(t *testing.T) {
	topic := func(state string, late bool, team string, pairs ...TopicPair) FamilyTopic {
		s := TopicStatus{State: state, Late: late}
		for _, p := range pairs {
			if late {
				s.Bad = append(s.Bad, p.Group)
			}
		}
		return FamilyTopic{Status: s, Team: team, Pairs: pairs}
	}
	for _, c := range []struct {
		name   string
		states []string
		want   string
	}{
		{"all without a reader", []string{TopicNoReader, TopicNoReader}, TopicNoReader},
		{"one in two without a reader", []string{TopicNoReader, TopicOK}, TopicOK},
		{"without a reader or a measure", []string{TopicNoReader, TopicUnmeasured}, TopicUnmeasured},
		{"all unmeasured", []string{TopicUnmeasured}, TopicUnmeasured},
		{"unmeasured beside a fine one", []string{TopicUnmeasured, TopicOK}, TopicOK},
		{"mixed", []string{TopicOK, TopicWatch, TopicLate, TopicNoReader}, TopicLate},
		{"replication first", []string{TopicLate, TopicUnderReplicated}, TopicUnderReplicated},
	} {
		var list []FamilyTopic
		for _, s := range c.states {
			list = append(list, topic(s, false, ""))
		}
		got := FamilyFactsOf(list, false)
		if got.TopicState != c.want {
			t.Errorf("%s: %s, want %s", c.name, got.TopicState, c.want)
		}
	}

	pair := func(group string, rate float64, secs int64, live bool) TopicPair {
		l := GroupLag{Group: group, Rate: rate, Behind: &Behind{Est: secs * 1000}}
		return TopicPair{GroupLag: l, Live: live, Positioned: true}
	}
	list := []FamilyTopic{
		topic(TopicOK, false, "a", pair("fast", 50, 0, true), pair("g1", 1, 0, true), pair("g2", 2, 0, true), pair("g3", 3, 0, true), pair("g4", 4, 0, true)),
		topic(TopicOK, false, "a", pair("fast", 50, 7, true), pair("stopped", 0, 9, false)),
		topic(TopicLate, true, "a", pair("late", 5, 600, true)),
	}
	got := FamilyFactsOf(list, false)
	var names []string
	for _, r := range got.Readers {
		names = append(names, r.Group)
	}
	if want := []string{"late", "fast", "g4", "g3", "g2", "g1"}; !slices.Equal(names, want) {
		t.Fatalf("readers %v, want %v", names, want)
	}
	if f := got.Readers[1]; f.Rate == nil || *f.Rate != 100 || f.RatePartial || f.Age == nil || *f.Age != 7 || f.Stopped {
		t.Errorf("fast: %+v", f)
	}
	if got.Late != 1 || got.States[TopicOK] != 2 || got.States[TopicLate] != 1 || got.Team != "a" || got.Teams != 1 {
		t.Errorf("%+v", got)
	}
	list[0].Team = "b"
	if got := FamilyFactsOf(list, false); got.Team != "" || got.Teams != 2 {
		t.Errorf("two teams: %q %d", got.Team, got.Teams)
	}
	list[0].Team = ""
	if got := FamilyFactsOf(list, false); got.Team != "" || got.Teams != 1 {
		t.Errorf("one team and a topic without: %q %d", got.Team, got.Teams)
	}
}

// A speed that nothing measured is not 0, and an age of 0 does not stand for a reader that is late by an age nobody knows.
func TestFamilyReaderSaysWhatIsNotMeasured(t *testing.T) {
	pair := func(group string, l GroupLag) TopicPair {
		l.Group = group
		return TopicPair{GroupLag: l, Live: true, Positioned: true}
	}
	current := GroupLag{Rate: 4, Behind: &Behind{}}
	late := GroupLag{Lag: 10, RateUnknown: true}
	fam := func(pairs ...TopicPair) FamilyReader {
		var list []FamilyTopic
		for _, p := range pairs {
			list = append(list, FamilyTopic{Pairs: []TopicPair{p}})
		}
		return FamilyFactsOf(list, false).Readers[0]
	}
	if r := fam(pair("g", current), pair("g", late)); r.Age != nil || r.Rate == nil || *r.Rate != 4 || !r.RatePartial {
		t.Errorf("one topic measured: %+v", r)
	}
	if r := fam(pair("g", late)); r.Rate != nil || !r.RatePartial {
		t.Errorf("no speed: %+v", r)
	}
	if r := fam(TopicPair{GroupLag: GroupLag{Group: "new"}, Live: true}); r.Rate != nil || !r.RatePartial {
		t.Errorf("no position: %+v", r)
	}
}

// The worst age and the late readers of a family are counted on all its readers, those cut off the list included.
func TestFamilyWorstAgeComesBeforeTheCut(t *testing.T) {
	var list []FamilyTopic
	add := func(group string, rate float64, secs int64, live bool) {
		l := GroupLag{Group: group, Rate: rate, Behind: &Behind{Est: secs * 1000}}
		list = append(list, FamilyTopic{Status: TopicStatus{State: TopicLate, Bad: []string{group}}, Pairs: []TopicPair{{GroupLag: l, Live: live, Positioned: true}}})
	}
	for i := range 7 {
		add(fmt.Sprintf("g%d", i), float64(10+i), 720, true)
	}
	add("blocked", 0, 259200, true)
	add("gone", 0, 1000000, false)
	got := FamilyFactsOf(list, false)
	if got.OldestAge == nil || *got.OldestAge != 259200 || got.LiveReaders != 8 || got.LateReaders != 8 || got.AgeUnknown {
		t.Errorf("%+v", got)
	}
	if got.Readers[0].Group != "gone" || got.Readers[1].Group != "blocked" {
		t.Errorf("the worst are named first: %+v", got.Readers)
	}
	// Alone, a stopped reader gives the age.
	if got := FamilyFactsOf(list[len(list)-1:], false); got.OldestAge == nil || *got.OldestAge != 1000000 || got.LiveReaders != 0 {
		t.Errorf("stopped alone: %+v", got)
	}
}

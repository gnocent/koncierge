package diag

import (
	"cmp"
	"math"
	"slices"
)

// States of a topic, the first true one in this order; what is read late counts, where the level of a topic ignores it.
const (
	TopicOffline         = "offline"
	TopicUnderMinISR     = "under_min_isr"
	TopicUnderReplicated = "under_replicated"
	TopicLate            = "late"      // a living reader is to treat
	TopicAbandoned       = "abandoned" // no living reader, and a stopped one is to treat
	TopicWatch           = "watch"
	TopicUnmeasured      = "unmeasured"
	TopicNoReader        = "no_reader"
	TopicOK              = "ok"
)

// TopicStates lists the states, the worst first.
var TopicStates = []string{TopicOffline, TopicUnderMinISR, TopicUnderReplicated, TopicLate, TopicAbandoned, TopicWatch,
	TopicUnmeasured, TopicNoReader, TopicOK}

// TopicPair is one group that reads a topic, or did.
type TopicPair struct {
	GroupLag
	// Live says that the group has someone reading (GroupReads).
	Live bool
	// Positioned says that GroupLag is a position; without one, only an assignment tells that the group reads.
	Positioned bool
	// KnownStopped says that the group is known to be stopped (Input.knownStopped): at a past date, one with members or a
	// protocol type then, and nobody reading.
	KnownStopped bool
}

// TopicPairs gives the readers of every topic: the positions, and the members that have partitions without one.
func TopicPairs(in Input) map[string][]TopicPair {
	out := map[string][]TopicPair{}
	seen := map[[2]string]bool{}
	for _, l := range in.Lags {
		out[l.Topic] = append(out[l.Topic], TopicPair{GroupLag: l, Live: in.reads(l.Group), Positioned: true, KnownStopped: in.knownStopped(l.Group)})
		seen[[2]string{l.Group, l.Topic}] = true
	}
	for _, g := range in.Topology.Groups {
		for _, m := range g.Members {
			for topic := range m.Assigned {
				if k := [2]string{g.Name, topic}; !seen[k] {
					seen[k] = true
					out[topic] = append(out[topic], TopicPair{GroupLag: GroupLag{Group: g.Name, Topic: topic}, Live: true})
				}
			}
		}
	}
	return out
}

// TopicFacts is what the state of one topic rests on.
type TopicFacts struct {
	Offline, UnderMinISR, UnderReplicated int // partitions
	Undescribable                         bool
	Silent                                bool // SilentTopics names it
	// NoReader is what NoReaderTopics says of it; nil when the readers are not all known.
	NoReader *bool
	// Past is a date in the past: only the groups that had members, or are known to be stopped, are judged, on the ages known then.
	Past  bool
	Pairs []TopicPair
}

// TopicReaderWorst is the reader of a topic that is the worst off, the living ones first.
type TopicReaderWorst struct {
	Group string `json:"group"`
	// Age is the age of its oldest unread message, in whole seconds; absent when not known.
	Age     *float64 `json:"age_s,omitempty"`
	Lag     int64    `json:"lag"`
	Stopped bool     `json:"stopped,omitempty"`
}

// TopicStatus is the state of one topic and what it says of its readers.
type TopicStatus struct {
	State string
	// Late says that it is read late, whatever State: a replication state goes before.
	Late        bool
	Reader      *TopicReaderWorst
	LiveReaders int
	// Groups are all its readers, Bad those that make it Late, Stopped those with a position and nobody reading.
	Groups, Bad, Stopped []string
}

// TopicStateOf is the one rule of the state of a topic, for the list and for the topic itself.
func TopicStateOf(f TopicFacts) TopicStatus {
	var out TopicStatus
	for _, p := range f.Pairs {
		out.Groups = append(out.Groups, p.Group)
		if p.Live {
			out.LiveReaders++
		} else if p.Positioned && (!f.Past || p.KnownStopped) {
			out.Stopped = append(out.Stopped, p.Group)
		}
	}
	living := out.LiveReaders > 0
	watch, undated := f.Silent, false
	blind := false // a living reader of which nothing is measured: nothing says it is on time
	worstRank := 0
	for _, p := range f.Pairs {
		unaged := p.Behind == nil && p.Lag > 0
		undated = undated || unaged && (f.Past || p.RateUnknown && p.Positioned && p.Unreadable == "" && (p.Live || !living))
		blind = blind || p.Live && (!p.Positioned || p.Unreadable != "")
		// A stopped reader does not count beside a living one; at a past date a group without members nor protocol type is not known to have read.
		if !p.Positioned || p.Unreadable != "" || !p.Live && (living || f.Past && !p.KnownStopped) || f.Past && p.Behind == nil && !unaged {
			continue
		}
		l, st := p.GroupLag, ""
		l.Abandoned = false // left out of the color of the flow, not of its topic
		var age *float64
		if !f.Past || !unaged {
			age, st = judge(l, p.Live)
		}
		if age != nil {
			whole := math.Round(*age) // no screen shows more
			age = &whole
		}
		switch st {
		case StateBad:
			out.Bad = append(out.Bad, p.Group)
		case StateWarn:
			watch = true
		}
		r := &TopicReaderWorst{Group: p.Group, Age: age, Lag: p.Lag, Stopped: !p.Live}
		if w, rank := out.Reader, healthRank(st); w == nil || cmp.Or(cmp.Compare(rank, worstRank),
			cmp.Compare(ageOrNone(w.Age), ageOrNone(r.Age)), cmp.Compare(w.Lag, r.Lag), cmp.Compare(r.Group, w.Group)) < 0 {
			out.Reader, worstRank = r, rank
		}
	}
	slices.Sort(out.Bad)
	out.Late = len(out.Bad) > 0
	switch {
	case f.Offline > 0:
		out.State = TopicOffline
	case f.UnderMinISR > 0:
		out.State = TopicUnderMinISR
	case f.UnderReplicated > 0:
		out.State = TopicUnderReplicated
	case f.Undescribable:
		out.State = TopicUnmeasured
	case out.Late && living:
		out.State = TopicLate
	case out.Late:
		out.State = TopicAbandoned
	case watch:
		out.State = TopicWatch
	case undated || blind || len(f.Pairs) == 0 && f.NoReader == nil:
		out.State = TopicUnmeasured
	case f.NoReader != nil && *f.NoReader:
		out.State = TopicNoReader
	default:
		out.State = TopicOK
	}
	return out
}

func ageOrNone(age *float64) float64 {
	if age == nil {
		return -1
	}
	return *age
}

// familyReadersNamed bounds the readers that a family names.
const familyReadersNamed = 6

// familyLateAfterS is the age from which a reader is late, in seconds.
const familyLateAfterS = 300

// FamilyTopic is one topic of a family: its state, its readers and the team that owns it ("" for none).
type FamilyTopic struct {
	Status TopicStatus
	Pairs  []TopicPair
	Team   string
	// Unrated says that what is produced into it is not measured.
	Unrated bool
	// MeansKnown says that the mean sizes of the topics are known at all; Mean is that of this one, absent when it has none.
	MeansKnown bool
	Mean       *float64
}

// FamilyReader is one group that reads topics of a family.
type FamilyReader struct {
	Group string `json:"group"`
	// Rate is what it reads of the topics of the family, msg/s; absent when measured on none. RatePartial says
	// that some are not measured: Rate is then a floor.
	Rate        *float64 `json:"rate,omitempty"`
	RatePartial bool     `json:"rate_partial,omitempty"`
	// BytesRate is Rate in bytes/s, an estimate (the rate of each topic times its mean size); absent when no mean size is known,
	// BytesPartial saying that a topic not measured, or with no mean size, is not counted.
	BytesRate    *float64 `json:"bytes_rate,omitempty"`
	BytesPartial bool     `json:"bytes_partial,omitempty"`
	// Age is the age of its oldest unread message over those topics, in whole seconds; absent when not known.
	Age     *float64 `json:"age_s,omitempty"`
	Stopped bool     `json:"stopped,omitempty"`

	bytes bytesSum
}

// FamilyFacts is what a family says beside its sums: the states of its topics, who reads them and whose they are.
type FamilyFacts struct {
	TopicState string         `json:"topic_state"`
	States     map[string]int `json:"states"`
	// Late counts the topics read late, whatever their state.
	Late int `json:"late"`
	// Readers are six at most, those that make a topic late first, the longest behind ahead, then the fastest.
	Readers []FamilyReader `json:"readers"`
	// The four below are counted on all the readers, before the cut. OldestAge is the worst age among the living
	// ones, among the stopped ones when none lives; absent when no age is known. AgeUnknown: a living one has none.
	LiveReaders int      `json:"live_readers"`
	LateReaders int      `json:"late_readers"`
	OldestAge   *float64 `json:"oldest_age_s,omitempty"`
	AgeUnknown  bool     `json:"age_unknown,omitempty"`
	// Team is the one that owns every topic; Teams how many own some.
	Team  string `json:"team,omitempty"`
	Teams int    `json:"teams"`
	// RatePartial says that some topic is not measured: the rate of the family is then a floor, and absent when
	// Rated is false. ReadPartial says that what some reader reads is not measured: `read` is a floor.
	RatePartial bool `json:"rate_partial,omitempty"`
	ReadPartial bool `json:"read_partial,omitempty"`
	Rated       bool `json:"-"`
}

// FamilyFactsOf sums the states of the topics of a family; past is a date in the past, where a group is stopped only
// when it is known to be (TopicPair.KnownStopped).
func FamilyFactsOf(topics []FamilyTopic, past bool) FamilyFacts {
	out := FamilyFacts{States: map[string]int{}, Readers: []FamilyReader{}}
	readers := map[string]*FamilyReader{}
	bad, teams, owned := map[string]bool{}, map[string]bool{}, 0
	undated := map[string]bool{}
	for _, t := range topics {
		out.States[t.Status.State]++
		if t.Unrated {
			out.RatePartial = true
		} else {
			out.Rated = true
		}
		if t.Status.Late {
			out.Late++
		}
		if t.Team != "" {
			teams[t.Team] = true
			owned++
		}
		for _, g := range t.Status.Bad {
			bad[g] = true
		}
		for _, p := range t.Pairs {
			r := readers[p.Group]
			if r == nil {
				r = &FamilyReader{Group: p.Group, Stopped: !p.Live && (!past || p.KnownStopped)}
				readers[p.Group] = r
			}
			if p.Positioned && !p.RateUnknown {
				if r.Rate == nil {
					r.Rate = new(float64)
				}
				*r.Rate += p.Rate
				mean := 0.0
				if t.Mean != nil {
					mean = *t.Mean
				}
				r.bytes.addSized(t.MeansKnown, mean, t.Mean != nil, p.Rate)
			} else {
				r.RatePartial, out.ReadPartial = true, true
				if t.MeansKnown {
					r.bytes.seen, r.bytes.partial = true, true
				}
			}
			switch {
			case !p.Positioned || p.Unreadable != "" || p.Behind == nil && p.Lag > 0:
				undated[p.Group] = true
			case p.Behind != nil:
				if age := math.Round(float64(p.Behind.Age()) / 1000); age > ageOrNone(r.Age) {
					r.Age = &age
				}
			}
		}
	}
	out.Teams = len(teams)
	if len(teams) == 1 && owned == len(topics) {
		for name := range teams {
			out.Team = name
		}
	}
	for _, r := range readers {
		// As tally.delay: a reader late by an age nobody knows is not up to date.
		if r.Age != nil && *r.Age == 0 && undated[r.Group] {
			r.Age = nil
		}
		r.BytesRate, r.BytesPartial = r.bytes.value()
		out.Readers = append(out.Readers, *r)
		if !r.Stopped {
			out.LiveReaders++
			out.AgeUnknown = out.AgeUnknown || r.Age == nil
			if ageOrNone(r.Age) >= familyLateAfterS {
				out.LateReaders++
			}
		}
	}
	for _, r := range out.Readers {
		if (!r.Stopped || out.LiveReaders == 0) && r.Age != nil && *r.Age > ageOrNone(out.OldestAge) {
			age := *r.Age
			out.OldestAge = &age
		}
	}
	slices.SortFunc(out.Readers, func(a, b FamilyReader) int {
		switch {
		case bad[a.Group] != bad[b.Group] && bad[a.Group]:
			return -1
		case bad[a.Group] != bad[b.Group]:
			return 1
		}
		if bad[a.Group] {
			if d := cmp.Compare(ageOrNone(b.Age), ageOrNone(a.Age)); d != 0 {
				return d
			}
		}
		return cmp.Or(cmp.Compare(ageOrNone(b.Rate), ageOrNone(a.Rate)), cmp.Compare(a.Group, b.Group))
	})
	out.Readers = out.Readers[:min(len(out.Readers), familyReadersNamed)]
	out.TopicState = familyState(out.States, len(topics))
	return out
}

// familyState is the worst of the red and amber states of the topics; without any, a family is read by nobody or
// not measured only when all its topics are.
func familyState(states map[string]int, topics int) string {
	for _, s := range TopicStates {
		if s == TopicUnmeasured {
			break
		}
		if states[s] > 0 {
			return s
		}
	}
	switch {
	case topics > 0 && states[TopicNoReader] == topics:
		return TopicNoReader
	case topics > 0 && states[TopicNoReader]+states[TopicUnmeasured] == topics:
		return TopicUnmeasured
	}
	return TopicOK
}

package clusters

import (
	"cmp"
	"maps"
	"slices"

	"koncierge/internal/diag"
	"koncierge/internal/model"
	"koncierge/internal/source"
)

// What the Teams screen and the teams tool say of each team, computed from a reading already made: no read of the
// cluster, no diagnosis. A figure that is not measured is absent, never 0.

// teamObjectRef names a topic (objTopic) or a group (objGroup).
type teamObjectRef struct {
	Kind string `json:"kind"`
	Name string `json:"name"`
}

// teamWorst is the late group of a team to look at first: one that reads before a stopped one, then the oldest delay.
type teamWorst struct {
	Group   string `json:"group"`
	AgeS    int64  `json:"age_s"`
	Stopped bool   `json:"stopped,omitempty"`
	Level   string `json:"level"`
}

// teamFact is what a team, or what no team owns, has to say beyond its counts.
type teamFact struct {
	Name  string   `json:"-"`
	Bytes *int64   `json:"bytes,omitempty"`
	Rate  *float64 `json:"rate,omitempty"`
	// RatePartial and BytesPartial say that some of its topics are not counted in Rate and Bytes: they are floors.
	RatePartial  bool `json:"rate_partial,omitempty"`
	BytesPartial bool `json:"bytes_partial,omitempty"`
	Late         int  `json:"late"`
	// AgeS is the oldest delay of its late groups, stopped ones included.
	AgeS  *int64     `json:"age_s,omitempty"`
	Worst *teamWorst `json:"worst,omitempty"`
	// LagUnknown counts the groups that have messages to read whose age is not known.
	LagUnknown int `json:"lag_unknown,omitempty"`
	// ReadBy are the other teams whose groups read its topics, ReadsFrom those whose topics its groups read.
	ReadBy    []string `json:"read_by,omitempty"`
	ReadsFrom []string `json:"reads_from,omitempty"`
	// First is the object to start with, for what no team owns only.
	First *teamObjectRef `json:"first,omitempty"`
}

type teamTopicFact struct {
	Name       string   `json:"name"`
	Team       string   `json:"team,omitempty"`
	Partitions int      `json:"partitions"`
	Bytes      *int64   `json:"bytes,omitempty"`
	Rate       *float64 `json:"rate,omitempty"`
	// MeanSize is the mean size of a message, live only: for the bytes beside its rate and what is read of it.
	MeanSize *int64 `json:"mean_size,omitempty"`
}

type teamRead struct {
	Topic string   `json:"topic"`
	Rate  *float64 `json:"rate,omitempty"`
}

type teamGroupFact struct {
	Name string `json:"name"`
	Team string `json:"team,omitempty"`
	// Members is absent when the group was not described.
	Members *int   `json:"members,omitempty"`
	Stopped bool   `json:"stopped,omitempty"`
	Late    bool   `json:"late,omitempty"`
	AgeS    *int64 `json:"age_s,omitempty"`
	// LagUnknown: some pair it has to read is not read, so it is never said up to date.
	LagUnknown bool     `json:"lag_unknown,omitempty"`
	Level      string   `json:"level"`
	Rate       *float64 `json:"rate,omitempty"`
	// RatePartial says that some of its reads are not counted in Rate.
	RatePartial bool       `json:"rate_partial,omitempty"`
	Reads       []teamRead `json:"reads"`
}

// teamSummary is the whole cluster. NoChannel and the principals are not facts of a reading: the caller sets them.
type teamSummary struct {
	Topics             int      `json:"topics"`
	Groups             int      `json:"groups"`
	None               int      `json:"none"`
	NoneTopics         int      `json:"none_topics"`
	NoneGroups         int      `json:"none_groups"`
	LateTeams          int      `json:"late_teams"`
	LentTeams          int      `json:"lent_teams"`
	NoChannel          int      `json:"no_channel"`
	Principals         *int     `json:"principals,omitempty"`
	PrincipalsAttached *int     `json:"principals_attached,omitempty"`
	Rate               *float64 `json:"rate,omitempty"`
	Bytes              *int64   `json:"bytes,omitempty"`
	RatePartial        bool     `json:"rate_partial,omitempty"`
	BytesPartial       bool     `json:"bytes_partial,omitempty"`
}

type teamFacts struct {
	// Teams are in the order of the configuration.
	Teams   []teamFact
	None    teamFact
	Topics  []teamTopicFact
	Groups  []teamGroupFact
	Summary teamSummary
	// ReadsUnknown: some consumer group has positions that are not read, so a topic with no reader may have one.
	ReadsUnknown bool
}

// teamTally is what gathers for one team before it is said.
type teamTally struct {
	fact              teamFact
	topics            []*teamTopicFact
	groups            []string
	readBy, readsFrom map[string]bool
}

// teamFactsOf computes the facts of the teams on a reading. topo is the reading; in holds its lags, rates and manual
// groups, and may be zero; refused are the groups whose positions could not be read; bytes is the size of each topic,
// nil when not kept; lv are the levels served elsewhere.
func teamFactsOf(teams *model.Teams, topo *source.Topology, in diag.Input, refused map[string]string, bytes map[string]int64, lv diag.Levels, live bool) teamFacts {
	by := map[string]*teamTally{}
	for _, name := range append(teams.Names(), "") {
		by[name] = &teamTally{fact: teamFact{Name: name}, readBy: map[string]bool{}, readsFrom: map[string]bool{}}
	}
	out := teamFacts{Topics: []teamTopicFact{}, Groups: []teamGroupFact{}}

	owner := map[string]string{} // of each topic that counts
	for i := range topo.Topics {
		tp := &topo.Topics[i]
		if tp.Internal {
			continue
		}
		f := teamTopicFact{Name: tp.Name, Team: teams.Topic(tp.Name), Partitions: len(tp.Partitions)}
		if size, ok := bytes[tp.Name]; ok {
			f.Bytes = &size
		}
		if rate, ok := in.Rates[tp.Name]; ok && !in.RateUnknown[tp.Name] {
			f.Rate = &rate
		}
		if mean, ok := in.Means[tp.Name]; ok {
			f.MeanSize = &mean
		}
		owner[tp.Name] = f.Team
		out.Topics = append(out.Topics, f)
	}
	for i := range out.Topics {
		f := &out.Topics[i]
		by[f.Team].topics = append(by[f.Team].topics, f)
	}

	lags := map[string][]diag.GroupLag{}
	for _, l := range withoutRefused(in.Lags, refused) {
		lags[l.Group] = append(lags[l.Group], l)
	}
	for i := range topo.Groups {
		g := &topo.Groups[i]
		f := teamGroupFact{Name: g.Name, Team: teams.Group(g.Name), Level: levelOfGroup(lv, g.Name).State, Reads: []teamRead{}}
		if !membersUnknown(g, live) {
			n := len(g.Members)
			f.Members, f.Stopped = &n, diag.KnownStopped(g, in.Manual, in.Past)
		}
		t := by[f.Team]
		// Without a row, nothing says that the group has nothing to read.
		unread := in.Lags == nil || refused[g.Name] != "" || in.ShareNotRead[g.Name] || in.ShareUnreadable[g.Name] != ""
		for _, l := range lags[g.Name] {
			unread = unread || l.Unreadable != "" || (l.Lag > 0 && l.Behind == nil)
			to, known := owner[l.Topic]
			if !known {
				continue
			}
			read := teamRead{Topic: l.Topic}
			if !l.RateUnknown {
				rate := l.Rate
				read.Rate, f.Rate = &rate, addKnown(f.Rate, &rate)
			}
			f.Reads = append(f.Reads, read)
			if to != f.Team && to != "" && f.Team != "" {
				by[to].readBy[f.Team] = true
				t.readsFrom[to] = true
			}
			// What no team owns reads and is read by teams, and is never named as one.
			if to == "" && f.Team != "" {
				by[""].readBy[f.Team] = true
			}
			if f.Team == "" && to != "" {
				by[""].readsFrom[to] = true
			}
		}
		f.RatePartial = f.Rate != nil && slices.ContainsFunc(f.Reads, func(r teamRead) bool { return r.Rate == nil })
		if behind := worstBehindOf(lags[g.Name]); behind != nil {
			age := behind.Age() / 1000
			f.AgeS, f.Late = &age, behind.Age() >= lateAgeMs
		}
		f.LagUnknown = unread
		if f.Late {
			t.late(&f)
		} else if unread {
			t.fact.LagUnknown++
		}
		t.groups = append(t.groups, f.Name)
		out.Groups = append(out.Groups, f)
	}

	out.ReadsUnknown = len(topo.Groups) > 0 && (in.Lags == nil || len(refused) > 0 || len(in.ShareNotRead) > 0 || len(in.ShareUnreadable) > 0)

	s := &out.Summary
	s.Topics, s.Groups = len(out.Topics), len(out.Groups)
	all := make([]*teamTopicFact, len(out.Topics))
	for i := range out.Topics {
		all[i] = &out.Topics[i]
	}
	s.Bytes, s.Rate = sizeAndRate(all, bytes != nil, in.Rates != nil)
	s.BytesPartial, s.RatePartial = partialSums(all, s.Bytes, s.Rate)
	for name, t := range by {
		t.fact.Bytes, t.fact.Rate = sizeAndRate(t.topics, bytes != nil, in.Rates != nil)
		t.fact.BytesPartial, t.fact.RatePartial = partialSums(t.topics, t.fact.Bytes, t.fact.Rate)
		t.fact.ReadBy, t.fact.ReadsFrom = slices.Sorted(maps.Keys(t.readBy)), slices.Sorted(maps.Keys(t.readsFrom))
		if name == "" {
			continue
		}
		if t.fact.Late > 0 {
			s.LateTeams++
		}
		if len(t.readBy) > 0 {
			s.LentTeams++
		}
	}
	for _, name := range teams.Names() {
		out.Teams = append(out.Teams, by[name].fact)
	}
	none := by[""]
	none.fact.First = none.first()
	out.None = none.fact
	s.NoneTopics, s.NoneGroups = len(none.topics), len(none.groups)
	s.None = s.NoneTopics + s.NoneGroups
	return out
}

// withoutRefused keeps the rows of the groups whose positions could not be read, without the figures that the collection
// held from before; nil stays nil.
func withoutRefused(lags []diag.GroupLag, refused map[string]string) []diag.GroupLag {
	out := slices.Clone(lags)
	for i := range out {
		if why := refused[out[i].Group]; why != "" {
			out[i].Behind, out[i].Rate, out[i].RateUnknown, out[i].Unreadable = nil, 0, true, why
		}
	}
	return out
}

// late counts a late group and keeps the oldest delay and the group to look at first; the groups come by name.
func (t *teamTally) late(g *teamGroupFact) {
	f := &t.fact
	f.Late++
	if f.AgeS == nil || *g.AgeS > *f.AgeS {
		f.AgeS = g.AgeS
	}
	w := f.Worst
	better := w == nil || (w.Stopped && !g.Stopped) || (w.Stopped == g.Stopped && *g.AgeS > w.AgeS)
	if better {
		f.Worst = &teamWorst{Group: g.Name, AgeS: *g.AgeS, Stopped: g.Stopped, Level: g.Level}
	}
}

// first is the worst late group, else the largest topic, else the first name.
func (t *teamTally) first() *teamObjectRef {
	if w := t.fact.Worst; w != nil {
		return &teamObjectRef{objGroup, w.Group}
	}
	if len(t.topics) > 0 {
		largest := slices.MaxFunc(t.topics, func(a, b *teamTopicFact) int {
			return cmp.Or(cmp.Compare(orZero(a.Bytes), orZero(b.Bytes)), cmp.Compare(b.Name, a.Name))
		})
		return &teamObjectRef{objTopic, largest.Name}
	}
	if len(t.groups) > 0 {
		return &teamObjectRef{objGroup, t.groups[0]}
	}
	return nil
}

// sizeAndRate adds what is measured of some topics: nil when none of them is, 0 when there is no topic.
func sizeAndRate(topics []*teamTopicFact, sizes, rates bool) (*int64, *float64) {
	var size *int64
	var rate *float64
	for _, tp := range topics {
		size, rate = addKnown(size, tp.Bytes), addKnown(rate, tp.Rate)
	}
	if len(topics) == 0 {
		if sizes {
			size = new(int64)
		}
		if rates {
			rate = new(float64)
		}
	}
	return size, rate
}

// partialSums says of the two sums that some topic is missing from them; an absent sum is not partial.
func partialSums(topics []*teamTopicFact, size *int64, rate *float64) (sizePartial, ratePartial bool) {
	for _, tp := range topics {
		sizePartial = sizePartial || size != nil && tp.Bytes == nil
		ratePartial = ratePartial || rate != nil && tp.Rate == nil
	}
	return sizePartial, ratePartial
}

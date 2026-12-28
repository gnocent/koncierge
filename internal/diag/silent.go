package diag

import (
	"cmp"
	"slices"
)

// The problem producer_silent: a topic that is usually written to, and that nothing has
// written to for longer than its silence (alerts.producer_silent). The clusters package
// does the reading and hands the diagnosis only the topics that are usually active (a
// mean of min_rate messages per minute or more over 7 days of data, the silence that applies
// to them being above 0): this decides when one of them is silent.
//
// Nothing is judged without proof: never on a last write that is unknown or has no sure date
// (the data hold no rise, so the write is older than they are: the silence would be a guess),
// never while the collection is late (Input.Stale: the ends read are those of an earlier
// reading), and never at a date in the past (no Input.Silent then).

// SilentTopic is a topic usually written to, with its last write.
type SilentTopic struct {
	Topic string
	// Rate is its mean production over the last 7 days, in messages per minute.
	Rate float64
	// LastWrite is when its end offset last rose, Unix ms; 0 when unknown. Open says that no rise
	// was found in the data and that date is the start of the data: the write is older, with no
	// date to count a silence from.
	LastWrite int64
	Open      bool
	// Silence is how long it may go without a write, in ms: above 0.
	Silence int64
}

// Silent is a topic that went silent: when it was last written to, how long ago (at the
// reading of the offsets), and its usual rate.
type Silent struct {
	Topic string
	// Since is the date of the last write, Unix ms.
	Since int64
	// For is the silence at the reading, in ms.
	For int64
	// Silence is the silence that applied to it, in ms: the threshold it went past.
	Silence int64
	Rate    float64
}

// judgeable says whether the silence of s can be counted at a reading made at at: its last write has a sure date.
func (s SilentTopic) judgeable(at int64) bool {
	return s.LastWrite > 0 && !s.Open && s.Silence > 0 && s.LastWrite <= at
}

// JudgeableSilent is how many topics SilentTopics can judge: none while the collection is late or the reading is
// not known.
func JudgeableSilent(in Input) (n int) {
	if in.SilentAt == 0 || len(in.Stale) > 0 {
		return 0
	}
	for _, s := range in.Silent {
		if s.judgeable(in.SilentAt) {
			n++
		}
	}
	return n
}

// SilentTopics gives the topics that went silent, the longest silence first. Nothing while
// the collection is late or when the reading is not known.
func SilentTopics(in Input) []Silent {
	if len(in.Silent) == 0 || in.SilentAt == 0 || len(in.Stale) > 0 {
		return nil
	}
	var out []Silent
	for _, s := range in.Silent {
		if !s.judgeable(in.SilentAt) {
			continue
		}
		if age := in.SilentAt - s.LastWrite; age > s.Silence {
			out = append(out, Silent{Topic: s.Topic, Since: s.LastWrite, For: age, Silence: s.Silence, Rate: s.Rate})
		}
	}
	slices.SortFunc(out, func(a, b Silent) int { return cmp.Or(cmp.Compare(b.For, a.For), cmp.Compare(a.Topic, b.Topic)) })
	return out
}

// producerSilentIssue lists the topics that went silent. The value of an object is its silence in ms,
// its reading the messages per minute it usually gets, its silence_ms the threshold that applied to it; the issue is as old as the oldest silence.
func producerSilentIssue(in Input) (Issue, bool) {
	silent := SilentTopics(in)
	if len(silent) == 0 {
		return Issue{}, false
	}
	items := make([]Item, 0, min(len(silent), maxItems))
	var since int64
	for i, s := range silent {
		if i < maxItems {
			rate := s.Rate
			items = append(items, Item{Name: s.Topic, Value: s.For, Reading: &rate, SilenceMs: s.Silence})
		}
		if since == 0 || s.Since < since {
			since = s.Since
		}
	}
	// The teams are those of all the topics, not of the fifty shown.
	teams := in.ownersOf(KindProducerSilent, func(yield func(string) bool) {
		for _, s := range silent {
			if !yield(s.Topic) {
				return
			}
		}
	})
	var objects []string
	if in.KeepObjects {
		for _, s := range silent {
			objects = append(objects, s.Topic)
		}
		slices.Sort(objects)
	}
	all := make([]string, len(silent))
	for i, s := range silent {
		all[i] = s.Topic
	}
	return Issue{ID: KindProducerSilent, Kind: KindProducerSilent, Severity: Warn, Levels: ObjLevels(ObjTopic, LevelWarn, all), Focus: Focus{Topics: names(items)}, Items: items, Total: len(silent), Since: since, Teams: teams, Objects: objects}, true
}

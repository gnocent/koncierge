// Package cleanup finds the topics and the consumer groups that no longer serve, since when, and what removing
// them would give back. It is pure: no network, no database, the time comes from Input, and what is not known is
// never judged.
package cleanup

import (
	"sort"
	"time"
)

// Kinds and reasons of a candidate.
const (
	KindTopic = "topic"
	KindGroup = "group"

	ReasonNeverWritten = "never_written"
	ReasonEmpty        = "empty"
	ReasonIdle         = "idle"
	ReasonNoReader     = "no_reader"
	ReasonNoMembers    = "no_members"
)

// DefaultIdleDays is the idle delay when Options leaves it out.
const DefaultIdleDays = 30

const day = 24 * time.Hour

// Options are the thresholds of a search.
type Options struct {
	IdleDays int
}

// Topic is what the collection knows of a topic. The caller sets User for the topics of the user nature only:
// the others are never judged.
type Topic struct {
	Name       string
	User       bool
	Partitions int
	// KeptKnown says that the offsets were read; Kept is then the number of messages still kept.
	KeptKnown bool
	Kept      int64
	// LastWrite is the last write seen (zero: none seen); Open says the write date is not settled; Never says that
	// the topic was never written.
	LastWrite time.Time
	Open      bool
	Never     bool
	// BytesKnown says that the size was collected; Bytes is then the disk of all the replicas.
	BytesKnown bool
	Bytes      int64
	// FirstSeen is when the collection first saw the topic (zero: unknown). Without it, or when it is more recent than
	// the idle delay, a topic is not said never written: it may have been created a moment ago.
	FirstSeen time.Time
	// Compacted says that cleanup.policy keeps the messages for good (compact without delete), or that it was not read:
	// such a topic is never judged idle or empty, its last write says nothing of whether it is used.
	Compacted bool
	// NoReader is the existing finding: written, read by no group, with its safeguards already applied.
	NoReader bool
}

// Group is what the collection knows of a consumer group. Judged is false for a group that is not described.
type Group struct {
	Name       string
	Judged     bool
	Members    int
	Partitions int
	// LastMember and LastCommit are the last signs seen (zero: none seen since the collection watches).
	LastMember time.Time
	LastCommit time.Time
}

// Input is everything Find reads.
type Input struct {
	// Now is the time of the reading that the figures come from, not the time of the call.
	Now time.Time
	// ObservedSince is when the collection started to watch (zero: unknown).
	ObservedSince           time.Time
	OffsetsRetentionMinutes int
	// GroupsIncomplete says that the reading of the consumer groups missed some of them.
	GroupsIncomplete bool
	Topics           []Topic
	Groups           []Group
}

// Candidate is a topic or a group that could go.
type Candidate struct {
	Kind   string `json:"kind"`
	Name   string `json:"name"`
	Reason string `json:"reason"`
	// Since is the last activity known; absent when none was observed, then SinceAtLeastDays says for how long.
	Since            *time.Time `json:"since,omitempty"`
	SinceAtLeastDays *int       `json:"since_at_least_days,omitempty"`
	Partitions       int        `json:"partitions"`
	Bytes            *int64     `json:"bytes,omitempty"`
}

// Total sums the candidates of a reason; Bytes counts the known sizes only.
type Total struct {
	Candidates int   `json:"candidates"`
	Partitions int   `json:"partitions"`
	Bytes      int64 `json:"bytes"`
}

// Totals sums all the candidates and each reason.
type Totals struct {
	Total
	ByReason map[string]Total `json:"by_reason"`
}

// Context gives what is needed to read the report.
type Context struct {
	OffsetsRetentionMinutes int `json:"offsets_retention_minutes,omitempty"`
	// ObservedDays is absent when the start of the observation is unknown.
	ObservedDays *int      `json:"observed_days,omitempty"`
	CollectedAt  time.Time `json:"collected_at"`
	// ClusterBytes, TopicsTotal and TopicsPartitions count the topics of the user nature only (the sizes known only).
	ClusterBytes     int64 `json:"cluster_bytes"`
	TopicsTotal      int   `json:"topics_total"`
	TopicsPartitions int   `json:"topics_partitions"`
	// GroupsTotal counts the groups that the search judges; GroupsIncomplete says the reading of the groups was partial.
	GroupsTotal      int  `json:"groups_total"`
	GroupsIncomplete bool `json:"groups_incomplete"`
}

// MaxKept is the number of kept topics that a report lists.
const MaxKept = 50

// Kept is a topic of the user nature that is not a candidate.
type Kept struct {
	Name       string `json:"name"`
	Bytes      *int64 `json:"bytes,omitempty"`
	Partitions int    `json:"partitions"`
}

// Report is the answer.
type Report struct {
	Candidates []Candidate `json:"candidates"`
	Totals     Totals      `json:"totals"`
	Context    Context     `json:"context"`
	// Kept lists the largest topics that serve (at most MaxKept, the largest first, then by name); KeptTotal counts them all.
	Kept      []Kept `json:"kept"`
	KeptTotal int    `json:"kept_total"`
}

// Find lists the candidates, the largest disk first (unknown last), then by name.
func Find(in Input, opt Options) Report {
	if opt.IdleDays <= 0 {
		opt.IdleDays = DefaultIdleDays
	}
	f := finder{in: in, idle: time.Duration(opt.IdleDays) * day}
	cands := []Candidate{}
	ctx := Context{OffsetsRetentionMinutes: in.OffsetsRetentionMinutes, CollectedAt: in.Now, GroupsIncomplete: in.GroupsIncomplete}
	kept := []Kept{}
	for _, t := range in.Topics {
		if !t.User {
			continue
		}
		ctx.TopicsTotal++
		ctx.TopicsPartitions += t.Partitions
		if t.BytesKnown {
			ctx.ClusterBytes += t.Bytes
		}
		if c, ok := f.topic(t); ok {
			cands = append(cands, c)
			continue
		}
		k := Kept{Name: t.Name, Partitions: t.Partitions}
		if t.BytesKnown {
			b := t.Bytes
			k.Bytes = &b
		}
		kept = append(kept, k)
	}
	for _, g := range in.Groups {
		if g.Judged {
			ctx.GroupsTotal++
		}
		if c, ok := f.group(g); ok {
			cands = append(cands, c)
		}
	}
	sort.SliceStable(kept, func(i, j int) bool {
		a, b := kept[i], kept[j]
		if (a.Bytes == nil) != (b.Bytes == nil) {
			return a.Bytes != nil
		}
		if a.Bytes != nil && *a.Bytes != *b.Bytes {
			return *a.Bytes > *b.Bytes
		}
		return a.Name < b.Name
	})
	keptTotal := len(kept)
	if len(kept) > MaxKept {
		kept = kept[:MaxKept]
	}
	sort.SliceStable(cands, func(i, j int) bool {
		a, b := cands[i], cands[j]
		if (a.Bytes == nil) != (b.Bytes == nil) {
			return a.Bytes != nil
		}
		if a.Bytes != nil && *a.Bytes != *b.Bytes {
			return *a.Bytes > *b.Bytes
		}
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		return a.Kind < b.Kind
	})
	tot := Totals{ByReason: map[string]Total{}}
	for _, c := range cands {
		r := tot.ByReason[c.Reason]
		r.Candidates++
		r.Partitions += c.Partitions
		tot.Candidates++
		tot.Partitions += c.Partitions
		if c.Bytes != nil {
			r.Bytes += *c.Bytes
			tot.Bytes += *c.Bytes
		}
		tot.ByReason[c.Reason] = r
	}
	if !in.ObservedSince.IsZero() {
		d := f.days(in.Now.Sub(in.ObservedSince))
		ctx.ObservedDays = &d
	}
	return Report{Candidates: cands, Totals: tot, Context: ctx, Kept: kept, KeptTotal: keptTotal}
}

type finder struct {
	in   Input
	idle time.Duration
}

func (f finder) days(d time.Duration) int {
	if d < 0 {
		return 0
	}
	return int(d / day)
}

// observed says the collection has watched for at least the idle delay.
func (f finder) observed() bool {
	return !f.in.ObservedSince.IsZero() && f.in.Now.Sub(f.in.ObservedSince) >= f.idle
}

// unseen sets the date of a candidate with no known activity: for how long at least it was watched.
func (f finder) unseen(c *Candidate) {
	if !f.in.ObservedSince.IsZero() {
		d := f.days(f.in.Now.Sub(f.in.ObservedSince))
		c.SinceAtLeastDays = &d
	}
}

func (f finder) topic(t Topic) (Candidate, bool) {
	if !t.User || t.Open || !t.KeptKnown {
		return Candidate{}, false
	}
	c := Candidate{Kind: KindTopic, Name: t.Name, Partitions: t.Partitions}
	if t.BytesKnown {
		b := t.Bytes
		c.Bytes = &b
	}
	setSince := func() {
		if t.LastWrite.IsZero() {
			f.unseen(&c)
			return
		}
		at := t.LastWrite
		c.Since = &at
	}
	switch {
	case t.Never:
		// Only a topic known for the whole delay: a topic created a moment ago has no write yet.
		if t.FirstSeen.IsZero() || f.in.Now.Sub(t.FirstSeen) < f.idle {
			return Candidate{}, false
		}
		c.Reason = ReasonNeverWritten
		d := f.days(f.in.Now.Sub(t.FirstSeen))
		c.SinceAtLeastDays = &d
	case t.Compacted && (t.Kept == 0 || t.LastWrite.IsZero() || f.in.Now.Sub(t.LastWrite) >= f.idle):
		// A compacted topic keeps its last values for good: not idle, not empty.
		return Candidate{}, false
	case t.Kept == 0:
		// Emptied by its retention, but only a topic whose last write is older than the delay.
		if t.LastWrite.IsZero() || f.in.Now.Sub(t.LastWrite) < f.idle {
			return Candidate{}, false
		}
		c.Reason = ReasonEmpty
		setSince()
	case t.LastWrite.IsZero():
		// Written at some time, never seen: only a watch as long as the delay says it is idle.
		if !f.observed() {
			return Candidate{}, false
		}
		c.Reason = ReasonIdle
		setSince()
	case f.in.Now.Sub(t.LastWrite) >= f.idle:
		c.Reason = ReasonIdle
		setSince()
	case t.NoReader:
		c.Reason = ReasonNoReader
		setSince()
	default:
		return Candidate{}, false
	}
	return c, true
}

func (f finder) group(g Group) (Candidate, bool) {
	if !g.Judged {
		return Candidate{}, false
	}
	c := Candidate{Kind: KindGroup, Name: g.Name, Partitions: g.Partitions}
	if g.Members > 0 {
		// A group with members is read, whatever its lag: only the groups without member are judged.
		return Candidate{}, false
	}
	last := g.LastMember
	if g.LastCommit.After(last) {
		last = g.LastCommit
	}
	if last.IsZero() {
		if !f.observed() {
			return Candidate{}, false
		}
		c.Reason = ReasonNoMembers
		f.unseen(&c)
		return c, true
	}
	if f.in.Now.Sub(last) < f.idle {
		return Candidate{}, false
	}
	c.Reason, c.Since = ReasonNoMembers, &last
	return c, true
}

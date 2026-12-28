// Package cleanup finds the topics and the consumer groups that no longer serve, since when, and what removing
// them would give back. An object is a candidate only when it passes each of its gates: nobody reads it, nobody writes
// it, nothing depends on it. It is pure: no network, no database, the time comes from Input, and what is not known
// holds the object.
package cleanup

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"koncierge/internal/security"
)

// Kinds and reasons of a candidate.
const (
	KindTopic = "topic"
	KindGroup = "group"
	KindACL   = "acl"

	ReasonNeverWritten = "never_written"
	ReasonEmpty        = "empty"
	ReasonIdle         = "idle"
	ReasonNoReader     = "no_reader"
	ReasonNoMembers    = "no_members"
	ReasonTopicDeleted = "topic_deleted"
)

// Codes of a use.
const (
	// UseConnector is a connector, by its name; UseConnect a Kafka Connect cluster that does not say what it uses.
	UseConnector = "connector"
	UseConnect   = "connect"
	// UseCritical is the mark "critical"; UseReplay a replay running or in pause, by its number, which one started on
	// another cluster does not give. Among the unknown, they could not be read.
	UseCritical = "critical"
	UseReplay   = "replay"
)

// Use is something that depends on a topic or a group, or a source of such things that could not be read.
type Use struct {
	Code string `json:"code"`
	Name string `json:"name,omitempty"`
}

// States of a gate.
const (
	Passed  = "passed"
	Held    = "held"
	Unknown = "unknown"
)

// Codes of a gate that holds, or does not know, besides those of a use.
const (
	CodeMembers   = "members"
	CodeActive    = "active"
	CodeReader    = "reader"
	CodeNew       = "new"
	CodeWritten   = "written"
	CodeCompacted = "compacted"

	CodeReaders     = "readers"
	CodeGroup       = "group"
	CodeOffsets     = "offsets"
	CodePolicy      = "policy"
	CodeWriteDate   = "write_date"
	CodeFirstSeen   = "first_seen"
	CodeObservation = "observation"
)

// Gate is one check of an object. Code says why it holds or does not know, Name what holds it, At (Unix ms) since when.
type Gate struct {
	State string `json:"state"`
	Code  string `json:"code,omitempty"`
	Name  string `json:"name,omitempty"`
	At    int64  `json:"at,omitempty"`
}

// Gates are the checks of an object; one that has no meaning for its kind is absent.
type Gates struct {
	Read    *Gate `json:"read,omitempty"`
	Written *Gate `json:"written,omitempty"`
	Used    *Gate `json:"used,omitempty"`
}

func (g Gates) passed() bool {
	for _, gate := range []*Gate{g.Read, g.Written, g.Used} {
		if gate != nil && gate.State != Passed {
			return false
		}
	}
	return true
}

// DefaultIdleDays is the idle delay when Options leaves it out.
const DefaultIdleDays = 30

const day = 24 * time.Hour

// maxGap is the longest stop of the collection that does not hide what ran during it.
const maxGap = 12 * time.Hour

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
	// FirstSeen is when the collection first saw the topic (zero: unknown). More recent than the idle delay, the topic is
	// new and never a candidate; without it, it is not said never written.
	FirstSeen time.Time
	// SinceHistory says that no creation was recorded: FirstSeen is then only the oldest capture still kept, which the
	// retention of the history moves forward. It does not make the topic new.
	SinceHistory bool
	// Compacted says that cleanup.policy keeps the messages for good (compact without delete), or that it was not read:
	// such a topic is never judged idle or empty, its last write says nothing of whether it is used.
	Compacted bool
	// Readers are the consumer groups that have a commit, a lag or an assigned partition on the topic, by name;
	// ReadersKnown says that none can be missing.
	Readers      []string
	ReadersKnown bool
	// PolicyUnread says that cleanup.policy was not read.
	PolicyUnread bool
	// Uses is what depends on the topic.
	Uses []Use
	// Family is the family of its name, by the rules of the cluster.
	Family string
}

// Group is what the collection knows of a consumer group. Judged is false for a group that is not described.
type Group struct {
	Name       string
	Judged     bool
	Members    int
	Partitions int
	// Reads says that the group has members, or assigns its partitions itself and its commits move.
	Reads bool
	// LastMember and LastCommit are the last signs seen (zero: none seen since the collection watches).
	LastMember time.Time
	LastCommit time.Time
	// Uses is what depends on the group.
	Uses   []Use
	Family string
}

// Input is everything Find reads.
type Input struct {
	// Now is the time of the reading that the figures come from, not the time of the call.
	Now time.Time
	// ObservedSince is when the collection started to watch (zero: unknown).
	ObservedSince           time.Time
	OffsetsRetentionMinutes int
	// Gaps are the stretches where the collection read nothing; GapsUnread says that they could not be read.
	Gaps       [][2]time.Time
	GapsUnread bool
	// GroupsIncomplete says that the reading of the consumer groups missed some of them.
	GroupsIncomplete bool
	Topics           []Topic
	Groups           []Group
	// UsesUnknown names what did not say what it uses: any topic or group may depend on it.
	UsesUnknown []Use
	// ACLs are those of the cluster, Deleted the latest deletion the history recorded, by topic. ACLsUnread says why
	// they cannot be judged: none is then listed.
	ACLs       []security.ACL
	Deleted    map[string]time.Time
	ACLsUnread string
	// TopicFamily gives the family of a topic name, for the ACLs; nil leaves them without.
	TopicFamily func(string) string
}

// LastReader is the latest of the consumer groups that read a topic and no longer live.
type LastReader struct {
	Group string `json:"group"`
	// At is its last sign (Unix ms), absent when none was observed.
	At int64 `json:"at,omitempty"`
}

// Candidate is a topic or a group that could go, or one that a gate holds.
type Candidate struct {
	Kind   string `json:"kind"`
	Name   string `json:"name"`
	Family string `json:"family,omitempty"`
	Reason string `json:"reason"`
	// Since is the last activity known; absent when none was observed, then SinceAtLeastDays says for how long.
	Since            *time.Time `json:"since,omitempty"`
	SinceAtLeastDays *int       `json:"since_at_least_days,omitempty"`
	Partitions       int        `json:"partitions"`
	Bytes            *int64     `json:"bytes,omitempty"`
	Gates            Gates      `json:"gates"`
	// Messages is the number of messages a topic keeps; absent when the offsets were not read.
	Messages   *int64      `json:"messages,omitempty"`
	LastReader *LastReader `json:"last_reader,omitempty"`
	// ACL is the whole binding of a candidate of kind acl; Name is then for display only.
	ACL *security.ACL `json:"acl,omitempty"`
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
	// TopicPartitions counts the partitions of the topics given back: those of a group are offsets, nothing is freed.
	TopicPartitions int `json:"topic_partitions"`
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
	// TooShort says that the collection has not watched for the idle delay yet: there is then no candidate.
	TooShort bool `json:"too_short,omitempty"`
	// JudgeableFrom (Unix ms) is then when the collection will have watched for the delay.
	JudgeableFrom int64 `json:"judgeable_from,omitempty"`
	// ACLs says why no ACL is judged; absent when they are.
	ACLs string `json:"acls,omitempty"`
}

// MaxKept is the number of kept topics that a report lists.
const MaxKept = 50

// MaxHeld is the number of held objects that a report lists.
const MaxHeld = 200

// Family sums the candidates and the held objects of one kind and family, all of them, listed or not.
type Family struct {
	Kind string `json:"kind"`
	Name string `json:"name"`
	// Count is the candidates (Ready) and the held; Held counts the latter by the first gate that stops them: read,
	// written, used.
	Count int    `json:"count"`
	Ready int    `json:"ready"`
	Held  [3]int `json:"held"`
	// Bytes is the known disk of the Count objects, ReadyBytes that of the candidates.
	Bytes      int64 `json:"bytes"`
	ReadyBytes int64 `json:"ready_bytes"`
	Partitions int   `json:"partitions"`
}

// Kept is a topic of the user nature that is not a candidate.
type Kept struct {
	Name       string `json:"name"`
	Bytes      *int64 `json:"bytes,omitempty"`
	Partitions int    `json:"partitions"`
	// Reader is a consumer group that reads it, Written its last write (Unix ms); absent when not known.
	Reader  string `json:"reader,omitempty"`
	Written int64  `json:"written,omitempty"`
}

// Report is the answer.
type Report struct {
	Candidates []Candidate `json:"candidates"`
	Totals     Totals      `json:"totals"`
	Context    Context     `json:"context"`
	// Kept lists the largest topics that serve (at most MaxKept, the largest first, then by name); KeptTotal counts them all.
	Kept      []Kept `json:"kept"`
	KeptTotal int    `json:"kept_total"`
	// Held lists the objects that pass the read or the written gate and are stopped by another (at most MaxHeld, the
	// largest first); HeldTotal counts them all.
	Held      []Candidate `json:"held"`
	HeldTotal int         `json:"held_total"`
	// Families are those of the candidates and the held, the most to give back first.
	Families []Family `json:"families"`
}

// Find lists the candidates, the largest disk first (unknown last), then by name.
func Find(in Input, opt Options) Report {
	if opt.IdleDays <= 0 {
		opt.IdleDays = DefaultIdleDays
	}
	f := newFinder(in, time.Duration(opt.IdleDays)*day)
	cands, held := []Candidate{}, []Candidate{}
	ctx := Context{OffsetsRetentionMinutes: in.OffsetsRetentionMinutes, CollectedAt: in.Now, GroupsIncomplete: in.GroupsIncomplete, ACLs: in.ACLsUnread}
	ctx.TooShort = !in.ObservedSince.IsZero() && in.Now.Sub(in.ObservedSince) < f.idle
	if ctx.TooShort {
		ctx.JudgeableFrom = in.ObservedSince.Add(f.idle).UnixMilli()
	}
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
		c := f.topic(t)
		switch {
		case !c.Gates.passed():
			if c.Gates.Read.State == Passed || c.Gates.Written.State == Passed {
				// Held is counted apart: a topic is a candidate, held or kept, never two of them.
				held = append(held, c)
				continue
			}
		case !ctx.TooShort:
			cands = append(cands, c)
			continue
		}
		k := Kept{Name: t.Name, Partitions: t.Partitions}
		if r := c.Gates.Read; r.Code == CodeReader && r.State == Held {
			k.Reader = r.Name
		}
		if !t.LastWrite.IsZero() && !t.Open {
			k.Written = t.LastWrite.UnixMilli()
		}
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
		switch c := f.group(g); {
		case !c.Gates.passed():
			if c.Gates.Read.State == Passed {
				held = append(held, c)
			}
		case !ctx.TooShort:
			cands = append(cands, c)
		}
	}
	for _, c := range f.acls() {
		switch {
		case !c.Gates.passed():
			held = append(held, c)
		case !ctx.TooShort:
			cands = append(cands, c)
		}
	}
	slices.SortStableFunc(kept, func(a, b Kept) int {
		return cmp.Or(bySize(a.Bytes, b.Bytes), cmp.Compare(a.Name, b.Name))
	})
	keptTotal := len(kept)
	if len(kept) > MaxKept {
		kept = kept[:MaxKept]
	}
	largestFirst(cands)
	largestFirst(held)
	fams := families(cands, held)
	heldTotal := len(held)
	if len(held) > MaxHeld {
		held = held[:MaxHeld]
	}
	tot := Totals{ByReason: map[string]Total{}}
	for _, c := range cands {
		r := tot.ByReason[c.Reason]
		r.Candidates++
		r.Partitions += c.Partitions
		tot.Candidates++
		tot.Partitions += c.Partitions
		if c.Kind == KindTopic {
			tot.TopicPartitions += c.Partitions
		}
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
	return Report{Candidates: cands, Totals: tot, Context: ctx, Kept: kept, KeptTotal: keptTotal, Held: held, HeldTotal: heldTotal, Families: fams}
}

// families counts the candidates and the held by kind and family, the most to give back first, then the most objects.
func families(cands, held []Candidate) []Family {
	by := map[[2]string]*Family{}
	out := []Family{}
	add := func(c Candidate) *Family {
		key := [2]string{c.Kind, c.Family}
		fam := by[key]
		if fam == nil {
			fam = &Family{Kind: c.Kind, Name: c.Family}
			by[key] = fam
		}
		fam.Count++
		fam.Partitions += c.Partitions
		if c.Bytes != nil {
			fam.Bytes += *c.Bytes
		}
		return fam
	}
	for _, c := range cands {
		fam := add(c)
		fam.Ready++
		if c.Bytes != nil {
			fam.ReadyBytes += *c.Bytes
		}
	}
	for _, c := range held {
		fam := add(c)
		for i, g := range []*Gate{c.Gates.Read, c.Gates.Written, c.Gates.Used} {
			if g != nil && g.State != Passed {
				fam.Held[i]++
				break
			}
		}
	}
	for _, fam := range by {
		out = append(out, *fam)
	}
	slices.SortFunc(out, func(a, b Family) int {
		return cmp.Or(cmp.Compare(b.ReadyBytes, a.ReadyBytes), cmp.Compare(b.Count, a.Count), cmp.Compare(a.Kind, b.Kind), cmp.Compare(a.Name, b.Name))
	})
	return out
}

// largestFirst orders by disk, unknown last, then by name and kind.
func largestFirst(cands []Candidate) {
	slices.SortStableFunc(cands, func(a, b Candidate) int {
		return cmp.Or(bySize(a.Bytes, b.Bytes), cmp.Compare(a.Name, b.Name), cmp.Compare(a.Kind, b.Kind))
	})
}

// bySize puts the largest size first, the unknown ones last.
func bySize(a, b *int64) int {
	switch {
	case a != nil && b != nil:
		return cmp.Compare(*b, *a)
	case a != nil:
		return -1
	case b != nil:
		return 1
	}
	return 0
}

// acls gives the candidates and the held of the ACLs whose topics are gone.
func (f finder) acls() []Candidate {
	if f.in.ACLsUnread != "" {
		return nil
	}
	names := make([]string, len(f.in.Topics))
	for i, t := range f.in.Topics {
		names[i] = t.Name
	}
	var out []Candidate
	for _, o := range OrphanACLs(f.in.ACLs, names, f.in.Deleted, f.in.Now, f.idle) {
		acl, used, deleted := o.ACL, o.Used, o.Deleted
		name := acl.Name
		if acl.Pattern == security.Prefixed {
			name += "*"
		}
		c := Candidate{
			Kind: KindACL, Reason: ReasonTopicDeleted, ACL: &acl, Since: &deleted, Gates: Gates{Used: &used},
			Name: strings.Join([]string{acl.Principal, string(acl.Operation), name}, " "),
		}
		if f.in.TopicFamily != nil {
			c.Family = f.in.TopicFamily(o.Topic)
		}
		out = append(out, c)
	}
	return out
}

type finder struct {
	in   Input
	idle time.Duration
	// readers is the read gate of each consumer group.
	readers map[string]Gate
	seen    map[string]time.Time
	// blind says that the collection stopped for long within the delay, or may have.
	blind bool
}

func newFinder(in Input, idle time.Duration) finder {
	f := finder{in: in, idle: idle, readers: map[string]Gate{}, seen: map[string]time.Time{}}
	f.blind = in.GapsUnread || slices.ContainsFunc(in.Gaps, func(g [2]time.Time) bool {
		from := g[0]
		if start := in.Now.Add(-idle); from.Before(start) {
			from = start
		}
		return g[1].Sub(from) > maxGap
	})
	for _, g := range in.Groups {
		last := g.LastMember
		if g.LastCommit.After(last) {
			last = g.LastCommit
		}
		f.seen[g.Name] = last
		f.readers[g.Name] = f.groupRead(g, last)
	}
	return f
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

// unseen sets the date of an object with no known activity: for how long at least it was watched.
func (f finder) unseen(c *Candidate) {
	if !f.in.ObservedSince.IsZero() {
		d := f.days(f.in.Now.Sub(f.in.ObservedSince))
		c.SinceAtLeastDays = &d
	}
}

// recent says that a date is within the idle delay.
func (f finder) recent(at time.Time) bool { return f.in.Now.Sub(at) < f.idle }

// groupRead says whether a consumer group still reads; last is its last sign (zero: none seen).
func (f finder) groupRead(g Group, last time.Time) Gate {
	switch {
	case g.Members > 0:
		return Gate{State: Held, Code: CodeMembers}
	case g.Reads:
		return Gate{State: Held, Code: CodeActive}
	case !g.Judged || f.in.GroupsIncomplete:
		return Gate{State: Unknown, Code: CodeGroup}
	case !last.IsZero() && f.recent(last):
		return Gate{State: Held, Code: CodeActive, At: last.UnixMilli()}
	case f.blind || last.IsZero() && !f.observed():
		return Gate{State: Unknown, Code: CodeObservation}
	}
	return Gate{State: Passed}
}

// topicRead is held by one reader that lives, whatever is not known of the others; it passes only when all the readers
// are known and none lives.
func (f finder) topicRead(t Topic) Gate {
	doubt := ""
	for _, name := range t.Readers {
		switch g := f.readers[name]; g.State {
		case Held:
			return Gate{State: Held, Code: CodeReader, Name: name, At: g.At}
		case Passed:
		default: // not known, a reader that the list of the groups does not hold included
			doubt = cmp.Or(doubt, name)
		}
	}
	switch {
	case !t.ReadersKnown:
		return Gate{State: Unknown, Code: CodeReaders}
	case doubt != "":
		return Gate{State: Unknown, Code: CodeReader, Name: doubt}
	}
	return Gate{State: Passed}
}

// lastReader is the reader of the latest sign among those given, all of them gone.
func (f finder) lastReader(readers []string) *LastReader {
	var out *LastReader
	var latest time.Time
	for _, name := range readers {
		if at := f.seen[name]; out == nil || at.After(latest) {
			out, latest = &LastReader{Group: name}, at
		}
	}
	if out != nil && !latest.IsZero() {
		out.At = latest.UnixMilli()
	}
	return out
}

// written also gives the reason of the candidate when it passes.
func (f finder) written(t Topic) (Gate, string) {
	unknown := func(code string) (Gate, string) { return Gate{State: Unknown, Code: code}, "" }
	held := func(code string, at time.Time) (Gate, string) {
		g := Gate{State: Held, Code: code}
		if !at.IsZero() {
			g.At = at.UnixMilli()
		}
		return g, ""
	}
	passed := func(reason string) (Gate, string) { return Gate{State: Passed}, reason }
	switch {
	case !t.FirstSeen.IsZero() && f.recent(t.FirstSeen) && (!t.SinceHistory || t.Never):
		// Created a moment ago, or again: a write date may be that of the topic it replaces.
		return held(CodeNew, t.FirstSeen)
	case !t.KeptKnown:
		return unknown(CodeOffsets)
	case t.PolicyUnread:
		return unknown(CodePolicy)
	case t.Open:
		return unknown(CodeWriteDate)
	case t.Never:
		// Only a topic known for the whole delay: a topic created a moment ago has no write yet.
		if t.FirstSeen.IsZero() {
			return unknown(CodeFirstSeen)
		}
		return passed(ReasonNeverWritten)
	case t.Compacted:
		// A compacted topic keeps its last values for good: its last write says nothing of its use.
		return held(CodeCompacted, time.Time{})
	case !t.LastWrite.IsZero() && f.recent(t.LastWrite):
		return held(CodeWritten, t.LastWrite)
	case t.Kept == 0:
		// Emptied by its retention, but only a topic whose last write is older than the delay.
		if t.LastWrite.IsZero() {
			return unknown(CodeWriteDate)
		}
		return passed(ReasonEmpty)
	case t.LastWrite.IsZero() && !f.observed():
		// Written at some time, never seen: only a watch as long as the delay says it is idle.
		return unknown(CodeObservation)
	}
	return passed(ReasonIdle)
}

// used is held by a use that is known, and unknown when something did not say what it uses.
func used(uses, unknown []Use) *Gate {
	switch {
	case len(uses) > 0:
		return &Gate{State: Held, Code: uses[0].Code, Name: uses[0].Name}
	case len(unknown) > 0:
		return &Gate{State: Unknown, Code: unknown[0].Code, Name: unknown[0].Name}
	}
	return &Gate{State: Passed}
}

func (f finder) topic(t Topic) Candidate {
	c := Candidate{Kind: KindTopic, Name: t.Name, Family: t.Family, Partitions: t.Partitions}
	if t.KeptKnown {
		n := t.Kept
		c.Messages = &n
	}
	if t.BytesKnown {
		b := t.Bytes
		c.Bytes = &b
	}
	read := f.topicRead(t)
	written, reason := f.written(t)
	c.Gates = Gates{Read: &read, Written: &written, Used: used(t.Uses, f.in.UsesUnknown)}
	if read.State == Passed {
		c.LastReader = f.lastReader(t.Readers)
	}
	// A topic that is still written is of interest only because nobody reads it.
	c.Reason = cmp.Or(reason, ReasonNoReader)
	switch {
	case t.Never && !t.FirstSeen.IsZero():
		d := f.days(f.in.Now.Sub(t.FirstSeen))
		c.SinceAtLeastDays = &d
	case t.LastWrite.IsZero():
		f.unseen(&c)
	default:
		at := t.LastWrite
		c.Since = &at
	}
	return c
}

func (f finder) group(g Group) Candidate {
	c := Candidate{Kind: KindGroup, Name: g.Name, Family: g.Family, Partitions: g.Partitions, Reason: ReasonNoMembers}
	// The topics that a connector does not tell say nothing of the consumer groups: that of a sink is in its settings.
	unknown := slices.DeleteFunc(slices.Clone(f.in.UsesUnknown), func(u Use) bool { return u.Code == UseConnector })
	read := f.readers[g.Name]
	c.Gates = Gates{Read: &read, Used: used(g.Uses, unknown)}
	if last := f.seen[g.Name]; last.IsZero() {
		f.unseen(&c)
	} else {
		c.Since = &last
	}
	return c
}

package collector

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"slices"
	"sort"
	"sync"
	"time"

	"koncierge/internal/kafkaclient"
	"koncierge/internal/source"
)

// A reading is incomplete when the broker that served it lagged behind its peers, and lists fewer topics or
// partitions than the cluster has. Metadata cannot tell it from a deletion: a topic that is gone and one that the
// broker has not learnt yet are both absent. The tracker keeps what the last complete reading held (names, IDs and
// numbers of partitions of the topics, in memory), and when a reading lacks a topic of it, or lacks partitions of
// one that kept its ID (a topic with another ID was recreated, not cut), it asks the other brokers by name, one
// after the other, and stops at the first that knows the topic: the reading is incomplete and the reference does
// not move. Only when all the brokers that answer ignore it is the topic said gone, and the reading becomes the
// reference. A first reading, which has no reference, is compared by its total of partitions with the greatest
// total of two other brokers. The history ingests what it is given, but keeps open the topics the reading lacks
// (store.Exact.HoldAbsent): only a reading judged complete closes them (store.History.CloseAbsent), the topics that
// the second opinion left undecided staying open until the next reading. The question covers them as it covers the
// topics the reference holds, since an incomplete reading may have written a topic that the reference never saw.
//
// Cost. On a healthy cluster nothing changes: a reading that lacks nothing asks nothing. On a real deletion, one
// small request by name (the topics in cause, 50 at most) goes to each of the other brokers, up to 16, once: the
// reading then becomes the reference and the question is not asked again. A request never creates a topic. The
// total of a first reading is a read of the whole metadata of two other brokers, asked at once and for 5 s each at most, once per session. A preview adds
// the same read to its judgement, at each preview (see IncompleteBy).
//
// Limits. A reading is wrongly adopted when all the brokers that are asked lag together on the topics it lacks
// (the brokers are asked in turn, and the first that knows more is enough: only all of them late at once, or all
// the ones that answer, defeats it). Past 16 brokers, the next ones are not asked. A broker that does not answer
// is no opinion, and when the budget of the second opinion (a minute in a cycle, 10 s for a preview) runs out, the brokers that answered
// stand: if all of them ignored the topic, it is taken as gone. A topic created less than one cycle of
// collection ago is not in the reference: a late reading of a cycle that lacks only such topics passes (the card of
// the home page). The reading of a preview does not: IncompleteBy also compares its total with the other brokers.

// opinionBrokers is how many other brokers a second opinion is asked of, at most: all the ones known and not set
// aside, up to this.
const opinionBrokers = 16

// opinionBudget bounds the second opinion of one reading of a cycle.
const opinionBudget = time.Minute

// previewTimes gives the time of the second opinion of a preview (IncompleteBy) from d, the duration of the last
// successful reading of the topology (0 before the first). each bounds each read of a broker (the total, and each
// question by name, which are asked one broker after the other): without it, brokers that are mute would eat the
// whole budget with the first one. total bounds the whole opinion: an action waits for it, and it must not outlast
// the action it judges. The brokers that stay mute in that time are the doubt. each is twice d between 5 and 20 s;
// total is twice each (10 to 40 s) without passing 55 s - d - 10 s, and not under 10 s. The reads of a cycle keep
// the step of the client.
func previewTimes(d time.Duration) (each, total time.Duration) {
	each = min(max(2*d, 5*time.Second), 20*time.Second)
	total = max(min(2*each, maxBudget-d-budgetMargin), 10*time.Second)
	return min(each, total/2), total
}

const (
	// maxBudget is the longest that an action may take: a proxy may cut a request at 60 s.
	maxBudget = 55 * time.Second
	// budgetMargin is what is left to the write, that shares the budget of the action.
	budgetMargin = 10 * time.Second
	// slowReading is the reading under which the budget of an action stays the base one.
	slowReading = 2500 * time.Millisecond
)

// ActionBudget is what a request of preview or execution may last, given base (the budget at a quick reading):
// base while the last reading took no more than 2,5 s, else that reading, the time of the second opinion and the
// margin of the write, between base and 55 s.
func (c *Cluster) ActionBudget(base time.Duration) time.Duration {
	d := c.ReadTook()
	if d <= slowReading {
		return base
	}
	_, total := previewTimes(d)
	return min(max(d+total+budgetMargin, base), max(maxBudget, base))
}

// replayPause is the wait before a refusal that rests on the total alone is played again (IncompleteBy).
const replayPause = 2 * time.Second

// An OpinionSource can give a second opinion on a reading, from brokers other than the one that served it
// (source.Kafka). A source that has none (the simulator) is never said to read incompletely: that is a limit.
type OpinionSource interface {
	TopicsOpinions(ctx context.Context, topo *source.Topology, names []string, n int, stop func(source.TopicsOpinion) bool) ([]source.TopicsOpinion, error)
	TotalOpinion(ctx context.Context, topo *source.Topology) (partitions int, broker int32, ok bool, err error)
}

// ReadingIncomplete is the state of a collector whose last reading of the topology is said incomplete: the brokers
// do not agree on what the cluster holds. Nothing is held back by the collector: it reads and ingests as ever, and
// the actions that compute on the whole cluster refuse. It ends when a reading agrees with the reference, or
// with the others. The value is never written again once given.
type ReadingIncomplete struct {
	// Since is when the state was first said (ms): the clock of the collector, not the date of a reading.
	Since int64 `json:"since"`
	// Topics and Partitions say what the reading lacks against the reference: the topics absent or short of
	// partitions, and the partitions missing in them. At a first reading there is no reference: Topics is 0 and
	// Partitions is the gap to the total of the other broker.
	Topics     int `json:"topics"`
	Partitions int `json:"partitions"`
	// Broker is the other broker whose opinion made the reading incomplete; nil when none gave one (brokers are
	// known, none answered the second opinion: the doubt is held against the reading).
	Broker *int32 `json:"broker,omitempty"`
}

// refTopic is what the reference keeps of a topic.
type refTopic struct {
	id    string
	parts int
}

// incompleteTracker holds the reference, with the generation of the cluster change it was made in: another
// generation is another cluster, and a reference that is not of this one tells nothing.
type incompleteTracker struct {
	mu  sync.Mutex
	gen uint64
	ref map[string]refTopic // nil: no complete reading yet
	// cursor is the last name asked when a sample did not conclude and more topics were lost than it holds: the next
	// reading asks the names after it (sorted, circular), so that all are asked in turn.
	cursor string
}

func (t *incompleteTracker) after(gen uint64) string {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.gen != gen {
		return ""
	}
	return t.cursor
}

func (t *incompleteTracker) reference(gen uint64) map[string]refTopic {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.gen != gen {
		return nil
	}
	return t.ref
}

func (t *incompleteTracker) adopt(gen uint64, ref map[string]refTopic) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.gen != gen {
		t.cursor = ""
	}
	t.gen, t.ref = gen, ref
}

// judgement is the verdict on one reading: inc when it is incomplete, else the reference it makes (adopt).
// A reading may also be neither: it leaves the reference as it is (adopt nil).
type judgement struct {
	inc   *ReadingIncomplete
	adopt map[string]refTopic
	// closed are the topics, among those the history holds open and the reading lacks, that the verdict confirms
	// gone. None when the reading is incomplete.
	closed []string
	// cursor: see incompleteTracker; "" starts again from the first name.
	cursor string
}

// lostTopic is a topic of the reference that a reading lacks, or reads with fewer partitions.
type lostTopic struct {
	name string
	was  refTopic
	now  int
}

// followReading judges the reading of a cycle, keeps its reference when it is complete, and gives the state for
// Health. ctx is the context of the collection, cycle the one of the reading (it knows the brokers that were silent).
//
// absent are the topics the history holds open and the reading lacks (store.Capture.Held). The second result is the
// ones to close: none when the reading is incomplete or doubtful, or when the collection stops.
func (c *Cluster) followReading(ctx, cycle context.Context, gen uint64, topo *source.Topology, absent []string) (*ReadingIncomplete, []string) {
	c.mu.RLock()
	prev := c.health.ReadingIncomplete
	c.mu.RUnlock()
	octx, cancel := opinionContext(ctx, cycle)
	defer cancel()
	j := c.judgeReading(octx, gen, topo, absent)
	if ctx.Err() != nil { // a stop in the middle of the question: nothing is concluded
		return prev, nil
	}
	if j.adopt != nil {
		c.incomplete.adopt(gen, j.adopt)
		c.incomplete.mu.Lock()
		c.incomplete.cursor = j.cursor
		c.incomplete.mu.Unlock()
	}
	if j.inc == nil {
		return nil, j.closed
	}
	j.inc.Since = c.clk.Now().UnixMilli()
	if prev != nil {
		j.inc.Since = prev.Since
	}
	return j.inc, nil
}

// IncompleteBy judges a reading made now, out of the cycles (the one that a preview of an action makes: it may fall
// on a broker that lags while the last collection was good) against the reference of the collector, asking other
// brokers when it must. It gives the state of the reading, nil when it is complete. It changes neither the
// reference nor Health.
//
// The reference is not enough to judge a preview. A topic made since the last collection is not in it, and a late
// reading that lacks only such topics loses nothing against it. So when the reference finds nothing, the total of
// partitions of the reading is also compared, as for a first reading (judgeTotal), with the greatest total of two
// other brokers: one that counts more says the reading incomplete. That is one read of the metadata of two other
// brokers (two requests) at each preview of an action on the whole cluster, and the cycles of the collector do not
// ask it. When no other broker answers, the verdict is the one of judgeTotal: the doubt, the preview is refused (a
// plan is not computed on a reading that cannot be compared). A source with no opinion (the simulator) keeps the
// reference alone. A refusal that rests on the total alone is played again once, after two seconds, before it is
// given (playAgain).
func (c *Cluster) IncompleteBy(ctx context.Context, topo *source.Topology) *ReadingIncomplete {
	gen, _ := c.begin()
	each, total := previewTimes(c.ReadTook())
	ctx, cancel := context.WithTimeout(source.WithReadTimeout(ctx, each), total)
	defer cancel()
	j := c.judgeReading(ctx, gen, topo, nil)
	if j.inc == nil && c.incomplete.reference(gen) != nil { // with no reference, judgeReading has compared the total
		op, _ := c.src.(OpinionSource)
		j = judgeTotal(ctx, op, topo)
	}
	if j.inc != nil && j.inc.Topics == 0 && j.inc.Broker != nil { // a refusal that rests on the total alone
		j = c.playAgain(ctx, j, topo)
	}
	if j.inc != nil {
		j.inc.Since = c.clk.Now().UnixMilli()
	}
	return j.inc
}

// playAgain plays a refusal on the total once more after replayPause. The total of another broker, read a moment
// after the reading, may differ from it without the reading being late. That holds for topics deleted in between
// (the others now count less) and not for topics made in between: the total of the reading is not read again, so
// the others still count more and the refusal stands. The second reading stands, whichever way it goes. When it gets no answer, or the wait is cut short by
// the end of ctx, the first verdict stands. A reading that is late on a deletion that was granted is not told apart
// by this: that is a limit.
func (c *Cluster) playAgain(ctx context.Context, first judgement, topo *source.Topology) judgement {
	op, _ := c.src.(OpinionSource)
	timer := time.NewTimer(replayPause)
	defer timer.Stop()
	select {
	case <-timer.C:
	case <-ctx.Done():
		return first
	}
	second := judgeTotal(ctx, op, topo)
	if second.inc != nil && second.inc.Broker == nil { // no answer: the doubt of a second reading is not worth more
		return first
	}
	return second
}

// opinionContext gives the second opinion its own time, with the brokers set aside by the reading in its cycle
// (it does not ask them again), and the stop of the collection.
func opinionContext(ctx, cycle context.Context) (context.Context, context.CancelFunc) {
	o, cancel := context.WithTimeout(context.WithoutCancel(cycle), opinionBudget)
	stop := context.AfterFunc(ctx, cancel)
	return o, func() { stop(); cancel() }
}

func (c *Cluster) judgeReading(ctx context.Context, gen uint64, topo *source.Topology, absent []string) judgement {
	op, _ := c.src.(OpinionSource)
	ref := c.incomplete.reference(gen)
	if ref == nil {
		j := judgeTotal(ctx, op, topo)
		if j.inc != nil {
			return j
		}
		if len(absent) == 0 || op == nil {
			j.closed = absent
			return j
		}
		// The total is complete, but the other brokers hide the same topics as this one (a right lost on a prefix, a
		// topic deleted since): equal totals say nothing of the names the history holds open. They are asked by name,
		// against an empty reference; the reference adopted is the one of the reading.
		ref = map[string]refTopic{}
	}
	lost := lostTopics(ref, topo)
	// The history may hold a topic that the reference does not (an incomplete reading wrote it, the reference did not
	// move): it is asked about, and before the others, or it would be closed on a reading that nobody checked.
	named := make(map[string]bool, len(lost))
	for _, l := range lost {
		named[l.name] = true
	}
	var unseen []lostTopic
	for _, name := range absent {
		if !named[name] {
			unseen = append(unseen, lostTopic{name: name})
		}
	}
	// Past the sample, the next reading goes on after the last name asked.
	cursor := c.incomplete.after(gen)
	lost = append(rotateAfter(unseen, cursor, func(l lostTopic) string { return l.name }), rotateAfter(lost, cursor, func(l lostTopic) string { return l.name })...)
	if len(lost) == 0 || op == nil {
		return judgement{adopt: referenceOf(topo, ref, nil), closed: absent}
	}
	sample := make([]string, 0, min(len(lost), kafkaclient.OpinionSample))
	for _, l := range lost[:min(len(lost), kafkaclient.OpinionSample)] {
		sample = append(sample, l.name)
	}
	// The brokers are asked one after the other, and the questions stop at the first that knows more than the
	// reading: it is incomplete, and no more broker is of use. Only if all that answer ignore the topics is it
	// a deletion. When the budget runs out before one has said more, those that answered stand (they are the
	// opinions there are: a reading is not held back for the brokers that were not reached); with none, it is
	// the doubt.
	ops, err := op.TopicsOpinions(ctx, topo, sample, opinionBrokers, func(o source.TopicsOpinion) bool {
		for _, l := range lost[:len(sample)] {
			if v := o.Topics[l.name]; v.Err == nil && v.Known && v.Partitions > l.now {
				return true
			}
		}
		return false
	})
	if c.log.Enabled(ctx, slog.LevelDebug) {
		answered := make([]string, 0, len(ops))
		for _, o := range ops {
			known := 0
			for _, l := range lost[:len(sample)] {
				if v := o.Topics[l.name]; v.Err == nil && v.Known {
					known++
				}
			}
			answered = append(answered, fmt.Sprintf("%d:%d/%d known", o.Broker, known, len(sample)))
		}
		readBy := int32(-1) // a seed answered
		if topo.ReadBy != nil {
			readBy = *topo.ReadBy
		}
		c.log.Debug("second opinion", "lost", len(lost), "asked", len(sample), "read_by", readBy, "answered", answered, "err", err)
	}
	switch {
	case err != nil || (len(ops) == 0 && len(topo.Brokers) > 1):
		// Brokers are there, none says anything: the reading cannot be told from a lagging one.
		return judgement{inc: lostState(lost, nil)}
	case len(ops) == 0:
		return judgement{adopt: referenceOf(topo, ref, nil), closed: absent} // a cluster of one broker: no one to disagree
	}
	concluded := map[string]bool{}
	for _, l := range lost[:len(sample)] {
		for _, o := range ops {
			v := o.Topics[l.name]
			switch {
			case v.Err != nil: // a right refused, a topic not ready: not an opinion
			case v.Known && v.Partitions > l.now:
				b := o.Broker
				return judgement{inc: lostState(lost, &b)}
			default:
				concluded[l.name] = true
			}
		}
	}
	// None knows more than the reading. A topic of the sample that no broker gave an opinion on stays as the
	// reference had it: the question is asked again at the next reading.
	var undecided map[string]bool
	for _, name := range sample {
		if !concluded[name] {
			if undecided == nil {
				undecided = map[string]bool{}
			}
			undecided[name] = true
		}
	}
	// The reading is complete: what it lacks is gone, all of it at the date of this reading, past the sample too when
	// the whole sample concluded. Else the sample says nothing of the others (a right lost on a prefix hides its
	// topics from the list and refuses them one by one): only the names that concluded are closed, the others stay
	// open and are asked at the next reading, from the name after the last asked. The absence is computed anew at
	// each capture.
	if undecided == nil {
		return judgement{adopt: referenceOf(topo, ref, nil), closed: absent}
	}
	for _, l := range lost[len(sample):] {
		undecided[l.name] = true
	}
	closed := slices.DeleteFunc(slices.Clone(absent), func(name string) bool { return undecided[name] })
	return judgement{adopt: referenceOf(topo, ref, undecided), closed: closed, cursor: sample[len(sample)-1]}
}

// rotateAfter puts first the names that sort after cursor, then the others (the list is kept sorted by name).
func rotateAfter[T any](list []T, cursor string, name func(T) string) []T {
	if cursor == "" {
		return list
	}
	i := sort.Search(len(list), func(i int) bool { return name(list[i]) > cursor })
	if i == 0 || i == len(list) {
		return list
	}
	return append(slices.Clone(list[i:]), list[:i]...)
}

// judgeTotal judges a reading that has no reference (the first of the session, or the first since the cluster
// changed, or since no reading was complete) by its total of partitions against the one of another broker.
func judgeTotal(ctx context.Context, op OpinionSource, topo *source.Topology) judgement {
	adopt := judgement{adopt: referenceOf(topo, nil, nil)}
	if op == nil {
		return adopt
	}
	read := topo.Counts().Partitions
	n, from, ok, err := op.TotalOpinion(ctx, topo)
	switch {
	case err != nil || (!ok && len(topo.Brokers) > 1):
		return judgement{inc: &ReadingIncomplete{}}
	case !ok:
		return adopt
	case n > read:
		return judgement{inc: &ReadingIncomplete{Partitions: n - read, Broker: &from}}
	}
	return adopt
}

// lostTopics lists, by name, the topics of the reference that topo lacks or reads with fewer partitions at an unchanged
// ID. A topic that topo gives with an error is neither: its partitions are not read, which is not a loss.
func lostTopics(ref map[string]refTopic, topo *source.Topology) []lostTopic {
	var out []lostTopic
	for name, was := range ref {
		t := topo.Topic(name)
		switch {
		case t == nil:
			out = append(out, lostTopic{name: name, was: was})
		case t.Err != "":
		case was.id != "" && t.ID != "" && was.id != t.ID: // recreated
		case len(t.Partitions) < was.parts:
			out = append(out, lostTopic{name: name, was: was, now: len(t.Partitions)})
		}
	}
	slices.SortFunc(out, func(a, b lostTopic) int { return cmp.Compare(a.name, b.name) })
	return out
}

// lostState is the state that says what the lost topics lack; broker is the one that knows them, nil in the doubt.
func lostState(lost []lostTopic, broker *int32) *ReadingIncomplete {
	s := &ReadingIncomplete{Topics: len(lost), Broker: broker}
	for _, l := range lost {
		s.Partitions += l.was.parts - l.now
	}
	return s
}

// referenceOf is the reference that topo makes: what it reads of each topic. A topic it gives with an error, and a
// topic in keep, are kept as the old reference had them.
func referenceOf(topo *source.Topology, old map[string]refTopic, keep map[string]bool) map[string]refTopic {
	ref := make(map[string]refTopic, len(topo.Topics))
	for i := range topo.Topics {
		t := &topo.Topics[i]
		if t.Err != "" {
			if was, ok := old[t.Name]; ok {
				ref[t.Name] = was
			}
			continue
		}
		ref[t.Name] = refTopic{id: t.ID, parts: len(t.Partitions)}
	}
	for name := range keep {
		if was, ok := old[name]; ok {
			ref[name] = was
		}
	}
	return ref
}

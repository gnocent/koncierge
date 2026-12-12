package collector

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"sync"
	"testing"
	"time"

	"koncierge/internal/kafkaclient"
	"koncierge/internal/source"
)

// cutSource is the simulator whose reading is edited as a broker that lags would give it: topics missing,
// partitions short. It has no second opinion (the simulator has none: see opinionSource).
type cutSource struct {
	source.Source
	mu   sync.Mutex
	edit func(*source.Topology)
}

func (s *cutSource) cut(edit func(*source.Topology)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.edit = edit
}

func (s *cutSource) Topology(ctx context.Context) (*source.Topology, error) {
	t, err := s.Source.Topology(ctx)
	s.mu.Lock()
	edit := s.edit
	s.mu.Unlock()
	if err == nil && edit != nil {
		edit(t)
	}
	return t, err
}

// opinionSource is a cutSource that gives a second opinion as the test says: what the other brokers answer by name,
// and for the total. It notes what it was asked.
type opinionSource struct {
	*cutSource
	omu    sync.Mutex
	topics func(names []string) ([]source.TopicsOpinion, error)
	total  func() (int, int32, bool, error)
	// asked are the lists of names asked, totals how many times the total was, and inCycle whether each was asked in a cycle.
	asked   [][]string
	caps    []int
	served  [][]int32 // the brokers whose opinion was given, by question: the ones asked
	totals  int
	inCycle []bool
	// budgets are the time left to each question of a total when it was asked (0 when its context has no end).
	budgets []time.Duration
	// readTimeouts are the bound of each read of a broker that the question carried (source.ReadTimeout), by question.
	readTimeouts []time.Duration
}

// TopicsOpinions gives the opinions that the test says, as the source does: in order, n of them at most, up to the
// first that stop says true of. It notes the cap it was given (caps).
func (s *opinionSource) TopicsOpinions(ctx context.Context, _ *source.Topology, names []string, n int, stop func(source.TopicsOpinion) bool) ([]source.TopicsOpinion, error) {
	s.omu.Lock()
	defer s.omu.Unlock()
	s.asked = append(s.asked, slices.Clone(names))
	s.caps = append(s.caps, n)
	s.inCycle = append(s.inCycle, kafkaclient.InCycle(ctx))
	s.readTimeouts = append(s.readTimeouts, source.ReadTimeout(ctx))
	if s.topics == nil {
		return nil, nil
	}
	all, err := s.topics(names)
	var out []source.TopicsOpinion
	var served []int32
	for _, o := range all {
		if len(out) >= n {
			break
		}
		out = append(out, o)
		served = append(served, o.Broker)
		if stop != nil && stop(o) {
			break
		}
	}
	s.served = append(s.served, served)
	return out, err
}

func (s *opinionSource) TotalOpinion(ctx context.Context, _ *source.Topology) (int, int32, bool, error) {
	s.omu.Lock()
	defer s.omu.Unlock()
	s.totals++
	s.inCycle = append(s.inCycle, kafkaclient.InCycle(ctx))
	var left time.Duration
	if end, ok := ctx.Deadline(); ok {
		left = time.Until(end)
	}
	s.budgets = append(s.budgets, left)
	s.readTimeouts = append(s.readTimeouts, source.ReadTimeout(ctx))
	if s.total == nil {
		return 0, 0, false, nil
	}
	return s.total()
}

func (s *opinionSource) counts() (asked, totals int) {
	s.omu.Lock()
	defer s.omu.Unlock()
	return len(s.asked), s.totals
}

// withoutTopics gives an edit that leaves the topics out of the reading.
func withoutTopics(names ...string) func(*source.Topology) {
	return func(t *source.Topology) {
		t.Topics = slices.DeleteFunc(t.Topics, func(tp source.Topic) bool { return slices.Contains(names, tp.Name) })
	}
}

// bulk gives an edit that adds n topics of one partition each, named bulk-00, bulk-01... to the reading.
func bulk(n int) func(*source.Topology) {
	return func(t *source.Topology) {
		for i := range n {
			t.Topics = append(t.Topics, source.Topic{Name: fmt.Sprintf("bulk-%02d", i), ID: fmt.Sprintf("id-bulk-%02d", i), Partitions: []source.Partition{{ID: 0, Leader: 1}}})
		}
		sort.Slice(t.Topics, func(i, j int) bool { return t.Topics[i].Name < t.Topics[j].Name })
	}
}

// viewsOf says of each name what the topology says of it, as a broker that knows the topic would; ignorant gives the
// answer of a broker that does not know it.
func viewsOf(full *source.Topology) func(string) kafkaclient.TopicView {
	return func(name string) kafkaclient.TopicView {
		if t := full.Topic(name); t != nil {
			return kafkaclient.TopicView{Known: true, ID: t.ID, Partitions: len(t.Partitions)}
		}
		return kafkaclient.TopicView{}
	}
}

func ignorant(string) kafkaclient.TopicView { return kafkaclient.TopicView{} }

// opinion makes the second opinion of one broker, answering each name as view says.
func opinion(broker int32, view func(string) kafkaclient.TopicView) func(names []string) ([]source.TopicsOpinion, error) {
	return func(names []string) ([]source.TopicsOpinion, error) {
		o := source.TopicsOpinion{Broker: broker, Topics: map[string]kafkaclient.TopicView{}}
		for _, n := range names {
			o.Topics[n] = view(n)
		}
		return []source.TopicsOpinion{o}, nil
	}
}

// incompleteRig is a collector on a simulator that lags when the test says, with a first complete reading taken (the
// reference), and the topology as it is when complete.
type incompleteRig struct {
	*rig
	src  *opinionSource
	full *source.Topology
}

func newIncompleteRig(t *testing.T) *incompleteRig {
	t.Helper()
	r := newRig(t)
	src := &opinionSource{cutSource: &cutSource{Source: r.sim}}
	r.coll.SetSource(src)
	full, err := r.sim.Topology(r.ctx)
	if err != nil {
		t.Fatal(err)
	}
	src.total = func() (int, int32, bool, error) { return full.Counts().Partitions, 3, true, nil }
	ir := &incompleteRig{rig: r, src: src, full: full}
	ir.read() // the first reading: the total is the one of the other broker, the reference is made
	if h := r.coll.Health(); h.ReadingIncomplete != nil {
		t.Fatalf("the first complete reading is said incomplete: %+v", h.ReadingIncomplete)
	}
	return ir
}

// read takes a topology reading, then 30 s pass.
func (ir *incompleteRig) read() *Health {
	ir.t.Helper()
	ir.coll.CollectTopology(ir.ctx)
	ir.clk.Advance(30 * time.Second)
	h := ir.coll.Health()
	if !h.LastTopologyOK {
		ir.t.Fatalf("the reading failed: %+v", h)
	}
	return &h
}

func (ir *incompleteRig) incomplete() *ReadingIncomplete { return ir.coll.Health().ReadingIncomplete }

func (ir *incompleteRig) refOf(name string) (refTopic, bool) {
	gen, _ := ir.coll.begin()
	r, ok := ir.coll.incomplete.reference(gen)[name]
	return r, ok
}

// A reading that loses a part of the topics, while another broker knows them, is incomplete and the reference does
// not move; it ends when the reading comes back.
func TestIncompleteReadingFallsWhenTheReadingReturns(t *testing.T) {
	ir := newIncompleteRig(t)
	ir.src.topics = opinion(3, viewsOf(ir.full))
	ir.src.cut(withoutTopics("orders", "payments", "clickstream"))

	ir.read()
	inc := ir.incomplete()
	if inc == nil || inc.Topics != 3 || inc.Partitions != 6+3+12 || inc.Broker == nil || *inc.Broker != 3 {
		t.Fatalf("the reading that lost three topics: %+v", inc)
	}
	if asked, _ := ir.src.counts(); asked != 1 {
		t.Errorf("the other brokers were asked %d times, want 1", asked)
	}
	since := inc.Since
	if was, ok := ir.refOf("orders"); !ok || was.parts != 6 {
		t.Errorf("the reference moved: %+v %v", was, ok)
	}
	ir.read() // it lasts, and its date is the one of the first
	if inc := ir.incomplete(); inc == nil || inc.Since != since {
		t.Errorf("the second reading: %+v, want the state since %d", inc, since)
	}
	ir.src.cut(nil)
	ir.read()
	if inc := ir.incomplete(); inc != nil {
		t.Errorf("the reading is back, the state stands: %+v", inc)
	}
	for i, c := range ir.src.inCycle {
		if !c {
			t.Errorf("the question %d was not asked in the cycle of the reading", i)
		}
	}
	// A reading short of partitions only (the topic is there) is a loss as well.
	ir.src.cut(func(t *source.Topology) {
		for i := range t.Topics {
			if t.Topics[i].Name == "orders" {
				t.Topics[i].Partitions = t.Topics[i].Partitions[:2]
			}
		}
	})
	ir.read()
	if inc := ir.incomplete(); inc == nil || inc.Topics != 1 || inc.Partitions != 4 {
		t.Errorf("a topic short of partitions: %+v", inc)
	}
}

// What every other broker ignores is a deletion: nothing is said, and the reading is the reference, so that the
// next one asks nothing.
func TestIncompleteReadingOfARealDeletionSaysNothing(t *testing.T) {
	ir := newIncompleteRig(t)
	ir.src.topics = func(names []string) ([]source.TopicsOpinion, error) {
		a, _ := opinion(3, ignorant)(names)
		b, _ := opinion(4, ignorant)(names)
		return append(a, b...), nil
	}
	ir.src.cut(withoutTopics("orders", "payments", "clickstream"))
	ir.read()
	if inc := ir.incomplete(); inc != nil {
		t.Fatalf("a deletion that all brokers confirm: %+v", inc)
	}
	if _, ok := ir.refOf("orders"); ok {
		t.Error("the reference keeps a topic that is gone")
	}
	ir.read()
	if asked, _ := ir.src.counts(); asked != 1 || ir.incomplete() != nil {
		t.Errorf("asked %d times, state %+v: the second reading has nothing to ask", asked, ir.incomplete())
	}
}

// brokers makes the second opinion of several brokers, numbered from 3, each answering as its view says: the others
// are asked in turn. It notes which opinions it handed out (served), the brokers that were really asked.
func brokers(views ...func(string) kafkaclient.TopicView) func(names []string) ([]source.TopicsOpinion, error) {
	return func(names []string) ([]source.TopicsOpinion, error) {
		var out []source.TopicsOpinion
		for i, view := range views {
			o := source.TopicsOpinion{Broker: int32(3 + i), Topics: map[string]kafkaclient.TopicView{}}
			for _, n := range names {
				o.Topics[n] = view(n)
			}
			out = append(out, o)
		}
		return out, nil
	}
}

// The case of the bench: the first two other brokers lag as the one of the reading does, the third knows. The
// reading is incomplete, and it is the third that says it.
func TestIncompleteReadingWhenOnlyTheThirdOtherBrokerKnows(t *testing.T) {
	ir := newIncompleteRig(t)
	ir.src.topics = brokers(ignorant, ignorant, viewsOf(ir.full), viewsOf(ir.full))
	ir.src.cut(withoutTopics("orders", "payments"))
	ir.read()
	inc := ir.incomplete()
	if inc == nil || inc.Topics != 2 || inc.Partitions != 6+3 || inc.Broker == nil || *inc.Broker != 5 {
		t.Fatalf("two brokers lag, the third knows: %+v, want incomplete by broker 5", inc)
	}
	if was, ok := ir.refOf("orders"); !ok || was.parts != 6 {
		t.Errorf("the reference moved: %+v %v", was, ok)
	}
	if want := []int{opinionBrokers}; !slices.Equal(ir.src.caps, want) {
		t.Errorf("cap of the brokers asked %v, want %v", ir.src.caps, want)
	}
}

// The brokers are asked in turn and the questions stop at the first that knows more: the brokers after it are not
// asked, and the one that said it is the one named.
func TestIncompleteReadingStopsAtTheFirstBrokerThatKnowsMore(t *testing.T) {
	ir := newIncompleteRig(t)
	ir.src.topics = brokers(ignorant, viewsOf(ir.full), viewsOf(ir.full), viewsOf(ir.full))
	ir.src.cut(withoutTopics("orders"))
	ir.read()
	inc := ir.incomplete()
	if inc == nil || inc.Broker == nil || *inc.Broker != 4 {
		t.Fatalf("incomplete %+v, want by broker 4 (the second asked)", inc)
	}
	if want := [][]int32{{3, 4}}; !slices.EqualFunc(ir.src.served, want, slices.Equal[[]int32]) {
		t.Errorf("brokers asked %v, want %v: the ones after the first that knows are not asked", ir.src.served, want)
	}
}

// A limit: when every broker that is asked lags too, the loss is taken for a deletion and the reading is adopted.
// Nothing tells a topic that all the brokers have not learnt from one that is gone.
func TestIncompleteReadingAdoptedWhenAllTheOtherBrokersLag(t *testing.T) {
	ir := newIncompleteRig(t)
	ir.src.topics = brokers(ignorant, ignorant, ignorant)
	ir.src.cut(withoutTopics("orders", "payments"))
	ir.read()
	if inc := ir.incomplete(); inc != nil {
		t.Errorf("every other broker lags: %+v, want the reading taken for a deletion (the limit)", inc)
	}
	if _, ok := ir.refOf("orders"); ok {
		t.Error("the reference keeps a topic that every broker ignores")
	}
}

// A topic with another ID is a topic recreated, not one cut; a topic that the reading gives with an error of right
// is not absent: nobody is asked, and the reference does not forget the partitions of the second.
func TestIncompleteReadingIgnoresRecreationAndRefusedRights(t *testing.T) {
	ir := newIncompleteRig(t)
	ir.src.topics = opinion(3, viewsOf(ir.full)) // if asked, it would say incomplete
	ir.src.cut(func(t *source.Topology) {
		for i := range t.Topics {
			switch t.Topics[i].Name {
			case "orders": // recreated with fewer partitions
				t.Topics[i].ID = "another-id"
				t.Topics[i].Partitions = t.Topics[i].Partitions[:2]
			case "payments": // not authorized now
				t.Topics[i].Err = "TOPIC_AUTHORIZATION_FAILED"
				t.Topics[i].Partitions = nil
			}
		}
	})
	ir.read()
	if inc := ir.incomplete(); inc != nil {
		t.Errorf("recreated and refused topics: %+v", inc)
	}
	if asked, _ := ir.src.counts(); asked != 0 {
		t.Errorf("the other brokers were asked %d times, want none", asked)
	}
	if was, ok := ir.refOf("orders"); !ok || was.id != "another-id" || was.parts != 2 {
		t.Errorf("the recreated topic in the reference: %+v %v", was, ok)
	}
	if was, ok := ir.refOf("payments"); !ok || was.parts != 3 {
		t.Errorf("the refused topic in the reference: %+v %v", was, ok)
	}
}

// A first reading has no reference: it is compared with the total of another broker, again at each reading until
// one is complete, and the state ends when the reading reaches that total.
func TestFirstReadingShorterThanTheTotalOfAnotherBroker(t *testing.T) {
	r := newRig(t)
	src := &opinionSource{cutSource: &cutSource{Source: r.sim}}
	r.coll.SetSource(src)
	full, err := r.sim.Topology(r.ctx)
	if err != nil {
		t.Fatal(err)
	}
	src.total = func() (int, int32, bool, error) { return full.Counts().Partitions, 5, true, nil }
	src.cut(withoutTopics("orders"))
	ir := &incompleteRig{rig: r, src: src, full: full}

	ir.read()
	inc := ir.incomplete()
	if inc == nil || inc.Topics != 0 || inc.Partitions != 6 || inc.Broker == nil || *inc.Broker != 5 {
		t.Fatalf("a first reading short of 6 partitions: %+v", inc)
	}
	ir.read()
	if _, totals := src.counts(); totals != 2 || ir.incomplete() == nil {
		t.Errorf("total asked %d times, state %+v: the comparison is made again at each reading", totals, ir.incomplete())
	}
	src.cut(nil)
	ir.read()
	if inc := ir.incomplete(); inc != nil {
		t.Errorf("the reading reached the total: %+v", inc)
	}
	ir.read()
	if _, totals := src.counts(); totals != 3 {
		t.Errorf("total asked %d times: a complete reading is the reference, and the total is no longer asked", totals)
	}
}

// Other brokers that are known and that do not answer: the reading cannot be told from a lagging one, it is said
// incomplete (doubt), with no broker, and the question is asked again at the next reading. At a first reading too.
func TestIncompleteReadingInDoubtWhenNoOtherBrokerAnswers(t *testing.T) {
	silent := errors.New("no answer")
	for name, answer := range map[string]func([]string) ([]source.TopicsOpinion, error){
		"error":    func([]string) ([]source.TopicsOpinion, error) { return nil, silent },
		"nobody":   func([]string) ([]source.TopicsOpinion, error) { return nil, nil }, // all set aside in the cycle
		"in error": opinion(3, func(string) kafkaclient.TopicView { return kafkaclient.TopicView{Err: silent} }),
	} {
		t.Run(name, func(t *testing.T) {
			ir := newIncompleteRig(t)
			ir.src.topics = answer
			ir.src.cut(withoutTopics("orders"))
			ir.read()
			inc := ir.incomplete()
			if name == "in error" {
				// An opinion in error is no opinion on the topic: no conclusion, the reference keeps it.
				if inc != nil {
					t.Errorf("topics given in error by the others: %+v", inc)
				}
				if was, ok := ir.refOf("orders"); !ok || was.parts != 6 {
					t.Errorf("the reference forgot the topic that nobody confirmed gone: %+v %v", was, ok)
				}
				ir.read()
				if asked, _ := ir.src.counts(); asked != 2 {
					t.Errorf("asked %d times, want the question again", asked)
				}
				return
			}
			if inc == nil || inc.Broker != nil || inc.Topics != 1 || inc.Partitions != 6 {
				t.Fatalf("no broker answers: %+v", inc)
			}
			ir.read()
			if asked, _ := ir.src.counts(); asked != 2 || ir.incomplete() == nil {
				t.Errorf("asked %d times, state %+v: the question is asked again", asked, ir.incomplete())
			}
		})
	}
	t.Run("first reading", func(t *testing.T) {
		r := newRig(t)
		src := &opinionSource{cutSource: &cutSource{Source: r.sim}, total: func() (int, int32, bool, error) { return 0, 0, false, silent }}
		r.coll.SetSource(src)
		ir := &incompleteRig{rig: r, src: src}
		ir.read()
		if inc := ir.incomplete(); inc == nil || inc.Broker != nil {
			t.Fatalf("a first reading that no broker confirms: %+v", inc)
		}
		src.total = func() (int, int32, bool, error) { return 0, 0, false, nil } // known brokers, but set aside in the cycle
		ir.read()
		if inc := ir.incomplete(); inc == nil {
			t.Error("brokers listed and none to ask: the doubt must hold")
		}
	})
}

// A cluster of one broker has no one to disagree with, and the simulator has no second opinion: neither is ever said
// to read incompletely, at the first reading or after, whatever is lost (a limit).
func TestIncompleteReadingNeverWithOneBrokerOrTheSimulator(t *testing.T) {
	one := func(t *source.Topology) { t.Brokers = t.Brokers[:1] }
	cases := map[string]func(*rig) (source.Source, *opinionSource){
		"one broker": func(r *rig) (source.Source, *opinionSource) {
			s := &opinionSource{cutSource: &cutSource{Source: r.sim}}
			s.cut(one)
			return s, s
		},
		"simulator": func(r *rig) (source.Source, *opinionSource) { return &cutSource{Source: r.sim}, nil },
	}
	for name, build := range cases {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			src, op := build(r)
			r.coll.SetSource(src)
			ir := &incompleteRig{rig: r}
			ir.read()
			cut := func(drop ...string) {
				edit := withoutTopics(drop...)
				if op != nil {
					op.cut(func(t *source.Topology) { one(t); edit(t) })
				} else {
					src.(*cutSource).cut(edit)
				}
			}
			cut("orders", "payments")
			ir.read()
			cut("clickstream", "hot-events", "legacy-events")
			ir.read()
			if inc := ir.incomplete(); inc != nil {
				t.Errorf("%+v", inc)
			}
			if op != nil {
				if _, totals := op.counts(); totals != 1 {
					t.Errorf("the total was asked %d times, want once (the first reading: a complete reading is the reference)", totals)
				}
			}
		})
	}
}

// With more than 50 topics in cause, 50 names are asked, the first by name, and one of them known by another
// broker is enough to say the reading incomplete: all the topics in cause count.
func TestIncompleteReadingAsksFiftyNamesAtMost(t *testing.T) {
	ir := newIncompleteRig(t)
	ir.src.cut(bulk(60))
	ir.read() // the reference holds the 60 topics
	names := make([]string, 60)
	for i := range names {
		names[i] = fmt.Sprintf("bulk-%02d", i)
	}
	ir.src.cut(nil)
	ir.src.topics = func(asked []string) ([]source.TopicsOpinion, error) {
		o := source.TopicsOpinion{Broker: 4, Topics: map[string]kafkaclient.TopicView{}}
		for _, n := range asked {
			o.Topics[n] = kafkaclient.TopicView{}
		}
		o.Topics["bulk-49"] = kafkaclient.TopicView{Known: true, ID: "id-bulk-49", Partitions: 1} // the last one asked
		return []source.TopicsOpinion{o}, nil
	}
	ir.read()
	inc := ir.incomplete()
	if inc == nil || inc.Topics != 60 || inc.Partitions != 60 || inc.Broker == nil || *inc.Broker != 4 {
		t.Fatalf("sixty topics lost: %+v", inc)
	}
	if len(ir.src.asked) != 1 || !slices.Equal(ir.src.asked[0], names[:50]) {
		t.Errorf("names asked: %v, want the first 50 by name", ir.src.asked)
	}
}

// A reading made now, out of the cycles, is judged against the reference without moving it nor Health.
func TestIncompleteByJudgesAFreshReadingAndKeepsTheReference(t *testing.T) {
	ir := newIncompleteRig(t)
	ir.src.cut(withoutTopics("orders", "payments"))
	fresh, err := ir.src.Topology(ir.ctx)
	if err != nil {
		t.Fatal(err)
	}
	ir.src.topics = opinion(3, viewsOf(ir.full))
	inc := ir.coll.IncompleteBy(ir.ctx, fresh)
	if inc == nil || inc.Topics != 2 || inc.Partitions != 9 || inc.Broker == nil || *inc.Broker != 3 || inc.Since == 0 {
		t.Fatalf("a fresh reading that lost two topics: %+v", inc)
	}
	if ir.incomplete() != nil {
		t.Error("the judgement of a fresh reading raised the state of the collector")
	}
	if ir.src.inCycle[len(ir.src.inCycle)-1] {
		t.Error("the question of a fresh reading was asked as in a cycle")
	}
	// Every broker ignores them: a deletion, nothing is said, and the reference is still the one of the collection.
	// (After a real deletion the other brokers count what the reading counts: the total of a preview agrees.)
	ir.src.topics = opinion(3, ignorant)
	full := ir.src.total
	ir.src.total = func() (int, int32, bool, error) { return fresh.Counts().Partitions, 3, true, nil }
	if inc := ir.coll.IncompleteBy(ir.ctx, fresh); inc != nil {
		t.Errorf("a deletion: %+v", inc)
	}
	ir.src.total = full
	if was, ok := ir.refOf("orders"); !ok || was.parts != 6 {
		t.Errorf("the reference moved with a fresh reading: %+v %v", was, ok)
	}
	// A complete one, and a collector that has no reference yet (the total is the judge).
	ir.src.cut(nil)
	whole, _ := ir.src.Topology(ir.ctx)
	if inc := ir.coll.IncompleteBy(ir.ctx, whole); inc != nil {
		t.Errorf("a complete fresh reading: %+v", inc)
	}
	r := newRig(t)
	src := &opinionSource{cutSource: &cutSource{Source: r.sim}, total: ir.src.total}
	r.coll.SetSource(src)
	src.cut(withoutTopics("orders"))
	short, _ := src.Topology(r.ctx)
	if inc := r.coll.IncompleteBy(r.ctx, short); inc == nil || inc.Partitions != 6 {
		t.Errorf("a fresh reading with no reference, short of 6 partitions: %+v", inc)
	}
}

// A preview whose reading lacks only topics that the reference does not hold (made since the last collection, the
// reference being short too) loses nothing against it: it is judged by its total of partitions against the other
// brokers, which count more. The cycles of the collector ask no total on a healthy cluster.
func TestIncompleteByComparesTheTotalWhenTheReferenceIsShort(t *testing.T) {
	ir := newIncompleteRig(t) // the reference is the reading of a moment when ten topics were not there yet
	now, _ := ir.sim.Topology(ir.ctx)
	bulk(10)(now)
	ir.src.topics = opinion(4, viewsOf(now))
	ir.src.total = func() (int, int32, bool, error) { return now.Counts().Partitions, 4, true, nil }
	asked0, totals0 := ir.src.counts()
	late, _ := ir.src.Topology(ir.ctx) // the preview falls on the broker that lags: it serves what the reference holds

	inc := ir.coll.IncompleteBy(ir.ctx, late)
	asked1, totals1 := ir.src.counts()
	if inc == nil || inc.Partitions != 10 || inc.Topics != 0 || inc.Broker == nil || *inc.Broker != 4 || inc.Since == 0 {
		t.Fatalf("a reading short of 10 partitions against the other brokers: %+v", inc)
	}
	// The refusal rests on the total alone: it is asked again once before it is given (the others still count more).
	if totals1-totals0 != 2 || asked1 != asked0 {
		t.Errorf("a total asked %d times, by name %d times; want two totals and no name", totals1-totals0, asked1-asked0)
	}
	if ir.incomplete() != nil {
		t.Error("the judgement of a preview raised the state of the collector")
	}

	// The same reading, and the others agree: complete.
	ir.src.total = func() (int, int32, bool, error) { return late.Counts().Partitions, 4, true, nil }
	if inc := ir.coll.IncompleteBy(ir.ctx, late); inc != nil {
		t.Errorf("all the brokers agree: %+v", inc)
	}
	// No other broker answers: the doubt of judgeTotal, the preview is refused.
	ir.src.total = func() (int, int32, bool, error) { return 0, 0, false, errors.New("no answer") }
	if inc := ir.coll.IncompleteBy(ir.ctx, late); inc == nil || inc.Broker != nil {
		t.Errorf("no other broker answers: %+v, want the doubt", inc)
	}

	// The cycles of the collector ask no total on a healthy cluster: only the previews do.
	ir.src.total = func() (int, int32, bool, error) { return late.Counts().Partitions, 4, true, nil }
	_, before := ir.src.counts()
	ir.read()
	ir.read()
	if _, after := ir.src.counts(); after != before {
		t.Errorf("the cycles asked %d totals on a healthy cluster, want none", after-before)
	}
	if ir.incomplete() != nil {
		t.Errorf("a healthy cluster: %+v", ir.incomplete())
	}
}

// A preview is an action that waits: its second opinion has 10 s, not the minute of a cycle. The brokers that stay
// mute are then the doubt, said at the end of those 10 s.
func TestIncompleteByAsksTheTotalWithinTenSeconds(t *testing.T) {
	ir := newIncompleteRig(t)
	whole, _ := ir.src.Topology(ir.ctx) // the reference finds nothing: the total is the judge
	ir.src.total = func() (int, int32, bool, error) { return 0, 0, false, errors.New("no answer") }
	before := len(ir.src.budgets)
	if inc := ir.coll.IncompleteBy(ir.ctx, whole); inc == nil {
		t.Fatal("no broker answers: want the doubt")
	}
	if len(ir.src.budgets) != before+1 {
		t.Fatalf("the total was asked %d times", len(ir.src.budgets)-before)
	}
	if left := ir.src.budgets[before]; left <= 0 || left > 10*time.Second {
		t.Errorf("the total was asked with %s left, want 10 s at most", left)
	}
}

// Each read of a total is bounded to 5 s under a preview only: the reading of a cycle keeps the step of the client,
// since at 100 000 partitions the read of a total may take longer than 5 s, and a cycle that gave up on it would
// say every reading unconfirmed, and every action refused with it.
func TestTheTotalOfACycleIsNotBoundedTo5SecondsButTheOneOfAPreviewIs(t *testing.T) {
	ir := newIncompleteRig(t) // the first reading, in a cycle, asked the total
	if len(ir.src.readTimeouts) == 0 {
		t.Fatal("the first reading did not ask the total")
	}
	for i, d := range ir.src.readTimeouts {
		if d != 0 {
			t.Errorf("question %d of a cycle carried a bound of %s on each read, want none", i, d)
		}
	}
	whole, _ := ir.src.Topology(ir.ctx)
	before := len(ir.src.readTimeouts)
	ir.coll.IncompleteBy(ir.ctx, whole)
	if len(ir.src.readTimeouts) != before+1 {
		t.Fatalf("the preview asked %d questions, want 1 (the total)", len(ir.src.readTimeouts)-before)
	}
	if d := ir.src.readTimeouts[before]; d != 5*time.Second {
		t.Errorf("the preview bound each read to %s, want 5 s", d)
	}
}

// The opinion by name of a preview is asked of the brokers one after the other, each within 5 s: the budget of the
// preview is not for the first that is mute.
func TestEachQuestionByNameOfAPreviewIsBoundedTo5Seconds(t *testing.T) {
	ir := newIncompleteRig(t)
	ir.src.cut(withoutTopics("orders", "payments"))
	fresh, _ := ir.src.Topology(ir.ctx)
	ir.src.topics = opinion(3, viewsOf(ir.full))
	before := len(ir.src.readTimeouts)
	if inc := ir.coll.IncompleteBy(ir.ctx, fresh); inc == nil || inc.Topics != 2 {
		t.Fatalf("two topics lost: %+v", inc)
	}
	if len(ir.src.readTimeouts) != before+1 {
		t.Fatalf("the preview asked %d questions by name, want 1", len(ir.src.readTimeouts)-before)
	}
	if d := ir.src.readTimeouts[before]; d != 5*time.Second {
		t.Errorf("the preview bound each read to %s, want 5 s", d)
	}
	// The reading of a cycle, which asks the same, keeps the step of the client.
	before = len(ir.src.readTimeouts)
	ir.read()
	for _, d := range ir.src.readTimeouts[before:] {
		if d != 0 {
			t.Errorf("a question of a cycle carried a bound of %s on each read, want none", d)
		}
	}
}

// A refusal that rests on the total alone is played again once, after a short wait, before it is given: the total
// of another broker, read a moment before or after the reading, may differ without the reading being late (topics
// made or deleted in between). The second answer stands.
func TestIncompleteByPlaysAgainARefusalOnTheTotal(t *testing.T) {
	ir := newIncompleteRig(t)
	whole, _ := ir.src.Topology(ir.ctx)
	parts := whole.Counts().Partitions

	// The others count more the first time, the same the second: the preview is accepted.
	calls := 0
	ir.src.total = func() (int, int32, bool, error) {
		calls++
		if calls == 1 {
			return parts + 3, 4, true, nil
		}
		return parts, 4, true, nil
	}
	_, before := ir.src.counts()
	start := time.Now()
	if inc := ir.coll.IncompleteBy(ir.ctx, whole); inc != nil {
		t.Errorf("the total agreed at the second reading: %+v", inc)
	}
	if _, after := ir.src.counts(); after-before != 2 {
		t.Errorf("the total was asked %d times, want 2", after-before)
	}
	if took := time.Since(start); took < time.Second {
		t.Errorf("the second reading came after %s, want a wait of about 2 s", took)
	}

	// The others count more both times: refused, with what the second reading says.
	calls = 0
	ir.src.total = func() (int, int32, bool, error) {
		calls++
		return parts + calls, 4, true, nil
	}
	_, before = ir.src.counts()
	inc := ir.coll.IncompleteBy(ir.ctx, whole)
	if inc == nil || inc.Partitions != 2 || inc.Broker == nil || *inc.Broker != 4 {
		t.Errorf("the others count more twice: %+v, want a gap of 2 (the second reading)", inc)
	}
	if _, after := ir.src.counts(); after-before != 2 {
		t.Errorf("the total was asked %d times, want 2", after-before)
	}

	// The doubt (no broker answers) is not played again: the budget is for the brokers that are mute.
	ir.src.total = func() (int, int32, bool, error) { return 0, 0, false, errors.New("no answer") }
	_, before = ir.src.counts()
	if inc := ir.coll.IncompleteBy(ir.ctx, whole); inc == nil || inc.Broker != nil {
		t.Errorf("no broker answers: %+v, want the doubt", inc)
	}
	if _, after := ir.src.counts(); after-before != 1 {
		t.Errorf("the doubt asked the total %d times, want 1", after-before)
	}

	// A second reading that gets no answer leaves the first verdict.
	calls = 0
	ir.src.total = func() (int, int32, bool, error) {
		calls++
		if calls == 1 {
			return parts + 3, 4, true, nil
		}
		return 0, 0, false, errors.New("no answer")
	}
	if inc := ir.coll.IncompleteBy(ir.ctx, whole); inc == nil || inc.Partitions != 3 || inc.Broker == nil {
		t.Errorf("the second reading got no answer: %+v, want the first verdict", inc)
	}
}

// A refusal on the lost topics (a broker knows them) is a refusal by name, not by the total: it is not played again.
func TestIncompleteByDoesNotPlayAgainARefusalOnTopics(t *testing.T) {
	ir := newIncompleteRig(t)
	ir.src.cut(withoutTopics("orders", "payments"))
	fresh, _ := ir.src.Topology(ir.ctx)
	ir.src.topics = opinion(3, viewsOf(ir.full))
	_, before := ir.src.counts()
	asked0, _ := ir.src.counts()
	start := time.Now()
	if inc := ir.coll.IncompleteBy(ir.ctx, fresh); inc == nil || inc.Topics != 2 {
		t.Fatalf("two topics lost: %+v", inc)
	}
	asked1, after := ir.src.counts()
	if after != before || asked1-asked0 != 1 {
		t.Errorf("%d totals and %d questions by name, want none and one", after-before, asked1-asked0)
	}
	if took := time.Since(start); took > time.Second {
		t.Errorf("a refusal on topics waited %s", took)
	}
}

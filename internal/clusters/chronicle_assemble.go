package clusters

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"koncierge/internal/chronicle"
	"koncierge/internal/operations"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// chronicleDeps are the readers of one chronicle: the real ones in the route, fakes in the tests.
type chronicleDeps struct {
	Hist       chronicleHistory // nil: the history is not open (nothing read of the events)
	Others     chronicleOthersSource
	Journal    chronicleGestureSource
	Topo       *source.Topology
	Connectors map[string][]string
	ConnGroups map[string]string // consumer group of each connector (key as Connectors), from its configuration; absent: connect-<name>
	SeenUntil  int64
	Interval   time.Duration
	Cluster    string
	Teams      []string // of the object
	Subjects   []string // subjects of the registry that the name of each ties to the topic (candidates, topicLinks checks them)
}

// ChronicleAnswer is what the route gives.
type ChronicleAnswer struct {
	Object   chronicle.Object `json:"object"`
	Items    []chronicle.Item `json:"items"`
	Partial  bool             `json:"partial,omitempty"`
	Pending  bool             `json:"pending,omitempty"`
	Gestures bool             `json:"gestures"` // false: the reader does not read the journal, so no gesture is in it
	NearMore int              `json:"near_more,omitempty"`
	// NearAt is the date (ms) of the state the neighbours are read from: always the present one (the latest capture), never the
	// date asked; NearToday says that the window ended before it, so that the neighbours are today's and may not be those of then.
	NearAt    int64 `json:"near_at,omitempty"`
	NearToday bool  `json:"near_today,omitempty"`
	// Collection says how fresh the reading of the cluster is: the chronicle is read from the history, so a stopped or late collection
	// shows here, not as a failed request.
	Collection *ChronicleCollection `json:"collection,omitempty"`
	Before     *chronicle.Before    `json:"before,omitempty"` // "just before": only when the route was asked with before=
}

// ChronicleCollection: LastSeen is the date (ms) of the latest capture (0: none yet); State is "ok", "late" (the latest capture is
// older than twice the interval: the cluster is unreachable or the collection stopped, since LastSeen) or "none".
type ChronicleCollection struct {
	State    string `json:"state"`
	LastSeen int64  `json:"last_seen"`
}

// gestureKind says that the action of a gesture is the kind that makes the change (gestureFor), or, for a change with no entry in it, no.
func gestureKind(change, gesture chronicle.Item) bool {
	return slicesContains(gestureFor[change.Type], store.AuditActionKind(gesture.Type))
}

func slicesContains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

// chronicleGestureDetails is all that the chronicle says of the details of a gesture: that brokers were named, that Kafka did not answer.
func chronicleGestureDetails(g ChronicleGesture) json.RawMessage {
	switch {
	case g.Away && g.Unsure:
		return json.RawMessage(`{"away":true,"unsure":true}`)
	case g.Unsure:
		return json.RawMessage(`{"unsure":true}`)
	}
	return json.RawMessage(`{"away":true}`)
}

// buildChronicle reads and puts together the chronicle of an object: events, holes, others and gestures (when the caller may
// read them), then Build. withNear adds the neighbours (one hop).
func buildChronicle(ctx context.Context, d chronicleDeps, self chronicle.Object, withNear bool, from, to int64, seeGestures bool) (ChronicleAnswer, error) {
	ans := ChronicleAnswer{Object: self, Gestures: seeGestures}
	var near []chronicle.Near
	if withNear {
		near, ans.NearMore = chronicle.Neighbours(d.Topo, self)
		if self.Kind == chronicle.KindTopic {
			near = append(near, topicLinks(d.Topo, self.Name, d.Connectors, d.Subjects)...)
		}
		for _, n := range connectLinks(d.Topo, self, d.Connectors, d.ConnGroups) { // a topic or a group of the topology is not twice a neighbour
			if !slices.Contains(near, n) && !slices.ContainsFunc(near, func(x chronicle.Near) bool { return x.Object == n.Object }) {
				near = append(near, n)
			}
		}
		if len(near) > chronicle.MaxNear { // the merged list is bounded, not only the topology's
			ans.NearMore += len(near) - chronicle.MaxNear
			near, ans.Partial = near[:chronicle.MaxNear], true
		}
	}
	var items []chronicle.Item
	add := func(it chronicle.Item) { items = append(items, it) }
	conv := func(evs ChronicleEvents, src string) {
		ans.Partial = ans.Partial || evs.Partial
		for _, e := range evs.Items {
			lo := e.TsLo
			if lo == e.TsHi {
				lo = 0
			}
			if !seeGestures { // the entry of the audit trail is for who may read the journal
				e.Event = withoutAuditID([]store.Event{e.Event})[0]
			}
			var own struct {
				Actor string `json:"actor"`
			}
			_ = json.Unmarshal(e.Details, &own)
			add(chronicle.Item{Source: src, Type: e.Type, TsLo: lo, Ts: e.TsHi, Object: e.Object, Relation: e.Relation, Count: e.Count, Ref: e.ID, Week: e.Week, Details: e.Details, Author: own.Actor, Covers: chronicle.ACLCovers(e.Type, e.Details)})
		}
	}
	if d.Hist != nil {
		gaps, err := readChronicleGaps(ctx, d.Hist, from, to)
		if err != nil {
			return ans, err
		}
		evs, err := readChronicleEventsTo(ctx, d.Hist, self, near, from, to, d.Interval, d.SeenUntil, gapReach(gaps, to))
		if err != nil {
			return ans, err
		}
		ans.Pending = evs.Pending
		conv(evs, "event")
		conv(gaps, "gap") // a hole is not a change: the reader draws it apart
		lvl, err := readChronicleClusterLevel(ctx, d.Hist, self, from, to, d.Interval)
		if err != nil {
			return ans, err
		}
		conv(lvl, "event")
	}
	oth, err := readChronicleOthers(ctx, d.Others, d.Cluster, self, near, d.Teams, withNear, from, to)
	if err != nil {
		return ans, err
	}
	ans.Partial = ans.Partial || oth.Partial
	at := chronicleAttachOf(self, near)
	for _, e := range oth.Episodes {
		n := at.ofEpisode(e)
		lo, hi := spanIn(e.Opened, e.Closed, to)
		add(chronicle.Item{Source: "episode", Type: e.Alert, TsLo: lo, Ts: hi, Object: n.Object, Relation: n.Relation, Ref: e.ID, Ongoing: goesOn(e.Closed, to)})
	}
	for _, o := range oth.Operations {
		n := at.ofOperation(o)
		start, end := o.Start, o.End
		if o.Started > 0 {
			start = o.Started
		}
		if o.Ended > 0 {
			end = o.Ended
		}
		lo, hi := spanIn(start, end, to)
		add(chronicle.Item{Source: "operation", Type: o.Kind, Author: o.Author, TsLo: lo, Ts: hi, Object: n.Object, Relation: n.Relation, Ref: o.ID, Ongoing: goesOn(end, to)})
	}
	for _, j := range oth.Jobs {
		n := at.of(j.Target)
		if n.Name == self.Name && self.Kind == chronicle.KindBroker {
			n = chronicle.Near{Object: self, Relation: chronicle.RelSelf}
		}
		lo, hi := spanIn(j.Created, j.Ended, to)
		add(chronicle.Item{Source: "job", Type: j.Kind, Author: j.Actor, TsLo: lo, Ts: hi, Object: n.Object, Relation: n.Relation, Ref: j.ID, Ongoing: goesOn(j.Ended, to)})
	}
	for _, a := range oth.Annotations {
		add(chronicle.Item{Source: "annotation", Type: a.Nature, TsLo: a.From, Ts: max(a.To, a.From), Object: chronicle.Object{Kind: a.Scope, Name: a.Name}, Relation: at.relationOf(chronicle.Object{Kind: a.Scope, Name: a.Name}), Ref: a.ID, Author: a.Author, Text: a.Text})
	}
	gs, cut, err := readChronicleGestures(ctx, d.Journal, d.Cluster, self, near, from, to, seeGestures)
	if err != nil {
		return ans, err
	}
	ans.Partial = ans.Partial || cut
	for _, g := range gs {
		it := chronicle.Item{Source: "gesture", Type: g.Action, Ts: g.Ts, Object: g.Object, Relation: at.relationOf(g.Object), Ref: g.ID, Actor: g.Actor}
		if g.Away || g.Unsure {
			it.Details = chronicleGestureDetails(g)
		}
		add(it)
	}
	var more bool
	ans.Items, more = chronicle.BuildSpan(items, func(c chronicle.Item) (int64, int64) {
		return gestureSpan(Change{TsLo: c.TsLo, TsHi: c.Ts}, d.Interval)
	}, gestureKind)
	ans.Partial = ans.Partial || more
	chronicle.SetKeys(ans.Items)
	if withNear && d.Topo != nil {
		ans.NearAt = d.Topo.At
		ans.NearToday = ans.NearAt > 0 && to+d.Interval.Milliseconds() < ans.NearAt
	}
	return ans, nil
}

// goesOn says that what ended at end (0: not yet) is still going at the end of the window.
func goesOn(end, to int64) bool { return end == 0 || end > to }

// spanIn is the interval of what began at start and ended at end (0: it goes on), cut to the end of the window: it may have begun
// before the window, so the newest bound is its end, not its start. An instant is (0, at), the convention of the other elements.
func spanIn(start, end, to int64) (lo, hi int64) {
	hi = to
	if end > 0 {
		hi = min(end, to)
	}
	if hi <= start {
		return 0, start
	}
	return start, hi
}

// chronicleAttach finds the object of the chronicle that an episode, an operation or a job is about: the object itself or one of
// its neighbours, by name (as the events are, by subject). An ACL is never one: its name is that of a resource, which a topic
// or a group may share.
type chronicleAttach struct {
	self   chronicle.Near
	byKey  map[string]chronicle.Near
	kinded map[string]chronicle.Near // by kind and name: a topic and a group may share a name
	near   []chronicle.Near
}

func chronicleAttachOf(self chronicle.Object, near []chronicle.Near) chronicleAttach {
	a := chronicleAttach{self: chronicle.Near{Object: self, Relation: chronicle.RelSelf}, byKey: map[string]chronicle.Near{}, kinded: map[string]chronicle.Near{}, near: near}
	a.byKey[self.Name] = a.self
	a.kinded[self.Kind+"|"+self.Name] = a.self
	for _, n := range near {
		if _, ok := a.byKey[n.Name]; !ok && n.Kind != kindACL {
			a.byKey[n.Name] = n
		}
		if _, ok := a.kinded[n.Kind+"|"+n.Name]; !ok && n.Kind != kindACL {
			a.kinded[n.Kind+"|"+n.Name] = n
		}
	}
	return a
}

// of is the first of the names that is the object or one of its neighbours; the object itself when none is.
func (a chronicleAttach) of(names ...string) chronicle.Near {
	for _, n := range names {
		if x, ok := a.byKey[n]; ok {
			return x
		}
	}
	return a.self
}

// ofEpisode is the object that an episode is about, by the kind that its alert gives to each name; the object itself when none is.
func (a chronicleAttach) ofEpisode(e store.Episode) chronicle.Near {
	for _, c := range episodeObjects(e) {
		if c.kind == "" {
			if x, ok := a.byKey[c.name]; ok {
				return x
			}
		} else if x, ok := a.kinded[c.kind+"|"+c.name]; ok {
			return x
		}
	}
	return a.self
}

// relationOf is the relation of an object of the chronicle to the object itself: self, that of the neighbour it is, or none (an
// annotation of the team or of the cluster, which belongs to no step of "just before" by its object).
func (a chronicleAttach) relationOf(o chronicle.Object) string {
	if o == a.self.Object {
		return chronicle.RelSelf
	}
	for _, n := range a.near {
		if n.Object == o {
			return n.Relation
		}
	}
	return ""
}

// ofOperation is the broker of the scope that is the object or a neighbour; else the operation is the cluster's.
func (a chronicleAttach) ofOperation(o store.Operation) chronicle.Near {
	var sc operations.Scope
	_ = json.Unmarshal(o.Scope, &sc)
	for _, b := range sc.Brokers {
		if x, ok := a.byKey[strconv.Itoa(int(b))]; ok && x.Kind == chronicle.KindBroker {
			return x
		}
	}
	if a.self.Kind == chronicle.KindCluster { // the operation of the cluster is the object's own
		return a.self
	}
	return chronicle.Near{Object: chronicle.Object{Kind: chronicle.KindCluster}, Relation: RelCluster}
}

// chronicleCache keeps an answer a minute by cluster, object, window, neighbours and right to see the gestures. It belongs to
// the registry (as orgMemo does): two servers share nothing.
type chronicleCache struct {
	mu sync.Mutex
	m  map[string]chronicleKept
}

type chronicleKept struct {
	at  int64
	ans ChronicleAnswer
}

// chronicleKey is what an answer depends on: never serve one of a right, of a window or of an object to another.
func chronicleKey(cluster string, self chronicle.Object, from, to int64, near, see bool, back int64) string {
	return fmt.Sprint(cluster, "|", self.Kind, "|", self.Name, "|", from, "|", to, "|", near, "|", see, "|", back)
}

// forget drops the answers of a cluster: a note written, changed or removed shows at once, not a minute later.
func (c *chronicleCache) forget(cluster string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for k := range c.m {
		if strings.HasPrefix(k, cluster+"|") {
			delete(c.m, k)
		}
	}
}

func (c *chronicleCache) kept(key string, now int64, make func() (ChronicleAnswer, error)) (ChronicleAnswer, error) {
	c.mu.Lock()
	if k, ok := c.m[key]; ok && now-k.at < 60_000 {
		c.mu.Unlock()
		return k.ans, nil
	}
	c.mu.Unlock()
	ans, err := make()
	if err != nil {
		return ans, err
	}
	c.mu.Lock()
	if c.m == nil || len(c.m) > 256 {
		c.m = map[string]chronicleKept{}
	}
	c.m[key] = chronicleKept{now, ans}
	c.mu.Unlock()
	return ans, nil
}

var _ = store.EvTopicCreated

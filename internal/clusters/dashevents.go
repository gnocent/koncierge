package clusters

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"koncierge/internal/chronicle"
	"koncierge/internal/dashboard"
	"koncierge/internal/diag"
	"koncierge/internal/rules"
	"koncierge/internal/store"
)

// eventLanes are the lanes of the form events, always all of them, in this order.
var eventLanes = []string{"alerts", "brokers", "topics", "operations", "notes"}

// eventsLane is one lane of the form events.
type eventsLane struct {
	Key   string           `json:"key"`
	Items []chronicle.Item `json:"items"`
}

// eventsAnswer is the answer of a block of the form events.
type eventsAnswer struct {
	From    int64        `json:"from"`
	To      int64        `json:"to"`
	Lanes   []eventsLane `json:"lanes"`
	Partial bool         `json:"partial"`
}

// eventsData answers a block of the form events: the chronicle of the cluster over the window of the block, plus every episode,
// move job and note of the cluster (the chronicle of the cluster keeps only some of them), ranged by lane (laneOf), oldest first.
func (h *handlers) eventsData(ctx context.Context, c *Cluster, b dashboard.Block, see bool, out blockData) (blockData, error) {
	a := &eventsAnswer{Lanes: make([]eventsLane, 0, len(eventLanes))}
	for _, k := range eventLanes {
		a.Lanes = append(a.Lanes, eventsLane{Key: k, Items: []chronicle.Item{}})
	}
	out.Events = a
	st := h.s.Store()
	if st == nil {
		return out, nil
	}
	span := dashboard.WindowLen(b.Window)
	if span <= 0 {
		span = 24 * time.Hour
	}
	to := h.s.Now().UnixMilli()
	to = (to + 59_999) / 60_000 * 60_000 // to the minute, as the route of the chronicle does, so that the memory is shared
	from := to - span.Milliseconds()
	a.From, a.To = from, to
	id := c.Cfg.ID
	self := chronicle.Object{Kind: chronicle.KindCluster}
	key := chronicleKey(id, self, from, to, false, see, 0)
	ans, err := h.reg.chronicleMem.kept(key, h.s.Now().UnixMilli(), func() (ChronicleAnswer, error) {
		d := chronicleDeps{Others: st, Journal: st, Cluster: id}
		if hist := c.History(); hist != nil {
			d.Hist = hist
		}
		if c.coll != nil {
			d.Topo = c.coll.Latest().Topology
			d.SeenUntil, d.Interval = c.latestCaptureAt(), chronicleInterval(c.Cfg.Collect, d.Topo)
		}
		d.Connectors, d.ConnGroups = c.connectorTopics(), c.connectorGroups()
		ans, err := buildChronicle(ctx, d, self, false, from, to, see)
		ans.Collection = collectionOf(d.SeenUntil, d.Interval, h.s.Now().UnixMilli())
		return ans, err
	})
	if err != nil {
		return out, err
	}
	items := append([]chronicle.Item(nil), ans.Items...) // the memory's slice is shared: never appended to
	a.Partial = ans.Partial
	have := map[string]bool{}
	for _, it := range items {
		have[it.Source+"|"+fmt.Sprint(it.Ref)] = true
	}
	add := func(it chronicle.Item) {
		if k := it.Source + "|" + fmt.Sprint(it.Ref); !have[k] {
			have[k] = true
			items = append(items, it)
		}
	}
	at := chronicleAttachOf(self, nil)
	eps, err := st.EpisodesBetween(ctx, []string{id}, from, to)
	if err != nil {
		return out, err
	}
	a.Partial = a.Partial || len(eps) >= store.EpisodesBetweenMost
	for _, e := range eps { // as buildChronicle does (chronicle_assemble.go, the loop on oth.Episodes), with the first object
		o := episodeObjectOf(c, e)
		lo, hi := spanIn(e.Opened, e.Closed, to)
		add(chronicle.Item{Source: "episode", Type: e.Alert, TsLo: lo, Ts: hi, Object: o, Relation: at.relationOf(o), Ref: e.ID, Ongoing: goesOn(e.Closed, to)})
	}
	jobs, err := st.MoveJobsNear(ctx, id, from, to)
	if err != nil {
		return out, err
	}
	a.Partial = a.Partial || len(jobs) >= store.NearJobsMost
	for _, j := range jobs { // as the loop on oth.Jobs
		n := at.of(j.Target)
		lo, hi := spanIn(j.Created, j.Ended, to)
		add(chronicle.Item{Source: "job", TsLo: lo, Ts: hi, Object: n.Object, Relation: n.Relation, Ref: j.ID, Ongoing: goesOn(j.Ended, to)})
	}
	notes, err := st.Annotations(ctx, id, from, to)
	if err != nil {
		return out, err
	}
	for _, n := range notes { // as the loop on oth.Annotations
		o := chronicle.Object{Kind: n.Scope, Name: n.Name}
		add(chronicle.Item{Source: "annotation", Type: n.Nature, TsLo: n.From, Ts: max(n.To, n.From), Object: o, Relation: at.relationOf(o), Ref: n.ID})
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].Ts > items[j].Ts })
	if len(items) > chronicle.MaxItems {
		items, a.Partial = items[:chronicle.MaxItems], true
	}
	if items == nil {
		items = []chronicle.Item{}
	}
	chronicle.SetKeys(items)
	for _, it := range items { // the cap is applied: the lanes are filled from the newest, then each is put oldest first
		if lane, keep := laneOf(it, see); keep {
			for i := range a.Lanes {
				if a.Lanes[i].Key == lane {
					a.Lanes[i].Items = append(a.Lanes[i].Items, it)
				}
			}
		}
	}
	for i := range a.Lanes {
		l := a.Lanes[i].Items
		sort.SliceStable(l, func(x, y int) bool { return l[x].Ts < l[y].Ts })
	}
	return out, nil
}

// laneOf is the lane of an element of the form events, and whether it is kept at all. A gesture is for who operates the cluster
// (see): for the others it is left out. Whatever is not named (a source, an event type) falls in the lane operations.
func laneOf(it chronicle.Item, see bool) (lane string, keep bool) {
	switch it.Source {
	case "episode":
		return "alerts", true
	case "annotation":
		return "notes", true
	case "gesture":
		return "notes", see
	case "event":
		switch {
		case strings.HasPrefix(it.Type, "broker_"), strings.HasPrefix(it.Type, "log_dir_"):
			return "brokers", true
		case strings.HasPrefix(it.Type, "topic_"):
			return "topics", true
		}
	}
	return "operations", true // operation, job, gap, the other events, and any other source
}

// episodeObjectOf is the object that an episode is about: the first that its alert gives a kind to; for a rule of the operators
// (rule_crossed), the kind of the scope of the metric of the rule (group, topic, broker) and the first object it names. The cluster when the
// episode does not say, a machine included: the chronicle has no such object.
func episodeObjectOf(c *Cluster, e store.Episode) chronicle.Object {
	if e.Kind == diag.KindRuleCrossed {
		if set := c.rules.Load(); set != nil && len(e.Items) > 0 {
			for _, r := range set.rules {
				if r.Name != e.Subject {
					continue
				}
				name := e.Items[0]
				switch r.Def.Scope {
				case rules.ScopeGroup:
					return chronicle.Object{Kind: chronicle.KindGroup, Name: name}
				case rules.ScopeTopic:
					return chronicle.Object{Kind: chronicle.KindTopic, Name: name}
				case rules.ScopeBroker:
					return chronicle.Object{Kind: chronicle.KindBroker, Name: name}
				}
			}
		}
		return chronicle.Object{Kind: chronicle.KindCluster}
	}
	for _, o := range episodeObjects(e) {
		if o.kind != "" {
			return chronicle.Object{Kind: o.kind, Name: o.name}
		}
	}
	return chronicle.Object{Kind: chronicle.KindCluster}
}

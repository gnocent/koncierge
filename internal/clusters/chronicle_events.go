package clusters

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"koncierge/internal/chronicle"
	"koncierge/internal/store"
)

// chronicleEventsMax is how many events one read keeps (the newest); the rest is said by Partial.
const chronicleEventsMax = 200

// chronicleSubjectsMax is how many subjects one query names (EventFilter.Subjects).
const chronicleSubjectsMax = 200

// chronicleHistory is what the chronicle reads of the history of a cluster (store.History).
type chronicleHistory interface {
	SearchEventsBudget(ctx context.Context, from, to int64, f store.EventFilter, limit int, before *store.EventCursor) ([]store.Event, *store.EventCursor, bool, error)
	EventGroups(ctx context.Context, from, to int64, f store.EventFilter, limit int) ([]store.EventGroup, int64, error)
	CountEventFacts(ctx context.Context, from, to int64, f store.EventFilter) (int, map[string]int, error)
}

// ChronicleEvent is a change of the history, with whose it is (the object or a neighbour). Count is more than 1 for the
// partitions of the object that were reassigned together.
type ChronicleEvent struct {
	store.Event
	Object   chronicle.Object
	Relation string
	Count    int
}

// ChronicleEvents is what was read: Partial says that the newest 200 were kept; Pending that a change of the last moments
// may still be seen by the next reading of the cluster (arbitrage 3).
type ChronicleEvents struct {
	Items   []ChronicleEvent
	Partial bool
	Pending bool
}

// eventKind is the kind of object that an event type is about ("" when it says nothing: the name alone decides). A topic and a
// group may share a name: a group deleted is never a change of the topic of that name.
func eventKind(t string) string {
	switch {
	case strings.HasPrefix(t, "group_"), strings.HasPrefix(t, "offsets_"):
		return chronicle.KindGroup
	case strings.HasPrefix(t, "topic_"), strings.HasPrefix(t, "partitions_"), strings.HasPrefix(t, "replicas_"):
		return chronicle.KindTopic
	case strings.HasPrefix(t, "connector_"):
		return chronicle.KindConnector
	case strings.HasPrefix(t, "broker_"), strings.HasPrefix(t, "log_dir"):
		return chronicle.KindBroker
	}
	return ""
}

// subjectOf is the subject that the events of an object carry.
func subjectOf(o chronicle.Object) string { return o.Name }

// readChronicleEvents reads the changes of an object and of its neighbours, by subject: never the events of the whole cluster
// (a cluster of 25 000 topics would drown the object). The replicas of the partitions are read for the object alone, by
// capture (a reassignment of 500 partitions is one element). The reading goes to `to` plus the period of capture, then keeps
// what began before `to`: a change seen after is an interval, not an instant. seenUntil is the date of the last reading
// of the cluster; when it is before to + interval, the answer is Pending.
func readChronicleEvents(ctx context.Context, h chronicleHistory, self chronicle.Object, near []chronicle.Near, from, to int64, interval time.Duration, seenUntil int64) (ChronicleEvents, error) {
	return readChronicleEventsTo(ctx, h, self, near, from, to, interval, seenUntil, 0)
}

// readChronicleEventsTo is readChronicleEvents that reads at least to reach: the end of a hole of the collection that covers `to`,
// where what happened in the window was seen only when the collection came back.
func readChronicleEventsTo(ctx context.Context, h chronicleHistory, self chronicle.Object, near []chronicle.Near, from, to int64, interval time.Duration, seenUntil, reach int64) (ChronicleEvents, error) {
	var res ChronicleEvents
	hi := max(to+interval.Milliseconds(), reach)
	res.Pending = seenUntil < hi
	types := chronicleSubjectTypes()

	rel := map[string]chronicle.Near{subjectOf(self): {Object: self, Relation: chronicle.RelSelf}}
	relBy := map[string]chronicle.Near{self.Kind + "|" + subjectOf(self): rel[subjectOf(self)]}
	subjects := []string{subjectOf(self)}
	for _, n := range near {
		if n.Kind == kindACL { // read whole, by readChronicleClusterLevel
			continue
		}
		if _, ok := relBy[n.Kind+"|"+subjectOf(n.Object)]; !ok {
			relBy[n.Kind+"|"+subjectOf(n.Object)] = n
		}
		if _, ok := rel[subjectOf(n.Object)]; !ok {
			rel[subjectOf(n.Object)] = n
			subjects = append(subjects, subjectOf(n.Object))
		}
	}
	keep := func(e store.Event) bool { // began before the end of the window
		lo := e.TsLo
		if lo == 0 {
			lo = e.TsHi
		}
		return lo < to
	}
	// The object is read alone, so that the neighbours never cut it; the cut is told before the filter on the end of the window.
	read := func(chunk []string) error {
		evs, _, _, err := h.SearchEventsBudget(ctx, from, hi, store.EventFilter{Types: types, Subjects: chunk}, chronicleEventsMax+1, nil)
		if err != nil {
			return err
		}
		if len(evs) > chronicleEventsMax {
			res.Partial = true
		}
		for _, e := range evs {
			if keep(e) {
				n, ok := relBy[eventKind(e.Type)+"|"+e.Subject]
				if !ok {
					if k := eventKind(e.Type); k != "" && slices.Contains([]string{chronicle.KindTopic, chronicle.KindGroup, chronicle.KindBroker, chronicle.KindConnector}, rel[e.Subject].Kind) {
						continue // the name is another kind of object's
					}
					n = rel[e.Subject]
				}
				res.Items = append(res.Items, ChronicleEvent{Event: e, Object: n.Object, Relation: n.Relation, Count: 1})
			}
		}
		return nil
	}
	if err := read(subjects[:1]); err != nil {
		return res, err
	}
	for chunk := range slices.Chunk(subjects[1:], chronicleSubjectsMax) {
		if err := read(chunk); err != nil {
			return res, err
		}
	}
	if typ := map[string]string{chronicle.KindTopic: store.EvReplicasChanged, chronicle.KindGroup: store.EvGroupRebalanced}[self.Kind]; typ != "" {
		gs, _, err := h.EventGroups(ctx, from, hi, store.EventFilter{Types: []string{typ}, Subject: subjectOf(self)}, chronicleEventsMax+1)
		if err != nil {
			return res, err
		}
		for _, g := range gs {
			e := store.Event{TsLo: g.TsLo, TsHi: g.TsHi, Type: g.Type, Severity: g.Severity, Subject: g.Subject}
			if keep(e) {
				res.Items = append(res.Items, ChronicleEvent{Event: e, Object: self, Relation: chronicle.RelSelf, Count: g.Count})
			}
		}
	}
	if self.Kind == chronicle.KindTopic {
		// The rebalances of the consumer groups that read the topic: their own type, read by their names, the newest 200 of the
		// period (the cut is told), and those that touch each other are one element.
		var names []string
		for _, n := range near {
			if n.Kind == chronicle.KindGroup && n.Name != "" && !slices.Contains(names, n.Name) {
				names = append(names, n.Name)
			}
		}
		var evs []store.Event
		for chunk := range slices.Chunk(names, chronicleSubjectsMax) {
			got, _, _, err := h.SearchEventsBudget(ctx, from, hi, store.EventFilter{Types: []string{store.EvGroupRebalanced}, Subjects: chunk}, chronicleEventsMax+1, nil)
			if err != nil {
				return res, err
			}
			evs = append(evs, got...)
		}
		slices.SortStableFunc(evs, func(a, b store.Event) int { return int(b.TsHi - a.TsHi) })
		if len(evs) > chronicleEventsMax {
			evs, res.Partial = evs[:chronicleEventsMax], true
		}
		slices.Reverse(evs) // oldest first, to fold those that touch
		var folded []ChronicleEvent
		for _, e := range evs {
			if !keep(e) {
				continue
			}
			lo := e.TsLo
			if lo == 0 {
				lo = e.TsHi
			}
			if i := slices.IndexFunc(folded, func(c ChronicleEvent) bool {
				return c.Subject == e.Subject && lo <= c.TsHi+interval.Milliseconds()
			}); i >= 0 {
				folded[i].TsHi, folded[i].Count = max(folded[i].TsHi, e.TsHi), folded[i].Count+1
				continue
			}
			n := relBy[chronicle.KindGroup+"|"+e.Subject]
			e.TsLo = lo
			folded = append(folded, ChronicleEvent{Event: e, Object: n.Object, Relation: n.Relation, Count: 1})
		}
		res.Items = append(res.Items, folded...)
	}
	slices.SortStableFunc(res.Items, func(a, b ChronicleEvent) int { return int(b.TsHi - a.TsHi) })
	if len(res.Items) > chronicleEventsMax { // the newest 200, the changes of the object first: a neighbour never takes its place
		selfs := 0
		for _, it := range res.Items {
			if it.Relation == chronicle.RelSelf {
				selfs++
			}
		}
		room := max(chronicleEventsMax-selfs, 0)
		kept := res.Items[:0:0]
		for _, it := range res.Items {
			if it.Relation == chronicle.RelSelf {
				kept = append(kept, it)
			} else if room > 0 {
				kept, room = append(kept, it), room-1
			}
		}
		res.Items, res.Partial = kept[:min(len(kept), chronicleEventsMax)], true
	}
	return res, nil
}

// chronicleSubjectTypes are the types read by the subject of an object or of a neighbour: the changes, those of a connector, of
// the registry and of a broker (its log directories included). Not replicas_changed (read by capture) nor the ACL (read
// whole, by readChronicleClusterLevel: their subject is the name of a resource, which a topic and a group may share).
func chronicleSubjectTypes() []string {
	types := slices.DeleteFunc(slices.Clone(store.ChangeTypes), func(t string) bool {
		return t == store.EvReplicasChanged || t == store.EvGroupRebalanced || t == store.EvACLAdded || t == store.EvACLRemoved
	})
	return append(types,
		store.EvConnectorCreated, store.EvConnectorDeleted, store.EvConnectorConfigChange, store.EvConnectorStateChanged,
		store.EvConnectorFailed, store.EvConnectorRecovered,
		store.EvSchemaRegistered, store.EvSchemaDeleted, store.EvSchemaLevelChanged, store.EvSchemaModeChanged,
		store.EvBrokerJoined, store.EvBrokerLeft, store.EvBrokerRestarted, store.EvBrokerLogDirsChanged,
		store.EvLogDirOffline, store.EvLogDirOnline)
}

// chronicleACLsMax is how many events of ACL one read keeps before saying that it is in part.
const chronicleACLsMax = 2000

// readChronicleClusterLevel reads what has no object of its own: the voters of the quorum, the global level and mode of the
// registry (subject "*"), and the ACL, that it keeps when they cover the object (ACLAbout). The ACL are read whole, 2 000 at
// most: past that the answer is Partial.
func readChronicleClusterLevel(ctx context.Context, h chronicleHistory, self chronicle.Object, from, to int64, interval time.Duration) (ChronicleEvents, error) {
	var res ChronicleEvents
	hi := to + interval.Milliseconds()
	keep := func(e store.Event) bool {
		lo := e.TsLo
		if lo == 0 {
			lo = e.TsHi
		}
		return lo < to
	}
	read := func(f store.EventFilter, limit int, obj chronicle.Object, rel string, about func(store.Event) bool) (bool, error) {
		evs, _, _, err := h.SearchEventsBudget(ctx, from, hi, f, limit+1, nil)
		if err != nil {
			return false, err
		}
		cut := len(evs) > limit
		evs = evs[:min(len(evs), limit)]
		for _, e := range evs {
			if keep(e) && (about == nil || about(e)) {
				res.Items = append(res.Items, ChronicleEvent{Event: e, Object: obj, Relation: rel, Count: 1})
			}
		}
		return cut, nil
	}
	cluster := chronicle.Object{Kind: chronicle.KindCluster}
	quorumRel := RelCluster
	if self.Kind == chronicle.KindCluster { // the cluster is the object: its own changes are its, whatever their subject
		quorumRel = chronicle.RelSelf
		for _, e := range clusterOwn {
			evs, _, _, err := h.SearchEventsBudget(ctx, from, hi, store.EventFilter{Types: e.types}, chronicleEventsMax+1, nil)
			if err != nil {
				return res, err
			}
			res.Partial = res.Partial || len(evs) > chronicleEventsMax
			for _, ev := range evs[:min(len(evs), chronicleEventsMax)] {
				if keep(ev) {
					res.Items = append(res.Items, ChronicleEvent{Event: ev, Object: chronicle.Object{Kind: e.kind, Name: ev.Subject}, Relation: chronicle.RelSelf, Count: 1})
				}
			}
		}
	}
	if _, err := read(store.EventFilter{Types: []string{store.EvQuorumVotersChanged}}, chronicleEventsMax, cluster, quorumRel, nil); err != nil {
		return res, err
	}
	if _, err := read(store.EventFilter{Types: []string{store.EvSchemaLevelChanged, store.EvSchemaModeChanged}, Subjects: []string{"*"}}, chronicleEventsMax, chronicle.Object{Kind: kindSchema, Name: "*"}, RelCluster, nil); err != nil {
		return res, err
	}
	if self.Kind == chronicle.KindTopic || self.Kind == chronicle.KindGroup {
		leftOut := false
		cut, err := read(store.EventFilter{Types: []string{store.EvACLAdded, store.EvACLRemoved}}, chronicleACLsMax, self, chronicle.RelSelf, // an ACL that covers the object is on its line (Covers says what it covers)
			func(e store.Event) bool {
				var o struct {
					Others int `json:"others"`
				}
				if json.Unmarshal(e.Details, &o) == nil && o.Others > 0 { // the collection bound its ACL events: some are not named
					leftOut = true
					return false
				}
				return chronicle.ACLAbout(self, e.Details)
			})
		if err != nil {
			return res, err
		}
		res.Partial = cut || leftOut
	}
	slices.SortStableFunc(res.Items, func(a, b ChronicleEvent) int { return int(b.TsHi - a.TsHi) })
	return res, nil
}

// clusterOwn are the changes that a chronicle of the cluster reads whole (the cluster is its object): the brokers that left or
// came, their disks and configuration, the topics.
var clusterOwn = []struct {
	kind  string
	types []string
}{
	{chronicle.KindBroker, []string{store.EvBrokerJoined, store.EvBrokerLeft, store.EvBrokerRestarted, store.EvBrokerLogDirsChanged,
		store.EvLogDirOffline, store.EvLogDirOnline, store.EvBrokerConfigChanged}},
	{chronicle.KindTopic, []string{store.EvTopicCreated, store.EvTopicDeleted, store.EvTopicConfigChanged}},
}

// RelCluster is the relation of what belongs to no object: the quorum, the global level of the registry.
const RelCluster = chronicle.RelCluster

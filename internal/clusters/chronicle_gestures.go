package clusters

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"koncierge/internal/chronicle"
	"koncierge/internal/store"
)

// chronicleGestureSource is what the chronicle reads of the journal of audit (store.Store).
type chronicleGestureSource interface {
	AuditObjects(ctx context.Context, cluster string, subjects []string, from, to int64) ([]store.AuditEntry, bool, error)
}

// ChronicleGesture is a gesture of Koncierge on the object or a neighbour. It carries no details: they are read when it is
// opened, by the route of the journal, under its own right.
type ChronicleGesture struct {
	ID     int64
	Ts     int64
	Actor  string
	Action string
	Target string
	Object chronicle.Object
	// Away: a removal of leaders (the entry names the brokers they leave), not an election of the preferred ones.
	Away bool
	// Unsure: it failed or was taken in part, and Kafka did not say whether it was done.
	Unsure bool
}

// readChronicleGestures reads the gestures of the object and of its neighbours (arbitrage 6: by subject, 500 at most, no
// details). Rule of the reader (arbitrage 7): who may not read the journal of audit (seeGestures false) is shown no gesture, no
// entry, no author drawn from the journal, and the journal is not even read. What the events carry, their own author, is
// not touched here. partial says that the newest 500 were kept.
func readChronicleGestures(ctx context.Context, src chronicleGestureSource, cluster string, self chronicle.Object, near []chronicle.Near, from, to int64, seeGestures bool) (out []ChronicleGesture, partial bool, err error) {
	if !seeGestures {
		return nil, false, nil
	}
	objects := map[string][]chronicle.Object{} // a topic and a group may share a name: the action says which one it was
	var subjects []string
	for _, o := range append([]chronicle.Object{self}, nearObjects(near)...) {
		s := subjectOf(o)
		if len(objects[s]) == 0 {
			subjects = append(subjects, s)
		}
		if !slices.Contains(objects[s], o) {
			objects[s] = append(objects[s], o)
		}
	}
	for chunk := range slices.Chunk(subjects, chronicleSubjectsMax) {
		entries, cut, err := src.AuditObjects(ctx, cluster, chunk, from, to)
		if err != nil {
			return nil, false, err
		}
		partial = partial || cut
		for _, e := range entries {
			sub := e.Target[len(cluster)+1:]
			if o, ok := gestureObject(objects[sub], e.Action); ok {
				var d struct{ Away, Unsure bool }
				json.Unmarshal(e.Details, &d)
				out = append(out, ChronicleGesture{ID: e.ID, Ts: e.Ts, Actor: e.Actor, Action: e.Action, Target: e.Target, Object: o, Away: d.Away, Unsure: d.Unsure})
			}
		}
	}
	slices.SortStableFunc(out, func(a, b ChronicleGesture) int { return int(b.Ts - a.Ts) })
	if len(out) > store.AuditObjectsMax {
		out, partial = out[:store.AuditObjectsMax], true
	}
	return out, partial, nil
}

func nearObjects(near []chronicle.Near) []chronicle.Object {
	out := make([]chronicle.Object, len(near))
	for i, n := range near {
		out[i] = n.Object
	}
	return out
}

// gestureObject is the one of the candidates (the object and its neighbours that carry the name of the gesture) that its action
// is about: "topic.delete" is about a topic, never about the group of the same name. An action with no kind goes to the first.
func gestureObject(cands []chronicle.Object, action string) (chronicle.Object, bool) {
	kind, _, _ := strings.Cut(store.AuditActionKind(action), ".")
	if !slices.Contains([]string{chronicle.KindTopic, chronicle.KindGroup, chronicle.KindConnector, chronicle.KindBroker}, kind) {
		kind = ""
	}
	for _, o := range cands {
		if kind == "" || o.Kind == kind {
			return o, true
		}
	}
	return chronicle.Object{}, false
}

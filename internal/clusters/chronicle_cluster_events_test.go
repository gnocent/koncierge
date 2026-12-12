package clusters

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"koncierge/internal/chronicle"
	"koncierge/internal/store"
)

// wholeHistory answers by types, and by subjects when some are given.
type wholeHistory struct {
	events  []store.Event
	filters []store.EventFilter
}

func (w *wholeHistory) SearchEventsBudget(_ context.Context, from, to int64, f store.EventFilter, limit int, _ *store.EventCursor) ([]store.Event, *store.EventCursor, bool, error) {
	w.filters = append(w.filters, f)
	var out []store.Event
	for _, e := range w.events {
		if e.TsHi >= from && e.TsHi <= to && slices.Contains(f.Types, e.Type) && (len(f.Subjects) == 0 || slices.Contains(f.Subjects, e.Subject)) {
			out = append(out, e)
		}
	}
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil, false, nil
}

func (w *wholeHistory) EventGroups(context.Context, int64, int64, store.EventFilter, int) ([]store.EventGroup, int64, error) {
	return nil, 0, nil
}

func TestChronicleClusterLevelACLQuorumAndGlobalRegistry(t *testing.T) {
	acl := func(id int64, typ, res, name, pat string) store.Event {
		return store.Event{ID: id, TsLo: 100, TsHi: 100, Type: typ, Subject: name,
			Details: []byte(fmt.Sprintf(`{"resource_type":%q,"resource_name":%q,"pattern":%q}`, res, name, pat))}
	}
	h := &wholeHistory{events: []store.Event{
		acl(1, store.EvACLAdded, "topic", "orders", "literal"),
		acl(2, store.EvACLRemoved, "topic", "ord", "prefixed"),
		acl(3, store.EvACLAdded, "topic", "payments", "literal"),
		acl(4, store.EvACLAdded, "group", "orders", "literal"),
		{ID: 5, TsLo: 100, TsHi: 100, Type: store.EvQuorumVotersChanged, Subject: "cid"},
		{ID: 6, TsLo: 100, TsHi: 100, Type: store.EvSchemaLevelChanged, Subject: "*"},
		{ID: 7, TsLo: 100, TsHi: 100, Type: store.EvSchemaLevelChanged, Subject: "orders-value"},
		{ID: 8, TsLo: 500, TsHi: 500, Type: store.EvQuorumVotersChanged, Subject: "cid"}, // after the window
	}}
	self := chronicle.Object{Kind: chronicle.KindTopic, Name: "orders"}
	res, err := readChronicleClusterLevel(context.Background(), h, self, 0, 300, time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	var ids []int64
	for _, it := range res.Items {
		ids = append(ids, it.ID)
	}
	slices.Sort(ids)
	if !slices.Equal(ids, []int64{1, 2, 5, 6}) || res.Partial {
		t.Errorf("the ACL that cover the topic, the quorum and the global level: %v %+v", ids, res)
	}
	// A broker has no ACL, and the other filters carry no subject-less read of anything else.
	b, _ := readChronicleClusterLevel(context.Background(), h, chronicle.Object{Kind: chronicle.KindBroker, Name: "1"}, 0, 300, time.Millisecond)
	if len(b.Items) != 2 {
		t.Errorf("a broker: quorum and registry only: %+v", b.Items)
	}
}

func TestChronicleClusterLevelACLCutIsSaid(t *testing.T) {
	h := &wholeHistory{}
	for i := 0; i < chronicleACLsMax+5; i++ {
		h.events = append(h.events, store.Event{ID: int64(i), TsLo: 1, TsHi: 1, Type: store.EvACLAdded, Subject: "orders",
			Details: []byte(`{"resource_type":"topic","resource_name":"orders","pattern":"literal"}`)})
	}
	res, _ := readChronicleClusterLevel(context.Background(), h, chronicle.Object{Kind: chronicle.KindTopic, Name: "orders"}, 0, 10, time.Millisecond)
	if !res.Partial || len(res.Items) != chronicleACLsMax {
		t.Errorf("partial=%v items=%d", res.Partial, len(res.Items))
	}
}

func TestChronicleSubjectTypesLeaveOutTheACLAndTheReplicas(t *testing.T) {
	ts := chronicleSubjectTypes()
	for _, bad := range []string{store.EvACLAdded, store.EvACLRemoved, store.EvReplicasChanged} {
		if slices.Contains(ts, bad) {
			t.Errorf("%s is not read by subject", bad)
		}
	}
	for _, good := range []string{store.EvConnectorConfigChange, store.EvSchemaRegistered, store.EvLogDirOffline, store.EvBrokerConfigChanged} {
		if !slices.Contains(ts, good) {
			t.Errorf("%s is read by subject", good)
		}
	}
}

func (*wholeHistory) CountEventFacts(context.Context, int64, int64, store.EventFilter) (int, map[string]int, error) {
	return 0, nil, nil
}

// Review 19: the event {"others": n} (the ACL that the collection left out) is not one of the object's, but the answer says it is in part.
func TestChronicleClusterLevelOthersACLMakeTheAnswerPartial(t *testing.T) {
	h := &wholeHistory{events: []store.Event{{ID: 1, TsLo: 5, TsHi: 5, Type: store.EvACLAdded, Subject: "*", Details: []byte(`{"others":12}`)}}}
	res, err := readChronicleClusterLevel(context.Background(), h, chronicle.Object{Kind: chronicle.KindTopic, Name: "orders"}, 0, 10, time.Millisecond)
	if err != nil || !res.Partial || len(res.Items) != 0 {
		t.Errorf("partial=%v items=%d err=%v", res.Partial, len(res.Items), err)
	}
}

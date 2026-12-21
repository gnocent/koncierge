package clusters

import (
	"context"
	"encoding/json"
	"testing"

	"koncierge/internal/chronicle"
	"koncierge/internal/dashboard"
	"koncierge/internal/rules"
	"koncierge/internal/store"
)

// eventsOf reads the answer of a block events of the cluster, 24 hours, as the server gives it.
func (r *rig) eventsOf(id string) eventsAnswer {
	r.t.Helper()
	raw := r.rawData(id, map[string]any{"form": "events", "clusters": []string{"demo"}, "object": "cluster",
		"selection": map[string]any{"mode": "all"}, "window": "24h"})
	var d struct {
		Events eventsAnswer `json:"events"`
	}
	if err := json.Unmarshal([]byte(raw), &d); err != nil {
		r.t.Fatal(err)
	}
	if len(d.Events.Lanes) != len(eventLanes) {
		r.t.Fatalf("lanes: %s", raw)
	}
	return d.Events
}

// laneOf puts each source and type in its lane, a gesture only for who operates the cluster.
func TestLaneOfRangesBySourceAndType(t *testing.T) {
	for _, c := range []struct {
		source, typ string
		see         bool
		lane        string
		keep        bool
	}{
		{"episode", "partitions_offline", false, "alerts", true},
		{"event", "broker_left", false, "brokers", true},
		{"event", "log_dir_offline", false, "brokers", true},
		{"event", "topic_created", false, "topics", true},
		{"event", "quorum_voters_changed", false, "operations", true},
		{"event", "schema.registered", false, "operations", true},
		{"event", "something_new", false, "operations", true},
		{"operation", "", false, "operations", true},
		{"job", "", false, "operations", true},
		{"gap", "", false, "operations", true},
		{"annotation", "note", false, "notes", true},
		{"gesture", "topic.create", true, "notes", true},
		{"gesture", "topic.create", false, "notes", false},
		{"unknown", "", true, "operations", true},
	} {
		lane, keep := laneOf(chronicle.Item{Source: c.source, Type: c.typ}, c.see)
		if lane != c.lane || keep != c.keep {
			t.Errorf("%s/%s see=%v: %s,%v want %s,%v", c.source, c.typ, c.see, lane, keep, c.lane, c.keep)
		}
	}
}

// Every type of event the chronicle of the cluster reads whole has its lane said here: a new type does not fall in operations unseen.
func TestLaneOfEveryClusterOwnTypeHasItsLane(t *testing.T) {
	want := map[string]string{
		store.EvBrokerJoined: "brokers", store.EvBrokerLeft: "brokers", store.EvBrokerRestarted: "brokers",
		store.EvBrokerLogDirsChanged: "brokers", store.EvLogDirOffline: "brokers", store.EvLogDirOnline: "brokers",
		store.EvBrokerConfigChanged: "brokers",
		store.EvTopicCreated:        "topics", store.EvTopicDeleted: "topics", store.EvTopicConfigChanged: "topics",
	}
	n := 0
	for _, g := range clusterOwn {
		for _, ty := range g.types {
			n++
			w, ok := want[ty]
			if !ok {
				t.Errorf("type %s has no lane in this test", ty)
				continue
			}
			if lane, keep := laneOf(chronicle.Item{Source: "event", Type: ty}, false); lane != w || !keep {
				t.Errorf("%s: %s,%v want %s", ty, lane, keep, w)
			}
		}
	}
	if n != len(want) {
		t.Errorf("%d types read, %d named here", n, len(want))
	}
}

// laneItems are the items of all the lanes.
func laneItems(a eventsAnswer) []chronicle.Item {
	var out []chronicle.Item
	for _, l := range a.Lanes {
		out = append(out, l.Items...)
	}
	return out
}

// inLane tells whether the lane holds the element of this source and ref.
func inLane(a eventsAnswer, lane, source string, ref int64) bool {
	for _, l := range a.Lanes {
		if l.Key == lane {
			for _, it := range l.Items {
				if it.Source == source && it.Ref == ref {
					return true
				}
			}
		}
	}
	return false
}

func TestDashEventsWithoutAnythingIsEmptyAndValid(t *testing.T) {
	r := newRig(t)
	a := r.eventsOf("e1")
	if len(laneItems(a)) != 0 || a.Partial || a.To != (t0.UnixMilli()+59_999)/60_000*60_000 || a.From != a.To-24*3600*1000 {
		t.Errorf("answer: %+v", a)
	}
	for i, l := range a.Lanes {
		if l.Key != eventLanes[i] || l.Items == nil {
			t.Errorf("lane %d: %+v", i, l)
		}
	}
}

func TestDashEventsShowAnEpisodeOfATopicAndANoteOfABroker(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	st := r.server.Store()
	now := t0.UnixMilli()
	a := store.Alert{Cluster: "demo", ID: "off-orders", Kind: "partitions_offline", Severity: "severe", Items: []string{"orders"}, Total: 1, Since: now - 3600_000}
	if err := st.PutAlert(ctx, a); err != nil {
		t.Fatal(err)
	}
	ep, err := st.EnsureEpisode(ctx, a)
	if err != nil {
		t.Fatal(err)
	}
	note, err := st.AddAnnotation(ctx, store.Annotation{Cluster: "demo", Nature: "note", Scope: "broker", Name: "2", From: now - 1800_000, Text: "disk swapped", Author: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	var gotEp, gotNote *chronicle.Item
	a2 := r.eventsOf("e2")
	items := laneItems(a2)
	for i, it := range items {
		switch {
		case it.Source == "episode" && it.Ref == ep:
			gotEp = &items[i]
		case it.Source == "annotation" && it.Ref == note.ID:
			gotNote = &items[i]
		}
	}
	if gotEp == nil || gotEp.Object != (chronicle.Object{Kind: chronicle.KindTopic, Name: "orders"}) || !gotEp.Ongoing {
		t.Errorf("episode: %+v in %+v", gotEp, items)
	}
	if gotNote == nil || gotNote.Object != (chronicle.Object{Kind: chronicle.KindBroker, Name: "2"}) {
		t.Errorf("note: %+v in %+v", gotNote, items)
	}
	if !inLane(a2, "alerts", "episode", ep) || !inLane(a2, "notes", "annotation", note.ID) {
		t.Errorf("episode not in alerts or note not in notes: %+v", a2.Lanes)
	}
}

func TestDashEventsANoteOfTheClusterIsNotTwice(t *testing.T) {
	r := newRig(t)
	note, err := r.server.Store().AddAnnotation(context.Background(), store.Annotation{Cluster: "demo", Nature: "note", Scope: "cluster", From: t0.UnixMilli() - 1800_000, Text: "freeze", Author: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, it := range laneItems(r.eventsOf("e3")) {
		if it.Source == "annotation" && it.Ref == note.ID {
			n++
		}
	}
	if n != 1 {
		t.Errorf("the note of the cluster is %d times in the answer, want 1", n)
	}
}

func TestDashEventsAreCutAtTheCapAndSaidPartial(t *testing.T) {
	r := newRig(t)
	st := r.server.Store()
	for i := 0; i < chronicle.MaxItems+5; i++ {
		if _, err := st.AddAnnotation(context.Background(), store.Annotation{Cluster: "demo", Nature: "note", Scope: "broker", Name: "1", From: t0.UnixMilli() - int64(i+1)*1000, Text: "n", Author: "alice"}); err != nil {
			t.Fatal(err)
		}
	}
	a := r.eventsOf("e4")
	items := laneItems(a)
	if !a.Partial || len(items) != chronicle.MaxItems {
		t.Fatalf("partial=%v items=%d", a.Partial, len(items))
	}
	notes := a.Lanes[4].Items
	if len(notes) != chronicle.MaxItems {
		t.Fatalf("notes lane: %d", len(notes))
	}
	for i := 1; i < len(notes); i++ {
		if notes[i].Ts < notes[i-1].Ts {
			t.Fatalf("not oldest first at %d", i)
		}
	}
}

func TestDashEventsEveryElementHasADistinctKey(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	st := r.server.Store()
	now := t0.UnixMilli()
	a := store.Alert{Cluster: "demo", ID: "off-orders", Kind: "partitions_offline", Severity: "severe", Items: []string{"orders"}, Total: 1, Since: now - 3600_000}
	if err := st.PutAlert(ctx, a); err != nil {
		t.Fatal(err)
	}
	if _, err := st.EnsureEpisode(ctx, a); err != nil {
		t.Fatal(err)
	}
	for i := range 3 {
		if _, err := st.AddAnnotation(ctx, store.Annotation{Cluster: "demo", Nature: "note", Scope: "broker", Name: "1", From: now - int64(i+1)*60_000, Text: "n", Author: "alice"}); err != nil {
			t.Fatal(err)
		}
	}
	items := laneItems(r.eventsOf("k1"))
	if len(items) < 4 {
		t.Fatalf("items: %+v", items)
	}
	seen := map[string]bool{}
	for _, it := range items {
		if it.Key == "" || seen[it.Key] {
			t.Errorf("key %q of %s/%d is empty or twice", it.Key, it.Source, it.Ref)
		}
		seen[it.Key] = true
	}
}

// The episode of a rule of the operators on the delay of a group is about that group, not about an object with no kind.
func TestDashEventsEpisodeOfARuleIsAboutItsGroup(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	v := 60.0
	if err := r.reg.SetRules([]rules.Spec{{Name: "lag-high", Metric: "group.lag_seconds", Op: ">", Value: &v}}); err != nil {
		t.Fatal(err)
	}
	a := store.Alert{Cluster: "demo", ID: "rule_crossed:lag-high", Kind: "rule_crossed", Severity: "warn", Subject: "lag-high", Items: []string{"billing"}, Total: 1, Since: t0.UnixMilli() - 3600_000}
	st := r.server.Store()
	if err := st.PutAlert(ctx, a); err != nil {
		t.Fatal(err)
	}
	ep, err := st.EnsureEpisode(ctx, a)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range laneItems(r.eventsOf("g1")) {
		if it.Source == "episode" && it.Ref == ep {
			if it.Object != (chronicle.Object{Kind: chronicle.KindGroup, Name: "billing"}) {
				t.Errorf("object: %+v", it.Object)
			}
			return
		}
	}
	t.Error("the episode is not in the answer")
}

// A gesture is for who operates the cluster: with see it is in the notes lane, without it is not.
func TestDashEventsGestureOnlyWithSee(t *testing.T) {
	r := newRig(t)
	if err := r.server.Store().Audit(r.ctx, "alice", "action.cluster.freeze", "demo/", nil); err != nil {
		t.Fatal(err)
	}
	gestures := func(see bool) int {
		b := dashboard.Block{ID: "g", Form: "events", Clusters: []string{"demo"}, Object: dashboard.ObjCluster, Window: "24h"}
		out, err := (&handlers{s: r.server, reg: r.reg}).eventsData(r.ctx, r.c, b, see, blockData{})
		if err != nil || out.Events == nil {
			t.Fatalf("see=%v: %v", see, err)
		}
		n := 0
		for _, it := range laneItems(*out.Events) {
			if it.Source == "gesture" {
				n++
			}
		}
		return n
	}
	if got := gestures(true); got != 1 {
		t.Errorf("with see: %d gestures, want 1", got)
	}
	if got := gestures(false); got != 0 {
		t.Errorf("without see: %d gestures, want 0", got)
	}
}

func TestDashEventsWithoutCollectionHasFiveEmptyLanes(t *testing.T) {
	r := newRig(t)
	b := dashboard.Block{ID: "n", Form: "events", Clusters: []string{"demo"}, Object: dashboard.ObjCluster, Window: "24h"}
	out, err := (&handlers{s: r.server, reg: r.reg}).eventsData(r.ctx, &Cluster{}, b, false, blockData{})
	if err != nil || out.Events == nil || len(out.Events.Lanes) != 5 || len(laneItems(*out.Events)) != 0 {
		t.Errorf("%+v %v", out.Events, err)
	}
}

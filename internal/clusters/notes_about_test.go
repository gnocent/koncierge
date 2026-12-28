package clusters

import (
	"slices"
	"testing"

	"koncierge/internal/diag"
	"koncierge/internal/model"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

func topicObj(name string) noteObject { return noteObject{noteTopic, name} }
func groupObj(name string) noteObject { return noteObject{noteGroup, name} }

func TestWhatANoteSpeaksOf(t *testing.T) {
	alive := noteObjects(&source.Topology{
		Topics: []source.Topic{{Name: "orders.created"}, {Name: "billing"}, {Name: "Audit"}, {Name: "__consumer_offsets", Internal: true}},
		Groups: []source.Group{{Name: "billing"}, {Name: "Night Batch"}, {Name: "etl/eu"}},
	}, model.NewTeams(nil))
	names := newNoteLexicon(alive)
	for _, c := range []struct {
		what string
		note store.Note
		want []noteObject
	}{
		{"end of a sentence", store.Note{Body: "We replay orders.created."}, []noteObject{topicObj("orders.created")}},
		{"backticks", store.Note{Body: "`orders.created`"}, []noteObject{topicObj("orders.created")}},
		{"a link", store.Note{Body: "[x](https://k/c/a/topics/orders.created?tab=1)"}, []noteObject{topicObj("orders.created")}},
		{"a longer name", store.Note{Body: "orders.created.v1 and old-orders.created"}, nil},
		{"the title", store.Note{Title: "About orders.created"}, []noteObject{topicObj("orders.created")}},
		{"the case is exact in the text", store.Note{Title: "audit", Body: "AUDIT"}, nil},
		{"not in a keyword", store.Note{Keywords: []string{"audit", "night batch"}}, []noteObject{groupObj("Night Batch"), topicObj("Audit")}},
		{"a name with a space", store.Note{Body: "Restart Night Batch, then wait."}, []noteObject{groupObj("Night Batch")}},
		{"a name with a slash", store.Note{Body: "`etl/eu`."}, []noteObject{groupObj("etl/eu")}},
		{"a name with a separator, bounded", store.Note{Body: "Night Batches, xetl/eu, etl/eu.old"}, nil},
		{"a topic and a consumer group of one name", store.Note{Body: "billing"}, []noteObject{groupObj("billing"), topicObj("billing")}},
		{"internal topics", store.Note{Body: "__consumer_offsets"}, nil},
		{"a note of this cluster", store.Note{Body: "Audit", Cluster: "a"}, []noteObject{topicObj("Audit")}},
		{"a note of another cluster", store.Note{Body: "Audit", Cluster: "b"}, nil},
	} {
		if got := names.spokenBy("a", c.note); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", c.what, got, c.want)
		}
	}
}

func TestANoteToReadAgain(t *testing.T) {
	orders, billing, old := topicObj("orders"), topicObj("billing"), groupObj("old")
	saved := store.Note{Updated: 100, Team: "payments"}
	general := store.Note{Updated: 100}
	moved := map[noteObject]string{orders: "logistics", billing: "payments"}
	deleted := map[noteObject]int64{old: 200}
	for _, c := range []struct {
		what   string
		note   store.Note
		spoken []noteObject
		alive  map[noteObject]string
		gone   map[noteObject]int64
		want   *noteStale
	}{
		{"deleted", general, []noteObject{old}, nil, deleted, &noteStale{Kind: "gone", Object: "group", Name: "old", At: 200}},
		{"the latest deletion", general, []noteObject{old, orders}, nil, map[noteObject]int64{old: 200, orders: 300}, &noteStale{Kind: "gone", Object: "topic", Name: "orders", At: 300}},
		{"created again", general, []noteObject{old}, map[noteObject]string{old: ""}, deleted, nil},
		{"saved since", store.Note{Updated: 201}, []noteObject{old}, nil, deleted, nil},
		{"moved", saved, []noteObject{orders}, moved, nil, &noteStale{Kind: "moved", Object: "topic", Name: "orders", Team: "logistics"}},
		{"one of two moved", saved, []noteObject{billing, orders}, moved, nil, nil},
		{"taken by no team", saved, []noteObject{orders}, map[noteObject]string{orders: ""}, nil, nil},
		{"a note about no team", general, []noteObject{orders}, moved, nil, nil},
		{"gone comes first", saved, []noteObject{old, orders}, moved, deleted, &noteStale{Kind: "gone", Object: "group", Name: "old", At: 200}},
		{"no object", saved, nil, moved, deleted, nil},
	} {
		got := staleNote(c.note, c.spoken, c.alive, c.gone)
		if (got == nil) != (c.want == nil) || got != nil && *got != *c.want {
			t.Errorf("%s: %+v, want %+v", c.what, got, c.want)
		}
	}
	for _, c := range []struct {
		notes, stale int
		want         string
	}{{0, 0, "none"}, {2, 2, "stale"}, {2, 1, "ok"}} {
		if got := toldOf(c.notes, c.stale); got != c.want {
			t.Errorf("told %d %d: %s, want %s", c.notes, c.stale, got, c.want)
		}
	}
	for _, c := range []struct {
		state    string
		critical bool
		want     string
	}{
		{diag.LevelBad, false, "alert"}, {diag.LevelWarn, true, "alert"}, {"ok", true, "critical"}, {diag.LevelMute, true, "critical"}, {"ok", false, "calm"},
	} {
		if got := noteLevel(diag.Level{State: c.state}, c.critical); got != c.want {
			t.Errorf("level %s %v: %s, want %s", c.state, c.critical, got, c.want)
		}
	}
}

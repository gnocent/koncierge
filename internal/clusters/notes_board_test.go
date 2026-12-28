package clusters

import (
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"testing"
	"time"

	"koncierge/internal/auth/ldaptest"
	"koncierge/internal/diag"
	"koncierge/internal/store"
)

func (r *rig) note(n store.Note) store.Note {
	r.t.Helper()
	n, err := r.server.Store().AddNote(r.ctx, n)
	if err != nil {
		r.t.Fatal(err)
	}
	return n
}

// judge stores the levels of a pass of the alerts on the latest reading.
func (r *rig) judge() {
	r.t.Helper()
	v := r.liveView()
	in, err := r.c.input(r.ctx, v)
	if err != nil {
		r.t.Fatal(err)
	}
	items, err := r.c.issuesOf(r.ctx, v, in)
	if err != nil {
		r.t.Fatal(err)
	}
	lv := diag.LevelsOf(in, items, diag.GroupStates(in))
	r.c.fleet.Store(&fleetMemo{At: r.clk.Now().UnixMilli(), State: StateOK, Levels: &lv})
}

func (r *rig) notesBoard(query string) (out noteBoard) {
	r.t.Helper()
	if status := r.get("/api/v1/clusters/demo/notes/board"+query, &out); status != 200 {
		r.t.Fatalf("board%s: %d", query, status)
	}
	return out
}

func (b noteBoard) object(kind, name string) *noteBoardObject {
	i := slices.IndexFunc(b.Objects, func(o *noteBoardObject) bool { return o.Kind == kind && o.Name == name })
	if i < 0 {
		return nil
	}
	return b.Objects[i]
}

func TestNotesBoard(t *testing.T) {
	r := newRig(t)
	r.run(25)
	r.c.coll.CollectTopology(r.ctx)
	quiet := r.notesBoard("")
	if quiet.LevelsKnown || quiet.GoneDays != 180 || quiet.Summary.Alerts != 0 || quiet.Summary.Objects != len(quiet.Objects) || len(quiet.Objects) == 0 {
		t.Fatalf("before a pass of the alerts: %+v", quiet)
	}
	var topics []string
	for _, o := range quiet.Objects {
		if o.Kind == noteTopic {
			topics = append(topics, o.Name)
		}
	}
	// A note of before a deletion that it names, then one that is up to date.
	old := r.note(store.Note{Title: "ghost", Body: "ghost.topic was replayed"})
	// The journal dates an event at the last reading.
	r.clk.Advance(time.Minute)
	r.c.coll.CollectTopology(r.ctx)
	r.journal(deletion(store.EvTopicDeleted, "ghost.topic"), deletion(store.EvTopicDeleted, "nobody.speaks"))
	r.clk.Advance(time.Minute)
	n := r.note(store.Note{Title: "First", Body: "About `" + topics[0] + "`.", Keywords: []string{"zeta"}})
	r.note(store.Note{Title: "Elsewhere", Body: topics[0], Cluster: "other"})
	r.note(store.Note{Title: "Contacts"})
	if _, err := r.server.Store().SetCritical(r.ctx, "demo", store.CriticalTopic, topics[1], "x", true); err != nil {
		t.Fatal(err)
	}
	r.sim.MachineDown("kafka-b")
	r.run(3)
	r.judge()

	got := r.notesBoard("")
	if !got.LevelsKnown || got.GoneUnknown {
		t.Fatalf("judged: %+v", got)
	}
	first := got.object(noteTopic, topics[0])
	if first == nil || first.Told != "ok" || !slices.Equal(first.Notes, []int64{n.ID}) || first.Level != "alert" || first.Cause == "" || first.Since == 0 {
		t.Errorf("an object in alert with a note: %+v", first)
	}
	if o := got.object(noteTopic, topics[1]); o == nil || !o.Critical || o.Told != "" || got.Objects[0].Name != topics[1] {
		t.Errorf("the critical one comes first: %+v, first %+v", o, got.Objects[0])
	}
	if len(got.Gone) != 1 || got.Gone[0].Name != "ghost.topic" || got.Gone[0].At == 0 || !slices.Equal(got.Gone[0].Notes, []int64{old.ID}) {
		t.Errorf("gone: %+v", got.Gone)
	}
	stale := map[int64]string{}
	for _, it := range got.Notes {
		if it.Stale != nil {
			stale[it.ID] = it.Stale.Kind + " " + it.Stale.Name
		}
	}
	if fmt.Sprint(stale) != fmt.Sprintf("map[%d:gone ghost.topic]", old.ID) {
		t.Errorf("stale %v", stale)
	}
	s := got.Summary
	// The note of a cluster that is not configured is read by nobody.
	if s.Notes != 3 || s.General != 1 || s.Stale != 1 || s.Told != 1 || s.Changed14d != 3 || s.Alerts == 0 || s.AlertsUntold != s.Alerts-1 {
		t.Errorf("summary: %+v", s)
	}

	// q narrows the notes and the objects, never the summary.
	q := r.notesBoard("?q=zeta")
	if len(q.Notes) != 1 || q.Notes[0].ID != n.ID || len(q.Objects) != 1 || q.Objects[0].Name != topics[0] || len(q.Gone) != 0 || q.Summary != s {
		t.Errorf("q=zeta: %d notes, %d objects, %d gone, %+v", len(q.Notes), len(q.Objects), len(q.Gone), q.Summary)
	}
	if byName := r.notesBoard("?q=" + topics[1]); byName.object(noteTopic, topics[1]) == nil {
		t.Error("an object is found by its name")
	}

	// Saved again, the note of the deleted topic has been read again.
	r.clk.Advance(time.Minute)
	if _, err := r.server.Store().UpdateNote(r.ctx, old); err != nil {
		t.Fatal(err)
	}
	if again := r.notesBoard(""); again.Summary.Stale != 0 || len(again.Gone) != 0 {
		t.Errorf("saved again: %+v %+v", again.Summary, again.Gone)
	}
}

// At a past date the objects, their levels and the deletions are those of the date.
func TestNotesBoardAtADate(t *testing.T) {
	r := newRig(t)
	r.run(25)
	r.note(store.Note{Title: "ghost.topic"})
	r.clk.Advance(time.Minute)
	r.c.coll.CollectTopology(r.ctx)
	r.sim.MachineDown("kafka-b")
	r.run(3)
	during := r.clk.Now().Add(-15 * time.Second).UnixMilli()
	r.sim.MachineUp("kafka-b")
	r.run(25)
	r.journal(deletion(store.EvTopicDeleted, "ghost.topic"))
	r.judge()

	now := r.notesBoard("")
	past := r.notesBoard(fmt.Sprintf("?at=%d", during))
	if len(now.Gone) != 1 || len(past.Gone) != 0 || past.Summary.Stale != 0 {
		t.Errorf("gone: now %+v, past %+v", now.Gone, past.Gone)
	}
	if !past.LevelsKnown || past.Summary.Alerts <= now.Summary.Alerts {
		t.Errorf("past %+v, now %+v", past.Summary, now.Summary)
	}
}

// Two people of different rights, one after the other on the same memory: each sees what their notes say.
func TestNotesBoardKeepsTheRoles(t *testing.T) {
	r := notesRig(t)
	alice, bob, carol := r.must("alice", ldaptest.AlicePassword), r.must("bob", ldaptest.BobPassword), r.must("carol", ldaptest.CarolPassword)
	read := func(p *person, cluster string) (out noteBoard, status int) {
		t.Helper()
		status, body := p.do("GET", "/api/v1/clusters/"+cluster+"/notes/board", nil)
		if status == 200 {
			if err := json.Unmarshal([]byte(body), &out); err != nil {
				t.Fatal(err)
			}
		}
		return out, status
	}
	empty, _ := read(alice, "b")
	name := empty.Objects[0].Name
	alice.addNote(map[string]any{"title": "for all", "body": name})
	alice.addNote(map[string]any{"title": "on a", "body": name, "cluster": "a"})
	carol.addNote(map[string]any{"title": "on c", "body": name, "cluster": "c"})

	titles := func(b noteBoard) (out []string) {
		for _, n := range b.Notes {
			out = append(out, n.Title)
		}
		slices.Sort(out)
		return out
	}
	for range 2 {
		for p, want := range map[*person][]string{alice: {"for all", "on a"}, bob: {"for all"}} {
			got, status := read(p, "b")
			if status != 200 || !slices.Equal(titles(got), want) || got.Summary.Notes != len(want) || got.Summary.Told != 1 {
				t.Errorf("%d: %v %+v, want %v", status, titles(got), got.Summary, want)
			}
		}
	}
	got, _ := read(alice, "b")
	for _, n := range got.Notes {
		if n.Elsewhere != (n.Title == "on a") {
			t.Errorf("%q: elsewhere %v", n.Title, n.Elsewhere)
		}
	}
	if _, status := read(bob, "a"); status != 404 {
		t.Errorf("bob reads the board of a: %d", status)
	}
}

// The same filter by person as the board, and an object that is not there is not told of.
func TestNotesAboutKeepsTheRoles(t *testing.T) {
	r := notesRig(t)
	alice, bob, carol := r.must("alice", ldaptest.AlicePassword), r.must("bob", ldaptest.BobPassword), r.must("carol", ldaptest.CarolPassword)
	status, body := alice.do("GET", "/api/v1/clusters/b/notes/board", nil)
	var board noteBoard
	if err := json.Unmarshal([]byte(body), &board); status != 200 || err != nil {
		t.Fatal(status, err)
	}
	o := board.Objects[0]
	alice.addNote(map[string]any{"title": "for all", "body": o.Name})
	alice.addNote(map[string]any{"title": "other", "body": "nothing"})
	alice.addNote(map[string]any{"title": "on a", "body": o.Name, "cluster": "a"})

	about := func(p *person, cluster, kind, name string) (int, string) {
		t.Helper()
		return p.do("GET", "/api/v1/clusters/"+cluster+"/notes/about?"+url.Values{"kind": {kind}, "name": {name}}.Encode(), nil)
	}
	for _, p := range []*person{alice, bob} {
		status, body := about(p, "b", o.Kind, o.Name)
		var got struct {
			Told  string
			Notes []noteBoardNote
		}
		if err := json.Unmarshal([]byte(body), &got); status != 200 || err != nil || got.Told != "ok" || len(got.Notes) != 1 || got.Notes[0].Title != "for all" {
			t.Errorf("%d %s", status, body)
		}
	}
	for what, c := range map[string]struct {
		p                   *person
		cluster, kind, name string
		want                int
	}{
		"no role":       {bob, "a", o.Kind, o.Name, 404},
		"other cluster": {carol, "b", o.Kind, o.Name, 404},
		"no object":     {alice, "b", noteTopic, "nope", 404},
		"bad kind":      {alice, "b", "broker", o.Name, 400},
	} {
		if status, body := about(c.p, c.cluster, c.kind, c.name); status != c.want {
			t.Errorf("%s: %d %s", what, status, body)
		}
	}
}

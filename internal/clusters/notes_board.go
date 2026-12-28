package clusters

import (
	"cmp"
	"context"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"koncierge/internal/api"
	"koncierge/internal/diag"
	"koncierge/internal/store"
)

// The Notes screen of a cluster: what counts, what is written of it and what is to be read again. Everything is
// computed for whoever asks, from the notes they may read: what is kept from one request to the next is facts
// (the words of a note, the deletions, when the problems began), never an answer.

// noteWordsMemo keeps the words of each note until it is saved again.
type noteWordsMemo struct {
	mu   sync.Mutex
	byID map[int64]*noteWords
}

func (m *noteWordsMemo) of(n store.Note) *noteWords {
	m.mu.Lock()
	defer m.mu.Unlock()
	w := m.byID[n.ID]
	if w == nil || w.updated != n.Updated {
		if m.byID == nil {
			m.byID = map[int64]*noteWords{}
		}
		w = wordsOf(n)
		m.byID[n.ID] = w
	}
	return w
}

// keep forgets the notes that are no longer there.
func (m *noteWordsMemo) keep(notes []store.Note) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.byID) <= len(notes) {
		return
	}
	there := make(map[int64]bool, len(notes))
	for _, n := range notes {
		there[n.ID] = true
	}
	for id := range m.byID {
		if !there[id] {
			delete(m.byID, id)
		}
	}
}

type noteBoardObject struct {
	Kind     string  `json:"kind"`
	Name     string  `json:"name"`
	Team     string  `json:"team,omitempty"`
	Level    string  `json:"level,omitempty"`
	Told     string  `json:"told,omitempty"`
	Critical bool    `json:"critical,omitempty"`
	Cause    string  `json:"cause,omitempty"`
	Since    int64   `json:"since,omitempty"`
	AgeS     *int64  `json:"age_s,omitempty"`
	Stopped  bool    `json:"stopped,omitempty"`
	Notes    []int64 `json:"notes,omitempty"`
}

type noteBoardGone struct {
	Kind  string  `json:"kind"`
	Name  string  `json:"name"`
	At    int64   `json:"at"`
	Notes []int64 `json:"notes"`
}

type noteBoardNote struct {
	noteItem
	Stale     *noteStale `json:"stale,omitempty"`
	Elsewhere bool       `json:"elsewhere,omitempty"`

	source store.Note
}

type noteSummary struct {
	Objects        int `json:"objects"`
	Told           int `json:"told"`
	Alerts         int `json:"alerts"`
	AlertsUntold   int `json:"alerts_untold"`
	CriticalUntold int `json:"critical_untold"`
	Stale          int `json:"stale"`
	Notes          int `json:"notes"`
	General        int `json:"general"`
	Changed14d     int `json:"changed_14d"`
}

type noteBoard struct {
	Objects     []*noteBoardObject `json:"objects"`
	Gone        []*noteBoardGone   `json:"gone,omitempty"`
	GoneDays    int                `json:"gone_days"`
	GoneUnknown bool               `json:"gone_unknown,omitempty"`
	LevelsKnown bool               `json:"levels_known,omitempty"`
	Notes       []noteBoardNote    `json:"notes"`
	Summary     noteSummary        `json:"summary"`
}

// noteProblem is a kind of problem of an object.
type noteProblem struct {
	noteObject
	cause string
}

// problemSince gives when each kind of problem of each object it names began; what is not known is absent.
func problemSince(issues []diag.Issue) map[noteProblem]int64 {
	out := map[noteProblem]int64{}
	for _, is := range issues {
		items := make(map[string]int64, len(is.Items))
		for _, it := range is.Items {
			items[it.Name] = it.Since
		}
		said := func(kind, name string) {
			since, listed := items[name]
			// Of an object cut from the list, the date of the problem is that of another one.
			if !listed && is.Total > len(is.Items) {
				return
			}
			since = cmp.Or(since, is.Since)
			k := noteProblem{noteObject{kind, name}, is.Kind}
			if was := out[k]; since > 0 && (was == 0 || since < was) {
				out[k] = since
			}
		}
		for _, l := range is.Levels {
			switch l.Kind {
			case diag.ObjTopic:
				said(noteTopic, l.Name)
			case diag.ObjGroup:
				said(noteGroup, l.Name)
			}
		}
		if len(is.Levels) == 0 {
			for _, t := range is.Focus.Topics {
				said(noteTopic, t)
			}
			for _, g := range is.Focus.Groups {
				said(noteGroup, g)
			}
		}
	}
	return out
}

const noteSinceKey = "notes.since"

// noteSince is problemSince of the view; the live one is diagnosed once per reading.
func (c *Cluster) noteSince(ctx context.Context, v *view) (map[noteProblem]int64, error) {
	offAt := offsetsAtOf(v)
	if v.Live {
		if got, ok := c.topoMemo.get(noteSinceKey, v.Topology, offAt); ok {
			return got.(map[noteProblem]int64), nil
		}
	}
	issues, err := c.viewIssues(ctx, v)
	if err != nil {
		return nil, err
	}
	out := problemSince(issues)
	if v.Live {
		c.topoMemo.put(noteSinceKey, v.Topology, offAt, out)
	}
	return out, nil
}

// noteReading is what the caller may be told of the notes on a cluster at a view: every topic and consumer group,
// the deleted ones that a note to read again names, and every note that the caller may read.
func (h *handlers) noteReading(r *http.Request, c *Cluster, v *view) (noteBoard, error) {
	ctx := r.Context()
	out := noteBoard{Objects: []*noteBoardObject{}, Notes: []noteBoardNote{}, GoneDays: int(c.Cfg.Retention.EventsKept() / (24 * time.Hour))}
	all, err := h.s.Store().Notes(ctx, store.NoteFilter{})
	if err != nil {
		return out, err
	}
	topicMarks, err := h.criticalSet(r, c.Cfg.ID, store.CriticalTopic)
	if err != nil {
		return out, err
	}
	groupMarks, err := h.criticalSet(r, c.Cfg.ID, store.CriticalGroup)
	if err != nil {
		return out, err
	}
	facts, _, lv, err := h.teamReading(ctx, c, v)
	if err != nil {
		return out, err
	}
	gone, unknown, err := c.noteGone(ctx, v)
	if err != nil {
		return out, err
	}
	out.GoneUnknown, out.LevelsKnown = unknown, !unmeasured(lv)
	var since map[noteProblem]int64
	if out.LevelsKnown {
		if since, err = c.noteSince(ctx, v); err != nil {
			return out, err
		}
	}

	alive := make(map[noteObject]string, len(facts.Topics)+len(facts.Groups))
	byName := make(map[noteObject]*noteBoardObject, cap(out.Objects))
	add := func(o noteObject, team string, level *diag.Level, critical bool) *noteBoardObject {
		b := &noteBoardObject{Kind: o.Kind, Name: o.Name, Team: team, Critical: critical, Level: noteLevel(*level, critical)}
		if b.Level == "alert" {
			b.Cause, b.Since = level.Cause, since[noteProblem{o, level.Cause}]
		}
		alive[o], byName[o] = team, b
		out.Objects = append(out.Objects, b)
		return b
	}
	for _, f := range facts.Topics {
		add(noteObject{noteTopic, f.Name}, f.Team, levelOfTopic(lv, f.Name), topicMarks[f.Name])
	}
	for _, f := range facts.Groups {
		b := add(noteObject{noteGroup, f.Name}, f.Team, levelOfGroup(lv, f.Name), groupMarks[f.Name])
		b.Stopped = f.Stopped
		if f.Late {
			b.AgeS = f.AgeS
		}
	}

	named := make(map[noteObject]bool, len(alive)+len(gone))
	for o := range alive {
		named[o] = true
	}
	for o := range gone {
		named[o] = true
	}
	lexicon := newNoteLexicon(named)
	me, recent := h.s.User(r), c.clk.Now().Add(-14*24*time.Hour).UnixMilli()
	h.noteWords.keep(all)
	staleOf := map[noteObject]int{}
	deleted := map[noteObject]*noteBoardGone{}
	s := &out.Summary
	for _, n := range all {
		if !h.noteSeen(me, n) {
			continue
		}
		spoken := lexicon.spokenWords(c.Cfg.ID, n, h.noteWords.of(n))
		item := noteBoardNote{noteItem: noteItem{n.ID, n.Title, n.Keywords, n.Cluster, n.Team, n.Author, n.Created, n.Updated},
			Elsewhere: n.Cluster != "" && n.Cluster != c.Cfg.ID, source: n}
		if !item.Elsewhere {
			item.Stale = staleNote(n, spoken, alive, gone)
		}
		for _, o := range spoken {
			if b := byName[o]; b != nil {
				b.Notes = append(b.Notes, n.ID)
				if item.Stale != nil {
					staleOf[o]++
				}
				continue
			}
			// A note saved since the deletion has been read again.
			if at := gone[o]; at > n.Updated {
				g := deleted[o]
				if g == nil {
					g = &noteBoardGone{Kind: o.Kind, Name: o.Name, At: at}
					deleted[o] = g
					out.Gone = append(out.Gone, g)
				}
				g.Notes = append(g.Notes, n.ID)
			}
		}
		out.Notes = append(out.Notes, item)
		s.Notes++
		if item.Stale != nil {
			s.Stale++
		}
		if len(spoken) == 0 && !item.Elsewhere {
			s.General++
		}
		if n.Updated >= recent {
			s.Changed14d++
		}
	}

	s.Objects = len(out.Objects)
	for _, b := range out.Objects {
		told := toldOf(len(b.Notes), staleOf[noteObject{b.Kind, b.Name}])
		if told != "none" {
			b.Told = told
			s.Told++
		}
		switch {
		case b.Level == "alert":
			s.Alerts++
			if told == "none" {
				s.AlertsUntold++
			}
		case b.Level == "critical" && told == "none":
			s.CriticalUntold++
		}
		if b.Level == "calm" {
			b.Level = ""
		}
	}
	slices.SortFunc(out.Objects, compareNoteObjects)
	slices.SortFunc(out.Gone, func(a, b *noteBoardGone) int { return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.Kind, b.Kind)) })
	return out, nil
}

// compareNoteObjects puts the alerts first, the critical ones then the longest delays ahead, then the other critical
// objects, then the calm ones, each by name.
func compareNoteObjects(a, b *noteBoardObject) int {
	rank := func(o *noteBoardObject) int {
		switch o.Level {
		case "alert":
			if o.Critical {
				return 0
			}
			return 1
		case "critical":
			return 2
		}
		return 3
	}
	var age int
	if a.Level == "alert" {
		age = cmp.Compare(orZero(b.AgeS), orZero(a.AgeS))
	}
	return cmp.Or(cmp.Compare(rank(a), rank(b)), age, cmp.Compare(a.Name, b.Name), cmp.Compare(a.Kind, b.Kind))
}

// search keeps the notes where every word of q is, and the objects whose name holds q or that a note kept speaks of.
func (b *noteBoard) search(q string) {
	if strings.TrimSpace(q) == "" {
		return
	}
	kept := map[int64]bool{}
	b.Notes = slices.DeleteFunc(b.Notes, func(n noteBoardNote) bool {
		ok := n.source.Matches(q)
		kept[n.ID] = ok
		return !ok
	})
	low := strings.ToLower(strings.TrimSpace(q))
	only := func(ids []int64) []int64 { return slices.DeleteFunc(ids, func(id int64) bool { return !kept[id] }) }
	b.Objects = slices.DeleteFunc(b.Objects, func(o *noteBoardObject) bool {
		o.Notes = only(o.Notes)
		return len(o.Notes) == 0 && !strings.Contains(strings.ToLower(o.Name), low)
	})
	b.Gone = slices.DeleteFunc(b.Gone, func(g *noteBoardGone) bool {
		g.Notes = only(g.Notes)
		return len(g.Notes) == 0
	})
}

// noteBoard serves GET /clusters/{id}/notes/board: at (the date of the view) and q.
func (h *handlers) noteBoard(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	v, ok := h.resolve(w, r, c)
	if !ok {
		return
	}
	out, err := h.noteReading(r, c, v)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	out.search(r.URL.Query().Get("q"))
	api.WriteJSON(w, http.StatusOK, out)
}

// noteAbout serves GET /clusters/{id}/notes/about?kind=topic|group&name=: what the board says of one object, with the
// notes that speak of it.
func (h *handlers) noteAbout(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	kind, name := r.URL.Query().Get("kind"), r.URL.Query().Get("name")
	if (kind != noteTopic && kind != noteGroup) || name == "" {
		h.s.Fail(w, r, api.BadRequest("kind must be topic or group, with a name"))
		return
	}
	v, ok := h.resolve(w, r, c)
	if !ok {
		return
	}
	board, err := h.noteReading(r, c, v)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	i := slices.IndexFunc(board.Objects, func(o *noteBoardObject) bool { return o.Kind == kind && o.Name == name })
	if i < 0 {
		h.s.Fail(w, r, api.NotFound("unknown "+kind))
		return
	}
	o := board.Objects[i]
	level := o.Level
	// Not judged is not calm.
	if level == "" && board.LevelsKnown {
		level = "calm"
	}
	api.WriteJSON(w, http.StatusOK, struct {
		Level    string          `json:"level,omitempty"`
		Told     string          `json:"told"`
		Critical bool            `json:"critical"`
		Notes    []noteBoardNote `json:"notes"`
	}{level, cmp.Or(o.Told, "none"), o.Critical,
		slices.DeleteFunc(board.Notes, func(n noteBoardNote) bool { return !slices.Contains(o.Notes, n.ID) })})
}

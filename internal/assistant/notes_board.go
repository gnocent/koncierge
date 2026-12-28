package assistant

import (
	"cmp"
	"fmt"
	"net/url"
	"strings"
)

// What the notes tool says of a cluster, and topic_detail and group_detail of their object: the answers of the routes
// of the Notes screen, so that the rights and what is to be read again are theirs. Never the text of a note.

const (
	maxNoteAbout  = 10 // objects named for a note
	maxNoteUntold = 20 // objects in alert or critical of which nothing is written
)

// boardNote is a note as notes/board and notes/about give it.
type boardNote struct {
	noteRow
	Author  string `json:"author"`
	Created int64  `json:"created"`
	Stale   *struct {
		Kind   string `json:"kind"`
		Object string `json:"object"`
		Name   string `json:"name"`
		At     int64  `json:"at"`
		Team   string `json:"team"`
	} `json:"stale"`
	Elsewhere bool `json:"elsewhere"`
}

// toReview says why a note is to be read again: an object it names was deleted, or went to another team.
type toReview struct {
	Because string `json:"because"`
	Object  string `json:"object"`
	Name    string `json:"name"`
	At      string `json:"deleted_at,omitempty"`
	Team    string `json:"now_of_team,omitempty"`
}

type noteOnCluster struct {
	noteListed
	About      []string  `json:"about,omitempty"`
	AboutTotal int       `json:"about_total,omitempty"`
	Review     *toReview `json:"to_review,omitempty"`
	Elsewhere  bool      `json:"about_another_cluster,omitempty"`
}

type objectUntold struct {
	Object   string `json:"object"`
	Name     string `json:"name"`
	Level    string `json:"level"`
	Critical bool   `json:"critical,omitempty"`
	Team     string `json:"team,omitempty"`
	Cause    string `json:"cause,omitempty"`
	Since    string `json:"since,omitempty"`
	Told     string `json:"told"`
	Link     string `json:"link"`
}

func (x *exec) toReview(n boardNote) *toReview {
	s := n.Stale
	if s == nil {
		return nil
	}
	return &toReview{Because: s.Kind, Object: s.Object, Name: s.Name, At: x.date(s.At), Team: s.Team}
}

func (x *exec) onCluster(cluster string, n boardNote) noteOnCluster {
	return noteOnCluster{noteListed: noteListed{Title: n.Title, Keywords: n.Keywords, Cluster: n.Cluster, Team: n.Team, Author: n.Author,
		Created: x.date(n.Created), Updated: x.date(n.Updated), Link: x.noteLink(cmp.Or(n.Cluster, cluster), n.ID)},
		Review: x.toReview(n), Elsewhere: n.Elsewhere}
}

func (x *exec) objectLink(cluster, kind, name string) string {
	part := "/t/"
	if kind == "group" {
		part = "/g/"
	}
	return x.link("/c/"+esc(cluster)+part+esc(name), nil)
}

// notesOn is the notes tool with on: the board of the Notes screen of that cluster, or with of what it says of one object.
func notesOn(x *exec, a args, cluster string) (any, error) {
	q := url.Values{}
	if err := x.at(a, q); err != nil {
		return nil, err
	}
	if of := a.str("of"); of != "" {
		return notesAbout(x, cluster, of, q)
	}
	search := strings.TrimSpace(a.str("q"))
	if search != "" {
		q.Set("q", search)
	}
	var board struct {
		Objects []struct {
			Kind     string  `json:"kind"`
			Name     string  `json:"name"`
			Team     string  `json:"team"`
			Level    string  `json:"level"`
			Told     string  `json:"told"`
			Critical bool    `json:"critical"`
			Cause    string  `json:"cause"`
			Since    int64   `json:"since"`
			Notes    []int64 `json:"notes"`
		} `json:"objects"`
		GoneDays    int            `json:"gone_days"`
		GoneUnknown bool           `json:"gone_unknown"`
		LevelsKnown bool           `json:"levels_known"`
		Notes       []boardNote    `json:"notes"`
		Summary     map[string]int `json:"summary"`
	}
	if err := x.get("/clusters/"+esc(cluster)+"/notes/board", q, &board); err != nil {
		return nil, err
	}
	about := map[int64][]string{}
	untold := []objectUntold{}
	untoldTotal := 0
	for _, o := range board.Objects {
		for _, id := range o.Notes {
			about[id] = append(about[id], o.Kind+":"+o.Name)
		}
		// The route puts the alerts first, then the critical objects.
		if o.Level == "" || o.Told == "ok" {
			continue
		}
		untoldTotal++
		if len(untold) < maxNoteUntold {
			untold = append(untold, objectUntold{o.Kind, o.Name, o.Level, o.Critical, o.Team, o.Cause, x.date(o.Since), cmp.Or(o.Told, "none"), x.objectLink(cluster, o.Kind, o.Name)})
		}
	}
	team, only, general := strings.TrimSpace(a.str("team")), strings.TrimSpace(a.str("cluster")), a.flag("general")
	list := []noteOnCluster{}
	for _, n := range board.Notes {
		if (team != "" && n.Team != team) || (only != "" && n.Cluster != only) || (general && (n.Cluster != "" || n.Team != "")) {
			continue
		}
		v := x.onCluster(cluster, n)
		v.About = top(about[n.ID], maxNoteAbout)
		if len(about[n.ID]) > maxNoteAbout {
			v.AboutTotal = len(about[n.ID])
		}
		list = append(list, v)
	}
	ans := map[string]any{"warning": noteWarning, "on": cluster, "total": len(list), "deletions_kept_days": board.GoneDays,
		"link": x.link("/c/"+esc(cluster)+"/org", url.Values{"tab": {"notes"}})}
	// The summary is that of the whole cluster: with a search, the objects are only some of them.
	if search == "" {
		if !board.LevelsKnown {
			delete(board.Summary, "alerts")
			delete(board.Summary, "alerts_untold")
		}
		ans["summary"] = board.Summary
	}
	if !board.LevelsKnown {
		ans["alerts_unknown"] = "the problems of the topics and consumer groups are not measured: which are in alert is not known"
	}
	if board.GoneUnknown {
		ans["deletions_unknown"] = "what was deleted could not be read: a note may be to review without it being said"
	}
	ans["untold"] = untold
	if untoldTotal > len(untold) {
		ans["untold_total"] = untoldTotal
	}
	return fit(ans, "notes", top(list, a.limit(30, 100))), nil
}

// notesAbout is what the Notes screen says of one object, named topic:<name> or group:<name>.
func notesAbout(x *exec, cluster, of string, q url.Values) (any, error) {
	kind, name, _ := strings.Cut(of, ":")
	if (kind != "topic" && kind != "group") || name == "" {
		return nil, fmt.Errorf("of must be topic:<name> or group:<name>")
	}
	q.Set("kind", kind)
	q.Set("name", name)
	var about struct {
		Level    string      `json:"level"`
		Told     string      `json:"told"`
		Critical bool        `json:"critical"`
		Notes    []boardNote `json:"notes"`
	}
	if err := x.get("/clusters/"+esc(cluster)+"/notes/about", q, &about); err != nil {
		return nil, err
	}
	list := []noteOnCluster{}
	for _, n := range about.Notes {
		list = append(list, x.onCluster(cluster, n))
	}
	ans := map[string]any{"warning": noteWarning, "on": cluster, "of": of, "told": about.Told, "critical": about.Critical,
		"total": len(list), "link": x.objectLink(cluster, kind, name)}
	if about.Level != "" {
		ans["level"] = about.Level
	}
	return fit(ans, "notes", list), nil
}

// putNotes adds to the detail of a topic or a consumer group the notes that speak of it.
func (x *exec) putNotes(ans map[string]any, cluster, kind, name string, q url.Values) {
	if x.env.NoNotes {
		return
	}
	about := url.Values{"kind": {kind}, "name": {name}}
	if at := q.Get("at"); at != "" {
		about.Set("at", at)
	}
	var got struct {
		Notes []boardNote `json:"notes"`
	}
	// An object the screen of the notes does not know (deleted since) has none to say; the detail stands without them.
	if x.get("/clusters/"+esc(cluster)+"/notes/about", about, &got) != nil || len(got.Notes) == 0 {
		return
	}
	type said struct {
		Title  string    `json:"title"`
		Link   string    `json:"link"`
		Review *toReview `json:"to_review,omitempty"`
	}
	list := []said{}
	for _, n := range top(got.Notes, maxNotes) {
		list = append(list, said{n.Title, x.noteLink(cmp.Or(n.Cluster, cluster), n.ID), x.toReview(n)})
	}
	ans["notes"], ans["notes_warning"] = list, noteWarning
	if len(got.Notes) > len(list) {
		ans["notes_total"] = len(got.Notes)
	}
}

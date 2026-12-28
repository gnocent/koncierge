package clusters

import (
	"cmp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"koncierge/internal/diag"
	"koncierge/internal/model"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// This file is the only place that says what a note speaks of: a topic or a consumer group is spoken of when its
// name is in the title, the keywords or the text. It is pure: what a caller may read is filtered before and after.

const (
	noteTopic = "topic"
	noteGroup = "group"
)

type noteObject struct{ Kind, Name string }

// noteObjects gives the topics (internal ones aside) and the consumer groups of a reading, each with its team,
// empty when it has none.
func noteObjects(t *source.Topology, teams *model.Teams) map[noteObject]string {
	out := make(map[noteObject]string, len(t.Topics)+len(t.Groups))
	for i := range t.Topics {
		if tp := &t.Topics[i]; !tp.Internal {
			out[noteObject{noteTopic, tp.Name}] = teams.Topic(tp.Name)
		}
	}
	for i := range t.Groups {
		out[noteObject{noteGroup, t.Groups[i].Name}] = teams.Group(t.Groups[i].Name)
	}
	return out
}

// noteLexicon finds names in a text by looking up its words, never by searching every name in every note: only the
// names that hold a separator (some consumer groups) are searched as they are.
type noteLexicon struct{ exact, lower noteIndex }

type noteIndex struct {
	words map[string][]noteObject
	odd   map[string][]noteObject
}

// noteSeparator cuts a text into words: a name of topic is made of letters, digits, '.', '_' and '-'.
func noteSeparator(r rune) bool {
	return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !unicode.IsMark(r) && r != '.' && r != '_' && r != '-'
}

// newNoteLexicon indexes the objects that the notes may name, those of the reading and those deleted.
func newNoteLexicon[V any](objects map[noteObject]V) noteLexicon {
	n := noteLexicon{noteIndex{map[string][]noteObject{}, map[string][]noteObject{}}, noteIndex{map[string][]noteObject{}, map[string][]noteObject{}}}
	for o := range objects {
		n.exact.add(o.Name, o)
		n.lower.add(strings.ToLower(o.Name), o)
	}
	return n
}

func (x noteIndex) add(key string, o noteObject) {
	m := x.words
	if strings.ContainsFunc(key, noteSeparator) {
		m = x.odd
	}
	m[key] = append(m[key], o)
}

// find looks up the words of a text, and searches the text for the names that hold a separator.
func (x noteIndex) find(words []string, text string, found map[noteObject]bool) {
	for _, w := range words {
		objects := x.words[w]
		if objects == nil { // the dot that ends a sentence, the dash that ends a line
			objects = x.words[strings.TrimRight(w, "._-")]
		}
		for _, o := range objects {
			found[o] = true
		}
	}
	for name, objects := range x.odd {
		if noteHolds(text, name) {
			for _, o := range objects {
				found[o] = true
			}
		}
	}
}

// noteWords is what a note says, cut once: its words and the texts they come from.
type noteWords struct {
	updated          int64
	text, keywords   string
	inText, inKeywds []string
}

func wordsOf(n store.Note) *noteWords {
	w := &noteWords{updated: n.Updated, text: n.Title + "\n" + n.Body, keywords: strings.Join(n.Keywords, "\n")}
	cut := func(s string) []string {
		out := strings.FieldsFunc(s, noteSeparator)
		slices.Sort(out)
		return slices.Clone(slices.Compact(out))
	}
	w.inText, w.inKeywds = cut(w.text), cut(w.keywords)
	return w
}

// noteHolds says whether name is in text and is not a part of a longer word.
func noteHolds(text, name string) bool {
	for from := 0; name != ""; {
		i := strings.Index(text[from:], name)
		if i < 0 {
			return false
		}
		start := from + i
		before, size := utf8.DecodeLastRuneInString(text[:start])
		after := strings.TrimLeft(text[start+len(name):], "._-")
		next, _ := utf8.DecodeRuneInString(after)
		if (size == 0 || noteSeparator(before)) && (after == "" || noteSeparator(next)) {
			return true
		}
		from = start + 1
	}
	return false
}

// spokenBy gives the objects of the cluster that a note speaks of, by kind then name; a note of another cluster
// speaks of none. The case counts in the title and the text, not in the keywords, which are kept in lower case.
func (n noteLexicon) spokenBy(cluster string, note store.Note) []noteObject {
	return n.spokenWords(cluster, note, wordsOf(note))
}

// spokenWords is spokenBy on words already cut.
func (n noteLexicon) spokenWords(cluster string, note store.Note, w *noteWords) []noteObject {
	if note.Cluster != "" && note.Cluster != cluster {
		return nil
	}
	found := map[noteObject]bool{}
	n.exact.find(w.inText, w.text, found)
	n.lower.find(w.inKeywds, w.keywords, found)
	var out []noteObject
	for o := range found {
		out = append(out, o)
	}
	slices.SortFunc(out, func(a, b noteObject) int { return cmp.Or(cmp.Compare(a.Kind, b.Kind), cmp.Compare(a.Name, b.Name)) })
	return out
}

// noteStale is why a note is to be read again: an object it names was deleted ("gone"), or all of them went to
// another team than the one the note is about ("moved", Team being that team).
type noteStale struct {
	Kind   string `json:"kind"`
	Object string `json:"object"`
	Name   string `json:"name"`
	At     int64  `json:"at,omitempty"`
	Team   string `json:"team,omitempty"`
}

// staleNote judges a note from what it speaks of, the objects of the reading with their team, and the deletions.
// A note saved since a deletion has been read again. nil: the note is up to date.
func staleNote(n store.Note, spoken []noteObject, alive map[noteObject]string, gone map[noteObject]int64) *noteStale {
	var out, moved *noteStale
	stayed := false
	for _, o := range spoken {
		team, there := alive[o]
		if !there {
			if at := gone[o]; at > n.Updated && (out == nil || at > out.At) {
				out = &noteStale{Kind: "gone", Object: o.Kind, Name: o.Name, At: at}
			}
			continue
		}
		if n.Team == "" || team == "" || team == n.Team {
			stayed = true
		} else if moved == nil {
			moved = &noteStale{Kind: "moved", Object: o.Kind, Name: o.Name, Team: team}
		}
	}
	if out == nil && !stayed {
		return moved
	}
	return out
}

// toldOf says whether an object is written about: "none", "stale" when all its notes are to be read again, "ok".
func toldOf(notes, stale int) string {
	switch {
	case notes == 0:
		return "none"
	case stale == notes:
		return "stale"
	}
	return "ok"
}

// noteLevel ranks an object for the notes: "alert" when it wears the colour of a problem, else "critical" when it
// is marked so, else "calm".
func noteLevel(l diag.Level, critical bool) string {
	switch {
	case l.State == diag.LevelWarn || l.State == diag.LevelBad:
		return "alert"
	case critical:
		return "critical"
	}
	return "calm"
}

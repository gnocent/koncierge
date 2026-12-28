// Package compose builds the composed message: the photos a screen takes, bounded and cleaned, then (in the files that follow) the text,
// the HTML sheet and the MIME message. It is pure: it reads no base and no network, and it takes nothing from a screen as markup.
package compose

import (
	"fmt"
	"math"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Bounds of a photo, in characters (not bytes) unless said.
const (
	MaxTitle      = 200
	MaxObject     = 300
	MaxLines      = 20
	MaxLine       = 500
	MaxBars       = 8
	MaxBarLabel   = 80
	MaxBarText    = 80
	MaxLink       = 500
	MaxClusters   = 2
	MaxClusterID  = 100
	MaxNote       = 8000
	maxAbsBarSize = 1e15
)

// Kinds of photo. A kind other than KindFleet names at least one cluster.
const (
	KindIssue    = "issue"
	KindAlert    = "alert"
	KindGroup    = "group"
	KindTopic    = "topic"
	KindBroker   = "broker"
	KindCurve    = "curve"
	KindView     = "view"
	KindIncident = "incident"
	KindFleet    = "fleet"
	KindEvents   = "events"
	KindConfig   = "config"
	KindScreen   = "screen" // the verdict and the figures of a screen, in lines: no bar, no image
)

var kinds = map[string]bool{KindIssue: true, KindAlert: true, KindGroup: true, KindTopic: true, KindBroker: true, KindCurve: true, KindView: true, KindIncident: true, KindFleet: true, KindEvents: true, KindConfig: true, KindScreen: true}

// Bar is one bar of a photo: a label, its size (a share of the widest bar, 0 to 1 after Clean) and the text that says it.
type Bar struct {
	Label string  `json:"label"`
	Value float64 `json:"value"`
	Text  string  `json:"text"`
}

// Piece is what a screen sends to take a photo of what it shows: facts the screen worded, never markup. At is the date of the facts
// (Unix ms), Link an address inside Koncierge (a path), Object the name of what the photo is about.
type Piece struct {
	Kind     string   `json:"kind"`
	Clusters []string `json:"clusters"`
	Object   string   `json:"object"`
	At       int64    `json:"at"`
	Title    string   `json:"title"`
	Lines    []string `json:"lines"`
	Bars     []Bar    `json:"bars"`
	Link     string   `json:"link"`
}

// Invalid is returned by Clean: the field and what is wrong with it, to be shown as it is.
type Invalid struct{ Field, Why string }

func (e *Invalid) Error() string { return e.Field + ": " + e.Why }

func bad(field, why string, a ...any) error {
	return &Invalid{Field: field, Why: fmt.Sprintf(why, a...)}
}

// Text cleans a text taken from a screen or typed: invalid UTF-8 is replaced, control characters (new lines and tabs included) become
// a space unless multiline keeps the new lines, characters that reorder or hide text (bidirectional controls, zero-width, byte-order
// mark) go, and the ends are trimmed.
func Text(s string, multiline bool) string {
	s = strings.ToValidUTF8(s, "�")
	if multiline {
		s = strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
	}
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '\n' && multiline:
			b.WriteRune(r)
		case unicode.IsControl(r) || r == ' ' || r == ' ':
			b.WriteRune(' ')
		case hidden(r):
		default:
			b.WriteRune(r)
		}
	}
	return strings.TrimSpace(b.String())
}

func hidden(r rune) bool {
	return (r >= 0x202A && r <= 0x202E) || (r >= 0x2066 && r <= 0x2069) || (r >= 0x200B && r <= 0x200F) || r == 0x2060 || r == 0xFEFF
}

// Clean checks a photo against the bounds and returns it with every text cleaned; the first fault is an *Invalid. It is the only way
// to a stored photo.
func (p Piece) Clean() (Piece, error) {
	out := Piece{Kind: p.Kind, At: p.At}
	if !kinds[p.Kind] {
		return out, bad("kind", "unknown kind %q", Text(p.Kind, false))
	}
	if len(p.Clusters) > MaxClusters {
		return out, bad("clusters", "at most %d", MaxClusters)
	}
	if len(p.Clusters) == 0 && p.Kind != KindFleet {
		return out, bad("clusters", "a cluster is needed")
	}
	seen := map[string]bool{}
	for _, c := range p.Clusters {
		c = Text(c, false)
		if c == "" || utf8.RuneCountInString(c) > MaxClusterID {
			return out, bad("clusters", "an identifier is empty or longer than %d", MaxClusterID)
		}
		if seen[c] {
			return out, bad("clusters", "the same cluster twice")
		}
		seen[c] = true
		out.Clusters = append(out.Clusters, c)
	}
	if p.At <= 0 {
		return out, bad("at", "a date is needed")
	}
	var err error
	if out.Object, err = bounded("object", p.Object, MaxObject, false); err != nil {
		return out, err
	}
	if out.Title, err = bounded("title", p.Title, MaxTitle, true); err != nil {
		return out, err
	}
	if len(p.Lines) > MaxLines {
		return out, bad("lines", "at most %d", MaxLines)
	}
	for _, l := range p.Lines {
		l, err := bounded("lines", l, MaxLine, false)
		if err != nil {
			return out, err
		}
		out.Lines = append(out.Lines, l)
	}
	if len(p.Bars) > MaxBars {
		return out, bad("bars", "at most %d", MaxBars)
	}
	for _, b := range p.Bars {
		if math.IsNaN(b.Value) || math.IsInf(b.Value, 0) || b.Value < 0 || b.Value > maxAbsBarSize {
			return out, bad("bars", "a size is not a number from 0 up")
		}
		label, err := bounded("bars", b.Label, MaxBarLabel, true)
		if err != nil {
			return out, err
		}
		text, err := bounded("bars", b.Text, MaxBarText, false)
		if err != nil {
			return out, err
		}
		out.Bars = append(out.Bars, Bar{Label: label, Value: b.Value, Text: text})
	}
	if out.Link, err = cleanLink(p.Link); err != nil {
		return out, err
	}
	return out, nil
}

// bounded cleans a text and refuses one over max characters (not cut: a cut fact says something else); required refuses an empty one.
func bounded(field, s string, max int, required bool) (string, error) {
	s = Text(s, false)
	if utf8.RuneCountInString(s) > max {
		return "", bad(field, "longer than %d characters", max)
	}
	if required && s == "" {
		return "", bad(field, "empty")
	}
	return s, nil
}

// cleanLink keeps an address inside Koncierge: a path that starts with one slash, with no scheme, no second slash, no backslash, no
// space or control character. Empty is allowed (no link).
func cleanLink(s string) (string, error) {
	if s == "" {
		return "", nil
	}
	if utf8.RuneCountInString(s) > MaxLink || !strings.HasPrefix(s, "/") || strings.HasPrefix(s, "//") || strings.ContainsAny(s, "\\ \"'<>`") {
		return "", bad("link", "not an address inside Koncierge")
	}
	for _, r := range s {
		if unicode.IsControl(r) || hidden(r) || r == utf8.RuneError {
			return "", bad("link", "not an address inside Koncierge")
		}
	}
	return s, nil
}

// Note cleans the comment a person writes under a photo (new lines kept) and refuses one over MaxNote characters.
func Note(s string) (string, error) {
	s = Text(s, true)
	if utf8.RuneCountInString(s) > MaxNote {
		return "", bad("note", "longer than %d characters", MaxNote)
	}
	return s, nil
}

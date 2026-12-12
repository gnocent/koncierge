package compose

import (
	"errors"
	"math"
	"strings"
	"testing"
)

func okPiece() Piece {
	return Piece{Kind: KindGroup, Clusters: []string{"prod"}, Object: "billing-sink", At: 1764489420000, Title: "Lag of billing-sink",
		Lines: []string{"partition 7 stands still", "since 06:56"}, Bars: []Bar{{Label: "p7", Value: 4200, Text: "4 200"}}, Link: "/clusters/prod/groups/billing-sink?at=1764489420000"}
}

func invalid(t *testing.T, p Piece, field string) {
	t.Helper()
	_, err := p.Clean()
	var inv *Invalid
	if !errors.As(err, &inv) || inv.Field != field {
		t.Errorf("want a fault on %s, got %v", field, err)
	}
}

func TestPieceCleanKeepsAGoodPiece(t *testing.T) {
	got, err := okPiece().Clean()
	if err != nil || got.Title != "Lag of billing-sink" || len(got.Lines) != 2 || got.Bars[0].Value != 4200 || got.Link == "" {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestPieceClustersAndKinds(t *testing.T) {
	p := okPiece()
	p.Clusters = nil
	invalid(t, p, "clusters") // zero is for fleet only
	p.Kind = KindFleet
	if _, err := p.Clean(); err != nil {
		t.Errorf("fleet without cluster: %v", err)
	}
	p = okPiece()
	p.Clusters = []string{"prod", "dev"}
	if _, err := p.Clean(); err != nil {
		t.Errorf("a comparison has two: %v", err)
	}
	p.Clusters = []string{"a", "b", "c"}
	invalid(t, p, "clusters")
	p.Clusters = []string{"a", "a"}
	invalid(t, p, "clusters")
	p.Clusters = []string{" "}
	invalid(t, p, "clusters")
	p.Clusters = []string{strings.Repeat("c", MaxClusterID+1)}
	invalid(t, p, "clusters")
	p = okPiece()
	p.Kind = "message"
	invalid(t, p, "kind")
	p = okPiece()
	p.At = 0
	invalid(t, p, "at")
}

func TestPieceBounds(t *testing.T) {
	cases := map[string]func(*Piece){
		"title":  func(p *Piece) { p.Title = strings.Repeat("é", MaxTitle+1) },
		"object": func(p *Piece) { p.Object = strings.Repeat("o", MaxObject+1) },
		"lines":  func(p *Piece) { p.Lines = make([]string, MaxLines+1) },
		"bars":   func(p *Piece) { p.Bars = make([]Bar, MaxBars+1) },
	}
	for field, f := range cases {
		p := okPiece()
		f(&p)
		invalid(t, p, field)
	}
	p := okPiece()
	p.Title = strings.Repeat("é", MaxTitle) // at the bound, counted in characters
	p.Lines = make([]string, MaxLines)
	p.Bars = make([]Bar, MaxBars)
	for i := range p.Bars {
		p.Bars[i].Label = "b"
	}
	if _, err := p.Clean(); err != nil {
		t.Errorf("at the bounds: %v", err)
	}
	p = okPiece()
	p.Lines = []string{strings.Repeat("x", MaxLine+1)}
	invalid(t, p, "lines")
	p = okPiece()
	p.Title = " \n "
	invalid(t, p, "title")
	for _, v := range []float64{-1, math.NaN(), math.Inf(1), 1e16} {
		p = okPiece()
		p.Bars[0].Value = v
		invalid(t, p, "bars")
	}
	p = okPiece()
	p.Bars[0].Label = strings.Repeat("l", MaxBarLabel+1)
	invalid(t, p, "bars")
}

func TestPieceLinkStaysInsideKoncierge(t *testing.T) {
	for _, l := range []string{"https://evil.test/x", "//evil.test/x", "javascript:alert(1)", "clusters/prod", "/a b", "/a\\b", "/a\"onclick=\"x", "/a<b", "/a\nb", "/a\u202eb", "/" + strings.Repeat("x", MaxLink)} {
		p := okPiece()
		p.Link = l
		invalid(t, p, "link")
	}
	p := okPiece()
	p.Link = ""
	if got, err := p.Clean(); err != nil || got.Link != "" {
		t.Errorf("no link: %+v %v", got, err)
	}
}

func TestTextIsCleaned(t *testing.T) {
	cases := []struct{ in, want string }{
		{"  a\tb\nc  ", "a b c"},
		{"ab\u202ecd", "abcd"},
		{"a\u200bb\ufeffc", "abc"},
		{"bad\xffbyte", "bad\uFFFDbyte"},
		{"x\x00y\x1bz", "x y z"},
		{"a\u2028b", "a b"},
	}
	for _, c := range cases {
		if got := Text(c.in, false); got != c.want {
			t.Errorf("Text(%q) = %q, want %q", c.in, got, c.want)
		}
	}
	if got := Text("one\r\ntwo\rthree\n\nx", true); got != "one\ntwo\nthree\n\nx" {
		t.Errorf("multiline: %q", got)
	}
	p := okPiece()
	p.Title = "a\u202eb\nc"
	p.Lines = []string{"l\x00m"}
	got, _ := p.Clean()
	if got.Title != "ab c" || got.Lines[0] != "l m" {
		t.Errorf("clean applies it: %+v", got)
	}
}

func TestNote(t *testing.T) {
	if got, err := Note("  line\r\nsecond\u202e "); err != nil || got != "line\nsecond" {
		t.Errorf("%q %v", got, err)
	}
	if _, err := Note(strings.Repeat("é", MaxNote)); err != nil {
		t.Errorf("at the bound: %v", err)
	}
	if _, err := Note(strings.Repeat("é", MaxNote+1)); err == nil {
		t.Error("over the bound accepted")
	}
}

// The photos a template takes by itself (events of the hour, configurations changed) are kinds of their own: a dossier that loses them loses
// "what changed" (J1a, review 3.1).
func TestPieceEventsAndConfigAreKinds(t *testing.T) {
	for _, k := range []string{KindEvents, KindConfig} {
		p := Piece{Kind: k, Clusters: []string{"prod"}, At: 1764489420000, Title: "Changes", Lines: []string{"08:50 Broker restarted b-3"}}
		got, err := p.Clean()
		if err != nil || got.Kind != k || len(got.Lines) != 1 {
			t.Errorf("%s: %+v %v", k, got, err)
		}
		p.Clusters = nil
		invalid(t, p, "clusters")
	}
}

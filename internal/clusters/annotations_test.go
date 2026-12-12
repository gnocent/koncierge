package clusters

import (
	"strings"
	"testing"

	"koncierge/internal/store"
)

func TestCleanAnnotation(t *testing.T) {
	teams := []string{"payments"}
	ok := annotationBody{Nature: "note", Scope: "topic", Name: "orders", From: 1000, Text: "freeze"}
	with := func(f func(*annotationBody)) annotationBody { b := ok; f(&b); return b }
	long := strings.Repeat("é", 501)
	for name, b := range map[string]annotationBody{
		"unknown nature":      with(func(b *annotationBody) { b.Nature = "x" }),
		"unknown scope":       with(func(b *annotationBody) { b.Scope = "x" }),
		"a name for cluster":  with(func(b *annotationBody) { b.Scope, b.Name = "cluster", "a" }),
		"broker not a number": with(func(b *annotationBody) { b.Scope, b.Name = "broker", "b1" }),
		"broker with a plus":  with(func(b *annotationBody) { b.Scope, b.Name = "broker", "+1" }),
		"topic without name":  with(func(b *annotationBody) { b.Name = " " }),
		"unknown team":        with(func(b *annotationBody) { b.Scope, b.Name = "team", "nobody" }),
		"no date":             with(func(b *annotationBody) { b.From = 0 }),
		"end before start":    with(func(b *annotationBody) { b.To = 999 }),
		"no text":             with(func(b *annotationBody) { b.Text = "  " }),
		"long text":           with(func(b *annotationBody) { b.Text = long }),
		"NUL in text":         with(func(b *annotationBody) { b.Text = "a\x00b" }),
		"ref on lines":        with(func(b *annotationBody) { b.Ref = "a\nb" }),
		"long ref":            with(func(b *annotationBody) { b.Ref = strings.Repeat("r", 65) }),
	} {
		if _, err := cleanAnnotation(b, teams); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	for name, b := range map[string]annotationBody{
		"topic":           ok,
		"lines in a text": with(func(b *annotationBody) { b.Text = "a\nb\tc" }),
		"500 characters":  with(func(b *annotationBody) { b.Text = long[:500] }),
		"cluster":         with(func(b *annotationBody) { b.Scope, b.Name = "cluster", "" }),
		"broker":          with(func(b *annotationBody) { b.Scope, b.Name = "broker", "3" }),
		"team":            with(func(b *annotationBody) { b.Scope, b.Name = "team", "payments" }),
		"a span":          with(func(b *annotationBody) { b.To = 2000; b.Nature = "change"; b.Ref = "CHG-1" }),
	} {
		if _, err := cleanAnnotation(b, teams); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	if a, _ := cleanAnnotation(with(func(b *annotationBody) { b.Text, b.Name = "  x  ", " orders " }), teams); a.Text != "x" || a.Name != "orders" {
		t.Errorf("trimmed: %+v", a)
	}
	if got := annotationTarget("prod", 7); got != "prod/annotation/7" {
		t.Errorf("target: %s", got)
	}
	if d := annotationDetails(store.Annotation{Scope: "topic", Name: "orders", Nature: "note", Text: "a text"}); d["text"] != nil || d["name"] != "orders" {
		t.Errorf("the journal keeps no text: %v", d)
	}
}

package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestAnnotations(t *testing.T) {
	ctx := context.Background()
	st, clk := open(t)
	if _, err := st.Annotation(ctx, 1); !errors.Is(err, ErrNotFound) {
		t.Fatalf("none yet: %v", err)
	}
	h := time.Hour.Milliseconds()
	a, err := st.AddAnnotation(ctx, Annotation{Cluster: "prod", Nature: AnnotationNote, Scope: "topic", Name: "orders", From: 10 * h, Text: "freeze", Author: "alice"})
	if err != nil || a.ID == 0 || a.Created != t0.UnixMilli() || a.Updated != a.Created {
		t.Fatalf("added: %+v %v", a, err)
	}
	b, _ := st.AddAnnotation(ctx, Annotation{Cluster: "prod", Nature: AnnotationChange, Scope: "cluster", From: 20 * h, To: 22 * h, Ref: "CHG-1", Author: "bob"})
	st.AddAnnotation(ctx, Annotation{Cluster: "dev", Nature: AnnotationNote, Scope: "team", Name: "pay", From: 15 * h, Author: "bob"})
	if _, err := st.AddAnnotation(ctx, Annotation{Cluster: "prod", Nature: "other", Scope: "topic", From: 1, Author: "x"}); err == nil {
		t.Error("a nature outside the list is refused by the base")
	}

	ids := func(cluster string, from, to int64) []int64 {
		t.Helper()
		l, err := st.Annotations(ctx, cluster, from, to)
		if err != nil {
			t.Fatal(err)
		}
		out := []int64{}
		for _, x := range l {
			out = append(out, x.ID)
		}
		return out
	}
	if got := ids("prod", 0, 0); len(got) != 2 || got[0] != a.ID || got[1] != b.ID {
		t.Errorf("all of prod, the oldest first: %v", got)
	}
	if got := ids("prod", 21*h, 30*h); len(got) != 1 || got[0] != b.ID {
		t.Errorf("a span that ends inside the window is kept, an instant before it is not: %v", got)
	}
	if got := ids("prod", 0, 10*h); len(got) != 1 || got[0] != a.ID {
		t.Errorf("the window bounds are inclusive: %v", got)
	}
	if got := ids("dev", 0, 0); len(got) != 1 {
		t.Errorf("another cluster has its own: %v", got)
	}

	// A save is refused when somebody saved since the read; the stamp read wins otherwise.
	clk.Advance(time.Hour)
	read := a
	mine := a
	mine.Text, mine.Author = "freeze until monday", "carol"
	up, err := st.UpdateAnnotation(ctx, mine)
	if err != nil || up.Text != "freeze until monday" || up.Author != "carol" || up.Created != read.Created || up.Updated != t0.Add(time.Hour).UnixMilli() || up.Cluster != "prod" {
		t.Fatalf("updated: %+v %v", up, err)
	}
	if _, err := st.UpdateAnnotation(ctx, read); !errors.Is(err, ErrConflict) {
		t.Errorf("an old stamp is a conflict: %v", err)
	}
	if got, _ := st.Annotation(ctx, a.ID); got.Text != "freeze until monday" {
		t.Errorf("the conflict changed nothing: %+v", got)
	}
	if _, err := st.UpdateAnnotation(ctx, Annotation{ID: 999, Nature: "note", Scope: "topic", Updated: 1}); !errors.Is(err, ErrNotFound) {
		t.Errorf("an unknown one: %v", err)
	}

	if err := st.DeleteAnnotation(ctx, b.ID); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteAnnotation(ctx, b.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("deleted twice: %v", err)
	}
}

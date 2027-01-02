package store

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// The declaration is one row a cluster: put, read back, replaced as a whole, and gone when everything in it is empty.
func TestSecurityDeclared(t *testing.T) {
	ctx := context.Background()
	st, clk := open(t)
	if _, err := st.SecurityDeclared(ctx, "banc"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("nothing declared yet: %v", err)
	}
	yes := true
	if _, _, changed, err := st.SetSecurityDeclared(ctx, "banc", "alice", whole([]string{"User:admin", "User:koncierge"}, &yes)); err != nil || !changed {
		t.Fatalf("declare: %v %v", changed, err)
	}
	got, err := st.SecurityDeclared(ctx, "banc")
	if err != nil || got.Author != "alice" || got.Updated != t0.UnixMilli() || !slices.Equal(got.SuperUsers, []string{"User:admin", "User:koncierge"}) || got.AllowEveryone == nil || !*got.AllowEveryone {
		t.Fatalf("read back: %+v %v", got, err)
	}
	// The same state again changes nothing and keeps its author and its date.
	clk.Advance(time.Hour)
	if _, _, changed, err := st.SetSecurityDeclared(ctx, "banc", "bob", whole([]string{"User:admin", "User:koncierge"}, &yes)); err != nil || changed {
		t.Errorf("same state: %v %v", changed, err)
	}
	if got, _ = st.SecurityDeclared(ctx, "banc"); got.Author != "alice" || got.Updated != t0.UnixMilli() {
		t.Errorf("kept: %+v", got)
	}
	// A whole new state replaces the old one; "not said" for the default is a null.
	if _, _, changed, err := st.SetSecurityDeclared(ctx, "banc", "bob", whole(nil, nil)); err != nil || !changed {
		t.Fatalf("empty: %v %v", changed, err)
	}
	if _, err := st.SecurityDeclared(ctx, "banc"); !errors.Is(err, ErrNotFound) {
		t.Errorf("an empty declaration is none: %v", err)
	}
	if _, _, changed, err := st.SetSecurityDeclared(ctx, "banc", "bob", whole(nil, nil)); err != nil || changed {
		t.Errorf("empty again: %v %v", changed, err)
	}
	no := false
	if _, _, _, err := st.SetSecurityDeclared(ctx, "demo", "bob", whole(nil, &no)); err != nil {
		t.Fatal(err)
	}
	got, err = st.SecurityDeclared(ctx, "demo")
	if err != nil || len(got.SuperUsers) != 0 || got.AllowEveryone == nil || *got.AllowEveryone {
		t.Errorf("a closed default alone: %+v %v", got, err)
	}
	if _, err := st.SecurityDeclared(ctx, "banc"); !errors.Is(err, ErrNotFound) {
		t.Errorf("another cluster has its own: %v", err)
	}
}

// Of people who declare at the same time, each finds what the one before wrote: the journal tells a chain without a hole, and the same
// state declared by several is one change.
func TestSecurityDeclaredAtTheSameTime(t *testing.T) {
	ctx := context.Background()
	st, _ := open(t)
	const people = 12
	type step struct{ before, after string }
	steps := make([]step, people)
	var wg sync.WaitGroup
	for i := range people {
		wg.Go(func() {
			name := fmt.Sprintf("User:u%d", i)
			before, _, changed, err := st.SetSecurityDeclared(ctx, "banc", "x", whole([]string{name}, nil))
			if err != nil || !changed {
				t.Errorf("%s: %v %v", name, changed, err)
			}
			steps[i] = step{strings.Join(before.SuperUsers, ","), name}
		})
	}
	wg.Wait()
	next := map[string]string{}
	for _, s := range steps {
		if other, twice := next[s.before]; twice {
			t.Errorf("%q and %q were both written over %q", other, s.after, s.before)
		}
		next[s.before] = s.after
	}
	var changes atomic.Int32
	for range people {
		wg.Go(func() {
			if _, _, changed, err := st.SetSecurityDeclared(ctx, "banc", "x", whole([]string{"User:same"}, nil)); err != nil {
				t.Error(err)
			} else if changed {
				changes.Add(1)
			}
		})
	}
	wg.Wait()
	if n := changes.Load(); n != 1 {
		t.Errorf("the same state declared %d times: %d changes", people, n)
	}
}

// whole is the merge of a declaration that says everything: what was found does not count.
func whole(users []string, allow *bool) func(SecurityDeclared) ([]string, *bool, error) {
	return func(SecurityDeclared) ([]string, *bool, error) { return users, allow, nil }
}

// Two people who each declare one setting at the same time keep both: each merges into what the other wrote.
func TestSecurityDeclaredSettingsAtTheSameTimeAreBothKept(t *testing.T) {
	ctx := context.Background()
	for range 20 {
		st, _ := open(t)
		yes := true
		var wg sync.WaitGroup
		wg.Go(func() {
			_, _, _, err := st.SetSecurityDeclared(ctx, "banc", "a", func(f SecurityDeclared) ([]string, *bool, error) { return []string{"User:admin"}, f.AllowEveryone, nil })
			if err != nil {
				t.Error(err)
			}
		})
		wg.Go(func() {
			_, _, _, err := st.SetSecurityDeclared(ctx, "banc", "b", func(f SecurityDeclared) ([]string, *bool, error) { return f.SuperUsers, &yes, nil })
			if err != nil {
				t.Error(err)
			}
		})
		wg.Wait()
		got, err := st.SecurityDeclared(ctx, "banc")
		if err != nil || !slices.Equal(got.SuperUsers, []string{"User:admin"}) || got.AllowEveryone == nil || !*got.AllowEveryone {
			t.Fatalf("one setting was lost: %+v %v", got, err)
		}
	}
}

package store

import (
	"context"
	"errors"
	"maps"
	"path/filepath"
	"slices"
	"testing"

	"koncierge/internal/clock"
)

func rolesOf(t *testing.T, st *Store, name string) map[string]string {
	t.Helper()
	got, err := st.UserClusterRoles(context.Background(), name)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// The roles of an account on the clusters are written with the account, in one
// go, and replaced as a whole; nil leaves them be.
func TestRolesOnClusters(t *testing.T) {
	ctx := context.Background()
	st, _ := open(t)
	if err := st.CreateUser(ctx, User{Name: "alice", Role: "none", Source: "local", Password: "h", Clusters: map[string]string{"a": "operator", "b": "reader", "c": "none"}}); err != nil {
		t.Fatal(err)
	}
	if got := rolesOf(t, st, "alice"); !maps.Equal(got, map[string]string{"a": "operator", "b": "reader", "c": "none"}) {
		t.Errorf("after the creation: %v", got)
	}
	if u, _ := st.User(ctx, "alice"); u.Role != "none" || len(u.Clusters) != 0 {
		t.Errorf("the account: %+v (the roles on the clusters are read apart)", u)
	}
	// A name already taken leaves the roles of its owner alone.
	if err := st.CreateUser(ctx, User{Name: "alice", Role: "reader", Source: "local", Clusters: map[string]string{"a": "none"}}); !errors.Is(err, ErrExists) {
		t.Errorf("duplicate: %v", err)
	}
	if got := rolesOf(t, st, "alice"); got["a"] != "operator" {
		t.Errorf("after a refused duplicate: %v", got)
	}
	// SaveUser without a map keeps them, with one replaces them, with an empty one clears them.
	if err := st.SaveUser(ctx, User{Name: "alice", Role: "reader", Source: "local"}); err != nil {
		t.Fatal(err)
	}
	if got := rolesOf(t, st, "alice"); len(got) != 3 {
		t.Errorf("SaveUser without roles: %v", got)
	}
	if err := st.SaveUser(ctx, User{Name: "alice", Role: "reader", Source: "local", Clusters: map[string]string{"b": "operator"}}); err != nil {
		t.Fatal(err)
	}
	if got := rolesOf(t, st, "alice"); !maps.Equal(got, map[string]string{"b": "operator"}) {
		t.Errorf("SaveUser with roles: %v", got)
	}
	if err := st.SaveUser(ctx, User{Name: "alice", Role: "reader", Source: "local", Clusters: map[string]string{}}); err != nil {
		t.Fatal(err)
	}
	if got := rolesOf(t, st, "alice"); len(got) != 0 {
		t.Errorf("SaveUser with no roles: %v", got)
	}
	// UpdateUserRoles changes the global role and the roles together.
	if err := st.UpdateUserRoles(ctx, "alice", "operator", map[string]string{"c": "reader"}); err != nil {
		t.Fatal(err)
	}
	if u, _ := st.User(ctx, "alice"); u.Role != "operator" || u.Password != "h" {
		t.Errorf("after UpdateUserRoles: %+v", u)
	}
	if got := rolesOf(t, st, "alice"); !maps.Equal(got, map[string]string{"c": "reader"}) {
		t.Errorf("after UpdateUserRoles: %v", got)
	}
	if err := st.UpdateUserRoles(ctx, "nobody", "reader", map[string]string{"a": "reader"}); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown account: %v", err)
	}
	if got := rolesOf(t, st, "nobody"); len(got) != 0 {
		t.Errorf("roles written for an account that is not there: %v", got)
	}
	if got := rolesOf(t, st, "bob"); got == nil || len(got) != 0 {
		t.Errorf("an account without roles: %v", got)
	}
}

// A database made before the roles on the clusters opens, and keeps its accounts.
func TestAnOlderDatabaseHasNoRolesOnClusters(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	db, err := OpenDB(filepath.Join(dir, "meta.db"), true)
	if err != nil {
		t.Fatal(err)
	}
	if err := Migrate(ctx, db, metaSchema[:10]); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO user(name, role, source, password, created_ms) VALUES ('alice', 'operator', 'local', 'h', 1)`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	st, err := Open(ctx, dir, clock.NewManual(t0))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if u, err := st.User(ctx, "alice"); err != nil || u.Role != "operator" {
		t.Errorf("alice: %+v %v", u, err)
	}
	if got := rolesOf(t, st, "alice"); len(got) != 0 {
		t.Errorf("roles of an older account: %v", got)
	}
}

// The journal narrowed to a scope: a cluster, the clusters kept, the clusters left out.
func TestAuditScopes(t *testing.T) {
	ctx := context.Background()
	st, _ := open(t)
	for _, target := range []string{"a/t", "b/t", "c/t", "", "10.0.0.1", "ab/t", "a/"} {
		if err := st.Audit(ctx, "x", "act", target, nil); err != nil {
			t.Fatal(err)
		}
	}
	targets := func(sc AuditScope) []string {
		t.Helper()
		entries, err := st.AuditsIn(ctx, sc, 100, 0)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, e := range entries {
			out = append(out, e.Target)
		}
		slices.Sort(out)
		return out
	}
	for name, tc := range map[string]struct {
		sc   AuditScope
		want []string
	}{
		"all":          {AuditScope{}, []string{"", "10.0.0.1", "a/", "a/t", "ab/t", "b/t", "c/t"}},
		"a prefix":     {AuditScope{Prefix: "a/"}, []string{"a/", "a/t"}},
		"only":         {AuditScope{Only: []string{"a/", "c/"}}, []string{"a/", "a/t", "c/t"}},
		"only nothing": {AuditScope{Only: []string{}}, []string{}},
		"except":       {AuditScope{Except: []string{"a/", "c/"}}, []string{"", "10.0.0.1", "ab/t", "b/t"}},
		"both":         {AuditScope{Prefix: "a/", Only: []string{"a/", "b/"}}, []string{"a/", "a/t"}},
		"prefix out":   {AuditScope{Prefix: "c/", Only: []string{"a/"}}, []string{}},
		"prefix cut":   {AuditScope{Prefix: "a/", Except: []string{"a/"}}, []string{}},
	} {
		if got := targets(tc.sc); !slices.Equal(got, tc.want) && !(len(got) == 0 && len(tc.want) == 0) {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
	if entries, err := st.AuditsOf(ctx, "b/", 10, 0); err != nil || len(entries) != 1 {
		t.Errorf("AuditsOf: %v %v", entries, err)
	}
}

func TestSilenceCluster(t *testing.T) {
	ctx := context.Background()
	st, _ := open(t)
	id, err := st.AddSilence(ctx, Silence{Cluster: "a", Until: 5, Author: "x"})
	if err != nil {
		t.Fatal(err)
	}
	if c, err := st.SilenceCluster(ctx, id); err != nil || c != "a" {
		t.Errorf("cluster of the silence: %q %v", c, err)
	}
	if _, err := st.SilenceCluster(ctx, id+1); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown silence: %v", err)
	}
}

// The exemption from the masking that the groups gave a directory account is
// kept with it, and replaced at each SaveUser.
func TestUserUnmaskedIsKeptAndReplaced(t *testing.T) {
	ctx := context.Background()
	st, _ := open(t)
	if err := st.SaveUser(ctx, User{Name: "dir", Role: "reader", Source: "ldap", Unmasked: true}); err != nil {
		t.Fatal(err)
	}
	if u, err := st.User(ctx, "dir"); err != nil || !u.Unmasked {
		t.Errorf("after the first save: %+v %v", u, err)
	}
	if err := st.SaveUser(ctx, User{Name: "dir", Role: "reader", Source: "ldap"}); err != nil {
		t.Fatal(err)
	}
	if u, _ := st.User(ctx, "dir"); u.Unmasked {
		t.Errorf("still unmasked after a save without: %+v", u)
	}
	if err := st.CreateUser(ctx, User{Name: "loc", Role: "reader", Source: "local"}); err != nil {
		t.Fatal(err)
	}
	if u, _ := st.User(ctx, "loc"); u.Unmasked {
		t.Errorf("a new account is unmasked: %+v", u)
	}
}

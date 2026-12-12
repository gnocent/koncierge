package store

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"koncierge/internal/clock"
)

func TestCatalogEntries(t *testing.T) {
	ctx := context.Background()
	st, clk := open(t)
	if _, err := st.CatalogEntry(ctx, "banc", "orders"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("no entry yet: %v", err)
	}
	saved, err := st.PutCatalogEntry(ctx, CatalogEntry{Cluster: "banc", Topic: "orders", Description: "Orders of the shop", Tags: []string{"pii", "sales"}, Author: "alice"})
	if err != nil || saved.Updated != t0.UnixMilli() {
		t.Fatalf("saved: %+v %v", saved, err)
	}
	// Another cluster has its own entry for the same name, and another topic its own.
	for _, e := range []CatalogEntry{
		{Cluster: "demo", Topic: "orders", Description: "elsewhere", Author: "bob"},
		{Cluster: "banc", Topic: "audit", Tags: []string{"audit"}, Author: "bob"},
	} {
		if _, err := st.PutCatalogEntry(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	clk.Advance(time.Hour)
	// Saving again replaces the entry, and stamps it.
	if _, err := st.PutCatalogEntry(ctx, CatalogEntry{Cluster: "banc", Topic: "orders", Description: "Orders", Tags: []string{"sales"}, Author: "bob"}); err != nil {
		t.Fatal(err)
	}
	got, err := st.CatalogEntry(ctx, "banc", "orders")
	if err != nil || got.Description != "Orders" || !slices.Equal(got.Tags, []string{"sales"}) || got.Author != "bob" || got.Updated != t0.Add(time.Hour).UnixMilli() {
		t.Errorf("entry: %+v %v", got, err)
	}
	all, err := st.CatalogEntries(ctx, "banc")
	if err != nil || len(all) != 2 || all[0].Topic != "audit" || all[1].Topic != "orders" {
		t.Errorf("entries of banc, by topic: %+v %v", all, err)
	}
	if none, err := st.CatalogEntries(ctx, "nowhere"); err != nil || none == nil || len(none) != 0 {
		t.Errorf("a cluster without entries lists an empty list: %#v %v", none, err)
	}
}

// An entry that holds nothing is not kept: emptying it is how it goes.
func TestAnEmptyCatalogEntryIsRemoved(t *testing.T) {
	ctx := context.Background()
	st, _ := open(t)
	if _, err := st.PutCatalogEntry(ctx, CatalogEntry{Cluster: "banc", Topic: "orders", Description: "x", Author: "alice"}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.PutCatalogEntry(ctx, CatalogEntry{Cluster: "banc", Topic: "orders", Author: "alice"}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CatalogEntry(ctx, "banc", "orders"); !errors.Is(err, ErrNotFound) {
		t.Errorf("emptied: %v", err)
	}
	// Removing what is not there is no error.
	if _, err := st.PutCatalogEntry(ctx, CatalogEntry{Cluster: "banc", Topic: "ghost", Author: "alice"}); err != nil {
		t.Errorf("remove an absent entry: %v", err)
	}
}

// A database made before the catalogue opens, and keeps what it had.
func TestAnOlderDatabaseHasNoCatalog(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	db, err := OpenDB(filepath.Join(dir, "meta.db"), true)
	if err != nil {
		t.Fatal(err)
	}
	var catalog int
	for i, step := range metaSchema {
		if strings.Contains(step, "CREATE TABLE topic_catalog") {
			catalog = i
		}
	}
	if catalog == 0 {
		t.Fatal("the catalogue migration is not in the schema")
	}
	if err := Migrate(ctx, db, metaSchema[:catalog]); err != nil {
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
	if entries, err := st.CatalogEntries(ctx, "banc"); err != nil || len(entries) != 0 {
		t.Errorf("entries of an older database: %v %v", entries, err)
	}
}

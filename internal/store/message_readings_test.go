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

func TestMessageReadingAddListRead(t *testing.T) {
	ctx := context.Background()
	st, clk := open(t)
	if got, err := st.MessageReadings(ctx, "prod", "orders"); err != nil || got == nil || len(got) != 0 {
		t.Fatalf("empty: %#v %v", got, err)
	}
	a, err := st.AddMessageReading(ctx, MessageReading{Cluster: "prod", Topic: "orders", Name: "stuck", Author: "alice", Spec: []byte(`{"mode":"last"}`)})
	if err != nil || a.ID == 0 || a.Created != t0.UnixMilli() || a.Updated != a.Created {
		t.Fatalf("added: %+v %v", a, err)
	}
	clk.Advance(time.Hour)
	b, _ := st.AddMessageReading(ctx, MessageReading{Cluster: "prod", Topic: "orders", Name: "alpha", Author: "bob", Shared: true, Spec: []byte(`{}`)})
	st.AddMessageReading(ctx, MessageReading{Cluster: "prod", Topic: "payments", Name: "other", Author: "bob", Spec: []byte(`{}`)})
	st.AddMessageReading(ctx, MessageReading{Cluster: "dev", Topic: "orders", Name: "other", Author: "bob", Spec: []byte(`{}`)})

	got, err := st.MessageReading(ctx, a.ID)
	if err != nil || got.Name != "stuck" || got.Shared || string(got.Spec) != `{"mode":"last"}` || got.Author != "alice" {
		t.Errorf("read: %+v %v", got, err)
	}
	if got, _ := st.MessageReading(ctx, b.ID); !got.Shared || got.Created != t0.Add(time.Hour).UnixMilli() {
		t.Errorf("shared: %+v", got)
	}
	if _, err := st.MessageReading(ctx, 999); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing: %v", err)
	}
	list, _ := st.MessageReadings(ctx, "prod", "orders")
	if len(list) != 2 || list[0].Name != "alpha" || list[1].Name != "stuck" {
		t.Errorf("a topic of a cluster, by name: %+v", list)
	}
	// The name is the author's: another author may use it, the same author may not.
	if _, err := st.AddMessageReading(ctx, MessageReading{Cluster: "prod", Topic: "orders", Name: "stuck", Author: "bob", Spec: []byte(`{}`)}); err != nil {
		t.Errorf("another author: %v", err)
	}
	if _, err := st.AddMessageReading(ctx, MessageReading{Cluster: "prod", Topic: "orders", Name: "stuck", Author: "alice", Spec: []byte(`{}`)}); !errors.Is(err, ErrExists) {
		t.Errorf("same author, same name: %v", err)
	}
}

// A base made before the table takes it at the next opening, and keeps what it had.
func TestMessageReadingMigratesAnOlderBase(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	clk := clock.NewManual(t0)
	step := slices.IndexFunc(metaSchema, func(q string) bool { return strings.Contains(q, "CREATE TABLE message_reading (") })
	db, err := OpenDB(filepath.Join(dir, "meta.db"), true)
	if err != nil {
		t.Fatal(err)
	}
	if err := Migrate(ctx, db, metaSchema[:step]); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO alert_outbox(channel, payload, next_at) VALUES ('webhook', '{}', 5)`); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	st, err := Open(ctx, dir, clk)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	var kept int
	if err := st.Meta.QueryRowContext(ctx, `SELECT count(*) FROM alert_outbox`).Scan(&kept); err != nil || kept != 1 {
		t.Errorf("line of before lost: %d %v", kept, err)
	}
	if _, err := st.AddMessageReading(ctx, MessageReading{Cluster: "c", Topic: "t", Name: "n", Author: "a", Spec: []byte(`{}`)}); err != nil {
		t.Errorf("table missing: %v", err)
	}
}

func TestMessageReadingUpdateAndDelete(t *testing.T) {
	ctx := context.Background()
	st, clk := open(t)
	add := func(name, author string) MessageReading {
		m, err := st.AddMessageReading(ctx, MessageReading{Cluster: "prod", Topic: "orders", Name: name, Author: author, Spec: []byte(`{"mode":"last"}`)})
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	a, b := add("one", "alice"), add("two", "alice")
	clk.Advance(time.Minute)
	// A renaming and a sharing keep the spec.
	got, err := st.UpdateMessageReading(ctx, a.ID, "uno", true, nil)
	if err != nil || got.Name != "uno" || !got.Shared || string(got.Spec) != `{"mode":"last"}` || got.Created != a.Created || got.Updated != a.Created+60000 {
		t.Fatalf("rename: %+v %v", got, err)
	}
	if got, _ := st.UpdateMessageReading(ctx, a.ID, "uno", true, []byte(`{"mode":"date"}`)); string(got.Spec) != `{"mode":"date"}` {
		t.Errorf("spec: %s", got.Spec)
	}
	if _, err := st.UpdateMessageReading(ctx, a.ID, "two", false, nil); !errors.Is(err, ErrExists) {
		t.Errorf("a name of the author's own: %v", err)
	}
	if got, _ := st.MessageReading(ctx, a.ID); got.Name != "uno" {
		t.Errorf("a refused renaming changed it: %+v", got)
	}
	if _, err := st.UpdateMessageReading(ctx, 999, "x", false, nil); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing: %v", err)
	}
	if err := st.DeleteMessageReading(ctx, b.ID); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteMessageReading(ctx, b.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("deleted twice: %v", err)
	}
	if list, _ := st.MessageReadings(ctx, "prod", "orders"); len(list) != 1 {
		t.Errorf("after delete: %+v", list)
	}
}

// An account keeps 50 readings on a topic, not on the others, and another account is not counted.
func TestMessageReadingBounds(t *testing.T) {
	if MaxMessageReadings != 50 {
		t.Fatalf("the bound is %d, the plan says 50", MaxMessageReadings)
	}
	ctx := context.Background()
	st, _ := open(t)
	for i := 0; i < MaxMessageReadings; i++ {
		if _, err := st.AddMessageReading(ctx, MessageReading{Cluster: "prod", Topic: "orders", Name: "n" + itoa(i), Author: "alice", Spec: []byte(`{}`)}); err != nil {
			t.Fatalf("%d: %v", i, err)
		}
	}
	if _, err := st.AddMessageReading(ctx, MessageReading{Cluster: "prod", Topic: "orders", Name: "more", Author: "alice", Spec: []byte(`{}`)}); !errors.Is(err, ErrTooMany) {
		t.Errorf("the 51st: %v", err)
	}
	for _, m := range []MessageReading{{Cluster: "prod", Topic: "payments", Author: "alice"}, {Cluster: "prod", Topic: "orders", Author: "bob"}, {Cluster: "dev", Topic: "orders", Author: "alice"}} {
		m.Name, m.Spec = "more", []byte(`{}`)
		if _, err := st.AddMessageReading(ctx, m); err != nil {
			t.Errorf("%+v: %v", m, err)
		}
	}
}

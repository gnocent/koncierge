package store

import (
	"context"
	"testing"
)

func putJSON(t *testing.T, st *Store, channel, payload string, held int, next int64) {
	t.Helper()
	if _, err := st.Meta.Exec(`INSERT INTO alert_outbox(channel, payload, next_at, held) VALUES (?,?,?,?)`, channel, payload, next, held); err != nil {
		t.Fatal(err)
	}
}

// A severe start queued after a line kept by the cap is not swallowed by the digest that takes that line, even when
// it entered after ReplaceCapped: the digest replaces first, in its own transaction.
func TestTakeCappedDoesNotSwallowASevereStartThatJustEntered(t *testing.T) {
	st := digestStore(t)
	putJSON(t, st, "webhook", `{"cluster":"c1","id":"a","phase":"start","severity":"warn","episode":1}`, 1, 500)
	putJSON(t, st, "webhook", `{"cluster":"c1","id":"a","phase":"start","severity":"severe","episode":2}`, 0, 100)
	n, err := st.TakeCapped(context.Background(), "webhook", "c1", 1000, func(l []Outgoing) ([]byte, error) {
		t.Errorf("the digest takes %d lines, severe start included", len(l))
		return []byte(`{"cluster":"c1","id":"digest","phase":"digest"}`), nil
	})
	if err != nil || n != 0 {
		t.Fatalf("took %d: %v", n, err)
	}
	var held int
	if err := st.Meta.QueryRow(`SELECT held FROM alert_outbox WHERE id = 1`).Scan(&held); err != nil || held != 0 {
		t.Fatalf("the line kept is released before the severe start: held %d, %v", held, err)
	}
}

// Only a severe end or event goes before a line kept by the cap; a severe start or comment of the same alert waits,
// or it would come before the start that it follows (disorder) and the kept line would come twice.
func TestDueSevereStartAndCommentWaitForTheLineKept(t *testing.T) {
	for phase, want := range map[string]bool{"start": false, "comment": false, "end": true, "event": true} {
		st := digestStore(t)
		putJSON(t, st, "webhook", `{"cluster":"c1","id":"a","phase":"start","severity":"warn","episode":1}`, 1, 500)
		putJSON(t, st, "webhook", `{"cluster":"c1","id":"a","phase":"`+phase+`","severity":"severe","episode":1}`, 0, 100)
		due, err := st.Due(context.Background(), 200, 10)
		if err != nil || (len(due) == 1) != want || len(due) > 1 {
			t.Fatalf("%s: %d due, want it %v: %v", phase, len(due), want, err)
		}
	}
}

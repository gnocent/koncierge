package store

import (
	"context"
	"testing"
)

// The end or the event of the severest level does not wait for the end of the hour behind a line of its alert kept
// by the cap; an end of a lower level does (the digest takes it with the line).
func TestDueDoesNotHoldASevereEndBehindALineKept(t *testing.T) {
	st := digestStore(t)
	putJSON(t, st, "webhook", `{"cluster":"c1","id":"a","phase":"start","severity":"warn","episode":1}`, 1, 5000)
	putJSON(t, st, "webhook", `{"cluster":"c1","id":"a","phase":"end","severity":"severe","episode":1}`, 0, 100)
	putJSON(t, st, "webhook", `{"cluster":"c1","id":"b","phase":"start","severity":"warn","episode":2}`, 1, 5000)
	putJSON(t, st, "webhook", `{"cluster":"c1","id":"b","phase":"end","severity":"warn","episode":2}`, 0, 100)
	due, err := st.Due(context.Background(), 1000, 10)
	if err != nil || len(due) != 1 || due[0].ID != 2 {
		t.Fatalf("due %+v: %v", due, err)
	}
}

package store

import (
	"context"
	"fmt"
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

// Due reads a page by channel: a channel with many lines does not fill the page of the others.
func TestDueReadsAPageByChannel(t *testing.T) {
	st := digestStore(t)
	for i := range 150 {
		putJSON(t, st, "a", fmt.Sprintf(`{"cluster":"c","id":"a%d","phase":"start","severity":"warn","episode":1}`, i), 0, 100)
	}
	putJSON(t, st, "b", `{"cluster":"c","id":"b","phase":"start","severity":"warn","episode":2}`, 0, 100)
	due, err := st.Due(context.Background(), 1000, 100)
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]int{}
	for _, o := range due {
		by[o.Channel]++
	}
	if by["a"] != 100 || by["b"] != 1 {
		t.Fatalf("by channel %v, want a 100, b 1", by)
	}
}

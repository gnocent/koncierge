package store

import (
	"context"
	"fmt"
	"testing"
)

// A digest waiting for a new try counts the alerts that its channel never received and that are going on: not those it
// received, not the closed ones, and not twice those whose failure is already noted.
func TestChannelStatesCountsTheAlertsOfAFailingDigestOnceAndOnlyIfNotReached(t *testing.T) {
	ctx := context.Background()
	st := digestStore(t)
	never, received, closed, failed := openEpisode(t, st, "c1", "never"), openEpisode(t, st, "c1", "recv"), openEpisode(t, st, "c1", "closed"), openEpisode(t, st, "c1", "failed")
	if err := st.RecordDelivery(ctx, received, "webhook", 5, ""); err != nil {
		t.Fatal(err)
	}
	if err := st.RecordDelivery(ctx, failed, "webhook", 6, "status"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Meta.Exec(`UPDATE alert_episode SET closed_ms = 9 WHERE id = ?`, closed); err != nil {
		t.Fatal(err)
	}
	list := ""
	for i, e := range []int64{never, received, closed, failed, never} {
		if i > 0 {
			list += ","
		}
		list += fmt.Sprintf(`{"episode":%d,"id":"x%d"}`, e, i)
	}
	if _, err := st.Meta.Exec(`INSERT INTO alert_outbox(channel, payload, next_at, held, tries, fail_class, fail_ms) VALUES ('webhook', ?, 100, 0, 1, 'status', 7)`,
		`{"cluster":"c1","id":"digest","phase":"digest","digest":{"list":[`+list+`]}}`); err != nil {
		t.Fatal(err)
	}
	states, err := st.ChannelStates(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if n := states["webhook"].NotReached; n != 2 { // never, failed
		t.Fatalf("not reached %d, want 2", n)
	}
}

// TakeCapped gives the end of the hour of a kept line to build, and none for the lines that followed it.
func TestTakeCappedGivesTheNextAtOfTheKeptLines(t *testing.T) {
	st := digestStore(t)
	putJSON(t, st, "webhook", `{"cluster":"c1","id":"a","phase":"start","severity":"warn","episode":1}`, 1, 500)
	putJSON(t, st, "webhook", `{"cluster":"c1","id":"a","phase":"end","severity":"warn","episode":1}`, 0, 900)
	var got []Outgoing
	if _, err := st.TakeCapped(context.Background(), "webhook", "c1", 1000, func(l []Outgoing) ([]byte, error) {
		got = l
		return []byte(`{"cluster":"c1","id":"digest","phase":"digest"}`), nil
	}); err != nil || len(got) != 2 || got[0].NextAt != 500 || got[1].NextAt != 0 {
		t.Fatalf("%+v %v", got, err)
	}
}

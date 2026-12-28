package store

import (
	"context"
	"testing"
)

// The closed alerts whose last send on a channel failed are counted by channel: not those going on, not those closed
// before since, not those received after the failure.
func TestClosedFailures(t *testing.T) {
	ctx := context.Background()
	st := digestStore(t)
	add := func(cluster, id string, closed, failedAt int64, class string) {
		e := openEpisode(t, st, cluster, id)
		if err := st.RecordDelivery(ctx, e, "webhook", failedAt, class); err != nil {
			t.Fatal(err)
		}
		if _, err := st.Meta.Exec(`UPDATE alert_episode SET closed_ms = ? WHERE id = ?`, closed, e); err != nil {
			t.Fatal(err)
		}
	}
	add("c1", "a", 200, 20, "status")
	add("c1", "b", 300, 10, "unreachable")
	add("c1", "sent", 300, 30, "")
	add("c1", "old", 100, 5, "status")
	add("c1", "going", 0, 40, "status")
	add("c2", "other", 300, 50, "status")
	got, err := st.ClosedFailures(ctx, []string{"c1"}, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got["webhook"] != (ClosedFailure{N: 2, Since: 10, Reason: "status"}) {
		t.Errorf("%+v", got)
	}
}

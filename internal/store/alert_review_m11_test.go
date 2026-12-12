package store

import (
	"context"
	"database/sql"
	"strconv"
	"strings"
	"testing"
)

func planOf(t *testing.T, st *Store, q string, args ...any) string {
	t.Helper()
	var plan []string
	err := queryRows(context.Background(), st.rdb, `EXPLAIN QUERY PLAN `+q, args, func(r *sql.Rows) error {
		var id, parent, unused int
		var d string
		if err := r.Scan(&id, &parent, &unused, &d); err != nil {
			return err
		}
		plan = append(plan, d)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return strings.Join(plan, " | ")
}

// The lines kept by the cap are found through a partial index, not by reading the queue.
func TestKeptLinesAreFoundThroughAPartialIndex(t *testing.T) {
	st := digestStore(t)
	for _, q := range []string{
		`SELECT EXISTS (SELECT 1 FROM alert_outbox WHERE held = 1)`,
		`SELECT count(*), coalesce(min(next_at), 0) FROM alert_outbox WHERE channel = 'w' AND held = 1`,
	} {
		if p := planOf(t, st, q); !strings.Contains(p, "alert_outbox_held") {
			t.Errorf("%s: plan %q", q, p)
		}
	}
}

// A digest of another cluster that names an episode number does not make the start of this one stand.
func TestStartStandsReadsTheDigestsOfItsClusterOnly(t *testing.T) {
	ctx := context.Background()
	st, _ := episodeStore(t)
	a := Alert{Cluster: "c", ID: "lag", Kind: "growing_lag", Severity: "warn", Since: 500, Notified: 600}
	id, _ := st.EnsureEpisode(ctx, a)
	other := `{"cluster":"other","id":"digest","phase":"digest","digest":{"list":[{"episode":` + strconv.FormatInt(id, 10) + `}]}}`
	putJSON(t, st, "hook", other, 0, 100)
	if ok, _ := st.StartStands(ctx, id, "hook"); ok {
		t.Error("the digest of another cluster makes the start stand")
	}
	mine := strings.Replace(other, `"other"`, `"c"`, 1)
	putJSON(t, st, "hook", mine, 0, 100)
	if ok, _ := st.StartStands(ctx, id, "hook"); !ok {
		t.Error("the digest of its cluster does not make it stand")
	}
}

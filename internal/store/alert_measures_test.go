package store

import (
	"context"
	"testing"
)

// An episode keeps what KeepMeasures makes of its figures, and keeps them once closed.
func TestEpisodeKeepsItsMeasures(t *testing.T) {
	ctx := context.Background()
	st := digestStore(t)
	id := openEpisode(t, st, "c", "a")
	for _, now := range []string{`[1]`, `[2]`} {
		var had []byte
		if err := st.KeepMeasures(ctx, id, func(old []byte) []byte { had = old; return []byte(now) }); err != nil {
			t.Fatal(err)
		}
		if now == `[2]` && string(had) != `[1]` {
			t.Errorf("old: %s", had)
		}
	}
	if _, err := st.Meta.Exec(`UPDATE alert_episode SET closed_ms = 9 WHERE id = ?`, id); err != nil {
		t.Fatal(err)
	}
	if e, err := st.EpisodeByID(ctx, id); err != nil || string(e.Measures) != `[2]` {
		t.Errorf("%s %v", e.Measures, err)
	}
}

package clusters

import (
	"context"
	"slices"

	"koncierge/internal/chronicle"
	"koncierge/internal/store"
)

// chronicleOlder is how far back the last change of an object is looked for when nothing stands on it in the window.
const chronicleOlder = 30 * 24 * 3600 * 1000

// chronicleBefore adds "just before" to an answer read over [at-back, at): the three steps, what was seen after at, the counts
// of the rest of the cluster (by type, facts and never lines: CountEventFacts) and, when nothing stands on the object, its last older change.
func chronicleBefore(ctx context.Context, d chronicleDeps, ans ChronicleAnswer, at, back int64) (ChronicleAnswer, error) {
	b := chronicle.SplitBefore(ans.Items, at, back)
	if d.Hist != nil {
		// The rest of the cluster is counted by type in SQL, without the object and the neighbours (told in their steps), the quorum
		// and the global level of the registry (RelCluster items, counted by SplitBefore), nor the ACL (told as covering).
		names := []string{subjectOf(ans.Object), "*"}
		for _, it := range ans.Items { // the neighbours that have something in the window
			if n := subjectOf(it.Object); !slices.Contains(names, n) {
				names = append(names, n)
			}
		}
		types := slices.DeleteFunc(append(chronicleSubjectTypes(), store.EvReplicasChanged, store.EvGroupRebalanced), func(t string) bool {
			return t == store.EvQuorumVotersChanged
		})
		for chunk := range slices.Chunk(names, chronicleSubjectsMax) {
			_, counts, err := d.Hist.CountEventFacts(ctx, at-back, at-1, store.EventFilter{Types: types, Without: chunk})
			if err != nil {
				return ans, err
			}
			for t, n := range counts {
				if b.Elsewhere == nil {
					b.Elsewhere = map[string]int{}
				}
				b.Elsewhere[t] += n
			}
		}
		if len(b.Self) == 0 && ans.Object.Kind != chronicle.KindCluster {
			old, err := readChronicleEvents(ctx, d.Hist, ans.Object, nil, at-back-chronicleOlder, at-back, d.Interval, d.SeenUntil)
			if err != nil {
				return ans, err
			}
			if len(old.Items) > 0 {
				e := old.Items[0]
				b.Older = &chronicle.Item{Source: "event", Type: e.Type, Ts: e.TsHi, Object: ans.Object, Relation: chronicle.RelSelf, Ref: e.ID, Week: e.Week}
				b.Older.Key = b.Older.KeyOf()
				if e.TsLo != e.TsHi {
					b.Older.TsLo = e.TsLo
				}
			}
		}
	}
	ans.Before = &b
	return ans, nil
}

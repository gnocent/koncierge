package clusters

import (
	"context"
	"slices"
	"sort"
	"sync/atomic"

	"koncierge/internal/store"
	"koncierge/internal/streams"
)

// streamsRestoreSpanMs is how far back the restorations are looked for: the positions are kept 72 hours.
// streamsRestorePurgeEveryMs is how often the old lines are purged: once a day, they age by days.
const streamsRestorePurgeEveryMs = int64(24 * 3600_000)

const streamsRestoreSpanMs = int64(72 * 3600_000)

// streamsRestoreJudgedPerPass bounds how many restorations a pass judges, all applications together: the others
// wait for the next pass (a start with no line, or an open line, is still there to be judged).
const streamsRestoreJudgedPerPass = 20

type streamsRestoreKey struct {
	receiver string
	from     int64
}

// streamsRestoreToJudge picks, among the starts, those to judge now: with no line yet, or with a line still open;
// those with no line first, then the open ones, the most recent first in each, at most limit.
func streamsRestoreToJudge(starts []streamsStart, existing []store.StreamsRestore, limit int) []streamsStart {
	done, opened := map[streamsRestoreKey]bool{}, map[streamsRestoreKey]bool{}
	for _, l := range existing {
		if l.Verdict != streams.VerdictOpen {
			done[streamsRestoreKey{l.Receiver, l.FromMs}] = true
		} else {
			opened[streamsRestoreKey{l.Receiver, l.FromMs}] = true
		}
	}
	var out []streamsStart
	for _, st := range starts {
		if !done[streamsRestoreKey{st.Receiver, st.At}] {
			out = append(out, st)
		}
	}
	// the starts with no line before the open ones, the most recent first in each
	sort.SliceStable(out, func(i, j int) bool {
		if a, b := !opened[streamsRestoreKey{out[i].Receiver, out[i].At}], !opened[streamsRestoreKey{out[j].Receiver, out[j].At}]; a != b {
			return a
		}
		return out[i].At > out[j].At
	})
	if len(out) > limit {
		out = out[:max(limit, 0)]
	}
	return out
}

// streamsRestoreLines says which lines to write for the starts seen: a start with no line is opened or concluded
// from what the positions say; a line still open is read again (it resumes after a restart, from the store alone);
// a concluded line is left as it is. An open line whose start left the 72 hours kept can no longer be concluded:
// its positions are gone, so it says gap, never a duration. judge builds the restoration of a start.
func streamsRestoreLines(cluster, app string, starts []streamsStart, existing []store.StreamsRestore, judge func(streamsStart) streams.Restore, now int64, limit int) []store.StreamsRestore {
	have := map[streamsRestoreKey]store.StreamsRestore{}
	for _, l := range existing {
		have[streamsRestoreKey{l.Receiver, l.FromMs}] = l
	}
	var out []store.StreamsRestore
	live := map[streamsRestoreKey]bool{}
	todo := map[streamsRestoreKey]bool{}
	for _, st := range streamsRestoreToJudge(starts, existing, limit) {
		todo[streamsRestoreKey{st.Receiver, st.At}] = true
	}
	for _, st := range starts {
		k := streamsRestoreKey{st.Receiver, st.At}
		live[k] = true
		if !todo[k] {
			continue
		}
		l, ok := have[k]
		r := judge(st)
		line := store.StreamsRestore{Cluster: cluster, App: app, Receiver: r.Receiver, FromMs: r.From, ToMs: r.To, Bytes: r.Bytes, Partitions: r.Partitions, Verdict: r.Verdict}
		if ok && l.ToMs == line.ToMs && l.Bytes == line.Bytes && l.Partitions == line.Partitions && l.Verdict == line.Verdict {
			continue // an open line judged the same is not written again
		}
		out = append(out, line)
	}
	for _, l := range existing {
		if l.Verdict == streams.VerdictOpen && !live[streamsRestoreKey{l.Receiver, l.FromMs}] && l.FromMs < now-streamsRestoreSpanMs {
			l.Verdict, l.ToMs = streams.VerdictGap, 0
			out = append(out, l)
		}
	}
	return out
}

// streamsRestores opens and concludes the restorations of the applications from the history and the positions of
// the collection, and writes them. A history or a store that cannot be read leaves things as they are: nothing is
// concluded on a reading that is missing.
func (c *Cluster) streamsRestores(ctx context.Context, apps []streams.Application, f streamsFacts, h streamsHistory, now int64) {
	if c.hist == nil || c.streamsStore == nil {
		return
	}
	streamsRestoreRotate(len(apps), &c.restoreFrom, streamsRestoreJudgedPerPass, func(i, budget int) int {
		app := &apps[i]
		spans, truncated, err := c.hist.GroupMembersOver(ctx, app.Name, now-streamsRestoreSpanMs, now)
		if err != nil || truncated {
			return 0
		}
		existing, err := c.streamsStore.StreamsRestores(ctx, c.Cfg.ID, app.Name)
		if err != nil {
			return 0
		}
		starts := streamsStartsKept(streamsStartsFrom(spans), existing)
		todo := streamsRestoreToJudge(starts, existing, budget)
		var pos map[string][]streams.Sample
		if len(todo) > 0 {
			// one reading of the positions for all the restorations of the application
			from, to := todo[0].At, todo[0].At
			for _, st := range todo {
				from, to = min(from, st.At), max(to, st.At)
			}
			var topics []string
			for _, s := range app.Stores {
				if !s.Approx {
					topics = append(topics, streamsReads(app, s)...)
				}
			}
			pos = c.streamsPositions(ctx, app.Name, topics, from, min(now, to+streamsRestoreWindowMs))
		}
		var changes []int64
		for _, ch := range streamsChangesSince(c.streamsChanges(h, app.Name), now) {
			changes = append(changes, ch.At)
		}
		// the reading goes up to the last capture that read the cluster: a pass during a delay of the collection leaves
		// the restoration open, the hole shows when the collection is back (unknown: the line stays open at its start,
		// when in doubt keep less)
		readUntil := int64(0)
		if k := c.streamsLastReadAt(ctx); k > 0 {
			readUntil = min(now, k)
		}
		judged := 0
		judge := func(st streamsStart) streams.Restore {
			judged++
			readTo := streamsReadTo(readUntil, st.At)
			rc := streamsCaseOf(app, st, f.Sizes, streamsWindowOf(pos, st.At, readTo), changes)
			rc.ReadTo = readTo
			return streams.ReadRestore(rc)
		}
		if lines := streamsRestoreLines(c.Cfg.ID, app.Name, starts, existing, judge, now, budget); len(lines) > 0 {
			_ = c.streamsStore.SaveStreamsRestores(ctx, lines)
		}
		return judged
	})
	if last := c.restorePurged.Load(); now-last >= streamsRestorePurgeEveryMs {
		c.restorePurged.Store(now)
		_ = c.streamsStore.PurgeStreamsRestores(ctx, now)
	}
}

// streamsReadTo is the date up to which the positions of a restoration that starts at `at` were read: the window of the
// reading, or the last capture that read the cluster when it is earlier. With no capture read known (readUntil 0) it is
// `at`: the line stays open, and in doubt less is kept, never up to now.
func streamsReadTo(readUntil, at int64) int64 {
	if readUntil <= 0 {
		return at
	}
	return min(readUntil, at+streamsRestoreWindowMs)
}

// streamsRestoreApp is the j-th application visited in a pass of n that starts at from.
func streamsRestoreApp(n, from, j int) int {
	if n == 0 {
		return 0
	}
	return (from + j) % n
}

// streamsStartsKept drops the starts older than the oldest line kept when the lines are at their count: the store
// has purged them, and they would be judged and written again at every pass only to be purged again.
func streamsStartsKept(starts []streamsStart, existing []store.StreamsRestore) []streamsStart {
	if len(existing) < store.StreamsRestoreKeep {
		return starts
	}
	oldest := existing[store.StreamsRestoreKeep-1].FromMs
	has := map[streamsRestoreKey]bool{}
	for _, l := range existing {
		has[streamsRestoreKey{l.Receiver, l.FromMs}] = true
	}
	return slices.DeleteFunc(slices.Clone(starts), func(st streamsStart) bool {
		return st.At < oldest || (st.At == oldest && !has[streamsRestoreKey{st.Receiver, st.At}])
	})
}

// streamsRestoreRotate visits the applications of a pass from where the last one stopped, each with what is left of the
// budget of the pass; visit says how much of it the application used. A budget used up stops the pass at the next
// application, which the following pass starts with.
func streamsRestoreRotate(n int, from *atomic.Int64, budget int, visit func(i, budget int) int) {
	for j := 0; j < n; j++ {
		i := streamsRestoreApp(n, int(from.Load()), j)
		if budget <= 0 {
			from.Store(int64(i))
			return
		}
		budget -= visit(i, budget)
		if budget <= 0 && j == n-1 {
			from.Store(int64(i)) // the last one used it up: the next pass starts with it
		}
	}
}

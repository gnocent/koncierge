package clusters

import (
	"cmp"
	"slices"
	"strings"

	"koncierge/internal/diag"
	"koncierge/internal/store"
)

// alertsNow is the summary of the alerts going on of a cluster, as the caller sees them.
type alertsNow struct {
	// Open counts the alerts that have lasted and are still there; Severe, Untaken and Silenced are among them.
	Open    int `json:"open"`
	Severe  int `json:"severe"`
	Untaken int `json:"untaken"` // nobody has taken it, neither silenced nor expected
	// Unseen counts the episodes going on that the caller has not opened, those closing included.
	Unseen   int `json:"unseen"`
	Silenced int `json:"silenced"`
	Waiting  int `json:"waiting"` // not lasted long enough to be an alert
	Closing  int `json:"closing"` // gone, not closed yet
	// First is the id of the alert to show first.
	First  string     `json:"first,omitempty"`
	Causes []nowCause `json:"causes"`
	Frozen *frozenOut `json:"frozen,omitempty"`
}

// causeOut is a root that alerts follow.
type causeOut struct {
	Episode   int64       `json:"episode"`
	Kind      string      `json:"kind"`
	Object    alertObject `json:"object"`
	At        int64       `json:"at"`
	End       int64       `json:"end,omitempty"` // 0: still there
	Followers int         `json:"followers"`
}

type nowCause struct {
	causeOut
	Taken bool `json:"taken"`
}

// frozenOut says that what is shown is no longer read. At is the last reading that was, 0 when there is none since
// Koncierge started; Of is all, or groups when only the positions of the consumer groups are not read.
type frozenOut struct {
	At int64  `json:"at,omitempty"`
	Of string `json:"of"`
}

// lastReads are the dates of the last readings of a cluster that succeeded, 0 for none.
type lastReads struct{ all, groups int64 }

// summarizeNow sums up list, the alerts of one cluster c, and open, its episodes going on. me is the caller;
// roots are the episodes that the alerts follow.
func summarizeNow(c *Cluster, list []alertView, open []alertEpisodeOut, me string, roots []store.Episode, reads lastReads) *alertsNow {
	s := &alertsNow{}
	for _, e := range open {
		if !slices.ContainsFunc(e.Seen, func(v store.Seen) bool { return v.User == me }) {
			s.Unseen++
		}
	}
	untaken := func(a *alertView) bool { return a.Episode.Taken == nil && !a.Silenced && a.Expected == nil }
	followers := map[int64]int{}
	var running, free []*alertView
	var storage, blind string
	for i := range list {
		a := &list[i]
		if a.Gone != 0 {
			s.Closing++
			if a.Kind == diag.KindStorageFailed {
				storage = a.ID
			}
			continue
		}
		switch a.Kind {
		case diag.KindStorageFailed:
			storage = a.ID
		case diag.KindCollectionFailed, diag.KindClusterChanged:
			// Positions alone leave the rest of the cluster read.
			if a.Kind == diag.KindClusterChanged || !strings.HasSuffix(a.ID, ":offsets") {
				s.Frozen = &frozenOut{At: reads.all, Of: "all"}
			} else if s.Frozen == nil {
				s.Frozen = &frozenOut{At: reads.groups, Of: "groups"}
			}
		}
		if a.Episode == nil {
			s.Waiting++
			continue
		}
		s.Open++
		running = append(running, a)
		if a.Severity == diag.Severe {
			s.Severe++
		}
		if a.Silenced {
			s.Silenced++
		}
		if untaken(a) {
			s.Untaken++
			free = append(free, a)
		}
		if a.Follows != nil {
			followers[a.Follows.Episode]++
		}
		if a.Kind == diag.KindClusterChanged || a.Kind == diag.KindCollectionFailed && (blind == "" || !strings.HasSuffix(a.ID, ":offsets")) {
			blind = a.ID
		}
	}
	worst := func(l []*alertView) string {
		if len(l) == 0 {
			return ""
		}
		return slices.MinFunc(l, func(a, b *alertView) int {
			return cmp.Or(cmp.Compare(diagRank(b.Severity), diagRank(a.Severity)), cmp.Compare(a.Episode.Opened, b.Episode.Opened), strings.Compare(a.ID, b.ID))
		}).ID
	}
	s.First = cmp.Or(storage, blind, worst(free), worst(running))
	s.Causes = []nowCause{}
	for _, k := range followedRoots(c, roots, followers) {
		i := slices.IndexFunc(roots, func(r store.Episode) bool { return r.ID == k.Episode })
		s.Causes = append(s.Causes, nowCause{k, roots[i].TakenBy != ""})
	}
	return s
}

// followedRoots gives the roots that are followed, the most followed first, then the oldest.
func followedRoots(c *Cluster, roots []store.Episode, followers map[int64]int) []causeOut {
	out := []causeOut{}
	for _, r := range roots {
		if n := followers[r.ID]; n > 0 {
			out = append(out, causeOut{Episode: r.ID, Kind: r.Kind, Object: objectOf(c, r), At: r.Opened, End: r.Closed, Followers: n})
		}
	}
	slices.SortFunc(out, func(a, b causeOut) int {
		return cmp.Or(cmp.Compare(b.Followers, a.Followers), cmp.Compare(a.At, b.At), cmp.Compare(a.Episode, b.Episode))
	})
	return out
}

// alertsPast is the summary of the episodes of a period of a cluster, judged at its end: what happened later is not
// said.
type alertsPast struct {
	Total        int `json:"total"`
	Open         int `json:"open"`
	OpenSevere   int `json:"open_severe"`
	Closed       int `json:"closed"`
	ClosedUnseen int `json:"closed_unseen"` // closed, and nobody had opened it
	Alone        int `json:"alone"`         // closed with nobody having taken it, its problem gone
	Silenced     int `json:"silenced"`
	// Cause is the most followed root; Recurring the alert and object with the most episodes, 3 at least.
	Cause     *causeOut  `json:"cause,omitempty"`
	Recurring *recurring `json:"recurring,omitempty"`
}

type recurring struct {
	Alert  string      `json:"alert"`
	Kind   string      `json:"kind"`
	Object alertObject `json:"object"`
	N      int         `json:"n"`
	Alone  int         `json:"alone"`
}

// summarizePast sums up views, the described episodes of a period of the cluster c that ends at to (ms), the latest
// to open first; roots are the episodes that they follow.
func summarizePast(c *Cluster, views []alertEpisodeOut, roots []store.Episode, to int64) *alertsPast {
	s := &alertsPast{Total: len(views)}
	followers := map[int64]int{}
	var repeats []*recurring
	byObject := map[string]*recurring{}
	for _, v := range views {
		closed := v.Closed != 0 && v.Closed <= to
		alone := closed && v.ResolvedAlone
		if closed {
			s.Closed++
			if !slices.ContainsFunc(v.Seen, func(x store.Seen) bool { return x.At <= to }) {
				s.ClosedUnseen++
			}
		} else {
			s.Open++
			if v.Severity == diag.Severe {
				s.OpenSevere++
			}
		}
		if alone {
			s.Alone++
		}
		// "Nothing was sent": a silence set after the mail left does not count.
		if v.Notified == 0 && len(v.Deliveries) == 0 && slices.ContainsFunc(v.Silences, func(x episodeSilenceOut) bool { return x.From < to }) {
			s.Silenced++
		}
		if v.Follows != nil {
			followers[v.Follows.Episode]++
		}
		if v.Object == nil {
			continue
		}
		key := v.Alert + "\x00" + v.Object.Kind + "\x00" + v.Object.Name
		r := byObject[key]
		if r == nil {
			r = &recurring{Alert: v.Alert, Kind: v.Kind, Object: *v.Object}
			byObject[key], repeats = r, append(repeats, r)
		}
		r.N++
		if alone {
			r.Alone++
		}
	}
	for _, r := range repeats {
		if r.N >= 3 && (s.Recurring == nil || r.N > s.Recurring.N) {
			s.Recurring = r
		}
	}
	for _, k := range followedRoots(c, roots, followers) {
		if k.At < to {
			if k.End > to {
				k.End = 0
			}
			s.Cause = &k
			break
		}
	}
	return s
}

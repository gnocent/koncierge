package alerts

import (
	"cmp"
	"slices"

	"koncierge/internal/diag"
	"koncierge/internal/store"
)

// How an alert follows its root.
const (
	HowEstablished = "established" // the link that was written when it opened
	HowTime        = "time"        // no link: it opened in the window of a root, which proves nothing
)

// RootKinds are the kinds of the alerts that others may follow.
var RootKinds = []string{diag.KindRackLost, diag.KindMachineLost, diag.KindBrokerLost, diag.KindBrokerFenced}

// broughtByALoss are the kinds that no root holds back (diag.LinkNever) and that the loss of a broker brings all the
// same: its partitions with fewer copies, the leaders it gave away, the topics that the next loss would stop. Opened in
// the window of a root, they coincide with it. The other kinds of that class (disks, certificates, collection) do not.
var broughtByALoss = map[string]bool{
	diag.KindOutOfISR: true, diag.KindOffline: true, diag.KindUnderMinISR: true, diag.KindLeadersNotPreferred: true,
	diag.KindLeadershipAway: true, diag.KindControllerLost: true, diag.KindExposedBroker: true,
	diag.KindExposedMachine: true, diag.KindExposedRack: true,
}

// Follow gives the episode of the root that an episode follows, and how; 0 and "" when none. roots are the
// episodes to choose from, going on or closed: those that are no root, or of another cluster, are passed over.
func Follow(ep store.Episode, roots []store.Episode) (root int64, how string) {
	if diag.ClassOf(ep.Kind) == diag.LinkRoot {
		return 0, ""
	}
	if ep.Root != 0 {
		return ep.Root, HowEstablished
	}
	if diag.ClassOf(ep.Kind) == diag.LinkNever && !broughtByALoss[ep.Kind] {
		return 0, ""
	}
	gap := func(r store.Episode) int64 { return max(ep.Opened-r.Opened, r.Opened-ep.Opened) }
	var best *store.Episode
	for i := range roots {
		r := &roots[i]
		if r.Cluster != ep.Cluster || diag.ClassOf(r.Kind) != diag.LinkRoot || !inWindow(ep.Opened, r.Opened) {
			continue
		}
		if r.Closed != 0 && r.Closed < ep.Opened {
			continue // over before the alert began: it explains nothing of it
		}
		if best == nil || cmp.Or(cmp.Compare(gap(*r), gap(*best)), cmp.Compare(r.ID, best.ID)) < 0 {
			best = r
		}
	}
	if best == nil {
		return 0, ""
	}
	return best.ID, HowTime
}

// Cover is what silences an alert.
type Cover struct {
	Until  int64   `json:"until"`
	By     string  `json:"by,omitempty"`     // only when one silence gives that end
	Reason string  `json:"reason,omitempty"` // the same
	IDs    []int64 `json:"ids"`              // every silence that takes part, ascending
}

// CoveredBy says whether silences cover an alert and until when: those that cover it alone (all of the cluster,
// its kind, its subject), or one on each of its objects. false when neither way does.
func CoveredBy(silences []store.Silence, kind, subject string, items []string, total int) (Cover, bool) {
	var alone, part []store.Silence
	ends := map[string]int64{} // the latest end by object
	for _, s := range silences {
		if s.Object == "" || s.Object == kind || (subject != "" && s.Object == subject) {
			alone = append(alone, s)
		} else {
			ends[s.Object] = max(ends[s.Object], s.Until)
		}
	}
	var until, objects int64 // objects: the first of the ends of the objects
	for _, s := range alone {
		until = max(until, s.Until)
	}
	each := len(items) > 0 && len(items) >= total
	for i, name := range items {
		end, ok := ends[name]
		if !ok {
			each = false
		} else if i == 0 || end < objects {
			objects = end
		}
	}
	if each {
		for _, s := range silences {
			if slices.Contains(items, s.Object) && !slices.Contains(alone, s) {
				part = append(part, s)
			}
		}
		until = max(until, objects)
	}
	if len(alone) == 0 && len(part) == 0 {
		return Cover{}, false
	}
	c := Cover{Until: until}
	var givers []store.Silence
	for _, s := range append(alone, part...) {
		c.IDs = append(c.IDs, s.ID)
		if s.Until == until {
			givers = append(givers, s)
		}
	}
	slices.Sort(c.IDs)
	if len(givers) == 1 {
		c.By, c.Reason = givers[0].Author, givers[0].Reason
	}
	return c, true
}

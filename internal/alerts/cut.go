package alerts

import (
	"context"
	"slices"
	"strings"
	"sync/atomic"

	"koncierge/internal/config"
	"koncierge/internal/diag"
	"koncierge/internal/rules"
	"koncierge/internal/store"
)

// What is cut. A problem that Koncierge recognises (rules.ShippedCatalog) can be cut in an environment,
// by default (group_emptied) or by alerts.shipped; a rule of the operators is followed on the clusters
// whose environment it is not off in (rules.Rule.AppliesEnv) and that it names. A problem that is cut still
// shows in the diagnosis and on the home screen: it opens no alert and sends nothing. An alert that was
// open when its problem is cut is retired: it closes as rule_cut, and no message goes out, not even its end.

// cutSet is what decides the cuts: the environment of each cluster and where each shipped problem is cut.
// Replaced as a whole, never changed once published.
type cutSet struct {
	env     map[string]string
	shipped []config.ShippedSetting
}

// SetEnvironments gives the environment of each cluster (by id), at the start.
func (e *Engine) SetEnvironments(env map[string]string) {
	cur := e.cutsNow()
	e.cuts.Store(&cutSet{env: env, shipped: cur.shipped})
}

// SetShipped changes where the shipped problems are cut (alerts.shipped), while the engine runs.
func (e *Engine) SetShipped(shipped []config.ShippedSetting) {
	cur := e.cutsNow()
	e.cuts.Store(&cutSet{env: cur.env, shipped: slices.Clone(shipped)})
}

// cutsNow is the cuts in force, none for an engine that was not made by New.
func (e *Engine) cutsNow() *cutSet {
	if c := e.cuts.Load(); c != nil {
		return c
	}
	return &cutSet{}
}

// SetRuleFollowed gives the engine what says whether a rule of the operators is still followed on a
// cluster (the registry, which holds the rule sets). Without it every rule is.
func (e *Engine) SetRuleFollowed(f func(cluster, rule string) bool) { e.followed.Store(&f) }

// cutKind says whether a kind of problem is cut on a cluster, by the environment of the cluster.
func (e *Engine) cutKind(cluster, kind string) bool {
	s, ok := rules.LookupShipped(kind)
	if !ok || !s.Cuttable {
		return false
	}
	cuts := e.cutsNow()
	g := config.Alerts{Shipped: cuts.shipped}
	return s.IsOff(cuts.env[cluster], g.OffInOf(s))
}

// Computed says whether the diagnosis makes a kind of problem for a cluster at all (rules.Shipped.Computed): a
// problem cut by default or cut everywhere is not made, so is not on the home screen nor in the fleet counts.
func (e *Engine) Computed(cluster, kind string) bool {
	s, ok := rules.LookupShipped(kind)
	if !ok {
		return true
	}
	cuts := e.cutsNow()
	g := config.Alerts{Shipped: cuts.shipped}
	return s.Computed(cuts.env[cluster], g.OffInOf(s))
}

// Excluded says whether a kind of problem is left out of every alert by alerts.exclude (read at the start).
func (e *Engine) Excluded(kind string) bool { return slices.Contains(e.cfg.Exclude, kind) }

// OffIn gives the environments where a shipped problem is cut as the settings in force have it: the entry of
// alerts.shipped, else the default of the problem; none for a kind that is not shipped.
func (e *Engine) OffIn(kind string) []string {
	s, ok := rules.LookupShipped(kind)
	if !ok {
		return nil
	}
	return config.Alerts{Shipped: e.cutsNow().shipped}.OffInOf(s)
}

// CutIn says whether a kind of problem is cut on a cluster, by the environment of the cluster.
func (e *Engine) CutIn(cluster, kind string) bool { return e.cutKind(cluster, kind) }

// cutAlert says whether an alert is one that is no longer followed: its kind is cut in the environment
// of its cluster, or it is the problem of a rule that is taken out, cut there, or does not name the cluster.
func (e *Engine) cutAlert(a store.Alert) bool {
	if a.Kind == diag.KindRuleCrossed {
		f := e.followed.Load()
		return f != nil && !(*f)(a.Cluster, strings.TrimPrefix(a.ID, diag.KindRuleCrossed+":"))
	}
	return e.cutKind(a.Cluster, a.Kind)
}

// ruleDropped says whether a problem is the crossing of a rule that the set in force no longer follows on the
// cluster. Read at the moment of the pass, after the alerts were read from the database: a hot change between the
// diagnosis and the pass is seen.
func (e *Engine) ruleDropped(cluster string, iss *diag.Issue) bool {
	if iss.Kind != diag.KindRuleCrossed {
		return false
	}
	f := e.followed.Load()
	return f != nil && !(*f)(cluster, strings.TrimPrefix(iss.ID, diag.KindRuleCrossed+":"))
}

// Retire retires the alerts of a cluster that are no longer followed (see cutAlert), without a message: each
// one's episode closes as rule_cut. It says how many went. The next pass of Observe does the same for what a
// cycle sees later, so that a cut taken between two passes does not send an end.
func (e *Engine) Retire(ctx context.Context, cluster string) (int, error) {
	known, err := e.st.Alerts(ctx, cluster)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, a := range known {
		if !e.cutAlert(a) {
			continue
		}
		if _, err := e.st.RetireAlert(ctx, cluster, a.ID); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

// cutHolder is the part of the engine that holds the cuts.
type cutHolder struct {
	cuts     atomic.Pointer[cutSet]
	followed atomic.Pointer[func(cluster, rule string) bool]
}

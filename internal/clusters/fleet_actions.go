package clusters

import (
	"cmp"
	"context"
	"slices"

	"koncierge/internal/auth"
	"koncierge/internal/diag"
	"koncierge/internal/store"
)

// The next actions of the home screen: one line per problem of the clusters that were read, and one for a cluster
// that cannot be seen, in the order in which an operator should look at them. A line is a problem (counted) or a risk
// to come: a resorbing lag and an operation are neither, so they are not here.

// maxActions bounds the lines of the answer, after the filter; Total says how many there were.
const maxActions = 200

// actionItems bounds the objects a line carries (the problem is whole in the memo: Total says how many it has).
const actionItems = 5

// The levels of a line, in the order of the screen: high, to come, medium, low.
const (
	LevelSevere   = "severe"
	LevelUpcoming = "upcoming"
	LevelWarn     = "warn"
	LevelInfo     = "info"
)

// The lines that say a cluster cannot be seen. They are not diagnosis kinds: the cluster is not "ill", it is not known.
const (
	KindClusterUnreachable = "cluster_unreachable"
	KindClusterFailed      = "cluster_failed"
	KindClusterNever       = "cluster_never"
)

// FleetAction is one line of the next actions.
type FleetAction struct {
	Cluster     string `json:"cluster"`
	ClusterName string `json:"cluster_name"`
	Environment string `json:"environment"`
	Priority    int    `json:"priority"`
	// Level is what the line says of itself: severe, upcoming (a risk to come), warn, info.
	Level string `json:"level"`
	// Unseen says that the line is about the cluster, which cannot be seen: it leads to the cluster, not to an object. Only
	// a cluster that is unreachable or did not start comes before the problems of its environment (isBlind); one that was
	// never joined is a medium line like another.
	Unseen bool `json:"unseen,omitempty"`
	// Critical says that an object of the problem carries the mark "critical" (the first fifty of them are looked at).
	Critical bool `json:"critical,omitempty"`
	// LastContact is, for an unreachable cluster, its last capture that read it (Unix ms).
	LastContact int64 `json:"last_contact,omitempty"`
	diag.Issue
}

// severityRank orders the severities.
var severityRank = map[string]int{diag.Severe: 0, diag.Warn: 1, diag.Info: 2}

// levelOf is the level of a line of the memo.
func levelOf(fi FleetIssue) string {
	switch {
	case fi.Class == ClassRisk:
		return LevelUpcoming
	case fi.Severity == diag.Severe:
		return LevelSevere
	case fi.Severity == diag.Warn:
		return LevelWarn
	}
	return LevelInfo
}

// criticalNamesOf reads the marks of a cluster: the names of the topics and the groups that carry one.
func criticalNamesOf(ctx context.Context, st *store.Store, cluster string) (topics, groups map[string]bool) {
	if st == nil {
		return nil, nil
	}
	marks, err := st.CriticalMarks(ctx, cluster, "")
	if err != nil || len(marks) == 0 {
		return nil, nil
	}
	topics, groups = map[string]bool{}, map[string]bool{}
	for _, m := range marks {
		if m.Kind == store.CriticalGroup {
			groups[m.Name] = true
		} else {
			topics[m.Name] = true
		}
	}
	return topics, groups
}

// isCriticalLine says whether an object of the problem carries the mark.
func isCriticalLine(is diag.Issue, topics, groups map[string]bool) bool {
	var marked map[string]bool
	switch diag.ItemsOf(is.Kind) {
	case diag.ItemsTopics:
		marked = topics
	case diag.ItemsGroups:
		marked = groups
	}
	return len(marked) > 0 && slices.ContainsFunc(is.Items, func(it diag.Item) bool { return marked[it.Name] })
}

// actionsOf builds the lines of one cluster of the list: those of the memo that count (a search that kept the cluster
// by some of its lines keeps those only), and the line of a cluster that cannot be seen. A cluster being read has none.
func actionsOf(ctx context.Context, st *store.Store, e fleetEntry) []FleetAction {
	it := e.item
	base := FleetAction{Cluster: it.ID, ClusterName: it.Name, Environment: it.Environment, Priority: it.Priority}
	switch it.State {
	case StateUnreachable, StateFailed:
		base.Level, base.Unseen, base.LastContact = LevelSevere, true, it.LastContact
		base.Issue = diag.Issue{ID: "state:" + it.State, Kind: KindClusterUnreachable, Severity: diag.Severe, Subject: it.Error, Since: it.AttemptAt, Total: 1}
		if it.State == StateFailed {
			base.Issue.Kind = KindClusterFailed
		}
		return []FleetAction{base}
	case StateNever:
		base.Level, base.Unseen = LevelWarn, true
		base.Issue = diag.Issue{ID: "state:never", Kind: KindClusterNever, Severity: diag.Warn, Subject: it.Error, Since: it.AttemptAt, Total: 1}
		return []FleetAction{base}
	case StateOK:
	default:
		return nil
	}
	var topics, groups map[string]bool
	loaded := false
	var out []FleetAction
	for i, fi := range e.m.Issues {
		if fi.Class != ClassProblem && fi.Class != ClassRisk {
			continue
		}
		if it.Found == "lines" && !slices.Contains(e.hits, i) {
			continue
		}
		if !loaded && len(fi.Items) > 0 {
			topics, groups = criticalNamesOf(ctx, st, it.ID)
			loaded = true
		}
		a := base
		a.Level, a.Critical = levelOf(fi), isCriticalLine(fi.Issue, topics, groups)
		a.Issue = fi.Issue
		if it.Role != auth.RoleOperator && a.Disk != nil { // as /issues: the path of the data directory is for the operators
			d := *a.Disk
			d.Path = ""
			a.Disk = &d
		}
		if len(a.Items) > actionItems {
			a.Items = slices.Clone(a.Items[:actionItems])
		}
		out = append(out, a)
	}
	return out
}

// isBlind says that the line is the one of a cluster that cannot be seen and that Koncierge has lost (unreachable, or
// not started): what is wrong there is not known, so it comes before what is known elsewhere. A cluster that was never
// joined is not: nothing was ever read of it, and its line (medium) takes its rank.
func isBlind(a FleetAction) bool {
	return a.Kind == KindClusterUnreachable || a.Kind == KindClusterFailed
}

// sortActions puts the lines in the order of the screen: the high ones of all environments first, a deadline to come
// included, then the environment, the clusters that cannot be seen (blind), the marked objects, the severity, the
// problem before the risk, then the cluster and the problem.
func sortActions(list []FleetAction) {
	flag := func(a, b bool) int { // true first
		switch {
		case a == b:
			return 0
		case a:
			return -1
		}
		return 1
	}
	slices.SortStableFunc(list, func(a, b FleetAction) int {
		return cmp.Or(flag(a.Severity == diag.Severe, b.Severity == diag.Severe), cmp.Compare(a.Priority, b.Priority),
			flag(isBlind(a), isBlind(b)), flag(a.Critical, b.Critical), cmp.Compare(severityRank[a.Severity], severityRank[b.Severity]),
			flag(a.Level != LevelUpcoming, b.Level != LevelUpcoming), cmp.Compare(a.Cluster, b.Cluster), cmp.Compare(a.ID, b.ID))
	})
}

// fleetActions gives the lines of the clusters of the list, in order, cut at limit once they are filtered and sorted;
// total is how many there were before the cut.
func fleetActions(ctx context.Context, st *store.Store, list []fleetEntry, limit int) (lines []FleetAction, total int) {
	var all []FleetAction
	for _, e := range list {
		all = append(all, actionsOf(ctx, st, e)...)
	}
	sortActions(all)
	if limit <= 0 || limit > maxActions {
		limit = maxActions
	}
	total = len(all)
	if len(all) > limit {
		all = all[:limit]
	}
	if all == nil {
		all = []FleetAction{}
	}
	return all, total
}

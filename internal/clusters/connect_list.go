package clusters

import (
	"cmp"
	"context"
	"net/http"
	"slices"
	"strings"

	"koncierge/internal/api"
	"koncierge/internal/collector"
	"koncierge/internal/connect"
	"koncierge/internal/store"
)

// The sorts of the list of the connectors.
const (
	sortHealth      = "health"
	sortFailedTasks = "failed_tasks"
	sortFailures    = "failures"
	sortLag         = "lag"
	sortName        = "name"
)

// classesShown is how many classes the counts of the list name, the others being told together.
const classesShown = 7

// classCount is a class of connector and how many there are, under the filters of the list.
type classCount struct {
	Class string `json:"class"`
	N     int    `json:"n"`
}

// connectFilters are what the list keeps of its query.
type connectFilters struct {
	text, only, group, topic string
	typ, class, sortBy       string
	healths                  []string
}

// connectFiltersOf reads the filters of the list; a value that means nothing is a 400.
func connectFiltersOf(r *http.Request) (connectFilters, error) {
	q := r.URL.Query()
	f := connectFilters{text: strings.ToLower(q.Get("q")), only: q.Get("connect"), group: q.Get("group"), topic: q.Get("topic"),
		typ: q.Get("type"), class: q.Get("class"), sortBy: cmp.Or(q.Get("sort"), sortHealth), healths: api.ListParam(r, "state")}
	for _, s := range f.healths {
		if _, known := healthRank[s]; !known {
			return f, api.BadRequest("state is FAILED, PAUSED, RUNNING or OTHER")
		}
	}
	if f.typ != "" && f.typ != connect.Source && f.typ != connect.Sink {
		return f, api.BadRequest("type is source or sink")
	}
	if !slices.Contains([]string{sortHealth, sortFailedTasks, sortFailures, sortLag, sortName}, f.sortBy) {
		return f, api.BadRequest("sort is health, failed_tasks, failures, lag or name")
	}
	return f, nil
}

// topClasses gives the most common classes and, apart, how many connectors are of the others.
func topClasses(by map[string]int) (shown []classCount, other int) {
	shown = []classCount{} // an empty list is [], not null
	for class, n := range by {
		shown = append(shown, classCount{class, n})
	}
	slices.SortFunc(shown, func(a, b classCount) int { return cmp.Or(cmp.Compare(b.N, a.N), strings.Compare(a.Class, b.Class)) })
	if len(shown) > classesShown {
		for _, c := range shown[classesShown:] {
			other += c.N
		}
		shown = shown[:classesShown]
	}
	return shown, other
}

// sortConnectors orders the list: by health (what is wrong first), by the number of failed tasks, of failures in 7 days, by lag
// (the largest first, a connector with none known last), or by name.
func sortConnectors(items []connectorItem, by string) {
	byName := func(a, b connectorItem) int {
		return cmp.Or(strings.Compare(a.Connect, b.Connect), strings.Compare(a.Name, b.Name))
	}
	slices.SortStableFunc(items, func(a, b connectorItem) int {
		switch by {
		case sortName:
			return byName(a, b)
		case sortFailedTasks:
			return cmp.Or(cmp.Compare(b.TaskStates[connect.Failed], a.TaskStates[connect.Failed]), cmp.Compare(healthRank[a.Health], healthRank[b.Health]), byName(a, b))
		case sortFailures:
			return cmp.Or(cmp.Compare(b.Failures7d, a.Failures7d), cmp.Compare(healthRank[a.Health], healthRank[b.Health]), byName(a, b))
		case sortLag:
			la, lb := int64(-1), int64(-1)
			if a.Lag != nil {
				la = *a.Lag
			}
			if b.Lag != nil {
				lb = *b.Lag
			}
			return cmp.Or(cmp.Compare(lb, la), cmp.Compare(healthRank[a.Health], healthRank[b.Health]), byName(a, b))
		}
		return cmp.Or(cmp.Compare(healthRank[a.Health], healthRank[b.Health]), byName(a, b))
	})
}

// failures7d counts the failures of each connector of a Connect cluster over the 7 days before now, from the journal.
func (c *Cluster) failures7d(ctx context.Context, connectName string) map[string]int {
	now := c.clk.Now().UnixMilli()
	by, err := c.hist.CountEventsBySubject(ctx, now-7*24*3600*1000, now, []string{store.EvConnectorFailed}, connectName+"/")
	if err != nil {
		return nil
	}
	return by
}

// lagOf gives the lag of the group of a sink as the list of the groups gives it; nil when the cluster has not read it.
func sinkLagOf(it connectorItem, snap *collector.Snapshot) *int64 {
	if it.Group == "" || snap == nil || snap.Topology == nil {
		return nil
	}
	g := snap.Topology.Group(it.Group)
	if g == nil {
		return nil
	}
	return summarizeGroup(g, snap).Lag
}

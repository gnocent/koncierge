package assistant

import (
	"fmt"
	"net/url"
	"slices"
)

// The parameters of open_screen proper to the domain of physical view (web/src/lib/tree/physique.json): those that a
// single domain reads. The ones shared by several domains stay in guidance.go.
// Mirror web/src/pages/Racks.svelte (`map`) and LAYER_IDS of web/src/lib/physique/layers.ts (`layer`).
var (
	physicalMapViews = []string{"evolution", "spread", "flow", "table"}
	physicalLayers   = []string{"flow", "disk", "leaders", "replication", "requests"}
)

// The panes of a rack and of a machine (web/src/lib/tree/physique.json, `pane` in the address): Description is the default, without a value.
var (
	rackPanes    = []string{"map", "activity"}
	machinePanes = []string{"map", "activity", "health"}
	paneAccepted = []string{"map", "activity", "health"}
)

// The values of view of the screen moves (web/src/pages/Moves.svelte, `view`): the flow of the partitions is the office.
var movesViews = []string{"list"}

// The values of view of the screen compare (web/src/pages/Compare.svelte, `view`): the drawing by rack is the office.
var compareViews = []string{"flux", "table"}

// The values of view of the screen versions (web/src/pages/Versions.svelte, `view`): the map is the office.
var versionsViews = []string{"history", "table"}

// The values of measure and by of the screen spread (web/src/lib/brokerSpread.ts, SPREAD_MEASURES; web/src/pages/Spread.svelte, `by`).
var (
	spreadMeasures = []string{"replicas", "leaders", "disk", "produced", "read", "cpu", "ram"}
	spreadBys      = []string{"broker", "rack"}
)

var paramsPhysique = map[string]any{
	"broker":  prop("integer", "The broker, for the screen broker."),
	"rack":    prop("string", "The rack, for the screen rack."),
	"machine": prop("string", "The machine, for the screen machine."),
	"pane":    enum("The pane of the screen rack (map, activity) or of the screen machine (map, activity, health): map is Description, the default without a value; activity is Activity, the thread; health (machine only) is Santé, the detail of the measures of the agent.", paneAccepted...),
	"map":     enum("The view of the overview: evolution (the brokers over the period), spread (the v33 name, still accepted: it opens the screen spread), flow, table. The map itself is the default, without a value.", physicalMapViews...),
	"layer":   enum("The layer of the map of the overview: flow (the default), disk, leaders, replication, requests.", physicalLayers...),
	"measure": enum("The measure of the screen spread: replicas, leaders, disk, produced (the default), read, cpu, ram.", spreadMeasures...),
	"by":      enum("What the screen spread compares: broker (the default) or rack.", spreadBys...),
	"problem": prop("string", "The id of a problem (cluster_status), highlighted on the map of the overview."),
	"from":    prop("string", "The screen compare: the date before, RFC 3339 with its offset, or a duration before now such as -6h; one hour before the second date when left out."),
	"to":      prop("string", "The screen compare: the date after, RFC 3339 with its offset, or now, or a duration before now; now when left out."),
}

// movesAddress writes the address of the screen moves (web/src/pages/Moves.svelte): job is the reassignment shown, as only
// table (the jobs as a table; the frieze is the default), view only list (the partitions as a list; the flow is the default).
func movesAddress(a args, q url.Values) error {
	if a.given("job") {
		n, ok := a.num("job")
		if !ok || n < 1 || n != float64(int64(n)) {
			return fmt.Errorf("job must be a number, 1 or more")
		}
		q.Set("job", fmt.Sprint(int64(n)))
	}
	if v := a.str("as"); v != "" {
		if v != "table" {
			return fmt.Errorf("as of the screen moves must be table (the frieze is the default)")
		}
		q.Set("as", v)
	}
	if v := a.str("view"); v != "" {
		if !slices.Contains(movesViews, v) {
			return fmt.Errorf("view of the screen moves must be one of %v (the flow is the default)", movesViews)
		}
		q.Set("view", v)
	}
	return nil
}

// versionsAddress writes the address of the screen versions (web/src/pages/Versions.svelte): view is history or table, the map is
// the default.
func versionsAddress(a args, q url.Values) error {
	if v := a.str("view"); v != "" {
		if !slices.Contains(versionsViews, v) {
			return fmt.Errorf("view of the screen versions must be one of %v (the map is the default)", versionsViews)
		}
		q.Set("view", v)
	}
	return nil
}

// spreadAddress writes the address of the screen spread (web/src/pages/Spread.svelte): measure and by, each only when given.
func spreadAddress(a args, q url.Values) error {
	for _, f := range []struct {
		name   string
		values []string
	}{{"measure", spreadMeasures}, {"by", spreadBys}} {
		if v := a.str(f.name); v != "" {
			if !slices.Contains(f.values, v) {
				return fmt.Errorf("%s of the screen spread must be one of %v", f.name, f.values)
			}
			q.Set(f.name, v)
		}
	}
	return nil
}

// compareAddress writes the address of the screen compare (web/src/pages/Compare.svelte): from and to are the two dates, in
// milliseconds on the screen, and view flux or table (the drawing by rack is the default).
func compareAddress(x *exec, a args, q url.Values) error {
	var ms [2]int64
	for i, f := range []string{"from", "to"} {
		v, err := x.when(a, f)
		if err != nil {
			return err
		}
		if v > 0 {
			q.Set(f, fmt.Sprint(v))
		}
		ms[i] = v
	}
	if ms[0] > 0 && ms[1] > 0 && ms[0] >= ms[1] {
		return fmt.Errorf("from must precede to")
	}
	if v := a.str("view"); v != "" {
		if !slices.Contains(compareViews, v) {
			return fmt.Errorf("view of the screen compare must be one of %v (the drawing by rack is the default)", compareViews)
		}
		q.Set("view", v)
	}
	return nil
}

package assistant

import (
	"cmp"
	"fmt"
	"net/url"
	"slices"
	"strings"
)

// The parameters of open_screen proper to the domain of physical view (web/src/lib/tree/physique.json): those that a
// single domain reads. The ones shared by several domains stay in guidance.go.
// Mirror web/src/pages/place/board/address.ts; `map` and `layer` are the former names, still accepted and written as `by` and `as`.
var (
	physicalMapViews = []string{"evolution", "spread", "flow", "table"}
	physicalLayers   = []string{"flow", "disk", "leaders", "replication", "requests"}
	physicalAxes     = []string{"flow", "disk", "leaders", "load", "replication", "requests", "exchanges"}
	physicalViews    = []string{"drawing", "time", "table"}
)

// physicalAddress writes the address of the map of a cluster, of a rack and of a machine: what is by default is not
// written. The pane health of a machine keeps its own `lu` (objectHealthAddress), already in q.
func physicalAddress(screen string, a args, q url.Values) error {
	onMap := screen == "overview"
	for _, n := range []string{"map", "layer", "unit"} {
		if a.str(n) != "" && !onMap {
			return fmt.Errorf("%s goes with the screen overview", n)
		}
	}
	old, layer := a.str("map"), a.str("layer")
	if old != "" && !slices.Contains(physicalMapViews, old) {
		return fmt.Errorf("map must be one of %v", physicalMapViews)
	}
	if layer != "" && !slices.Contains(physicalLayers, layer) {
		return fmt.Errorf("layer must be one of %v", physicalLayers)
	}
	// The v33 name of the gaps view still opens the screen spread: nothing of the map is written.
	if old == "spread" {
		return nil
	}
	if !onMap && screen != "rack" && screen != "machine" {
		return nil
	}
	axes := physicalAxes
	if !onMap {
		axes = axes[:len(axes)-1]
	}
	by := a.str("by")
	if by != "" && !slices.Contains(axes, by) {
		return fmt.Errorf("by of the screen %s must be one of %v (flow is the default)", screen, axes)
	}
	if by == "" && old == "flow" {
		by = "exchanges"
	}
	if by == "" {
		by = layer
	}
	if by != "" && by != "flow" {
		q.Set("by", by)
	}
	as := a.str("as")
	if as != "" && (!onMap || !slices.Contains(physicalViews, as)) {
		return fmt.Errorf("as of the screen %s must be one of %v, on the overview only", screen, physicalViews)
	}
	if as == "" {
		as = map[string]string{"evolution": "time", "table": "table"}[old]
	}
	if as != "" && as != "drawing" {
		q.Set("as", as)
	}
	if lu := a.str("lu"); lu != "" && a.str("pane") != "health" {
		kinds := map[string][]string{"overview": {"broker", "machine", "rack"}, "rack": {"broker", "machine", "topic"}, "machine": {"broker", "machine"}}[screen]
		kind, name, ok := strings.Cut(lu, ":")
		if !ok || name == "" || !slices.Contains(kinds, kind) {
			return fmt.Errorf("lu of the screen %s must be kind:name, the kind one of %v", screen, kinds)
		}
		q.Set("lu", lu)
	}
	if a.str("unit") == "msgs" {
		q.Set("unit", "msgs")
	}
	return nil
}

// The panes of a rack and of a machine (web/src/lib/tree/physique.json, `pane` in the address): Description is the default, without a value.
var (
	rackPanes    = []string{"map", "activity"}
	machinePanes = []string{"map", "activity", "health"}
	paneAccepted = []string{"map", "activity", "health"}
)

// The values of view of the screen moves (web/src/pages/moves/address.ts): the drawing is the default; list (now table) and flow
// (now the drawing) are old values, still accepted.
var movesViews = []string{"time", "table", "list", "flow"}

// The values of view of the screen compare (web/src/pages/compare/address.ts): the drawing is the default; racks and flux are
// old values, one drawing shows both.
var compareViews = []string{"table", "racks", "flux"}

// The values of view of the screen versions: the drawing is the default; history (of before) is still accepted and opens it,
// table is written as=table.
var versionsViews = []string{"history", "table"}

// The values of measure and by of the screen spread (web/src/pages/spread/facts.ts, measureWord; Spread.svelte, `by`).
var (
	spreadMeasures = []string{"replicas", "leaders", "disk", "produced", "read", "cpu", "ram"}
	spreadBys      = []string{"broker", "rack"}
)

var paramsPhysique = map[string]any{
	"broker":  prop("string", "The broker, a number, for the screen broker; to show it alone: screen topic with the tab partitions (the partitions it holds), moves (a receiving broker), flow (the brokers, several separated by commas, physical view); on the list topics, only the topics with a replica on this broker; on the list groups, only the consumer groups with a position on a partition that this broker leads (several separated by commas on both lists)."),
	"rack":    prop("string", "The rack, for the screen rack."),
	"machine": prop("string", "The machine, for the screen machine."),
	"pane":    enum("The pane of the screen rack (map, activity) or of the screen machine (map, activity, health): map is Description, the default without a value; activity is Activity, the thread; health (machine only) is Santé, the detail of the measures of the agent (view=curves and lu go with it).", paneAccepted...),
	"map":     enum("Former name, still accepted on the overview: evolution is as=time, flow is by=exchanges, table is as=table, spread opens the screen spread. Prefer by and as.", physicalMapViews...),
	"layer":   enum("Former name of by on the overview, still accepted: flow (the default), disk, leaders, replication, requests.", physicalLayers...),
	"unit":    enum("The unit of the map of the overview: bytes (the default) or msgs.", "bytes", "msgs"),
	"measure": enum("The measure the screen spread draws alone: replicas, leaders, disk, produced, read, cpu, ram; omit it for the seven side by side.", spreadMeasures...),
	"by":      enum("What the overview, a rack or a machine looks at: flow (the rate, the default), disk, leaders, load, replication, requests, and on the overview exchanges (between racks). What the screen spread compares: broker (the default) or rack. List topics: the axis, size (the default), produced, read, lag, retention, split (under and over partitioned, concentrated) or batches (the topics whose batches are too small, to regroup). List families: the axis, size (the default), produced, read or lag. List groups: the axis of the drawing, host (the machines), subnet, broker, topic or size; omit it for one row a consumer group. Screen moves: past (the jobs that are over; the running ones without it). Screen compare: topic (broker without it). Screen audit: the rows by object or by cluster (actor, the default). List acls: the drawing by resource (the default), account or team (who may write and read the topics of which team); without it the table opens. Screen teams: team (the default) or object. Screen notes: object (the default), subject or keyword.", append(slices.Concat(spreadBys, physicalAxes), "host", "subnet", "topic", "size", "past", "actor", "object", "team", "subject", "keyword", "cluster", "resource", "account", "produced", "read", "lag", "retention", "split", "growth")...),
	"problem": prop("string", "The id of a problem (cluster_status), highlighted on the map of the overview."),
	"from":    prop("string", "The screen compare: the date before, RFC 3339 with its offset, or a duration before now such as -6h; one hour before the second date when left out."),
	"to":      prop("string", "The screen compare: the date after, RFC 3339 with its offset, or now, or a duration before now; now when left out."),
}

// brokersOf reads broker as the address of a screen writes it: the numbers, sorted, each once.
func brokersOf(a args) ([]string, error) {
	v, err := text(a, "broker")
	if err != nil {
		return nil, err
	}
	if v = strings.ReplaceAll(v, " ", ""); !brokerList.MatchString(v) {
		return nil, fmt.Errorf("broker must be a broker number, or several separated by commas")
	}
	ids := strings.Split(v, ",")
	slices.SortFunc(ids, func(x, y string) int { return cmp.Or(cmp.Compare(len(x), len(y)), strings.Compare(x, y)) })
	return slices.Compact(ids), nil
}

// oneBroker reads broker where a screen shows one only.
func oneBroker(a args) (string, error) {
	ids, err := brokersOf(a)
	if err != nil {
		return "", err
	}
	if len(ids) > 1 {
		return "", fmt.Errorf("broker: one broker alone is shown there")
	}
	return ids[0], nil
}

// movesAddress writes the address of the screen moves (web/src/pages/moves/address.ts): job is the reassignment shown, by=past the
// jobs that are over, view time or table (the drawing is the default). The old values are translated as the screen does.
func movesAddress(a args, q url.Values) error {
	if a.given("job") {
		n, ok := a.num("job")
		if !ok || n < 1 || n != float64(int64(n)) {
			return fmt.Errorf("job must be a number, 1 or more")
		}
		q.Set("job", fmt.Sprint(int64(n)))
	}
	if v := a.str("by"); v != "" {
		if v != "past" {
			return fmt.Errorf("by of the screen moves must be past (the running jobs are the default)")
		}
		q.Set("by", v)
	}
	if a.given("broker") {
		broker, err := oneBroker(a)
		if err != nil {
			return err
		}
		q.Set("broker", broker)
		q.Set("lu", "broker:"+broker)
	}
	switch v := a.str("view"); v {
	case "", "flow":
	case "time", "table":
		q.Set("view", v)
	case "list":
		q.Set("view", "table")
	default:
		return fmt.Errorf("view of the screen moves must be one of %v (the drawing is the default)", movesViews)
	}
	if v := a.str("as"); v != "" { // the former table of the jobs
		if v != "table" {
			return fmt.Errorf("as of the screen moves must be table")
		}
		q.Set("by", "past")
		q.Set("view", "table")
	}
	return nil
}

// tableAddress writes as=table, the only value of as on a screen that has a drawing and a table.
func tableAddress(screen string, a args, q url.Values) error {
	if v := a.str("as"); v != "" {
		if v != "table" {
			return fmt.Errorf("as of the screen %s must be table", screen)
		}
		q.Set("as", v)
	}
	return nil
}

// versionsAddress writes the address of the screen versions (web/src/pages/versions/Versions.svelte): as=table, the drawing
// without it.
func versionsAddress(a args, q url.Values) error {
	if v := a.str("view"); v != "" {
		if !slices.Contains(versionsViews, v) {
			return fmt.Errorf("view of the screen versions must be one of %v (the drawing is the default)", versionsViews)
		}
		if v == "table" {
			q.Set("as", v)
		}
	}
	return tableAddress("versions", a, q)
}

// spreadAddress writes the address of the screen spread (web/src/pages/spread/Spread.svelte): measure, by and as, each only when
// given.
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
	return tableAddress("spread", a, q)
}

// compareAddress writes the address of the screen compare (web/src/pages/compare/address.ts): from and to are the two dates, in
// milliseconds on the screen, by=topic its other axis, and view table (the drawing is the default).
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
	if v := a.str("by"); v != "" && v != "broker" {
		if v != "topic" {
			return fmt.Errorf("by of the screen compare must be broker or topic")
		}
		q.Set("by", v)
	}
	if v := a.str("view"); v != "" {
		if !slices.Contains(compareViews, v) {
			return fmt.Errorf("view of the screen compare must be one of %v (the drawing is the default)", compareViews)
		}
		if v == "table" {
			q.Set("view", v)
		}
	}
	return nil
}

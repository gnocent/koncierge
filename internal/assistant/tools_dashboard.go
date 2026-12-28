package assistant

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strings"

	"koncierge/internal/dashboard"
)

// dashboardTools read and write the dashboard of the person, through the same routes as the screen.
func dashboardTools() []*Tool {
	return []*Tool{
		{
			Name:        "dashboard_read",
			Description: "The dashboard of the person: its blocks (what each shows and under which form), their layout and the forms with their sizes. " + boardHelp,
			Params:      object(nil, map[string]any{"board": boardProp}),
			run: func(x *exec, a args) (any, error) {
				if err := refuseCluster(a); err != nil {
					return nil, err
				}
				var out map[string]any
				return out, x.call("GET", dashboardPath(x, a, ""), nil, nil, &out)
			},
		},
		{
			Name:        "dashboard_set_block",
			Description: dashboardSetDescription(),
			Params:      dashboardSetParams(),
			writes:      true,
			run: func(x *exec, a args) (any, error) {
				if err := refuseCluster(a); err != nil {
					return nil, err
				}
				dry, _ := a["dry_run"].(bool)
				id, body, err := setBody(a, !dry)
				if err != nil {
					return nil, err
				}
				var before map[string]any
				x.call("GET", dashboardPath(x, a, ""), nil, nil, &before) // the layout before: what the new block shortens is told by comparing
				if dry {
					return dryRun(x, a, id, body, before)
				}
				var out map[string]any
				if err := x.call("PUT", dashboardPath(x, a, "/blocks/"+esc(id)), nil, body, &out); err != nil {
					return nil, err
				}
				out["block_id"] = id
				if p := boardBlocks(out)[id]; p != nil {
					out["placed"] = map[string]any{"col": p["col"], "row": p["row"], "w": p["w"], "h": p["h"]}
				}
				was, now := boardBlocks(before), boardBlocks(out)
				var shortened []map[string]any
				for bid, nb := range now {
					ob := was[bid]
					if bid == id || ob == nil {
						continue
					}
					if oh, nh := num(ob["h"]), num(nb["h"]); nh < oh {
						shortened = append(shortened, map[string]any{"block_id": bid, "title": nb["title"], "h": nb["h"]})
					}
				}
				if len(shortened) > 0 {
					sort.Slice(shortened, func(i, j int) bool { return shortened[i]["block_id"].(string) < shortened[j]["block_id"].(string) })
					out["shortened"] = shortened
				}
				return out, nil
			},
		},
		{
			Name: "dashboard_move",
			Description: "Moves a block to a cell of the grid: col and row are the column and the row of its top left corner; col goes from 0 to 12 minus the width of the block, row from 0 to 15 (a cell where the block does not fit is refused). " +
				"The blocks it covers move aside, the dashboard stays packed upwards and no block overlaps another. Read the dashboard first (dashboard_read) to know the places (layout). " + boardHelp,
			Params: dashboardBlockParams(map[string]any{
				"col": prop("integer", "Column of the top left corner, from 0 to 12 minus the width of the block."),
				"row": prop("integer", "Row of the top left corner, from 0 to 15."),
			}, "col", "row"),
			writes: true,
			run: func(x *exec, a args) (any, error) {
				if err := refuseCluster(a); err != nil {
					return nil, err
				}
				col, okC := a.num("col")
				row, okR := a.num("row")
				if !okC || !okR {
					return nil, fmt.Errorf("col and row are required: the cell of the top left corner (col from 0 to 12 minus the width of the block, row from 0 to 15)")
				}
				var out map[string]any
				return out, x.call("POST", dashboardPath(x, a, "/blocks/"+esc(a.str("block_id"))+"/move"), nil, map[string]any{"col": int(col), "row": int(row)}, &out)
			},
		},
		{
			Name:        "dashboard_resize",
			Description: "Resizes a block, in cells; a size out of the bounds of its form is brought within them, and the width also stops at the right edge of the grid (the answer gives the size kept). The blocks it now covers move aside. " + boardHelp,
			Params: dashboardBlockParams(map[string]any{
				"w": prop("integer", "Width in cells."),
				"h": prop("integer", "Height in cells."),
			}, "w", "h"),
			writes: true,
			run: func(x *exec, a args) (any, error) {
				if err := refuseCluster(a); err != nil {
					return nil, err
				}
				w, okW := a.num("w")
				h, okH := a.num("h")
				if !okW || !okH {
					return nil, fmt.Errorf("w and h are required: the size in cells")
				}
				var out map[string]any
				return out, x.call("POST", dashboardPath(x, a, "/blocks/"+esc(a.str("block_id"))+"/resize"), nil, map[string]any{"w": int(w), "h": int(h)}, &out)
			},
		},
		{
			Name:        "dashboard_remove",
			Description: "Removes a block from the dashboard of the person. " + boardHelp,
			Params:      dashboardBlockParams(nil),
			writes:      true,
			run: func(x *exec, a args) (any, error) {
				if err := refuseCluster(a); err != nil {
					return nil, err
				}
				var out map[string]any
				return out, x.call("DELETE", dashboardPath(x, a, "/blocks/"+esc(a.str("block_id"))), nil, nil, &out)
			},
		},
		{
			Name:        "dashboard_undo",
			Description: "Undoes the last set of changes not yet undone: all the changes of one message to the assistant, or one gesture made in the page. " + boardHelp,
			Params:      object(nil, map[string]any{"board": boardProp}),
			writes:      true,
			run: func(x *exec, a args) (any, error) {
				if err := refuseCluster(a); err != nil {
					return nil, err
				}
				var out map[string]any
				return out, x.call("POST", dashboardPath(x, a, "/undo"), nil, nil, &out)
			},
		},
	}
}

// setBody is the body the block of dashboard_set_block makes: the id (made up when left out and fresh is set; a dry
// run leaves it out, the draft names it itself), the block without the fields the form does not take.
func setBody(a args, fresh bool) (string, map[string]any, error) {
	b, _ := a["block"].(map[string]any)
	if b == nil {
		return "", nil, fmt.Errorf("block is required: an object describing the block")
	}
	body := map[string]any{}
	for k, v := range b {
		body[k] = v
	}
	if (body["col"] == nil) != (body["row"] == nil) {
		return "", nil, fmt.Errorf("col and row go together: give both (the cell of the top left corner) or neither")
	}
	id, _ := body["id"].(string)
	if id == "" && fresh {
		raw := make([]byte, 6)
		rand.Read(raw)
		id = hex.EncodeToString(raw)
	}
	delete(body, "id")
	if f, _ := body["form"].(string); f == "flow" || f == "cluster_state" || f == "thread" || f == "events" || f == "cumulative" {
		delete(body, "measure") // these forms have none: a model that gives one anyway is not refused for it
	}
	if f, _ := body["form"].(string); f == "events" && body["selection"] == nil {
		body["selection"] = map[string]any{"mode": "all"} // events draws the cluster: its selection is ignored, none is asked for
	}
	return id, body, nil
}

// dryRun answers what dashboard_set_block would do, through the route of the block to blank (the same checks as the
// PUT, nothing written): the verdict of each form, the number of objects, the place and the blocks it shortens.
func dryRun(x *exec, a args, id string, body map[string]any, before map[string]any) (any, error) {
	if id != "" {
		body["id"] = id
	}
	var out map[string]any
	if err := x.call("POST", dashboardPath(x, a, "/draft"), nil, body, &out); err != nil {
		return nil, err
	}
	out["dry_run"] = true
	delete(out, "data")                                                          // the preview of the page; the model reads the block once set
	if b, _ := out["block"].(map[string]any); b != nil && out["refuse"] == nil { // refused for the place: none is given
		out["placed"] = map[string]any{"col": b["col"], "row": b["row"], "w": b["w"], "h": b["h"]}
	}
	if ids, _ := out["shortened"].([]any); len(ids) > 0 {
		was := boardBlocks(before)
		cells, _ := out["cells"].([]any)
		var short []map[string]any
		for _, c := range cells {
			m, _ := c.(map[string]any)
			bid, _ := m["id"].(string)
			for _, s := range ids {
				if s == bid {
					short = append(short, map[string]any{"block_id": bid, "title": was[bid]["title"], "h": m["h"]})
				}
			}
		}
		sort.Slice(short, func(i, j int) bool { return short[i]["block_id"].(string) < short[j]["block_id"].(string) })
		out["shortened"] = short
	}
	return out, nil
}

// dashboardBlockParams are the parameters of the tools that act on one block.
func dashboardBlockParams(more map[string]any, required ...string) map[string]any {
	props := map[string]any{
		"board":    boardProp,
		"block_id": prop("string", "Id of the block (dashboard_read)."),
	}
	for k, v := range more {
		props[k] = v
	}
	return object(append([]string{"block_id"}, required...), props)
}

// boardProp is the parameter that says which dashboard a dashboard tool acts on.
var boardProp = prop("string", "Which dashboard. Left out: the one the person looks at in the panel (the dashboard of a cluster when its dashboard page is open, the global one anywhere else; always the global one for an MCP client). \"global\": their dashboard over all clusters. The id of a cluster: the dashboard of that cluster's page. Pass it only when the person names that dashboard expressly. The cluster a block is about goes in block.clusters, never here.")

// boardHelp ends the description of each tool of the dashboard.
const boardHelp = "board says which dashboard and is left out most of the time: the dashboard is then the one the person looks at (the dashboard of a cluster when its dashboard page is open, the global one anywhere else). " +
	"Pass \"global\" or the id of a cluster only when the person names that dashboard expressly (\"my global dashboard\", \"the dashboard of the cluster X\"); a cluster named for what a block shows (\"the lag of X\", \"for the cluster X\") goes in block.clusters, never in board."

// pageBoard finds the cluster in the address of the dashboard page of a cluster.
var pageBoard = regexp.MustCompile(`^/c/([^/?#]+)/dashboard([/?#]|$)`)

// boardOf is the dashboard a call acts on, "" for the global one: the one board names, else the one of the page the
// person looks at. A call without a page (the MCP server) and without board acts on the global one.
func boardOf(board, page string) string {
	switch board {
	case "global":
		return ""
	case "":
		if m := pageBoard.FindStringSubmatch(page); m != nil {
			if id, err := url.PathUnescape(m[1]); err == nil {
				return id
			}
		}
		return ""
	}
	return board
}

// refuseCluster refuses a top-level cluster, the old name of board: it was mistaken for the cluster a block is about. An empty one is ignored.
func refuseCluster(a args) error {
	if a.str("cluster") != "" {
		return fmt.Errorf("cluster is not a parameter of this tool: board says which dashboard (left out for the one the person looks at, \"global\", or the id of a cluster for the dashboard of its page) and block.clusters says which cluster a block is about")
	}
	return nil
}

func dashboardPath(x *exec, a args, rest string) string {
	if id := boardOf(a.str("board"), x.env.page); id != "" {
		return "/clusters/" + esc(id) + "/dashboard" + rest
	}
	return "/dashboard" + rest
}

// boardBlocks indexes the blocks of a dashboard answer by id.
func boardBlocks(board map[string]any) map[string]map[string]any {
	out := map[string]map[string]any{}
	list, _ := board["blocks"].([]any)
	for _, x := range list {
		if m, _ := x.(map[string]any); m != nil {
			if id, _ := m["id"].(string); id != "" {
				out[id] = m
			}
		}
	}
	return out
}

func num(v any) float64 {
	f, _ := v.(float64)
	return f
}

func formNames() []string {
	out := make([]string, len(dashboard.Forms))
	for i, f := range dashboard.Forms {
		out[i] = f.Name
	}
	return out
}

// measureFamilies are the families of the measures, in the order the catalogue lists them first.
func measureFamilies() []string {
	var out []string
	for _, m := range dashboard.Measures {
		if !slices.Contains(out, m.Family) {
			out = append(out, m.Family)
		}
	}
	return out
}

func measureNames() []string {
	out := make([]string, len(dashboard.Measures))
	for i, m := range dashboard.Measures {
		out[i] = m.Name
	}
	return out
}

func dashboardSetDescription() string {
	var forms, measures []string
	for _, f := range dashboard.Forms {
		n := fmt.Sprintf("%d object", f.MinObjects)
		switch {
		case f.MaxObjects >= 1<<10:
			n = "any number of clusters"
		case f.MinObjects != f.MaxObjects:
			n = fmt.Sprintf("%d to %d objects", f.MinObjects, f.MaxObjects)
		case f.MinObjects > 1:
			n = fmt.Sprintf("%d objects", f.MinObjects)
		}
		forms = append(forms, fmt.Sprintf("%s (%s, default %dx%d, smallest %dx%d cells)", f.Name, n, f.Default.W, f.Default.H, f.Min.W, f.Min.H))
	}
	for _, fam := range measureFamilies() {
		var list []string
		for _, m := range dashboard.Measures {
			if m.Family != fam {
				continue
			}
			n := fmt.Sprintf("%s (%s, in %s", m.Name, m.Object, m.Unit)
			if m.Agent != "" {
				n += "; needs the " + m.Agent + " agent"
			}
			if m.Usual {
				n += "; takes usual"
			}
			list = append(list, n+")")
		}
		measures = append(measures, fam+": "+strings.Join(list, ", "))
	}
	return "Adds a block to the dashboard of the person, or replaces the one with the same id. " + boardHelp + " Forms: " + strings.Join(forms, "; ") +
		". Measures by family (object, unit; an agent measure is refused on a cluster without that agent, the catalogue route says which are available): " + strings.Join(measures, ". ") +
		". Rules: a form shows only the number of objects it takes (use reduce sum or max to fold a selection into one); the window is now for the flow form and for the measures of a cluster; " +
		"multiples is one small curve per object (2 to 30 named objects, or the selection all whose objects beyond 30 are counted; never the window now) with scale shared or own; treemap is topics, the area is the measure and the colour the growth of the size over the window; " +
		"topology is every broker of the cluster by rack: selection all, one broker measure; " +
		"thread is the production and the reading of one topic or one group (selection names with exactly one name, window 1h, 6h, 24h, 72h or 7d, no measure); " +
		"events is the chronicle of the cluster in five lanes (object cluster, window 6h, 24h, 72h, 7d or 15d, no measure, the selection is ignored); " +
		"saturation is the time left before a limit is reached (object broker, rack or host, a machine admitted for this form only, or group for the retention; selection all, names or pattern; window now; measure left out = the disks, or the retention for a group, broker_fd_used_ratio for the file descriptors of a broker, host_memory_used_ratio for the memory of a machine); " +
		"partitions is one bar per partition of one topic (selection names with exactly one name; measure and window left out = now, else topic_rate over 6h to 72h, topic_size over 24h to 15d or topic_readers over 6h to 15d, one curve per partition); " +
		"matrix is the lag of consumer groups on the topics they read (object group, selection top, names or pattern, window now; measure left out = the lag in messages, group_topic_delay = the lag in time); " +
		"quadrant puts 3 to 30 topics, groups, brokers or machines of one object kind on two measures, measure horizontal and measure_y vertical (required, another measure of the same object), measure_size the size of the points (optional, a third one), window now, no reduce sum or max; " +
		"ranking is the rank of 3 to 10 objects over time, one line each (any measure that keeps a series, window 6h to 15d); " +
		"beforeafter is the change of 2 to 30 objects between the first and the last hour of the window (any measure that keeps a series, window 24h, 72h or 7d); " +
		"waterfall is how one parent (selection names with exactly one name) is made of its children, fixed by the parent measure: cluster_rate gives brokers, cluster_size topics, cluster_lag groups, rack_in, rack_out and rack_disk brokers, group_lag the topics of the group, topic_readers_lag the groups of the topic (window 1h to 15d); " +
		"deviation is each object against the usual range of its hour, over 24h, 72h or 7d (measure topic_rate, group_lag, group_delay, group_topic_delay, broker_process_cpu, broker_in or broker_out); " +
		"balance is every broker of the cluster by rack against the mean (selection all, 2 brokers at least, one broker measure, window now); " +
		"horizon is 2 to 30 objects as folded bands, one row each, drawn from zero to its own peak (any measure that keeps a series, window 6h to 15d); " +
		"peaks is 2 to 30 objects, one row each, with the hour at which each one is at its highest, the rows ordered by that hour (any measure that keeps a series, window 1h to 15d), where heat shows how every hour compares with the usual of its row; " +
		"calendar is one measure by hour over 7d or 15d, one row per day (one object, a measure that keeps a series); " +
		"cumulative is the messages written and read for one group added up since the start of the window, the gap between the two curves being the lag, to see when and why a group falls behind (selection names with exactly one name, window 6h, 24h, 72h, 7d or 15d, no measure); " +
		"candles is one candle per time slice (start, end, lowest, highest), to see the peaks an average curve hides (one object, a measure that keeps a series, window 24h, 72h, 7d or 15d); " +
		"ridges is one curve per day, stacked over each other, to compare the shape of the days, where calendar gives the same hours as colours (one object, a measure that keeps a series, window 7d or 15d); " +
		"parallel is 3 to 30 objects of one kind across 3 to 6 measures, measure then measures, to spot the object that stands out on several measures at once, where quadrant crosses two (window now, no reduce sum or max); " +
		"marimekko is 2 to 12 topics, each as wide as its size and shared in height between the brokers grouped by rack, to see a badly spread topic (measure topic_size, window now); " +
		"usual: true on a line draws the usual range of the hour behind the curve (24h or 7d, one series read as it is, only for a measure marked takes usual, never with reduce sum or max). " +
		"dry_run: true checks the block without writing anything and answers verdicts (for each form, ok, the reductions that admit it and the code of the refusal), count (the objects the selection finds), placed, shortened and refuse (blocks or rows when the place cannot be made), or error when the block itself is refused: use it to try a form before setting it. " +
		"a block is about one cluster, except cluster_state. " +
		"The selection all is only for multiples, topology, saturation and balance; bars, line, heat and peaks take names, top or pattern; treemap, like multiples, never takes the window now. " +
		"Size: without w and h, a new block takes its default size, or the largest that fits down to its smallest; on a full dashboard (12 columns, 16 rows) the other blocks are shortened, down to their smallest height, to make room; a refusal \"no room\" means that was not enough: remove a block or make one narrower. Give w and h only when the person asks for a size: it is kept when shortening the other blocks makes room for it, else the block takes the largest smaller size that fits; say so to the person when placed is smaller than asked. The answer gives placed (col, row, w, h) and shortened (the blocks shortened, with their new h). " +
		"Without col and row (both or neither), a new block takes the first free place and a replaced block keeps its cell. Read the dashboard first (dashboard_read) to change an existing block. A refusal says the admitted values."
}

func dashboardSetParams() map[string]any {
	sel := map[string]any{
		"type": "object", "description": "Which objects: mode names (names, 12 at most), all (every broker or every rack of the cluster), pattern (a prefix and a trailing *), top (n objects ranked by the measure by), readers (of: the topics whose consumer groups are wanted).",
		"properties": map[string]any{
			"mode":    enum("How the objects are chosen.", dashboard.Selections...),
			"names":   map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "For names."},
			"pattern": prop("string", "For pattern."),
			"n":       prop("integer", "For top: how many."),
			"by":      prop("string", "For top: the measure that ranks."),
			"of":      map[string]any{"type": "object", "description": "For readers: a selection of topics."},
		},
		"required": []string{"mode"},
	}
	block := object([]string{"form", "clusters", "object", "selection", "reduce", "window"}, map[string]any{
		"id":           prop("string", "Id of the block; to replace a block, its id; a new one when left out."),
		"form":         enum("How the block is drawn.", formNames()...),
		"title":        prop("string", "Plain text, 60 characters at most, in the language of your answers."),
		"w":            prop("integer", "Width in cells; the default of the form when left out (the current one for a block replaced)."),
		"h":            prop("integer", "Height in cells; the default of the form when left out (the current one for a block replaced)."),
		"col":          prop("integer", "Column of the top left corner, from 0 to 12 minus the width of the block; give col and row together or neither."),
		"row":          prop("integer", "Row of the top left corner, from 0 to 15; give col and row together or neither."),
		"clusters":     map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Ids of the cluster (one, except for cluster_state)."},
		"object":       enum("The kind of object shown.", dashboard.Objects...),
		"selection":    sel,
		"measure":      enum("The measure (the horizontal axis of a quadrant); left out for the forms flow, cluster_state, thread, events and cumulative, which have none. Optional for saturation (left out = disk, or retention for a group; else broker_fd_used_ratio or host_memory_used_ratio), partitions (left out = now; else topic_rate, topic_size or topic_readers over a window) and matrix (left out = the lag in messages; else group_topic_delay).", measureNames()...),
		"reduce":       enum("each: one per object; sum or max: fold the selection into one (max is the worst one: the lowest for an idle share). A measure that does not add up (a share, a latency, an age, a fill) takes max only: sum is refused.", dashboard.Reduces...),
		"window":       enum("The period.", dashboard.Windows...),
		"measure_y":    enum("Form quadrant only, required: the measure of the vertical axis, of the same object as measure and different from it.", measureNames()...),
		"measure_size": enum("Form quadrant only, optional: the measure of the size of the points, of the same object, different from measure and measure_y.", measureNames()...),
		"measures":     map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "minItems": 2, "maxItems": 5, "description": "Form parallel only, required: the measures of the axes after measure, names of the same list as measure, of the same object, all different."},
		"usual":        prop("boolean", "Form line only: draw the usual range of the hour behind the curve; 24h or 7d, one series, a measure marked takes usual."),
		"scale":        enum("Form multiples only: shared (one scale for all the curves, the default) or own (one per curve).", "shared", "own"),
	})
	return object([]string{"block"}, map[string]any{
		"board":   boardProp,
		"block":   block,
		"dry_run": prop("boolean", "Check the block and answer what setting it would do (verdicts of every form, count, placed, shortened) without writing anything."),
	})
}

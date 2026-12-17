package assistant

import (
	"fmt"
	"net/url"
)

// lagGridTools is the grid of the lag of the partitions that a group has on a topic.
func lagGridTools() []*Tool {
	return []*Tool{{
		Name: "lag_grid",
		Description: "The lag, in messages, of the partitions that a consumer group has on one topic, over a window of up to 72 hours cut in 24 columns at most: for each of the most late partitions " +
			"(limit rows, 12 by default, 48 at most) the maximum of the lag in each column (null where the column has no measure) and the maximum of the row; rest folds the other partitions in one row, " +
			"the maximum of each column; thresholds gives the lag in messages from which the group is a minute then five behind at the speed it reads. step_s is the length of a column, from the start of the first. " +
			"Answers \"is the lag on one partition or on all\" and \"since when\"; it says nothing of the cause. The link opens the group on that topic.",
		Params: object([]string{"group", "topic"}, map[string]any{
			"cluster": argCluster,
			"group":   prop("string", "Name of the consumer group."),
			"topic":   prop("string", "Name of the topic it reads."),
			"at":      argAt,
			"hours":   prop("integer", "Length of the window that ends at at (or now), in hours: 24 by default, 72 at most."),
			"limit":   prop("integer", "How many partitions to give, the most late first: 12 by default, 48 at most."),
		}),
		run: lagGrid,
	}}
}

// lagGridMaxCols is how many columns the grid has at most.
const lagGridMaxCols = 24

func lagGrid(x *exec, a args) (any, error) {
	id, err := x.cluster(a)
	if err != nil {
		return nil, err
	}
	group, topic := a.str("group"), a.str("topic")
	if group == "" || topic == "" {
		return nil, fmt.Errorf("group and topic are required")
	}
	hours := 24
	if n, ok := a.num("hours"); ok && n >= 1 {
		hours = min(int(n), 72)
	}
	limit := a.limit(12, 48)
	q := url.Values{"topic": {topic}}
	if err := x.at(a, q); err != nil {
		return nil, err
	}
	to := x.env.Now.UnixMilli()
	linkAt := url.Values{}
	if v := q.Get("at"); v != "" {
		linkAt.Set("at", v)
		fmt.Sscan(v, &to)
	}
	cols := min(hours, lagGridMaxCols)
	q.Set("to", fmt.Sprint(to))
	q.Set("from", fmt.Sprint(to-int64(hours)*3600*1000))
	q.Set("cols", fmt.Sprint(cols))
	type row struct {
		Partition int32    `json:"partition"`
		Max       int64    `json:"max"`
		Cells     []*int64 `json:"cells"`
	}
	type rest struct {
		Count int      `json:"count"`
		Cells []*int64 `json:"cells"`
	}
	var g struct {
		From       int64          `json:"from"`
		Step       int            `json:"step"`
		Partitions int            `json:"partitions"`
		Measured   int            `json:"measured"`
		Complete   bool           `json:"complete"`
		Thresholds map[string]any `json:"thresholds"`
		Rows       []row          `json:"rows"`
		Rest       *rest          `json:"rest"`
	}
	if err := x.get("/clusters/"+esc(id)+"/groups/"+esc(group)+"/lag-grid", q, &g); err != nil {
		return nil, err
	}
	rows, left := g.Rows, g.Rest
	if len(rows) > limit {
		// The partitions the limit leaves out join the folded row: the maximum of each column.
		cut := rows[limit:]
		rows = rows[:limit]
		if left == nil {
			left = &rest{Cells: make([]*int64, cols)}
		}
		left.Count += len(cut)
		for _, r := range cut {
			for i, c := range r.Cells {
				if c != nil && i < len(left.Cells) && (left.Cells[i] == nil || *left.Cells[i] < *c) {
					v := *c
					left.Cells[i] = &v
				}
			}
		}
	}
	ans := map[string]any{
		"cluster": id, "group": group, "topic": topic, "step_s": g.Step, "from": x.date(g.From * 1000),
		"partitions": g.Partitions, "measured": g.Measured, "complete": g.Complete, "thresholds": g.Thresholds,
		"link": x.link("/c/"+esc(id)+"/g/"+esc(group)+"/t/"+esc(topic), linkAt),
	}
	if left != nil {
		ans["rest"] = left
	}
	return fit(ans, "rows", rows), nil
}

package assistant

import (
	"fmt"
	"net/url"
)

// lagGridTools is the grid of the lag of the partitions that a group has on a topic.
func lagGridTools() []*Tool {
	return []*Tool{{
		Name: "lag_grid",
		Description: "The lag, in messages, of the partitions that a consumer group has on one topic (or, with by, summed by member, machine, topic or family of topics), over a window of up to 72 hours cut in 24 columns at most: for each of the most late partitions " +
			"(limit rows, 12 by default, 48 at most) the maximum of the lag in each column (null where the column has no measure) and the maximum of the row; rest folds the other partitions in one row, " +
			"the maximum of each column; now is the lag of the last measure of a row (null when it is older than 15 minutes), and for rest the greatest of those; behind is, column by column, the worst age in seconds of the position of the group on a row (how long its next message has been waiting, 0 when up to date, null when not collected), and open says that an age of the row is only a lower bound; a partition is to watch from 60 s of behind and bad from 300 s; rest has the worst of each. step_s is the length of a column, from the start of the first. produced and read are, column by column, the speed (msg/s) at which the partition was written and read; " +
			"with lost, lost is the messages of the lag that the retention had deleted before they were read, a level in the column and not a count of those deleted during it (null or left out where not measured). " +
			"With by, each row is a member, a machine (host), a topic or a family of topics as the cluster names them (topic is then optional: all the topics of the group) with key (empty for the partitions that no member holds), client_id, host, topics (by family only: how many topics of the group the row adds up, rest too), partitions, late (those 60 s behind or more) and the same columns, where lag, produced, read and lost are sums over the partitions measured and behind is the worst age; read_size and produced_size are the mean bytes of a message read and produced, live only (with *_partial, some have no known size: the bytes are a floor). " +
			"With by, q keeps only the partitions that the filter of the page of the group keeps: an exact topic, an exact family, an exact machine, an exact member (client.id, « · » and the last four characters of its id), a partition (p5), else what a topic, a machine or a member holds. The sums by member or machine are over the partitions that each holds now (at at), over the whole window, not those it held at the time of a column. read, beside partitions, is how many partitions were read: complete is false when not all were. " +
			"Answers \"is the lag on one partition or on all\" and \"since when\"; it says nothing of the cause. The link opens the group, on that topic when one is given.",
		Params: object([]string{"group"}, map[string]any{
			"cluster": argCluster,
			"group":   prop("string", "Name of the consumer group."),
			"topic":   prop("string", "Name of a topic it reads; required without by."),
			"by":      enum("Sum the rows by member, machine, topic or family of topics instead of giving partitions.", "member", "host", "topic", "family"),
			"q":       prop("string", "With by, the filter: an exact topic, family, machine or member, a partition (p5), else a part of a topic, machine, client.id or instance id."),
			"lost":    prop("boolean", "Also give what the retention deleted before it was read."),
			"at":      argAt,
			"hours":   prop("integer", "Length of the window that ends at at (or now), in hours: 24 by default, 72 at most."),
			"limit":   prop("integer", "How many rows to give, the most late first: 12 by default, 48 at most."),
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
	group, topic, by := a.str("group"), a.str("topic"), a.str("by")
	if group == "" || (topic == "" && by == "") {
		return nil, fmt.Errorf("group is required, and topic or by")
	}
	hours := 24
	if n, ok := a.num("hours"); ok && n >= 1 {
		hours = min(int(n), 72)
	}
	limit := a.limit(12, 48)
	q := url.Values{}
	if topic != "" {
		q.Set("topic", topic)
	}
	if by != "" {
		q.Set("by", by)
	} else {
		q.Set("rates", "1")
	}
	if f := a.str("q"); f != "" {
		q.Set("q", f)
	}
	if a.flag("lost") {
		q.Set("lost", "1")
	}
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
	path := "/c/" + esc(id) + "/g/" + esc(group)
	if topic != "" {
		path += "/t/" + esc(topic)
	}
	api := "/clusters/" + esc(id) + "/groups/" + esc(group) + "/lag-grid"
	head := func(g lagGridHead) map[string]any {
		ans := map[string]any{
			"cluster": id, "group": group, "step_s": g.Step, "from": x.date(g.From * 1000),
			"partitions": g.Partitions, "read": g.Read, "measured": g.Measured, "complete": g.Complete,
			"link": x.link(path, linkAt),
		}
		if topic != "" {
			ans["topic"] = topic
		}
		return ans
	}
	if by != "" {
		return lagGridBy(x, api, q, head, by, limit, cols)
	}
	type row struct {
		Partition int32      `json:"partition"`
		Max       int64      `json:"max"`
		Cells     []*int64   `json:"cells"`
		Now       *int64     `json:"now"`
		Behind    []*int64   `json:"behind"`
		Open      bool       `json:"open,omitempty"`
		Produced  []*float64 `json:"produced,omitempty"`
		Read      []*float64 `json:"read,omitempty"`
		Lost      []*int64   `json:"lost,omitempty"`
	}
	type rest struct {
		Count  int      `json:"count"`
		Cells  []*int64 `json:"cells"`
		Now    *int64   `json:"now"`
		Behind []*int64 `json:"behind"`
		Open   bool     `json:"open,omitempty"`
		Lost   []*int64 `json:"lost,omitempty"`
	}
	var g struct {
		lagGridHead
		Rows []row `json:"rows"`
		Rest *rest `json:"rest"`
	}
	if err := x.get(api, q, &g); err != nil {
		return nil, err
	}
	rows, left := g.Rows, g.Rest
	if len(rows) > limit {
		// The partitions the limit leaves out join the folded row: the maximum of each column.
		cut := rows[limit:]
		rows = rows[:limit]
		if left == nil {
			left = &rest{Cells: make([]*int64, cols), Behind: make([]*int64, cols)}
		}
		left.Count += len(cut)
		for _, r := range cut {
			if r.Now != nil && (left.Now == nil || *left.Now < *r.Now) {
				left.Now = r.Now
			}
			left.Open = left.Open || r.Open
			maxInto(left.Cells, r.Cells)
			maxInto(left.Behind, r.Behind)
			if r.Lost != nil {
				if left.Lost == nil {
					left.Lost = make([]*int64, cols)
				}
				maxInto(left.Lost, r.Lost)
			}
		}
	}
	for i := range rows {
		roundAll(rows[i].Produced)
		roundAll(rows[i].Read)
	}
	ans := head(g.lagGridHead)
	if left != nil {
		ans["rest"] = left
	}
	return fit(ans, "rows", rows), nil
}

// maxInto keeps in each column of into the greater of its value and of the one of cells; a column of cells without a value
// changes nothing.
func maxInto(into, cells []*int64) {
	for i, c := range cells {
		if c != nil && i < len(into) && (into[i] == nil || *into[i] < *c) {
			v := *c
			into[i] = &v
		}
	}
}

// lagGridHead is what the route says of the grid beside its rows.
type lagGridHead struct {
	From       int64 `json:"from"`
	Step       int   `json:"step"`
	Partitions int   `json:"partitions"`
	Read       int   `json:"read"`
	Measured   int   `json:"measured"`
	Complete   bool  `json:"complete"`
}

// lagSums are the columns of a row by member, machine, topic or family, or of the rows folded in one.
type lagSums struct {
	Partitions int        `json:"partitions"`
	Late       int        `json:"late"`
	Lag        []*int64   `json:"lag"`
	Behind     []*int64   `json:"behind"`
	Produced   []*float64 `json:"produced"`
	Read       []*float64 `json:"read"`
	Lost       []*int64   `json:"lost,omitempty"`
	Now        *int64     `json:"now"`
	Open       bool       `json:"open,omitempty"`
	// The mean size, bytes, of the messages read and produced; not said of rows folded here.
	ReadSize            *float64 `json:"read_size,omitempty"`
	ReadSizePartial     bool     `json:"read_size_partial,omitempty"`
	ProducedSize        *float64 `json:"produced_size,omitempty"`
	ProducedSizePartial bool     `json:"produced_size_partial,omitempty"`
}

// fold adds the row r to s: sums, but the worst age.
func (s *lagSums) fold(r *lagSums, cols int) {
	s.Partitions += r.Partitions
	s.Late += r.Late
	s.Open = s.Open || r.Open
	s.ReadSize, s.ReadSizePartial, s.ProducedSize, s.ProducedSizePartial = nil, false, nil, false
	if r.Now != nil {
		now := *r.Now
		if s.Now != nil {
			now += *s.Now
		}
		s.Now = &now
	}
	sumInto(s.Lag, r.Lag)
	sumInto(s.Produced, r.Produced)
	sumInto(s.Read, r.Read)
	maxInto(s.Behind, r.Behind)
	if r.Lost != nil {
		if s.Lost == nil {
			s.Lost = make([]*int64, cols)
		}
		sumInto(s.Lost, r.Lost)
	}
}

// lagGridBy is the answer of lag_grid with by: the rows are the members, machines, topics or families.
func lagGridBy(x *exec, path string, q url.Values, head func(lagGridHead) map[string]any, by string, limit, cols int) (any, error) {
	type row struct {
		Key      string `json:"key"`
		ClientID string `json:"client_id,omitempty"`
		Host     string `json:"host,omitempty"`
		Topics   int    `json:"topics,omitempty"`
		lagSums
	}
	type rest struct {
		Count  int `json:"count"`
		Topics int `json:"topics,omitempty"`
		lagSums
	}
	var g struct {
		lagGridHead
		Rows []row `json:"rows"`
		Rest *rest `json:"rest"`
	}
	if err := x.get(path, q, &g); err != nil {
		return nil, err
	}
	rows, left := g.Rows, g.Rest
	if len(rows) > limit {
		cut := rows[limit:]
		rows = rows[:limit]
		if left == nil {
			left = &rest{lagSums: lagSums{Lag: make([]*int64, cols), Behind: make([]*int64, cols), Produced: make([]*float64, cols), Read: make([]*float64, cols)}}
		}
		left.Count += len(cut)
		for i := range cut {
			left.fold(&cut[i].lagSums, cols)
			left.Topics += cut[i].Topics // a topic is in one family only
		}
	}
	for i := range rows {
		roundAll(rows[i].Produced)
		roundAll(rows[i].Read)
	}
	ans := head(g.lagGridHead)
	ans["by"] = by
	if left != nil {
		roundAll(left.Produced)
		roundAll(left.Read)
		ans["rest"] = left
	}
	return fit(ans, "rows", rows), nil
}

// sumInto adds to each column of into the value of cells; a column of cells without a value changes nothing.
func sumInto[T int64 | float64](into, cells []*T) {
	for i, c := range cells {
		if c != nil && i < len(into) {
			v := *c
			if into[i] != nil {
				v += *into[i]
			}
			into[i] = &v
		}
	}
}

// roundAll rounds the speeds of a row as the other answers do.
func roundAll(cells []*float64) {
	for _, c := range cells {
		if c != nil {
			*c = round(*c)
		}
	}
}

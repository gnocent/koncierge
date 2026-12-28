package clusters

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"koncierge/internal/api"
	"koncierge/internal/auth"
	"koncierge/internal/collector"
	"koncierge/internal/dashboard"
	"koncierge/internal/diag"
	"koncierge/internal/model"
	"koncierge/internal/store"
)

// dataObject is one object of a block as the page draws it. Value and Trend are absent when the object has no reading;
// Points is [] for a series with no point and absent where the form draws none.
type dataObject struct {
	Name   string        `json:"name"`
	Value  *float64      `json:"value,omitempty"`
	Trend  *float64      `json:"trend,omitempty"`
	Points *[]CurvePoint `json:"points,omitempty"`
	Gone   bool          `json:"gone,omitempty"`
	// Of is, for an indicator folded on the maximum, the name of the object that holds it (a "top 1" has one object: it is named too).
	Of string `json:"of,omitempty"`
	// LastAt is the date, Unix ms, of the last point of a series whose object has left the topology.
	LastAt int64 `json:"last_at,omitempty"`
	// Group is the rack of a broker of the form topology.
	Group string `json:"group,omitempty"`
	// Growth is the growth of the size of a topic over the window, the colour of the form treemap.
	Growth *float64 `json:"growth,omitempty"`
	// Share is the share of the object in the total of the cluster for the measure.
	Share *float64 `json:"share,omitempty"`
	// Level is the level of alert of the object (the form topology).
	Level string `json:"level,omitempty"`
	// LevelCause says why Level is not ok (the form topology).
	LevelCause string `json:"level_cause,omitempty"`
	// Lost says that the broker is lost (the form topology).
	Lost bool `json:"lost,omitempty"`
	// Item is the mount point of a machine disk (the form saturation).
	Item string `json:"item,omitempty"`
	// Partial is the slices of the points that do not count all the members (the brokers or machines the object folds);
	// absent when all are measured.
	Partial []dataPartial `json:"partial,omitempty"`
	// Since is the date (Unix seconds) the curve really starts at, when it starts later than the window (a topic younger
	// than it, a hole at its start); absent when it starts with the window.
	Since int64 `json:"since,omitempty"`
	// ValuePartial is the same for Value; absent when it counts all the members.
	ValuePartial *dataCount `json:"value_partial,omitempty"`
	// AtLeast says that Value leaves out messages of unknown size (an estimate of bytes from the offsets): a floor.
	AtLeast bool `json:"at_least,omitempty"`
	// DaysLeft, FullAt and Status are the projection of a disk of the form saturation: days left, date it is full (Unix ms),
	// and full_in or insufficient_history.
	DaysLeft *float64 `json:"days_left,omitempty"`
	FullAt   int64    `json:"full_at,omitempty"`
	Status   string   `json:"status,omitempty"`
	// MeanSize is the mean size of a message of the object, bytes, for the bytes beside its rate of messages; absent when not known.
	MeanSize *float64 `json:"mean_size,omitempty"`
}

// dataRack is a rack of the form topology: its brokers by name, and the value of its measure when it has one.
type dataRack struct {
	Name     string   `json:"name"`
	Machines []string `json:"machines"`
	Brokers  int      `json:"brokers"`
	Value    *float64 `json:"value,omitempty"`
}

// dataOthers folds the objects a form keeps out of its drawing: how many, and their value summed.
type dataOthers struct {
	Count int     `json:"count"`
	Value float64 `json:"value"`
}

// blockData is the answer of the data route of a block.
type blockData struct {
	Form string `json:"form"`
	Unit string `json:"unit"`
	// At is the date of the last reading of the cluster (Unix ms, 0 when none) and State its state, as in ClusterValue.
	At      int64         `json:"at"`
	State   string        `json:"state"`
	More    int           `json:"more"`
	Objects []dataObject  `json:"objects"`
	Cluster *ClusterValue `json:"cluster,omitempty"`
	// Flow is the flow of the topics of a block of the form flow, the objects staying empty; absent when the block names no topic.
	Flow *diag.Flow `json:"flow,omitempty"`
	// Heat is the grid of a block of the forms of hours (inHours), whose objects keep no points.
	Heat *dashHeatData `json:"heat,omitempty"`
	// Clusters is one line per cluster of a block of the form cluster_state, in the order of the block.
	Clusters []clusterRow `json:"clusters,omitempty"`
	// Racks is the racks of a block of the form topology, with their machines.
	Racks []dataRack `json:"racks,omitempty"`
	// Worst says that the value that stands for several objects is the worst of them, not their sum: the measure does not
	// add up (a share, a latency), or a stored block asked for a sum of it. Absent when the values add up.
	Worst bool `json:"worst,omitempty"`
	// Others is what the form treemap folds into its "others" cell.
	Others *dataOthers `json:"others,omitempty"`
	// Thread, Events and Saturation are the answers of the forms of the same names.
	Thread     *threadAnswer     `json:"thread,omitempty"`
	Events     *eventsAnswer     `json:"events,omitempty"`
	Saturation *saturationAnswer `json:"saturation,omitempty"`
	// Usual is the usual band of a curve (the measure admits it), UsualMissing that the band was asked for and cannot be drawn.
	Usual        *usualBandData `json:"usual,omitempty"`
	UsualMissing bool           `json:"usual_missing,omitempty"`
	// Partitions, Matrix and Calendar are the answers of the forms partitions, matrix and calendar.
	Partitions *partitionsData `json:"partitions,omitempty"`
	Matrix     *matrixData     `json:"matrix,omitempty"`
	Calendar   *calendarData   `json:"calendar,omitempty"`
	// The answers of the seven cross-cutting forms.
	Quadrant    *quadrantData    `json:"quadrant,omitempty"`
	Ranking     *rankingData     `json:"ranking,omitempty"`
	BeforeAfter *beforeAfterData `json:"beforeafter,omitempty"`
	Waterfall   *waterfallData   `json:"waterfall,omitempty"`
	Deviation   *deviationData   `json:"deviation,omitempty"`
	Balance     *balanceData     `json:"balance,omitempty"`
	Horizon     *horizonData     `json:"horizon,omitempty"`
	// The answers of the five other forms; ridges answers in Calendar.
	Cumulative *cumulativeData `json:"cumulative,omitempty"`
	Candles    *candlesData    `json:"candles,omitempty"`
	Parallel   *parallelData   `json:"parallel,omitempty"`
	Marimekko  *marimekkoData  `json:"marimekko,omitempty"`
}

// quadrantData is the answer of the form quadrant: x, y and size name measures; from and step of the other forms are in
// Unix seconds.
type quadrantData struct {
	X        string          `json:"x"`
	Y        string          `json:"y"`
	Size     string          `json:"size"`
	XUnit    string          `json:"x_unit"`
	YUnit    string          `json:"y_unit"`
	SizeUnit string          `json:"size_unit"`
	LogX     bool            `json:"log_x"`
	LogY     bool            `json:"log_y"`
	MedianX  float64         `json:"median_x"`
	MedianY  float64         `json:"median_y"`
	Points   []quadrantPoint `json:"points"`
}

type quadrantPoint struct {
	Name string   `json:"name"`
	X    *float64 `json:"x"`
	Y    *float64 `json:"y"`
	Size *float64 `json:"size"`
	Hot  bool     `json:"hot"`
}

// rankingData is the answer of the form ranking: per object its rank and its value at each step.
type rankingData struct {
	From int64        `json:"from"`
	Step int64        `json:"step"`
	Unit string       `json:"unit"`
	Rows []rankingRow `json:"rows"`
}

type rankingRow struct {
	Name   string     `json:"name"`
	Ranks  []*int     `json:"ranks"`
	Values []*float64 `json:"values"`
}

// beforeAfterData is the answer of the form beforeafter: two periods [from, to] (Unix seconds); change is a ratio (0.25
// is + 25 %), null for a new object.
type beforeAfterData struct {
	Unit   string           `json:"unit"`
	Before [2]int64         `json:"before"`
	After  [2]int64         `json:"after"`
	Rows   []beforeAfterRow `json:"rows"`
	Others int              `json:"others"`           // moved by less than 25 %
	Unread int              `json:"unread,omitempty"` // no reading in the last period: nothing is said of them
}

type beforeAfterRow struct {
	Name   string   `json:"name"`
	Before *float64 `json:"before"`
	After  *float64 `json:"after"`
	Change *float64 `json:"change"`
}

// waterfallData is the answer of the form waterfall: a parent going from start to end by the steps of its children.
type waterfallData struct {
	Parent      string          `json:"parent"`
	Child       string          `json:"child"` // the object of the steps (topic, broker, group): where a step leads
	Unit        string          `json:"unit"`
	Start       *float64        `json:"start"` // null: no child has a point in the first hour (a cluster younger than the window)
	End         *float64        `json:"end"`
	Steps       []waterfallStep `json:"steps"`
	Others      int             `json:"others"`
	OthersDelta float64         `json:"others_delta"`
	// Rest is what the disks of a cluster gained or lost that no topic of the steps explains; the size of a cluster only.
	Rest float64 `json:"rest,omitempty"`
}

type waterfallStep struct {
	Name  string  `json:"name"`
	Delta float64 `json:"delta"`
}

// deviationData is the answer of the form deviation: per object and step a value, the usual band and where it stands.
type deviationData struct {
	From int64          `json:"from"`
	Step int64          `json:"step"`
	Unit string         `json:"unit"`
	Rows []deviationRow `json:"rows"`
}

type deviationRow struct {
	Name  string          `json:"name"`
	Cells []deviationCell `json:"cells"`
}

// deviationCell: S is in, above, below or none.
type deviationCell struct {
	V  *float64 `json:"v"`
	Lo *float64 `json:"lo"`
	Hi *float64 `json:"hi"`
	S  string   `json:"s"`
}

// balanceData is the answer of the form balance: the brokers by rack around the mean; band is a fraction (0.2), off a
// ratio to the mean.
type balanceData struct {
	Unit  string        `json:"unit"`
	Mean  float64       `json:"mean"`
	Band  float64       `json:"band"`
	Racks []balanceRack `json:"racks"`
}

type balanceRack struct {
	Name    string          `json:"name"`
	Brokers []balanceBroker `json:"brokers"`
}

type balanceBroker struct {
	ID    int      `json:"id"`
	Value *float64 `json:"value"`
	Up    bool     `json:"up"`
	Off   *float64 `json:"off"`
	// Out is diag.LotOver or diag.LotUnder when the broker stands out of the brokers that run and hold something, as the
	// screen of the gaps judges it; Empty is a broker that runs and holds nothing, left out of that judgment.
	Out   string `json:"out,omitempty"`
	Empty bool   `json:"empty,omitempty"`
}

// horizonData is the answer of the form horizon: one row of values per object, max the highest of their values (the page draws
// each row from zero to its own peak, written at its end).
type horizonData struct {
	From int64        `json:"from"`
	Step int64        `json:"step"`
	Unit string       `json:"unit"`
	Max  float64      `json:"max"`
	Rows []horizonRow `json:"rows"`
}

type horizonRow struct {
	Name   string     `json:"name"`
	Values []*float64 `json:"values"`
}

// cumulativeData is the answer of the form cumulative: the messages a group had written to it and has read, added up
// since from (Unix seconds), one column per step (seconds). written minus read is the lag, which is not sent twice; a
// column keeps the 5 min sample of the largest lag, the last one the most recent. State is ok, empty or share.
type cumulativeData struct {
	From    int64    `json:"from"`
	Step    int64    `json:"step"`
	State   string   `json:"state"`
	Topics  []string `json:"topics"`
	Written []*int64 `json:"written"`
	// Read may be negative: the position went back before the start of the window.
	Read []*int64 `json:"read"`
	// Worst is there as soon as there is a point, even without lag.
	Worst *cumulativeWorst `json:"worst,omitempty"`
	// Rates is absent when there is none.
	Rates *cumulativeRates `json:"rates,omitempty"`
	Marks []cumulativeMark `json:"marks"`
}

// cumulativeWorst is the sample of the largest lag: T is its exact date, so that the page finds its column by
// (t - from) / step and writes the figure it draws. Behind is in seconds, of the worst partition, null without measure. Own
// is the age in seconds of what the group was reading then, null when the writes reached it before the window.
type cumulativeWorst struct {
	T      int64  `json:"t"`
	Lag    int64  `json:"lag"`
	Behind *int64 `json:"behind"`
	Own    *int64 `json:"own"`
}

// cumulativeRates is the rates of writing and reading between the samples dated From and To.
type cumulativeRates struct {
	From    int64   `json:"from"`
	To      int64   `json:"to"`
	Written float64 `json:"written"`
	Read    float64 `json:"read"`
}

// cumulativeMark is an event on the curves; Kind is stopped, back or recreated, and Topic is empty for stopped.
type cumulativeMark struct {
	T     int64  `json:"t"`
	To    int64  `json:"to"`
	Kind  string `json:"kind"`
	Topic string `json:"topic"`
}

// candlesData is the answer of the form candles: one candle per step (seconds) from from (Unix seconds), a null cell
// having no measure.
type candlesData struct {
	From int64  `json:"from"`
	Step int64  `json:"step"`
	Unit string `json:"unit"`
	// Worse is the direction that is bad for the measure: up, down, or empty when neither is.
	Worse string `json:"worse"`
	// Points is what one point of 5 min is worth: peak (its highest, the series being read finer than 5 min), mean (its
	// average, a measure of an agent, or the commits of a group, beyond 72h), or empty (the measure itself).
	Points string        `json:"points"`
	Cells  []*candleCell `json:"cells"`
}

// candleCell is the open, close, lowest and highest value of the points of a step.
type candleCell struct {
	O  float64 `json:"o"`
	C  float64 `json:"c"`
	Lo float64 `json:"lo"`
	Hi float64 `json:"hi"`
}

// parallelData is the answer of the form parallel: one axis per measure and one row per object across them.
type parallelData struct {
	Axes []parallelAxis `json:"axes"`
	Rows []parallelRow  `json:"rows"`
}

type parallelAxis struct {
	Measure string  `json:"measure"`
	Unit    string  `json:"unit"`
	Max     float64 `json:"max"`
}

// parallelRow has one value per axis; Empty is a broker without any replica, and Leads the axes (from 0) where the
// object alone is first.
type parallelRow struct {
	Name   string     `json:"name"`
	Rack   string     `json:"rack"`
	Empty  bool       `json:"empty"`
	Values []*float64 `json:"values"`
	Leads  []int      `json:"leads"`
}

// marimekkoData is the answer of the form marimekko: the size of the topics shared out between the parts, which are the
// brokers or the racks (By).
type marimekkoData struct {
	By    string          `json:"by"`
	Unit  string          `json:"unit"`
	Parts []marimekkoPart `json:"parts"`
	// Topics goes from the largest to the smallest.
	Topics []marimekkoTopic `json:"topics"`
}

// marimekkoPart is a broker or a rack (Rack is then Name); Empty: no replica in it.
type marimekkoPart struct {
	Name  string `json:"name"`
	Rack  string `json:"rack"`
	Empty bool   `json:"empty"`
}

// marimekkoTopic is a column. Gap is empty, missing (a size at least is missing: Bytes is the sum of the known ones) or
// kept (the sizes are complete but older than a silent broker or a failed log directory); the last two are hatched.
type marimekkoTopic struct {
	Name  string `json:"name"`
	Bytes int64  `json:"bytes"`
	Gap   string `json:"gap"`
	// Cells is aligned with the parts.
	Cells []marimekkoCell `json:"cells"`
}

// marimekkoCell is what a topic takes in a part; Hot is always false by rack.
type marimekkoCell struct {
	Bytes int64 `json:"bytes"`
	Hot   bool  `json:"hot"`
}

// usualBandData is the usual band of a series: per point of the curve its low and high bounds (null where unknown), for
// each point -1, 0 or 1 when the mean of its hour is below, in or above the band, and the worst hour (null when none is out).
type usualBandData struct {
	Lo    []*float64  `json:"lo"`
	Hi    []*float64  `json:"hi"`
	Out   []int       `json:"out"`
	Worst *usualWorst `json:"worst"`
}

type usualWorst struct {
	T     int64   `json:"t"`
	Value float64 `json:"value"`
	Bound float64 `json:"bound"`
}

// partitionsData is the answer of the form partitions: the partitions of a topic, their mean size and, when there are too
// many to draw, how they are packed.
type partitionsData struct {
	Parts  []partitionRow `json:"parts"`
	Mean   float64        `json:"mean"`
	Packed int            `json:"packed,omitempty"`
	// Last is the identifier of the last partition when packed (the last run is shorter).
	Last int `json:"last,omitempty"`
	// Time is the measure of the partitions in time (not "now"): the values of each run of partitions at each step.
	Time *partitionsTime `json:"time,omitempty"`
}

type partitionsTime struct {
	Measure string         `json:"measure"`
	Unit    string         `json:"unit"`
	From    int64          `json:"from"`
	Step    int64          `json:"step"`
	Ranges  []partitionRun `json:"ranges"`
	Values  [][]*float64   `json:"values"`
}

type partitionRun struct {
	First int `json:"first"`
	Last  int `json:"last"`
}

type partitionRow struct {
	ID    int   `json:"id"`
	Bytes int64 `json:"bytes"`
	Under bool  `json:"under"`
}

// matrixData is the answer of the form matrix: groups by topics, a pair carrying its lag and whether the group lost the topic.
type matrixData struct {
	Groups     []matrixGroup `json:"groups"`
	Topics     []string      `json:"topics"`
	Pairs      []matrixPair  `json:"pairs"`
	MoreGroups int           `json:"more_groups"`
	MoreTopics int           `json:"more_topics"`
	// Measure is the measure of the pairs (empty: the lag, a pair then has no delay).
	Measure string `json:"measure,omitempty"`
}

type matrixGroup struct {
	Name  string `json:"name"`
	State string `json:"state"`
}

type matrixPair struct {
	G    int   `json:"g"`
	T    int   `json:"t"`
	Lag  int64 `json:"lag"`
	Lost bool  `json:"lost"`
	// Delay is the delay in seconds, absent when the matrix has no measure.
	Delay *float64 `json:"delay,omitempty"`
}

// calendarData is the answer of the form calendar: from (Unix seconds), one label per day and 24 hourly cells per day (null
// without point).
type calendarData struct {
	From  int64        `json:"from"`
	Days  []string     `json:"days"`
	Hours [][]*float64 `json:"hours"`
	Unit  string       `json:"unit"`
	// MeanSize: see dataObject.
	MeanSize *float64 `json:"mean_size,omitempty"`
}

// dashHeatCols is the number of columns of a heat grid, whatever the window.
const dashHeatCols = 24

// inHours says if a form is drawn from the grid of hours: the heat map and the peak hours.
func inHours(form string) bool { return form == "heat" || form == "peaks" }

// dashHeatData is the grid of the forms of hours: from and step in Unix seconds, one row per object, a cell being the mean of
// the points of its column (null without point), median the median of the non-null cells of all the rows.
type dashHeatData struct {
	From   int64         `json:"from"`
	Step   int64         `json:"step"`
	Hours  int           `json:"hours"`
	Median float64       `json:"median"`
	Rows   []dashHeatRow `json:"rows"`
}

type dashHeatRow struct {
	Name  string     `json:"name"`
	Cells []*float64 `json:"cells"`
	Gone  bool       `json:"gone,omitempty"`
}

// dashHeatGrid bins the series of the objects (in the order of objs) into cols columns of step seconds from from. A
// point dated exactly at the end of the last column counts in it.
func dashHeatGrid(from, step int64, cols int, objs []dataObject, series func(name string) []CurvePoint) *dashHeatData {
	h := &dashHeatData{From: from, Step: step, Hours: cols, Rows: []dashHeatRow{}}
	var all []float64
	for _, o := range objs {
		sums, ns := make([]float64, cols), make([]int, cols)
		for _, p := range series(o.Name) {
			i := int((p.T - from) / step)
			if p.T == from+int64(cols)*step {
				i = cols - 1
			}
			if p.T >= from && i < cols {
				sums[i] += p.V
				ns[i]++
			}
		}
		row := dashHeatRow{Name: o.Name, Gone: o.Gone, Cells: make([]*float64, cols)}
		for i := range row.Cells {
			if ns[i] > 0 {
				v := sums[i] / float64(ns[i])
				row.Cells[i] = &v
				all = append(all, v)
			}
		}
		h.Rows = append(h.Rows, row)
	}
	if n := len(all); n > 0 {
		slices.Sort(all)
		h.Median = all[n/2]
		if n%2 == 0 {
			h.Median = (all[n/2-1] + all[n/2]) / 2
		}
	}
	return h
}

func notYet(what string) error {
	return api.BadRequest(what + " is not yet drawn by the data of a block")
}

// dashboardData gives the data of one block of the dashboard of the caller, read from the collection and the store.
func (h *handlers) dashboardData(w http.ResponseWriter, r *http.Request) {
	scope, ok := h.dashScope(w, r)
	if !ok {
		return
	}
	v, err := h.s.Store().CurrentDashboard(r.Context(), h.s.User(r).Name, scope)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		h.s.Fail(w, r, err)
		return
	}
	d, err := decodeDashboard(v.Doc)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	id := r.PathValue("bid")
	i := indexOfBlock(d.Blocks, id)
	if i < 0 {
		h.s.Fail(w, r, unknownBlock(id))
		return
	}
	out, err := h.dataOf(r, scope, d.Blocks[i])
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, out)
}

// dataOf computes the data of a block for the caller of r, whether the block is recorded or not: the visibility of its
// clusters (scope is the dashboard it belongs to, "" for the global one) and the role of the caller are checked here.
func (h *handlers) dataOf(r *http.Request, scope string, b dashboard.Block) (blockData, error) {
	if len(b.Clusters) == 0 {
		return blockData{}, api.BadRequest("the block has no cluster")
	}
	if b.Form == "cluster_state" {
		return h.clusterStateData(r, b)
	}
	for _, cl := range b.Clusters {
		if scope == "" && !h.visible(r, cl) {
			return blockData{}, api.NotFound("not accessible")
		}
	}
	see := h.s.User(r).RoleOn(b.Clusters[0]) == auth.RoleOperator
	return h.blockData(r.Context(), b, see)
}

// clusterStateData answers a block cluster_state: one line per cluster, a cluster the caller does not see being a bare
// inaccessible line. The block is refused only when the caller sees none of its clusters.
func (h *handlers) clusterStateData(r *http.Request, b dashboard.Block) (blockData, error) {
	me := h.s.User(r)
	out := blockData{Form: b.Form, Objects: []dataObject{}, State: "ok", Clusters: make([]clusterRow, 0, len(b.Clusters))}
	seen := false
	for _, id := range b.Clusters {
		c, _ := h.reg.Get(id)
		if c == nil || !h.visible(r, id) {
			out.Clusters = append(out.Clusters, inaccessibleRow)
			continue
		}
		seen = true
		out.Clusters = append(out.Clusters, stateRow(r.Context(), c, me.RoleOn(id)))
		if m := c.fleetNow(); m != nil && m.At > out.At {
			out.At = m.At
		}
	}
	if !seen {
		return blockData{}, api.NotFound("not accessible")
	}
	return out, nil
}

// blockData answers a block; see says that the caller is an operator of the cluster of the block (it shows the gestures).
func (h *handlers) blockData(ctx context.Context, b dashboard.Block, see bool) (blockData, error) {
	worst := false
	if m, ok := dashboard.MeasureByName(b.Measure); ok && b.Reduce == "sum" && !m.Additive {
		// A block laid before the catalogue said which measures add up: it shows the worst value, and says so.
		b.Reduce, worst = "max", true
	}
	out, err := h.plainBlockData(ctx, b, see)
	if err == nil {
		h.withMeans(b, &out)
	}
	out.Worst = out.Worst || worst
	if err != nil || b.Form != "line" || !b.Usual {
		return out, err
	}
	c, ok := h.reg.Get(b.Clusters[0])
	if !ok {
		return out, nil
	}
	return h.usualData(ctx, c, b, see, out)
}

// plainBlockData is blockData without the options of a form.
func (h *handlers) plainBlockData(ctx context.Context, b dashboard.Block, see bool) (res blockData, err error) {
	defer func() { // the page reads the indicator of a cluster in data.cluster, whatever the source of its measure
		if err == nil && b.Object == dashboard.ObjCluster && b.Form == "indicator" && res.Cluster == nil && len(res.Objects) > 0 {
			cv := ClusterValue{State: res.State, At: res.At}
			if v := res.Objects[0].Value; v != nil {
				cv.Value = *v
			}
			res.Cluster = &cv
		}
	}()
	out := blockData{Form: b.Form, Objects: []dataObject{}}
	c, ok := h.reg.Get(b.Clusters[0])
	if !ok {
		return out, api.NotFound("not accessible")
	}
	out.State = c.FleetState()
	if m := c.fleetNow(); m != nil {
		out.At = m.At
	}
	switch b.Form {
	case "indicator", "line", "bars", "flow", "heat", "peaks", "multiples", "treemap", "topology", "thread", "events", "saturation", "partitions", "matrix", "calendar",
		"quadrant", "ranking", "beforeafter", "waterfall", "deviation", "balance", "horizon",
		"cumulative", "candles", "ridges", "parallel", "marimekko":
	default:
		return out, notYet("the form " + b.Form)
	}
	switch b.Form {
	case "flow":
		return h.flowData(ctx, c, b, out)
	case "thread":
		return h.threadData(ctx, c, b, see, out)
	case "events":
		return h.eventsData(ctx, c, b, see, out)
	case "saturation":
		return h.saturationData(ctx, c, b, see, out)
	case "partitions":
		return h.partitionsData(ctx, c, b, see, out)
	case "matrix":
		return h.matrixData(ctx, c, b, see, out)
	case "calendar", "ridges":
		return h.calendarData(ctx, c, b, see, out)
	case "quadrant":
		return h.dashQuadrant(ctx, c, b, see, out)
	case "ranking":
		return h.dashRanking(ctx, c, b, see, out)
	case "beforeafter":
		return h.dashBeforeAfter(ctx, c, b, see, out)
	case "waterfall":
		return h.dashWaterfall(ctx, c, b, see, out)
	case "deviation":
		return h.dashDeviation(ctx, c, b, see, out)
	case "balance":
		return h.dashBalance(ctx, c, b, see, out)
	case "horizon":
		return h.dashHorizon(ctx, c, b, see, out)
	case "cumulative":
		return h.dashCumulative(ctx, c, b, see, out)
	case "candles":
		return h.dashCandles(ctx, c, b, see, out)
	case "parallel":
		return h.dashParallel(ctx, c, b, see, out)
	case "marimekko":
		return h.dashMarimekko(ctx, c, b, see, out)
	}
	if cm, ok := dashboard.MeasureByName(b.Measure); b.Object == dashboard.ObjCluster && !(ok && cm.Series) {
		if b.Form != "indicator" {
			return out, notYet("the form " + b.Form + " for a cluster")
		}
		cv, err := h.clusterMeasure(ctx, c, b.Measure)
		if err != nil {
			return out, err
		}
		out.Cluster = &cv
		out.At, out.State = cv.At, cv.State
		if m, ok := dashboard.MeasureByName(b.Measure); ok {
			out.Unit = m.Unit
		}
		return out, nil
	}
	m, ok := dashboard.MeasureByName(b.Measure)
	if !ok {
		return out, api.BadRequest("unknown measure " + b.Measure)
	}
	out.Unit = m.Unit
	if c.coll == nil {
		return out, nil
	}
	names, gone, _, err := h.resolveRender(ctx, b)
	if err != nil {
		return out, api.BadRequest(err.Error())
	}
	if b.Object == dashboard.ObjCluster {
		names = names[:1] // the page draws the first cluster of the block
	}
	switch b.Form {
	case "multiples":
		return h.multiplesData(ctx, c, b, m, names, gone, out)
	case "treemap":
		return h.treemapData(ctx, c, b, m, names, gone, out)
	case "topology":
		return h.topologyData(ctx, c, b, m, names, gone, out)
	}
	if names, out.More, err = h.capNames(ctx, c, b, names); err != nil {
		return out, err
	}
	now := h.reg.clk.Now().Unix()
	span := dashboard.WindowLen(b.Window)
	if span == 0 {
		span = time.Hour // "now" draws the last hour of a curve
	}
	from := now - int64(span/time.Second)
	folded := b.Reduce == "sum" || b.Reduce == "max"
	red := foldDir(b.Reduce, m) // "min" for the worst of a measure that is bad when it falls
	kind, keysOf := memberKeys(c, m, names)
	var step int64
	cols := dashHeatCols
	if inHours(b.Form) {
		// a column is no finer than the step of the series, or some columns would stay empty
		secs := int64(span / time.Second)
		step = secs / dashHeatCols
		if kind != "" {
			eff := int64(h.gridStep(c, kind, from))
			if folded || grouped(m) {
				eff = max(eff, int64(collector.StepAgg))
			}
			step = max(step, eff)
		}
		step = max(step, 1)
		cols = int(min(max(secs/step, 1), dashHeatCols))
		from = now - int64(cols)*step
	}
	canCurve := kind != "" && m.Name != dashboard.TopicGrowth
	grouped := grouped(m) // a series is the reduction of those of the members of the object
	if (b.Form == "line" || inHours(b.Form)) && !canCurve {
		return out, notYet("a curve of the measure " + m.Name)
	}
	vals, err := h.valuesOf(ctx, c, b, m, names)
	if err != nil {
		return out, err
	}
	// pts are the series of the block by name of object (or "sum" or "max"), when the measure keeps one.
	var pts map[string][]CurvePoint
	// seen is the slices where each member is measured, kept for the objects that fold brokers or machines.
	var seen map[string]map[int64]bool
	ofBrokers := m.OfBroker != "" // a rack or a cluster: the sum of its brokers
	if b.Object == dashboard.ObjBroker || b.Object == dashboard.ObjHost || ofBrokers {
		seen = map[string]map[int64]bool{}
	}
	// membersOf is what the object made of these names folds: nothing when it is a broker or a machine on its own.
	membersOf := func(ns ...string) []string {
		switch {
		case seen == nil || !folded && !ofBrokers:
			return nil
		case b.Object == dashboard.ObjHost:
			return ns
		}
		var out []string
		for _, n := range ns {
			out = append(out, keysOf[n]...)
		}
		return out
	}
	if canCurve && len(names) > 0 {
		if grouped {
			pts = map[string][]CurvePoint{}
			for _, n := range names {
				if len(keysOf[n]) == 0 {
					continue
				}
				got, err := h.blockSeriesOf(ctx, c, inHours(b.Form), kind, keysOf[n], objectReduce(m), from, now, m.Scale, seen)
				if err != nil {
					return out, err
				}
				pts[n] = got[objectReduce(m)]
				if seen != nil && b.Object == dashboard.ObjHost { // a machine is measured when one of its items is
					seen[n] = map[int64]bool{}
					for _, p := range pts[n] {
						seen[n][p.T] = true
					}
				}
			}
			if folded {
				pts[red] = foldPoints(red, pts)
			}
		} else {
			keys := make([]string, len(names))
			for i, n := range names {
				keys[i] = keysOf[n][0]
			}
			if pts, err = h.blockSeriesOf(ctx, c, inHours(b.Form), kind, keys, red, from, now, m.Scale, seen); err != nil {
				return out, err
			}
		}
	}
	// has is the members that have a present value, read once, the brokers of a rack or a cluster being read apart.
	has := vals
	if ofBrokers {
		if has, err = h.memberValues(ctx, c, m, membersOf(names...)); err != nil {
			return out, err
		}
	}
	ptsOf := func(n string) []CurvePoint {
		if grouped {
			return pts[n]
		}
		return pts[seriesKey(m, n)]
	}
	if inHours(b.Form) {
		for _, n := range names {
			o := dataObject{Name: n, Gone: gone[n]}
			if x, ok := vals[n]; ok && !o.Gone {
				o.setValue(x)
			}
			out.Objects = append(out.Objects, o)
		}
		rows, get := out.Objects, ptsOf
		if folded {
			o := dataObject{Name: b.Reduce}
			for _, n := range names {
				if x, ok := vals[n]; ok {
					o.setValue(foldValue(red, o.Value, x))
				}
			}
			if o.Value != nil {
				if o.ValuePartial, err = h.valuePartial(ctx, c, m, membersOf(names...), has); err != nil {
					return out, err
				}
			}
			out.Objects = []dataObject{o}
			rows, get = out.Objects, func(string) []CurvePoint { return pts[red] }
		}
		out.Heat = dashHeatGrid(from, step, cols, rows, get)
		return out, nil
	}
	if folded {
		o := dataObject{Name: b.Reduce}
		for _, n := range names {
			if x, ok := vals[n]; ok {
				if b.Reduce == "max" && (o.Value == nil || worseThan(m, x, *o.Value)) {
					o.Of = n
				}
				o.setValue(foldValue(red, o.Value, x))
			}
		}
		if canCurve {
			o.withPoints(thinPoints(b.Form == "bars", pts[red]))
			if o.Partial, err = h.partialOf(ctx, c, m, kind, *o.Points, membersOf(names...), seen, from); err != nil {
				return out, err
			}
			o.datesStart(from, now)
		}
		if o.Value != nil {
			if o.ValuePartial, err = h.valuePartial(ctx, c, m, membersOf(names...), has); err != nil {
				return out, err
			}
		}
		out.Objects = append(out.Objects, o)
		return out, h.markUnsized(ctx, c, kind, keysOf, out.Objects)
	}
	for _, n := range names {
		o := dataObject{Name: n, Gone: gone[n]}
		if x, ok := vals[n]; ok && !o.Gone { // a gone object keeps no value, only the date of its last point
			o.setValue(x)
		}
		if canCurve {
			o.withPoints(thinPoints(b.Form == "bars", ptsOf(n)))
			if o.Partial, err = h.partialOf(ctx, c, m, kind, *o.Points, membersOf(n), seen, from); err != nil {
				return out, err
			}
			o.datesStart(from, now)
		}
		if o.Value != nil {
			if o.ValuePartial, err = h.valuePartial(ctx, c, m, membersOf(n), has); err != nil {
				return out, err
			}
		}
		if o.Gone && canCurve {
			if o.LastAt, err = h.lastAt(ctx, c, m, n, now); err != nil {
				return out, err
			}
		}
		out.Objects = append(out.Objects, o)
	}
	if b.Form == "bars" {
		for n := range gone {
			delete(vals, n) // a gone object ranks last
		}
		ranked := rankNamesBy(objNames(out.Objects), vals, dashboard.Peak(m.Name) == "down")
		byName := map[string]dataObject{}
		for _, o := range out.Objects {
			byName[o.Name] = o
		}
		out.Objects = out.Objects[:0]
		for _, n := range ranked {
			out.Objects = append(out.Objects, byName[n])
		}
	}
	return out, h.markUnsized(ctx, c, kind, keysOf, out.Objects)
}

// dashBarPoints is the most points a bar keeps for its small curve.
const dashBarPoints = 24

// thinPoints keeps one point out of N so that at most dashBarPoints remain, the last one always; p as is when on is false.
func thinPoints(on bool, p []CurvePoint) []CurvePoint {
	if !on || len(p) <= dashBarPoints {
		return p
	}
	n := (len(p) + dashBarPoints - 1) / dashBarPoints
	out := make([]CurvePoint, 0, dashBarPoints)
	for i := len(p) - 1; i >= 0 && len(out) < dashBarPoints; i -= n { // from the end, so the last is kept
		out = append(out, p[i])
	}
	slices.Reverse(out)
	return out
}

func seriesKey(m dashboard.Measure, name string) string {
	if m.Suffix != "" {
		return name + "|" + m.Suffix
	}
	return name
}

func objNames(objs []dataObject) []string {
	out := make([]string, len(objs))
	for i, o := range objs {
		out[i] = o.Name
	}
	return out
}

// foldValue folds x into the value so far (nil: the first).
func foldValue(reduce string, cur *float64, x float64) float64 {
	switch {
	case cur == nil:
		return x
	case reduce == "max":
		return max(*cur, x)
	case reduce == "min":
		return min(*cur, x)
	}
	return *cur + x
}

// foldDir is the reduction that keeps the worst value of the measure when the block asks for the maximum: the lowest for a
// measure that is bad when it falls (the idle share of the request handlers), the highest otherwise.
func foldDir(reduce string, m dashboard.Measure) string {
	if reduce == "max" && dashboard.Peak(m.Name) == "down" {
		return "min"
	}
	return reduce
}

// worseThan says that x is worse than y for the measure.
func worseThan(m dashboard.Measure, x, y float64) bool {
	if dashboard.Peak(m.Name) == "down" {
		return x < y
	}
	return x > y
}

func (o *dataObject) setValue(x float64) { o.Value = &x }

// withPoints sets the curve of the object and, with a value, its trend: the value less the first point of the window.
func (o *dataObject) withPoints(p []CurvePoint) {
	if p == nil {
		p = []CurvePoint{}
	}
	o.Points = &p
	if o.Value != nil && len(p) > 0 {
		t := *o.Value - p[0].V
		o.Trend = &t
	}
}

// datesStart says where the curve of the object really starts, over a window that began at from: a start later than a
// slice and than 5 % of the window is dated (Since), and a start that is partial (a member of the sum had no point yet)
// gives no trend, which would be that of the members present only.
func (o *dataObject) datesStart(from, now int64) {
	if o.Points == nil || len(*o.Points) == 0 {
		return
	}
	first := (*o.Points)[0].T
	if first-from > max(int64(collector.StepAgg), (now-from)/20) {
		o.Since = first
	}
	for _, p := range o.Partial {
		if p.T == first {
			o.Trend = nil
		}
	}
}

// lastAt is the date (Unix ms) of the last point the collection holds for an object, over its retention; 0 when none.
func (h *handlers) lastAt(ctx context.Context, c *Cluster, m dashboard.Measure, name string, now int64) (int64, error) {
	span := c.Cfg.Retention.Aggregates
	if span <= 0 {
		span = 15 * 24 * time.Hour
	}
	kind, keysOf := memberKeys(c, m, []string{name})
	keys := keysOf[name]
	if len(keys) == 0 {
		return 0, nil // a rack or a group that is gone has no member left to name its series
	}
	reduce := "each"
	if grouped(m) {
		reduce = objectReduce(m)
	}
	got, err := h.blockSeriesScaled(ctx, c, kind, keys, reduce, now-int64(span/time.Second), now, false, m.Scale)
	if err != nil {
		return 0, err
	}
	k := keys[0]
	if reduce != "each" {
		k = reduce
	}
	if p := got[k]; len(p) > 0 {
		return p[len(p)-1].T * 1000, nil
	}
	return 0, nil
}

// memberKeys are the kind of the series of a measure and, for each object, the keys of the series that make its own: its
// own for most measures, those of its brokers for a rack, of its group|topic pairs for a group (to be summed), of its
// items for a machine (folded by m.Fold).
func memberKeys(c *Cluster, m dashboard.Measure, names []string) (string, map[string][]string) {
	out := make(map[string][]string, len(names))
	switch {
	case m.OfBroker != "":
		bm, ok := dashboard.MeasureByName(m.OfBroker)
		if !ok || c.coll == nil {
			return "", out
		}
		members := rackMembers(c, names)
		if m.Object == dashboard.ObjCluster {
			members = clusterMembers(c, names)
		}
		for r, ids := range members {
			for _, id := range ids {
				out[r] = append(out[r], seriesKey(bm, id))
			}
		}
		return bm.Kind, out
	case m.Object == dashboard.ObjHost:
		if c.coll == nil {
			return "", out
		}
		for n, keys := range hostItemKeys(c, m.Suffix, names) {
			out[n] = keys
		}
		return m.Kind, out
	case m.SumReaders:
		if c.coll == nil {
			return "", out
		}
		for t, keys := range readerPairs(c, names) {
			out[t] = keys
		}
		return m.Kind, out
	case m.SumPairs || m.Name == groupTopicDelay:
		if c.coll == nil {
			return "", out
		}
		var groups []string
		for _, n := range names {
			if m.Name == groupTopicDelay && strings.Contains(n, "|") {
				// a pair "group|topic" (cut at the last "|") is its own series, with no unfolding
				out[n] = []string{seriesKey(m, n)}
				continue
			}
			groups = append(groups, n)
		}
		for g, topics := range groupTopics(c, groups) {
			for _, t := range topics {
				out[g] = append(out[g], seriesKey(m, g+"|"+t))
			}
		}
		return m.Kind, out
	}
	for _, n := range names {
		out[n] = []string{seriesKey(m, n)}
	}
	return m.Kind, out
}

// foldPoints folds the series by name of object into one, slice by slice: the sum or the maximum of those that have a point.
func foldPoints(reduce string, byName map[string][]CurvePoint) []CurvePoint {
	acc := map[int64]float64{}
	seen := map[int64]bool{}
	for _, ps := range byName {
		for _, p := range ps {
			switch {
			case !seen[p.T]:
				acc[p.T] = p.V
			case reduce == "max":
				acc[p.T] = max(acc[p.T], p.V)
			case reduce == "min":
				acc[p.T] = min(acc[p.T], p.V)
			default:
				acc[p.T] += p.V
			}
			seen[p.T] = true
		}
	}
	out := make([]CurvePoint, 0, len(acc))
	for t, v := range acc {
		out = append(out, CurvePoint{t, v})
	}
	slices.SortFunc(out, func(a, b CurvePoint) int { return int(a.T - b.T) })
	return out
}

// flowData answers a block of the form flow: the flow of the topics of the block (those a group reads, for a group) and
// of their readers, built from the collection alone, the way the diagnosis reads it; the producers are not asked.
func (h *handlers) flowData(ctx context.Context, c *Cluster, b dashboard.Block, out blockData) (blockData, error) {
	if c.coll == nil {
		return out, nil
	}
	names, _, _, err := h.resolveRender(ctx, b)
	if err != nil {
		return out, api.BadRequest(err.Error())
	}
	if names, out.More, err = h.capNames(ctx, c, b, names); err != nil {
		return out, err
	}
	snap := c.coll.Latest()
	if snap.Topology == nil {
		return out, nil
	}
	topics := names
	if b.Object == dashboard.ObjGroup {
		topics = nil
		byGroup := groupTopics(c, names)
		for _, g := range names {
			topics = append(topics, byGroup[g]...)
		}
	}
	if len(topics) == 0 {
		return out, nil // FlowQuery.Topics empty would be the whole cluster
	}
	in, err := c.input(ctx, &view{Live: true, At: snap.Topology.At, Topology: snap.Topology, Snapshot: snap})
	if err != nil {
		return out, err
	}
	f := diag.BuildFlow(in, model.NewFamilies(c.Cfg.Families), diag.FlowQuery{Topics: topics})
	out.Flow = &f
	return out, nil
}

// valuesOf is the present value of each object of a block for its measure: the growth over the window for topic_growth.
func (h *handlers) valuesOf(ctx context.Context, c *Cluster, b dashboard.Block, m dashboard.Measure, names []string) (map[string]float64, error) {
	if m.Name != dashboard.TopicGrowth {
		return h.currentValues(ctx, c, m, names)
	}
	span := dashboard.WindowLen(b.Window)
	if span == 0 {
		span = 24 * time.Hour // the catalogue refuses "now" for this measure
	}
	now := h.reg.clk.Now().Unix()
	return h.growthOf(ctx, c, names, now-int64(span/time.Second), now)
}

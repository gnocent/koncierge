package clusters

import (
	"cmp"
	"context"
	"net/http"
	"net/url"
	"slices"

	"koncierge/internal/api"
	"koncierge/internal/collector"
	"koncierge/internal/diag"
	"koncierge/internal/series"
)

// The board of the consumer groups (GET /api/v1/clusters/{id}/consumers/board): the rows of the list (groupRows), reduced to what
// one line draws and all of them, the late first, with what the whole cluster says of its groups whatever the filters.

// lateAgeMs is the age of the oldest unread message from which a group is late.
const lateAgeMs = diag.DelayWarn * 1000

// boardWholeKey keeps in the memo the rows without any filter, those the summary stands on.
const boardWholeKey = "board:whole"

// boardAxesKey keeps in the memo the axes of the reading and the machines of its late groups.
const boardAxesKey = "board:axes"

type boardAxesOf struct {
	axes      boardAxes
	hosts     map[string][]lateHost
	late      map[string]bool
	positions map[string][]axisPosition // of the late groups, live
}

// boardRow is one group of the board: see groupOut for the fields it shares with the list.
type boardRow struct {
	Name         string      `json:"name"`
	Family       string      `json:"family,omitempty"`
	Team         string      `json:"team,omitempty"`
	Nature       string      `json:"nature,omitempty"`
	Type         string      `json:"type,omitempty"`
	Coordination string      `json:"coordination,omitempty"`
	State        string      `json:"state"`
	Critical     bool        `json:"critical,omitempty"`
	Level        *diag.Level `json:"level,omitempty"`
	Verdict      string      `json:"verdict,omitempty"`
	// Members is left out when it is not known, Undescribed then says that the broker did not describe the group.
	Members                *int                   `json:"members,omitempty"`
	Undescribed            bool                   `json:"undescribed,omitempty"`
	Topics                 int                    `json:"topics"`
	Partitions             int                    `json:"partitions,omitempty"`
	Coordinator            int32                  `json:"coordinator"`
	CoordinatorUnreachable bool                   `json:"coordinator_unreachable,omitempty"`
	Class                  string                 `json:"class,omitempty"`
	LastAdvance            int64                  `json:"last_advance,omitempty"`
	CommitsRefused         bool                   `json:"commits_refused,omitempty"`
	Lag                    *int64                 `json:"lag,omitempty"`
	LagUnreadable          string                 `json:"lag_unreadable,omitempty"`
	RetentionLeft          *diag.RetentionLeftOut `json:"retention_left,omitempty"`
	Behind                 *diag.Behind           `json:"behind,omitempty"`
	Lost                   *int64                 `json:"lost,omitempty"`
	Produced               *float64               `json:"produced,omitempty"`
	// Read is what the group reads, msg/s; left out when unknown.
	Read *float64 `json:"read,omitempty"`
	// Restless: a group with members whose rebalances are over the threshold, late or not.
	Restless bool `json:"restless,omitempty"`
	// TopicsByLag is said of a late group only.
	TopicsByLag []topicLag `json:"topics_by_lag,omitempty"`
	// LateHosts are the machines that hold its late partitions, the worst first; live only.
	LateHosts []lateHost `json:"late_hosts,omitempty"`
	// DrainsAt is when a draining group (class easing) will have read what waits, Unix ms, from the last reading of the offsets; live only,
	// left out when the group does not drain or its catch-up tells no time.
	DrainsAt int64 `json:"drains_at,omitempty"`
	// Trend is the slope of the lag (rising, stable or falling), as the list of groups gives it; left out when the group is up to
	// date or a speed is not measured.
	Trend    string `json:"trend,omitempty"`
	activity string // for the summary
	stopped  bool   // diag.KnownStopped, for the summary
	// reads and made are what it reads and what is produced for it, with the size of the messages, for the summary.
	reads, made sizeSum
	eta         int64 // the catch-up of a draining group, ms, to date DrainsAt
}

func (r *boardRow) late() bool { return r.Behind != nil && r.Behind.Age() >= lateAgeMs }

// rank orders the board: the late groups, then those to watch, then the others.
func (r *boardRow) rank() int {
	switch {
	case r.late():
		return 0
	case r.Level != nil && (r.Level.State == diag.LevelWarn || r.Level.State == diag.LevelBad):
		return 1
	}
	return 2
}

func boardRowOf(o *groupOut) boardRow {
	r := boardRow{Name: o.Name, Family: o.Family, Team: o.Team, Nature: o.Nature, Type: o.Type, Coordination: o.Coordination,
		State: o.State, Critical: o.Critical, Level: o.Level, Verdict: verdictName(o), Undescribed: o.Undescribed, Topics: len(o.Topics),
		Partitions: o.Partitions, Coordinator: o.Coordinator, CoordinatorUnreachable: o.CoordinatorUnreachable, Class: o.Class,
		LastAdvance: o.LastAdvance, CommitsRefused: o.CommitsRefused, Lag: o.Lag, LagUnreadable: o.LagUnreadable,
		RetentionLeft: o.RetentionLeft, Behind: o.Behind, Lost: o.Lost, Produced: o.Produced, activity: groupActivity(o), stopped: o.stopped,
		reads: o.reads, made: o.made}
	if !o.membersUnknown {
		r.Members = &o.Members
	}
	if !o.RateUnknown {
		r.Read = &o.Rate
	}
	if r.late() {
		r.TopicsByLag = o.TopicsByLag
	}
	if o.Class == diag.ClassEasing && o.CatchUp != nil && o.CatchUp.State == diag.CatchEta {
		r.eta = o.CatchUp.ETA
	}
	if o.CatchUp != nil && o.CatchUp.State != diag.CatchUpToDate {
		r.Trend = o.CatchUp.Trend
	}
	r.Restless = o.Members > 0 && o.Rebalances != nil && o.Rebalances.Over
	return r
}

func boardRows(items []groupOut) []boardRow {
	rows := make([]boardRow, len(items))
	for i := range items {
		rows[i] = boardRowOf(&items[i])
	}
	slices.SortFunc(rows, func(a, b boardRow) int {
		ra := a.rank()
		if c := cmp.Compare(ra, b.rank()); c != 0 {
			return c
		}
		if ra == 0 {
			return cmp.Or(cmp.Compare(b.Behind.Age(), a.Behind.Age()), cmp.Compare(a.Name, b.Name))
		}
		return cmp.Or(cmp.Compare(orZero(b.Read), orZero(a.Read)), cmp.Compare(a.Name, b.Name))
	})
	return rows
}

type boardMost struct {
	Name string `json:"name"`
	Lag  int64  `json:"lag"`
}

// boardNoMember counts the groups that nobody reads: a group that assigns its partitions itself has no member and reads, one
// whose members are not known is not counted.
type boardNoMember struct {
	Count   int    `json:"count"`
	Name    string `json:"name,omitempty"`
	Waiting bool   `json:"waiting,omitempty"`
}

type boardSummary struct {
	Total int `json:"total"`
	Late  int `json:"late"`
	// Undated counts the groups that are not late for lack of a figure: their commits are refused, or the age of what waits for them
	// is not known.
	Undated *int `json:"undated,omitempty"`
	// Retention counts the groups whose verdict is retention; Level is the worst of the late groups.
	Retention int        `json:"retention"`
	Level     string     `json:"level,omitempty"`
	Lag       *int64     `json:"lag,omitempty"`
	Most      *boardMost `json:"most,omitempty"`
	Read      *float64   `json:"read,omitempty"`
	Produced  *float64   `json:"produced,omitempty"`
	// The two in bytes per second, estimates, live; Partial says that some of the messages have no known size: the figure is a floor.
	ReadBytes            *float64 `json:"read_bytes,omitempty"`
	ReadBytesPartial     bool     `json:"read_bytes_partial,omitempty"`
	ProducedBytes        *float64 `json:"produced_bytes,omitempty"`
	ProducedBytesPartial bool     `json:"produced_bytes_partial,omitempty"`

	NoMember boardNoMember `json:"no_member"`
	Restless int           `json:"restless"`
	// RestlessLate is how many of the restless groups are late as well.
	RestlessLate int `json:"restless_late,omitempty"`
	// LateEasing is how many of the late groups drain (class easing); left out when none does.
	LateEasing int `json:"late_easing,omitempty"`
	// Oldest is the late group that has waited longest.
	Oldest  *boardOldest `json:"oldest,omitempty"`
	Trouble int          `json:"trouble"`
	// Active is left out, not 0, when the activity of no group is known.
	Active  *int `json:"active,omitempty"`
	Stopped int  `json:"stopped"`
}

type boardOldest struct {
	Name string `json:"name"`
	Age  int64  `json:"age"`
	Open bool   `json:"open,omitempty"`
}

// addKnown adds a figure to a sum that stays nil while nothing is known.
func addKnown[T int64 | float64](sum, v *T) *T {
	if v == nil {
		return sum
	}
	if sum == nil {
		sum = new(T)
	}
	*sum += *v
	return sum
}

// boardSummaryOf sums up the rows, in the order of the board: the group it names is the first one there.
func boardSummaryOf(rows []boardRow) boardSummary {
	s := boardSummary{Total: len(rows), Undated: new(int)}
	levels := []string{diag.LevelOK, diag.LevelMute, diag.LevelWarn, diag.LevelBad} // the worst last
	var reads, made sizeSum
	for i := range rows {
		r := &rows[i]
		switch r.Verdict {
		case diag.VerdictRetention, diag.VerdictStuck, diag.VerdictStopped, diag.VerdictHotPartition, diag.VerdictSlow, diag.VerdictUnsettled:
			s.Trouble++
		}
		if r.stopped {
			s.Stopped++
		}
		if r.activity != "" && r.activity != diag.ActivityUnknown {
			if s.Active == nil {
				s.Active = new(int)
			}
			if r.activity == diag.ActivityActive {
				*s.Active++
			}
		}
		if !r.late() && (r.CommitsRefused || r.Behind == nil && (r.Lag == nil || *r.Lag != 0)) {
			*s.Undated++
		}
		if r.late() {
			if s.Oldest == nil {
				s.Oldest = &boardOldest{r.Name, r.Behind.Age(), r.Behind.Open}
			}
			s.Late++
			if r.Class == diag.ClassEasing {
				s.LateEasing++
			}
			if r.Level != nil && slices.Index(levels, r.Level.State) > slices.Index(levels, s.Level) {
				s.Level = r.Level.State
			}
		}
		if r.Verdict == diag.VerdictRetention && !r.CommitsRefused {
			s.Retention++
		}
		s.Lag, s.Read, s.Produced = addKnown(s.Lag, r.Lag), addKnown(s.Read, r.Read), addKnown(s.Produced, r.Produced)
		reads.join(r.reads)
		made.join(r.made)
		if r.Lag != nil && *r.Lag > 0 && (s.Most == nil || *r.Lag > s.Most.Lag) {
			s.Most = &boardMost{r.Name, *r.Lag}
		}
		if r.Members != nil && *r.Members == 0 && r.Coordination != diag.CoordManual {
			if s.NoMember.Count == 0 {
				s.NoMember.Name = r.Name
			}
			s.NoMember.Count++
			s.NoMember.Waiting = s.NoMember.Waiting || orZero(r.Lag) > 0
		}
		if r.Restless {
			s.Restless++
			if r.late() {
				s.RestlessLate++
			}
		}
	}
	s.ReadBytes, s.ReadBytesPartial = reads.known(s.Read)
	s.ProducedBytes, s.ProducedBytesPartial = made.known(s.Produced)
	return s
}

// boardRoot is what both answers of the board say of the reading.
type boardRoot struct {
	At   int64 `json:"at"`
	Live bool  `json:"live"`
	// ReadAt, Now, OffsetsAt, OffsetsPending, Refused, Counts: see the list of the groups.
	ReadAt         int64 `json:"read_at,omitempty"`
	Now            int64 `json:"now,omitempty"`
	OffsetsAt      int64 `json:"offsets_at,omitempty"`
	OffsetsPending bool  `json:"offsets_pending,omitempty"`
	Refused        int   `json:"refused,omitempty"`
	// GroupsPartial says that a coordinator did not answer: some groups are missing, and Total is a floor.
	GroupsPartial bool        `json:"groups_partial,omitempty"`
	Counts        groupCounts `json:"counts"`
	Total         int         `json:"total"`
}

type boardOut struct {
	boardRoot
	Summary boardSummary `json:"summary"`
	Axes    boardAxes    `json:"axes"`
	Rows    []boardRow   `json:"rows"`
	*BoardValues
}

// boardCellsOut is the answer with cols: the same rows in the same order, as what was measured of them over the window.
type boardCellsOut struct {
	boardRoot
	// From is the start of the window, Unix seconds; Step the seconds of a column.
	From  int64        `json:"from"`
	Step  float64      `json:"step"`
	Cols  int          `json:"cols"`
	Cells []boardCells `json:"cells"`
}

// boardCells cuts one group into columns, null where one has no measure.
type boardCells struct {
	Name string `json:"name"`
	// Behind is the age of the oldest unread message, seconds.
	Behind []*float64 `json:"behind"`
	Lag    []*float64 `json:"lag,omitempty"`
	Read   []*float64 `json:"read,omitempty"`
}

const (
	// boardLagCells is how many of the first rows carry their lag over the window.
	boardLagCells = 16
	// boardReadMax is how many groups at most carry what they read over the window: a series per topic of each is read.
	boardReadMax = 48
)

func (h *handlers) groupsBoard(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	v, ok := h.resolve(w, r, c)
	if !ok {
		return
	}
	cols, err := api.IntParam(r, "cols", 0, 1, gridMaxCols) // 0: the rows
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	by, err := choiceParam(r, "by", "host", "subnet", "broker", "topic", "size")
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	var key string
	var offAt int64
	kept := v.Live && cols == 0
	if kept {
		offAt = offsetsAtOf(v)
		key = "board?" + r.URL.Query().Encode()
		if got, ok := c.topoMemo.get(key, v.Topology, offAt); ok {
			out := got.(boardOut)
			out.Now = nowIfLive(c, v)
			api.WriteJSON(w, http.StatusOK, out)
			return
		}
	}
	rows, ok := h.groupRows(w, r, c, v)
	if !ok {
		return
	}
	list := boardRows(rows.items)
	root := boardRoot{At: v.At, Live: v.Live, ReadAt: c.readAtOf(r.Context(), v), Now: nowIfLive(c, v), OffsetsAt: rows.offsetsAt, OffsetsPending: rows.offsetsPending,
		Refused: rows.refused, GroupsPartial: rows.in.GroupsMissing, Counts: rows.counts, Total: len(list)}
	if cols > 0 {
		h.boardCells(w, r, c, root, list, rows.items, cols, by)
		return
	}
	whole, ok := h.boardWhole(w, r, c, v, offAt, rows)
	if !ok {
		return
	}
	all := boardRows(whole.items)
	axes, err := h.boardAxesOf(r.Context(), c, v, offAt, all, whole.in)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	// A time counts from the reading of the offsets the catch-up rests on.
	base := cmp.Or(rows.offsetsAt, root.Now)
	for i := range list {
		list[i].LateHosts = axes.hosts[list[i].Name]
		if v.Live && base > 0 && list[i].eta > 0 {
			list[i].DrainsAt = base + list[i].eta
		}
	}
	// The figures and the counts of the axes are those of the object that reduces the board, when there is one: they are read under
	// its name.
	scope, reduced, ok := h.boardScope(w, r, c, v, list, all)
	if !ok {
		return
	}
	out := boardOut{boardRoot: root, Summary: boardSummaryOf(scope), Axes: axes.axes, Rows: list}
	if !v.Live { // the size of the messages is that of now
		out.Summary.ReadBytes, out.Summary.ProducedBytes = nil, nil
	}
	if reduced {
		own := make(map[string]bool, len(scope))
		for i := range scope {
			own[scope[i].Name] = true
		}
		out.Axes, _ = groupAxes(v.Topology, whole.in.Lags, axes.late, v.Live, axes.positions, own)
	}
	if by != "" && by != "size" {
		in := axisInput{topo: v.Topology, lines: whole.in.Lags, rates: whole.in.Rates, rateUnknown: whole.in.RateUnknown, live: v.Live,
			positions: axes.positions, late: axes.late, manual: map[string]bool{}}
		for i := range list {
			in.kept = append(in.kept, list[i].Name)
			in.manual[list[i].Name] = list[i].Coordination == diag.CoordManual
		}
		out.BoardValues = axisValuesOf(by, in)
	}
	if kept {
		c.topoMemo.put(key, v.Topology, offAt, out)
	}
	api.WriteJSON(w, http.StatusOK, out)
}

// boardCells answers the rows over a window: the age of each, the lag of the first ones and, with by=size and few enough
// groups, what each reads.
func (h *handlers) boardCells(w http.ResponseWriter, r *http.Request, c *Cluster, root boardRoot, list []boardRow, items []groupOut, cols int, by string) {
	fromMs, toMs, ok := h.window(w, r, 24*3600*1000)
	if !ok {
		return
	}
	from, to := fromMs/1000, toMs/1000
	if to <= from {
		h.s.Fail(w, r, api.BadRequest("the window must last a second at least"))
		return
	}
	names := make([]string, len(list))
	for i := range list {
		names[i] = list[i].Name
	}
	past := r.URL.Query().Get("at") != ""
	behind, err := h.boardSeries(r.Context(), c, collector.KindGroupBehind, names, from, to, past, cols)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	lag, err := h.boardSeries(r.Context(), c, collector.KindGroupTotal, names[:min(len(names), boardLagCells)], from, to, past, cols)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	var read map[string][]*float64
	if by == "size" && len(list) <= boardReadMax {
		var pairs []string
		for i := range items {
			for _, topic := range items[i].Topics {
				pairs = append(pairs, items[i].Name+"|"+topic)
			}
		}
		of, err := h.boardSeries(r.Context(), c, collector.KindGroupCommit, pairs, from, to, past, cols)
		if err != nil {
			h.s.Fail(w, r, err)
			return
		}
		read = map[string][]*float64{}
		for i := range items {
			sum := make([]*float64, cols)
			for _, topic := range items[i].Topics {
				for col, v := range of[items[i].Name+"|"+topic] {
					sum[col] = addKnown(sum[col], v)
				}
			}
			read[items[i].Name] = sum
		}
	}
	out := boardCellsOut{boardRoot: root, From: from, Step: float64(to-from) / float64(cols), Cols: cols, Cells: make([]boardCells, len(names))}
	for i, name := range names {
		out.Cells[i] = boardCells{Name: name, Behind: behind[name], Lag: lag[name], Read: read[name]}
	}
	api.WriteJSON(w, http.StatusOK, out)
}

// boardSeries cuts the series of 5 min of each key into the columns of the window, as the grid does; every key has its
// columns, null without a measure. The keys are read by lots, of which the columns alone are kept: the points of all the
// groups of a large cluster over a month would not be held at once.
func (h *handlers) boardSeries(ctx context.Context, c *Cluster, kind string, keys []string, from, to int64, past bool, cols int) (map[string][]*float64, error) {
	step, counter := int64(collector.StepAgg), curveKinds[kind]
	start := from
	if counter { // a speed rests on the point before it
		start -= step
	}
	end := frozenEnd(to, step, past, h.reg.clk.Now())
	curve := h.curveCutter(ctx, c, kind, collector.StepAgg, past)
	out := make(map[string][]*float64, len(keys))
	for lot := range slices.Chunk(keys, gridMaxKeys) {
		blocks, err := c.coll.SeriesOf(ctx, kind, lot, collector.StepAgg, start, to)
		if err != nil {
			return nil, err
		}
		for _, key := range lot {
			var pts []series.Point
			if b, ok := blocks[key]; ok {
				pts = b.Points(start, end)
			}
			points, covers, err := curve(key, pts)
			if err != nil {
				return nil, err
			}
			out[key] = gridCellsOver(points, covers, from, to, cols, foldOf(kind, key))
		}
	}
	return out, nil
}

// boardAxesOf counts the axes of the reading, once for all the filters. Live, the late partitions are read for the late
// groups alone, with their pace over the last minutes, as the page of a group reads them.
func (h *handlers) boardAxesOf(ctx context.Context, c *Cluster, v *view, offAt int64, all []boardRow, in diag.Input) (boardAxesOf, error) {
	if v.Live {
		if got, ok := c.topoMemo.get(boardAxesKey, v.Topology, offAt); ok {
			return got.(boardAxesOf), nil
		}
	}
	late := map[string]bool{}
	positions := map[string][]axisPosition{}
	behind, written := c.behindOf(v), v.partitionRate()
	for i := range all {
		if !all[i].late() {
			continue
		}
		late[all[i].Name] = true
		g := v.Topology.Group(all[i].Name)
		if !v.Live || g == nil || g.Type == "share" {
			continue
		}
		read := h.positionsOf(ctx, c, v, g, ownerOf(g), "")
		list := make([]axisPosition, len(read))
		for j, po := range read {
			list[j] = axisPosition{Topic: po.Topic, Partition: po.Partition, Member: po.Member, Read: po.Rate, LagUnknown: po.Lag == nil}
			if po.Lag != nil && *po.Lag > 0 {
				list[j].Lag = *po.Lag
				list[j].Age, _ = behind(g.Name, po.Topic, po.Partition)
			}
			// A group that nobody reads reads 0, whatever its commits did in the last minutes, as its line does.
			switch {
			case g.Undescribed:
				list[j].Read = nil
			case !diag.GroupReads(g, in.Manual):
				list[j].Read = new(float64)
			}
			if rate, ok := written(po.Topic, po.Partition); ok {
				list[j].Produced = &rate
			}
		}
		positions[g.Name] = list
	}
	out := boardAxesOf{late: late, positions: positions}
	out.axes, out.hosts = groupAxes(v.Topology, in.Lags, late, v.Live, positions, nil)
	if v.Live {
		c.topoMemo.put(boardAxesKey, v.Topology, offAt, out)
	}
	return out, nil
}

// boardWhole gives the rows without any filter: those of the request when it has none, else those kept for the reading, else
// read again.
func (h *handlers) boardWhole(w http.ResponseWriter, r *http.Request, c *Cluster, v *view, offAt int64, rows groupRowsOut) (groupRowsOut, bool) {
	q := r.URL.Query()
	q.Del("at")
	q.Del("by") // not a filter: it adds the values of an axis to the same rows
	if len(q) > 0 {
		return h.wholeRows(w, r, c, v, offAt)
	}
	if v.Live {
		c.topoMemo.put(boardWholeKey, v.Topology, offAt, rows)
	}
	return rows, true
}

// boardObjects are the filters that name another object (what the groups read, where they run, whose they are): the screen is reduced to
// it, where the others narrow the list itself.
var boardObjects = []string{"broker", "topic", "topic_family", "host", "net", "coordinator", "family", "team"}

// boardScope gives the rows of the object that reduces the board, all of them without one; reduced says whether there is one. `list`
// are those of the request: they are the object's own when nothing else filters.
func (h *handlers) boardScope(w http.ResponseWriter, r *http.Request, c *Cluster, v *view, list, all []boardRow) (rows []boardRow, reduced, ok bool) {
	object, others := url.Values{}, r.URL.Query()
	others.Del("at")
	others.Del("by") // not a filter
	for _, k := range boardObjects {
		if others.Get(k) != "" {
			object[k] = others[k]
		}
		others.Del(k)
	}
	if len(object) == 0 {
		return all, false, true
	}
	if len(others) == 0 {
		return list, true, true
	}
	only := r.Clone(r.Context())
	only.URL.RawQuery = object.Encode()
	got, ok := h.groupRows(w, only, c, v)
	return boardRows(got.items), true, ok
}

// wholeRows gives the rows without any filter to a request whose own parameters are not those of the board: those kept
// for the reading, else read with none, then kept.
func (h *handlers) wholeRows(w http.ResponseWriter, r *http.Request, c *Cluster, v *view, offAt int64) (groupRowsOut, bool) {
	if v.Live {
		if got, ok := c.topoMemo.get(boardWholeKey, v.Topology, offAt); ok {
			return got.(groupRowsOut), true
		}
	}
	bare := r.Clone(r.Context())
	bare.URL.RawQuery = ""
	rows, ok := h.groupRows(w, bare, c, v)
	if ok && v.Live {
		c.topoMemo.put(boardWholeKey, v.Topology, offAt, rows)
	}
	return rows, ok
}

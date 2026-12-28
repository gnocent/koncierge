package clusters

import (
	"context"
	"sort"
	"time"

	"koncierge/internal/dashboard"
	"koncierge/internal/diag"
	"koncierge/internal/model"
)

// threadReader is one reader of the thread: a consumer group, its reading and its lag.
type threadReader struct {
	Name   string    `json:"name"`
	State  string    `json:"state"`
	Read   FlowCurve `json:"read"`
	Lag    FlowCurve `json:"lag"`
	LagNow int64     `json:"lag_now"`
	// LagUnknown says that the lag of the group was not read (a share group): LagNow of 0 is then not a lag.
	LagUnknown bool `json:"lag_unknown,omitempty"`
}

// threadAnswer is the answer of a block of the form thread.
type threadAnswer struct {
	From     int64          `json:"from"`
	Step     float64        `json:"step"`
	Produced FlowCurve      `json:"produced"`
	Readers  []threadReader `json:"readers"`
	More     int            `json:"more"`
	Lost     bool           `json:"lost"`
	Topics   int            `json:"topics"`
	// MeanSize: see dataObject.
	MeanSize *float64 `json:"mean_size,omitempty"`
}

// threadReaders is the most readers a thread draws.
const threadReaders = 3

// threadCols is the columns of the curves by window: the series of a topic and of a group have a step of 300 s.
var threadCols = map[string]int{"1h": 12, "6h": 72, "24h": 96, "72h": 144, "7d": 168}

// threadData answers a block of the form thread: for a topic, what it receives, then what its (at most three) busiest-lagging groups
// read, with their lag; for a group, what the topics it reads produce, and the group alone as reader. Without collection, an empty and valid answer; a topic or a group that has gone is lost.
func (h *handlers) threadData(ctx context.Context, c *Cluster, b dashboard.Block, see bool, out blockData) (blockData, error) {
	ans := &threadAnswer{Readers: []threadReader{}}
	out.Thread = ans
	cols := threadCols[b.Window]
	isGroup := b.Object == dashboard.ObjGroup
	if c.coll == nil || (b.Object != dashboard.ObjTopic && !isGroup) || len(b.Select.Names) == 0 || cols == 0 {
		return out, nil
	}
	snap := c.coll.Latest()
	if snap.Topology == nil {
		return out, nil
	}
	name := b.Select.Names[0]
	q := diag.FlowQuery{Topics: []string{name}, Series: true}
	if isGroup {
		q = diag.FlowQuery{Group: name, Series: true}
	}
	if (!isGroup && snap.Topology.Topic(name) == nil) || (isGroup && snap.Topology.Group(name) == nil) {
		ans.Lost = true
		return out, nil
	}
	in, err := c.input(ctx, &view{Live: true, At: snap.Topology.At, Topology: snap.Topology, Snapshot: snap})
	if err != nil {
		return out, err
	}
	f := diag.BuildFlow(in, model.NewFamilies(c.Cfg.Families), q)
	to := h.reg.clk.Now().Unix() / 300 * 300
	span := int64(dashboard.WindowLen(b.Window) / time.Second)
	cur, err := c.flowSeries(ctx, f, seriesWindow{from: to - span, to: to, cols: cols})
	if err != nil {
		return out, err
	}
	if cur == nil {
		return out, nil
	}
	ans.From, ans.Step = cur.From, cur.Step
	if isGroup {
		ans.Topics = f.TopicsTotal
		for _, g := range f.Groups {
			if g.Name != name {
				continue
			}
			ans.Produced = cur.Intake[g.ID]
			ans.Readers = append(ans.Readers, readerOf(g, cur))
		}
		return out, nil
	}
	ans.Produced = cur.Produced["t:"+name]
	for _, g := range f.Groups {
		if g.Kind != diag.NodeGroup { // the groups beyond the bound are folded in a node "others:groups": not a reader
			continue
		}
		ans.Readers = append(ans.Readers, readerOf(g, cur))
	}
	sort.SliceStable(ans.Readers, func(i, j int) bool {
		a, z := ans.Readers[i], ans.Readers[j]
		if a.LagNow != z.LagNow {
			return a.LagNow > z.LagNow
		}
		return a.Name < z.Name
	})
	ans.More = max(f.GroupsTotal-min(len(ans.Readers), threadReaders), 0)
	if len(ans.Readers) > threadReaders {
		ans.Readers = ans.Readers[:threadReaders]
	}
	return out, nil
}

// readerOf is the reader that a group node of the flow makes, with its curves.
func readerOf(g diag.FlowNode, cur *flowCurves) threadReader {
	r := threadReader{Name: g.Name, State: g.GroupState, Read: cur.Read[g.ID], Lag: cur.Lag[g.ID], LagUnknown: g.LagUnknown}
	if !g.LagUnknown {
		r.LagNow = g.Lag
	}
	return r
}

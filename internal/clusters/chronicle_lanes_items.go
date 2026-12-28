package clusters

// The alerts and the operations of the lanes.

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"koncierge/internal/alerts"
	"koncierge/internal/chronicle"
	"koncierge/internal/operations"
	"koncierge/internal/store"
)

// lanesBefore is how far before the period a root is looked for: an alert of the period may follow it.
const lanesBefore = 60 * 60 * 1000

type lanesFollows struct {
	Episode int64  `json:"episode"`
	How     string `json:"how"`
}

type lanesAlert struct {
	ID       int64            `json:"id"`
	Alert    string           `json:"alert"`
	Kind     string           `json:"kind"`
	Severity string           `json:"severity"`
	Object   chronicle.Object `json:"object"`
	Objects  []string         `json:"objects,omitempty"`
	From     int64            `json:"from"`
	To       int64            `json:"to,omitempty"`
	Notified int64            `json:"notified,omitempty"`
	Channels []string         `json:"channels,omitempty"`
	TakenBy  string           `json:"taken_by,omitempty"`
	Taken    int64            `json:"taken,omitempty"`
	Follows  *lanesFollows    `json:"follows,omitempty"`
}

type lanesOperation struct {
	ID      string      `json:"id"`
	Source  string      `json:"source"` // declared, job or seen
	Kind    string      `json:"kind,omitempty"`
	State   string      `json:"state"`
	From    int64       `json:"from"`
	To      int64       `json:"to,omitempty"`
	By      string      `json:"by,omitempty"`
	Brokers []int32     `json:"brokers"`
	Units   []lanesUnit `json:"units,omitempty"`
}

type lanesUnit struct {
	Unit   string `json:"unit"`
	State  string `json:"state"`
	Down   int64  `json:"down,omitempty"`
	Back   int64  `json:"back,omitempty"`
	Synced int64  `json:"synced,omitempty"`
}

// lanesAlerts are the episodes that meet [from, to), oldest first, each with the root it follows. episodes are those of a
// wider span, to choose the roots from.
func (h *handlers) lanesAlerts(ctx context.Context, c *Cluster, from, to int64, episodes []store.Episode) ([]lanesAlert, error) {
	var kept []store.Episode
	var ids []int64
	for _, e := range episodes {
		if e.Opened < to && (e.Closed == 0 || e.Closed > from) {
			kept = append(kept, e)
			ids = append(ids, e.ID)
		}
	}
	slices.Reverse(kept) // they come newest first
	sent, err := h.channelsOf(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := []lanesAlert{}
	for _, e := range kept {
		a := lanesAlert{ID: e.ID, Alert: e.Alert, Kind: e.Kind, Severity: e.Severity, Object: episodeObjectOf(c, e), Objects: e.Items,
			From: e.Opened, To: e.Closed, Notified: e.Notified, Channels: sent[e.ID], TakenBy: e.TakenBy, Taken: e.Taken}
		if root, how := alerts.Follow(e, episodes); root != 0 {
			a.Follows = &lanesFollows{Episode: root, How: how}
		}
		out = append(out, a)
	}
	return out, nil
}

// channelsOf gives the channels that received each episode.
func (h *handlers) channelsOf(ctx context.Context, ids []int64) (map[int64][]string, error) {
	out := map[int64][]string{}
	if len(ids) == 0 {
		return out, nil
	}
	got, err := h.s.Store().Deliveries(ctx, ids)
	if err != nil {
		return nil, err
	}
	for id, list := range got {
		for _, d := range list {
			if d.Sent > 0 {
				out[id] = append(out[id], d.Channel)
			}
		}
		slices.Sort(out[id])
	}
	return out, nil
}

// lanesOperations are the declared operations, the jobs of Koncierge and the restarts seen outside any operation.
func (h *handlers) lanesOperations(ctx context.Context, c *Cluster, from, to int64) ([]lanesOperation, bool, error) {
	st := h.s.Store()
	out := []lanesOperation{}
	ops, err := st.Operations(ctx, c.Cfg.ID, from, to)
	if err != nil {
		return nil, false, err
	}
	for _, op := range ops {
		var scope operations.Scope
		_ = json.Unmarshal(op.Scope, &scope)
		o := lanesOperation{ID: fmt.Sprintf("d%d", op.ID), Source: "declared", Kind: op.Kind, State: "programmed", From: op.Start, To: op.End,
			By: op.Author, Brokers: append([]int32{}, scope.Brokers...)}
		switch {
		case op.EndedBy == store.OperationEndedByCancelled:
			o.State = "cancelled"
		case op.Ended > 0:
			o.State, o.To = "ended", op.Ended
		case op.Started > 0:
			o.State, o.To = "running", 0
		}
		if op.Started > 0 {
			o.From = op.Started
		}
		units, err := st.OperationUnits(ctx, op.ID)
		if err != nil {
			return nil, false, err
		}
		for _, u := range units {
			o.Units = append(o.Units, lanesUnit{Unit: u.Unit, State: u.State, Down: u.Down, Back: u.Back, Synced: u.Synced})
		}
		out = append(out, o)
	}
	jobs, err := st.MoveJobsNear(ctx, c.Cfg.ID, from, to-1)
	if err != nil {
		return nil, false, err
	}
	for _, j := range jobs {
		out = append(out, lanesOperation{ID: fmt.Sprintf("j%d", j.ID), Source: "job", Kind: j.Kind, State: j.State, From: j.Created, To: j.Ended,
			By: j.Actor, Brokers: append([]int32{}, j.Brokers...)})
	}
	seen, err := st.SeenRestarts(ctx, c.Cfg.ID, from, to)
	if err != nil {
		return nil, false, err
	}
	for _, r := range seen {
		if !operations.HeldByOperation(ops, r.Broker, r.Down, r.Back) {
			out = append(out, lanesOperation{ID: fmt.Sprintf("s%d-%d", r.Broker, r.Down), Source: "seen", State: r.State, From: r.Down, To: r.Back,
				Brokers: []int32{r.Broker}})
		}
	}
	slices.SortStableFunc(out, func(a, b lanesOperation) int { return int(a.From - b.From) })
	return out, len(jobs) >= 200, nil
}

package clusters

import (
	"cmp"
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"strings"

	"koncierge/internal/api"
	"koncierge/internal/connect"
)

// connector.offsets: the offsets that a source keeps at Connect (its position in the system it reads), read, changed or erased
// while the connector is stopped. A sink has its positions in its consumer group: the gesture of the group changes them.

// sourceOffsetBody is one partition of a source to change: Offset null erases it.
type sourceOffsetBody struct {
	Partition map[string]any `json:"partition"`
	Offset    map[string]any `json:"offset"`
}

// offsetsView is the offsets of a source as a plan shows them, before and after.
type offsetsView struct {
	Connect   string               `json:"connect"`
	Connector string               `json:"connector"`
	State     string               `json:"state"`
	Offsets   []connectOffsetEntry `json:"offsets"`
}

// offsetsResult is what the execution answers: the offsets read again, and whether Connect changed only what it keeps itself.
type offsetsResult struct {
	offsetsView
	FrameworkOnly bool `json:"framework_only,omitempty"`
}

func entriesOf(offsets []connect.Offset) []connectOffsetEntry {
	out := make([]connectOffsetEntry, len(offsets))
	for i, o := range offsets {
		out[i] = connectOffsetEntry{Partition: o.Partition, Offset: o.Offset}
	}
	// Connect does not promise an order, and a plan holds for what it shows.
	key := func(e connectOffsetEntry) string { b, _ := json.Marshal(e.Partition); return string(b) }
	slices.SortFunc(out, func(a, b connectOffsetEntry) int { return cmp.Compare(key(a), key(b)) })
	return out
}

// afterAlter gives the entries that remain once the edits are made: a partition that is named takes its new offset, or is erased
// by a null one; one that is not named stays.
func afterAlter(before []connectOffsetEntry, edits []sourceOffsetBody) []connectOffsetEntry {
	out := slices.Clone(before)
	for _, e := range edits {
		at := slices.IndexFunc(out, func(o connectOffsetEntry) bool { return reflect.DeepEqual(o.Partition, e.Partition) })
		switch {
		case e.Offset == nil && at >= 0:
			out = slices.Delete(out, at, at+1)
		case e.Offset != nil && at >= 0:
			out[at].Offset = e.Offset
		case e.Offset != nil:
			out = append(out, connectOffsetEntry{Partition: e.Partition, Offset: e.Offset})
		}
	}
	return out
}

func planConnectorOffsets(ctx context.Context, c *Cluster, b actionBody) (*prepared, error) {
	cc, err := connectFor(c, b)
	if err != nil {
		return nil, err
	}
	switch {
	case b.ResetOffsets && len(b.SourceOffsets) > 0:
		return nil, api.BadRequest("reset_offsets and source_offsets are two ways: send one")
	case !b.ResetOffsets && len(b.SourceOffsets) == 0:
		return nil, api.BadRequest("reset_offsets, or source_offsets with the partitions to change, is required")
	}
	for _, e := range b.SourceOffsets {
		if len(e.Partition) == 0 {
			return nil, api.BadRequest("source_offsets: each entry names its partition")
		}
	}
	// The state and the offsets are read from Connect, not from the last reading: they are too old to change anything.
	cn, err := cc.client.Connector(ctx, b.Connector)
	if err != nil {
		return nil, connectError(err)
	}
	p := &prepared{plan: planOut{Target: b.Connect + "/" + b.Connector, Destructive: b.ResetOffsets, Confirm: ""}, quiet: true}
	if b.ResetOffsets {
		p.plan.Confirm = b.Connector
	}
	view := offsetsView{Connect: b.Connect, Connector: b.Connector, State: cn.State, Offsets: []connectOffsetEntry{}}
	gates := gatesOf(cc.snapshot().info.Version)
	var live []connect.Offset
	switch {
	case cn.Type != connect.Source:
		p.plan.Blockers = append(p.plan.Blockers, note{Code: "not_source", Detail: cn.Group()})
	case !gates.OffsetsWrite:
		p.plan.Blockers = append(p.plan.Blockers, note{Code: "unsupported"})
	default:
		if live, err = cc.client.SourceOffsets(ctx, b.Connector); err != nil {
			if connect.Unsupported(err) {
				p.plan.Blockers = append(p.plan.Blockers, note{Code: "unsupported"})
			} else {
				return nil, connectError(err)
			}
		}
		if cn.State != connect.Stopped {
			p.plan.Blockers = append(p.plan.Blockers, note{Code: "not_stopped", Detail: cn.State})
		}
	}
	view.Offsets = entriesOf(live)
	after := view
	if b.ResetOffsets {
		after.Offsets = []connectOffsetEntry{}
	} else {
		after.Offsets = afterAlter(view.Offsets, b.SourceOffsets)
	}
	if !b.ResetOffsets {
		// An offset has the shape that its plugin wrote: the keys of the one before. A new one is held to the keys of the others.
		for _, e := range b.SourceOffsets {
			if e.Offset == nil || len(view.Offsets) == 0 {
				continue
			}
			ref := view.Offsets[0].Offset
			if at := slices.IndexFunc(view.Offsets, func(o connectOffsetEntry) bool { return reflect.DeepEqual(o.Partition, e.Partition) }); at >= 0 {
				ref = view.Offsets[at].Offset
			}
			if !sameKeys(ref, e.Offset) {
				bad, _ := json.Marshal(e.Partition)
				p.plan.Blockers = append(p.plan.Blockers, note{Code: "offset_shape", Detail: string(bad)})
			}
		}
	}
	p.plan.Before, p.plan.After, p.basis = view, after, view
	if len(p.plan.Blockers) == 0 && reflect.DeepEqual(view.Offsets, after.Offsets) {
		p.plan.Blockers = append(p.plan.Blockers, note{Code: "no_change"})
	}
	if b.ResetOffsets {
		// The connector starts again where its configuration says, which for a source that reads a database is often from the first row.
		p.plan.Warnings = append(p.plan.Warnings, note{Code: "offsets_reset"})
		if mode := snapshotMode(cn); mode != "" {
			p.plan.Warnings = append(p.plan.Warnings, note{Code: "reset_snapshot", Detail: mode})
		}
	}
	p.run = func(ctx context.Context) (any, error) {
		var out connect.Outcome
		var err error
		if b.ResetOffsets {
			out, err = cc.client.ResetOffsets(ctx, b.Connector)
		} else {
			edits := make([]connect.Offset, len(b.SourceOffsets))
			for i, e := range b.SourceOffsets {
				edits[i] = connect.Offset{Partition: e.Partition, Offset: e.Offset}
			}
			out, err = cc.client.AlterOffsets(ctx, b.Connector, edits)
		}
		if err != nil && !connect.StateUnknown(err) {
			return nil, err
		}
		res := offsetsResult{offsetsView: offsetsView{Connect: b.Connect, Connector: b.Connector, State: connect.Stopped, Offsets: []connectOffsetEntry{}}, FrameworkOnly: out.FrameworkOnly}
		rctx, cancel := context.WithTimeout(ctx, connectSettle)
		defer cancel()
		if read, rerr := cc.client.SourceOffsets(rctx, b.Connector); rerr == nil {
			res.Offsets = entriesOf(read)
			cc.keepOffsets(b.Connector, read, c.clk.Now().UnixMilli())
		} else if err == nil {
			return nil, nil // written, and not read again: the audit trail has what was asked
		}
		return res, err
	}
	return p, nil
}

// snapshotMode says that a connector will take a snapshot of what it reads when it starts without offsets, and how its configuration
// calls it: Debezium takes one by default ("initial"), and the modes that start with one are said.
func snapshotMode(cn connect.Connector) string {
	mode := cn.Config["snapshot.mode"]
	if mode == "" && strings.Contains(strings.ToLower(cn.Class), "debezium") {
		mode = "initial"
	}
	switch mode {
	case "initial", "always", "initial_only", "when_needed", "full":
		return mode
	}
	return ""
}

// keepOffsets puts offsets that were just read into the last reading, so that the screens do not show those of up to five minutes ago.
func (cc *connectCluster) keepOffsets(name string, items []connect.Offset, at int64) {
	cc.mu.Lock()
	defer cc.mu.Unlock()
	next := make(map[string]sourceOffsets, len(cc.last.offsets)+1)
	for k, v := range cc.last.offsets {
		next[k] = v
	}
	next[name] = sourceOffsets{items: items, at: at, tryAt: at}
	cc.last.offsets = next
}

// sameKeys says that two offsets have the same keys, whatever their values.
func sameKeys(a, b map[string]any) bool {
	if len(a) != len(b) {
		return false
	}
	for k := range a {
		if _, ok := b[k]; !ok {
			return false
		}
	}
	return true
}

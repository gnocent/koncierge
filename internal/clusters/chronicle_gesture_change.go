package clusters

// One gesture of the journal opened: what it changed, before and after, read from the entry and, for the leaders and the
// replicas, from the history.

import (
	"cmp"
	"encoding/json"
	"slices"
	"strconv"
	"strings"

	"koncierge/internal/connect"
	"koncierge/internal/offsets"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// Subjects of a change.
const (
	changeLeaders    = "leaders"
	changePartitions = "partitions"
	changeConfig     = "config"
	changeOffsets    = "offsets"
	changeReplicas   = "replicas"
	changeRights     = "rights"
)

// gestureColumns is how many columns of a change are told.
const gestureColumns = 12

type gestureColumn struct {
	Name   string  `json:"name"`
	Before *string `json:"before"` // null: none, or not known
	After  *string `json:"after"`
	Hit    bool    `json:"hit"` // it changed
}

type gestureChange struct {
	Of      string          `json:"of"`
	Columns []gestureColumn `json:"columns"`
	Rest    int             `json:"rest,omitempty"`
}

func column(name string, before, after *string) gestureColumn {
	hit := (before == nil) != (after == nil) || before != nil && *before != *after
	return gestureColumn{Name: name, Before: before, After: after, Hit: hit}
}

// settingColumn is the column of a setting, its secrets hidden on both sides whatever the entry holds.
func settingColumn(key string, before, after *string, secret bool) gestureColumn {
	hide := func(v *string) *string {
		if v == nil || *v == "" {
			return v
		}
		out := connect.Masked
		if !secret {
			out = connect.MaskSettings(map[string]string{key: *v}, nil)[key]
		}
		return &out
	}
	c := column(key, before, after) // told from the values as they are: two secrets that differ still changed
	c.Before, c.After = hide(before), hide(after)
	return c
}

// cutColumns keeps the columns that changed first, gestureColumns at most.
func cutColumns(of string, cols []gestureColumn) *gestureChange {
	if len(cols) == 0 {
		return nil
	}
	slices.SortStableFunc(cols, func(a, b gestureColumn) int {
		switch {
		case a.Hit == b.Hit:
			return 0
		case a.Hit:
			return -1
		}
		return 1
	})
	out := &gestureChange{Of: of, Columns: cols}
	if len(cols) > gestureColumns {
		out.Columns, out.Rest = cols[:gestureColumns], len(cols)-gestureColumns
	}
	return out
}

func text(v string) *string { return &v }

// entryChange reads the before and the after that the entry of an action keeps; nil when its form is not one of those read.
func entryChange(e store.AuditEntry) *gestureChange {
	kind := store.AuditActionKind(e.Action)
	var d struct {
		Before  json.RawMessage  `json:"before"`
		After   json.RawMessage  `json:"after"`
		Changes []offsets.Change `json:"changes"`
	}
	if json.Unmarshal(e.Details, &d) != nil {
		return nil
	}
	// A write that failed part of the way shows what was written only.
	if wrote := wroteGroups(e); strings.HasPrefix(e.Action, "action.failed.") && len(wrote) > 0 {
		d.Changes = slices.DeleteFunc(d.Changes, func(c offsets.Change) bool { return !slices.Contains(wrote, c.Group) })
	}
	var cols []gestureColumn
	switch {
	case kind == actTopicConfig:
		var moves []struct {
			Key     string  `json:"key"`
			Before  string  `json:"before"`
			After   *string `json:"after"`
			Becomes *struct {
				Value string `json:"value"`
			} `json:"becomes"`
		}
		if json.Unmarshal(d.Before, &moves) != nil {
			return nil
		}
		for _, m := range moves {
			after := m.After
			if after == nil && m.Becomes != nil {
				after = &m.Becomes.Value // the override removed: what the broker gives
			}
			cols = append(cols, settingColumn(m.Key, &m.Before, after, false))
		}
		return cutColumns(changeConfig, cols)
	case kind == actConnectorConfig:
		var after struct {
			Changes []connect.Change `json:"changes"`
		}
		if json.Unmarshal(d.After, &after) != nil {
			return nil
		}
		for _, c := range after.Changes {
			before, next := &c.Before, &c.After
			switch c.Kind {
			case "added":
				before = nil
			case "removed":
				next = nil
			}
			col := settingColumn(c.Key, before, next, c.Secret)
			col.Hit = true
			cols = append(cols, col)
		}
		return cutColumns(changeConfig, cols)
	case kind == actQuotaSet || kind == actQuotaDelete:
		var before, after struct {
			Values map[string]float64 `json:"values"`
		}
		if json.Unmarshal(d.Before, &before) != nil {
			return nil
		}
		if len(d.After) > 0 && json.Unmarshal(d.After, &after) != nil {
			return nil
		}
		number := func(m map[string]float64, key string) *string {
			v, ok := m[key]
			if !ok {
				return nil
			}
			return text(strconv.FormatFloat(v, 'f', -1, 64))
		}
		keys := map[string]bool{}
		for k := range before.Values {
			keys[k] = true
		}
		for k := range after.Values {
			keys[k] = true
		}
		for k := range keys {
			cols = append(cols, column(k, number(before.Values, k), number(after.Values, k)))
		}
		slices.SortFunc(cols, func(a, b gestureColumn) int { return cmp.Compare(a.Name, b.Name) })
		return cutColumns(changeConfig, cols)
	case kind == actTopicPartitions:
		var before, after struct {
			Partitions int `json:"partitions"`
		}
		if json.Unmarshal(d.Before, &before) != nil || json.Unmarshal(d.After, &after) != nil || before.Partitions == 0 {
			return nil
		}
		return cutColumns(changePartitions, []gestureColumn{column("partitions", text(strconv.Itoa(before.Partitions)), text(strconv.Itoa(after.Partitions)))})
	case strings.HasPrefix(kind, "offsets."):
		position := func(v int64) *string {
			if v == offsets.None {
				return nil
			}
			return text(strconv.FormatInt(v, 10))
		}
		for _, c := range d.Changes {
			cols = append(cols, column(c.Group+" "+c.Topic+"/"+strconv.Itoa(int(c.Partition)), position(c.Old), position(c.New)))
		}
		return cutColumns(changeOffsets, cols)
	}
	return nil
}

// movedChange compares the leaders or the replicas of the partitions that a job sent, between two states of the cluster.
func movedChange(of string, before, after *source.Topology, sent map[source.PartitionRef]bool) *gestureChange {
	value := func(p source.Partition) *string {
		if of == changeLeaders {
			return text(strconv.Itoa(int(p.Leader)))
		}
		ids := make([]string, len(p.Replicas))
		for i, r := range p.Replicas {
			ids[i] = strconv.Itoa(int(r))
		}
		return text(strings.Join(ids, ","))
	}
	was := map[source.PartitionRef]*string{}
	for ref, p := range partitionsOf(before) {
		if sent[ref] {
			was[ref] = value(p)
		}
	}
	var refs []source.PartitionRef
	now := partitionsOf(after)
	for ref := range was {
		if _, ok := now[ref]; ok {
			refs = append(refs, ref)
		}
	}
	slices.SortFunc(refs, func(a, b source.PartitionRef) int {
		return cmp.Or(cmp.Compare(a.Topic, b.Topic), cmp.Compare(a.Partition, b.Partition))
	})
	var cols []gestureColumn
	for _, ref := range refs {
		cols = append(cols, column(ref.Topic+"/"+strconv.Itoa(int(ref.Partition)), was[ref], value(now[ref])))
	}
	return cutColumns(of, cols)
}

func partitionsOf(t *source.Topology) map[source.PartitionRef]source.Partition {
	out := map[source.PartitionRef]source.Partition{}
	if t == nil {
		return out
	}
	for _, tp := range t.Topics {
		for _, p := range tp.Partitions {
			out[source.PartitionRef{Topic: tp.Name, Partition: p.ID}] = p
		}
	}
	return out
}

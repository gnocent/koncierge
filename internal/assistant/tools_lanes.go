package assistant

import (
	"cmp"
	"fmt"
	"net/url"
	"slices"
	"strconv"
)

// The lanes of the screens events and journal, without their columns: what a tool can say in words.

const (
	lanesToolAlerts     = 25
	lanesToolOperations = 15
	gestureToolItems    = 5
	gestureToolEffects  = 40
)

// chronicleLanes gives the cluster over a period: the counts of events, the gravest moment, the alerts and the operations.
// The gestures of the lanes are left to the tool audit.
func chronicleLanes(x *exec, id string, q url.Values) (any, error) {
	var out map[string]any
	if err := x.get("/clusters/"+esc(id)+"/chronicle/lanes", q, &out); err != nil {
		return nil, err
	}
	for _, k := range []string{"step_ms", "focus", "gestures", "notes"} {
		delete(out, k)
	}
	if events, ok := out["events"].(map[string]any); ok {
		kinds, _ := events["kinds"].([]any)
		for _, k := range kinds {
			if line, ok := k.(map[string]any); ok {
				delete(line, "cells")
				delete(line, "inner")
			}
		}
	}
	if moment, ok := out["moment"].(map[string]any); ok {
		delete(moment, "isr")
	}
	operations, _ := out["operations"].([]any)
	slices.Reverse(operations) // the latest first
	out["operations_total"], out["operations"] = len(operations), top(operations, lanesToolOperations)
	alerts, _ := out["alerts"].([]any)
	// The severe ones first, then those still open, then the latest.
	rank := func(v any) (int, float64) {
		m, _ := v.(map[string]any)
		n := 0
		if m["severity"] == "severe" {
			n += 2
		}
		if m["to"] == nil {
			n++
		}
		from, _ := m["from"].(float64)
		return n, from
	}
	slices.SortStableFunc(alerts, func(a, b any) int {
		na, fa := rank(a)
		nb, fb := rank(b)
		return cmp.Or(cmp.Compare(nb, na), cmp.Compare(fb, fa))
	})
	out["alerts_total"] = len(alerts)
	out["link"] = x.link("/c/"+esc(id)+"/events", nil)
	return fit(out, "alerts", top(alerts, lanesToolAlerts)), nil
}

// gestureRows gives the gestures of a cluster by account or by object, each row with its counts and its first gestures.
func gestureRows(x *exec, id, by string, q url.Values) (any, error) {
	q.Del("cluster")
	q.Del("limit")
	q.Set("by", by)
	var out map[string]any
	if err := x.get("/clusters/"+esc(id)+"/chronicle/gestures", q, &out); err != nil {
		return nil, err
	}
	delete(out, "step_ms")
	if rest, ok := out["rest"].(map[string]any); ok {
		delete(rest, "cells")
	}
	rows, _ := out["rows"].([]any)
	for _, r := range rows {
		if row, ok := r.(map[string]any); ok {
			delete(row, "cells")
			items, _ := row["items"].([]any)
			row["items"] = top(items, gestureToolItems)
		}
	}
	out["link"] = x.link("/c/"+esc(id)+"/journal", nil)
	return fit(out, "rows", rows), nil
}

// gestureRead gives one gesture of the journal of a cluster: what it changed, the events that answer it.
func gestureRead(x *exec, id string, entry int64) (any, error) {
	var out map[string]any
	if err := x.get("/clusters/"+esc(id)+"/chronicle/gestures/"+strconv.FormatInt(entry, 10), nil, &out); err != nil {
		return nil, err
	}
	out["link"] = x.link("/c/"+esc(id)+"/journal", url.Values{"entry": {fmt.Sprint(entry)}})
	effects, ok := out["effects"].([]any)
	if !ok {
		return out, nil // not read yet: absent is not none
	}
	if out["effects_total"] == nil && len(effects) > gestureToolEffects {
		out["effects_total"] = len(effects)
	}
	return fit(out, "effects", top(effects, gestureToolEffects)), nil
}

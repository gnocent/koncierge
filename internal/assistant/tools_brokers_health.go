package assistant

import (
	"encoding/json"
	"fmt"
	"net/url"
	"slices"

	"koncierge/internal/diag"
)

// What the health screens of a broker and of a machine add, read from the routes of the screens so that both say the same.

// pacedMounts bounds the file systems of a host that are told, fullest first.
const pacedMounts = 20

// neighbours is where a broker stands among the others in the last column of the last day (or of the day before at).
func (x *exec) neighbours(id string, broker int32, at url.Values) (map[string]any, error) {
	var r struct {
		From, To     int64
		Cols         int
		Scope        string
		Estimated    bool
		Written      []diag.NeighbourColumn
		Read         []diag.NeighbourColumn
		UnevenSince  int64 `json:"uneven_since"`
		UnevenBefore bool  `json:"uneven_before"`
	}
	if err := x.get(fmt.Sprintf("/clusters/%s/brokers/%d/neighbours", esc(id), broker), at, &r); err != nil {
		return nil, err
	}
	if r.Cols == 0 || len(r.Written) != r.Cols {
		return nil, fmt.Errorf("no column to compare")
	}
	out := map[string]any{"scope": r.Scope, "estimated": r.Estimated, "column_from": x.date(r.To - (r.To-r.From)/int64(r.Cols)),
		"written_bytes_per_s": r.Written[r.Cols-1]}
	if len(r.Read) == r.Cols {
		out["read_bytes_per_s"] = r.Read[r.Cols-1]
	}
	if r.UnevenSince > 0 {
		out["uneven_since"] = x.date(r.UnevenSince)
		if r.UnevenBefore {
			// The gap was there at the start of the window: it began earlier.
			out["uneven_before"] = true
		}
	}
	return out, nil
}

// pace is what the last day says of a disk; Used and TakenDay are shares, absent when not measured.
type pace struct {
	Disk       string   `json:"disk,omitempty"`
	UsedPct    *float64 `json:"used_pct,omitempty"`
	UsedAt     string   `json:"used_at,omitempty"`
	TakenDay   *float64 `json:"taken_pct_per_day,omitempty"`
	FullAtDay  string   `json:"full_at_day,omitempty"`
	FullOn     string   `json:"full_on,omitempty"`
	FullBasis  string   `json:"full_basis,omitempty"`
	OverSince  string   `json:"over_since,omitempty"`
	OverBefore bool     `json:"over_before,omitempty"`
}

// diskPace gives the disks of one broker or host, fullest first.
func (x *exec) diskPace(id, scope, name string) ([]pace, error) {
	var r struct {
		Items []struct {
			Scope      string   `json:"scope"`
			Name       string   `json:"name"`
			Item       string   `json:"item"`
			Used       *float64 `json:"used"`
			UsedAt     int64    `json:"used_at"`
			TakenDay   *float64 `json:"taken_day"`
			FullAtDay  int64    `json:"full_at_day"`
			FullOn     int64    `json:"full_on"`
			FullBasis  string   `json:"full_basis"`
			OverSince  int64    `json:"over_since"`
			OverBefore bool     `json:"over_before"`
		} `json:"items"`
	}
	if err := x.get("/clusters/"+esc(id)+"/saturation", url.Values{"all": {"true"}}, &r); err != nil {
		return nil, err
	}
	pct := func(v *float64) *float64 {
		if v == nil {
			return nil
		}
		p := *v * 100
		return sig(&p)
	}
	var out []pace
	for _, it := range r.Items {
		if it.Scope == scope && it.Name == name && it.Used != nil {
			out = append(out, pace{it.Item, pct(it.Used), x.date(it.UsedAt), pct(it.TakenDay), x.date(it.FullAtDay), x.date(it.FullOn), it.FullBasis, x.date(it.OverSince), it.OverBefore})
		}
	}
	slices.SortStableFunc(out, func(a, b pace) int {
		if *a.UsedPct > *b.UsedPct {
			return -1
		} else if *a.UsedPct < *b.UsedPct {
			return 1
		}
		return 0
	})
	return out, nil
}

// brokerChanges puts under changes what touched a broker over the period, its dates written out, within the bound of the answer.
func (x *exec) brokerChanges(ans map[string]any, id string, broker int32, period url.Values) error {
	var r map[string]any
	if err := x.get(fmt.Sprintf("/clusters/%s/brokers/%d/changes", esc(id), broker), period, &r); err != nil {
		return err
	}
	x.writeDates(r)
	list, _ := r["changes"].([]any)
	others, _ := r["neighbours"].([]any)
	delete(r, "changes")
	delete(r, "neighbours")
	delete(r, "live")
	delete(r, "at")
	if g, ok := r["groups"]; ok {
		r["consumer_groups_rebalanced_during_stops"] = g
		delete(r, "groups")
	}
	short := func(m map[string]any, key string, n int) {
		if l, ok := m[key].([]any); ok && len(l) > n {
			m[key], m[key+"_left_out"] = l[:n], len(l)-n
		}
	}
	for _, c := range list {
		if m, ok := c.(map[string]any); ok {
			short(m, "lines", 12)
			short(m, "peers", 5)
			if led, ok := m["led"].(map[string]any); ok {
				short(led, "peers", 5)
			}
		}
	}
	// The other brokers that changed or exchanged something with it.
	n, o := len(list), min(len(others), 12)
	for _, b := range others[:o] {
		if m, ok := b.(map[string]any); ok {
			short(m, "changes", 6)
		}
	}
	ans["changes"] = r
	for {
		r["list"], r["exchanged_with"] = top(list, n), top(others, o)
		delete(r, "list_left_out")
		delete(r, "exchanged_with_left_out")
		if n < len(list) {
			r["list_left_out"] = len(list) - n
		}
		if o < len(others) {
			r["exchanged_with_left_out"] = len(others) - o
		}
		if b, err := json.Marshal(ans); err != nil || len(b) <= MaxResult-256 || n == 0 && o == 0 {
			return nil
		}
		if o > 0 && (len(others) > 0 && o >= n || n == 0) {
			o = o * 3 / 4
		} else {
			n = n * 3 / 4
		}
	}
}

// writeDates replaces, at every depth, the epoch milliseconds of the dates of the changes by written dates.
func (x *exec) writeDates(v any) {
	switch v := v.(type) {
	case map[string]any:
		for k, e := range v {
			if slices.Contains([]string{"from", "to", "synced_at", "led_at", "reach_from", "pending_from"}, k) {
				if d := x.dateOfMs(e); d != nil {
					v[k] = d
					continue
				}
			}
			x.writeDates(e)
		}
	case []any:
		for _, e := range v {
			x.writeDates(e)
		}
	}
}

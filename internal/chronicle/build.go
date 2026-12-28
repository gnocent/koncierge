package chronicle

import (
	"encoding/json"
	"fmt"
	"slices"
)

// MaxItems is how many elements one chronicle gives (the newest); Build says when it cut.
const MaxItems = 200

// Item is one element of a chronicle, whatever it comes from (an event, an episode, an operation, a gesture, an annotation).
// A change that a gesture explains carries it (GestureID, Actor from the journal): one line, not two.
type Item struct {
	Source    string `json:"source"`            // "event", "gesture", "episode", "operation", "job", "annotation", "gap"
	Type      string `json:"type,omitempty"`    // the event type, or the action of a gesture
	TsLo      int64  `json:"ts_lo,omitempty"`   // 0: an instant, at Ts
	Ts        int64  `json:"ts"`                // newest bound
	Ongoing   bool   `json:"ongoing,omitempty"` // an episode, an operation or a job that has not ended: Ts is the end of the window, not its end
	Object    Object `json:"object"`
	Relation  string `json:"relation,omitempty"`
	Count     int    `json:"count,omitempty"`
	Ref       int64  `json:"ref,omitempty"` // the id of what it comes from
	GestureID int64  `json:"gesture_id,omitempty"`
	Actor     string `json:"actor,omitempty"` // of the gesture tied to it
	// Week and Ref name an event (an id is only unique in the file of its week). Details are its old and new values, without
	// the entry of the audit trail for a reader; Author is the one the event carries itself (not drawn from the journal).
	Week    string          `json:"week,omitempty"`
	Details json.RawMessage `json:"details,omitempty"`
	Author  string          `json:"author,omitempty"`
	// Text is what a person wrote in an annotation; its Author is that person.
	Text string `json:"text,omitempty"`
	// Key is unique in the whole window (a week included): source, week and ref.
	Key string `json:"key"`
	// Covers is what an ACL (acl_added, acl_removed) covers of the object: "topic orders", "topic bill* (prefixed)", "group *".
	Covers string `json:"covers,omitempty"`
}

// KeyOf is source:week:ref, the identifier of an element in a window that spans weeks (an id is only unique in its week).
// A grouping (replicas_changed of a topic, group_rebalanced of a group) has no Ref: its type, bounds and object tell it apart.
func (it Item) KeyOf() string {
	if it.Ref == 0 {
		return fmt.Sprintf("%s:%s:0:%s:%d:%d:%s:%s", it.Source, it.Week, it.Type, it.TsLo, it.Ts, it.Object.Kind, it.Object.Name)
	}
	return fmt.Sprintf("%s:%s:%d", it.Source, it.Week, it.Ref)
}

// SetKeys gives each item its Key; a key met twice (two groupings with the same bounds) takes its rank, so that all stay unique.
func SetKeys(items []Item) {
	seen := map[string]int{}
	for i := range items {
		k := items[i].KeyOf()
		if n := seen[k]; n > 0 {
			k = fmt.Sprintf("%s#%d", k, n)
		}
		seen[items[i].KeyOf()]++
		items[i].Key = k
	}
}

// ACLCovers is what the details of an ACL event cover; empty for any other event.
func ACLCovers(typ string, details []byte) string {
	if typ != "acl_added" && typ != "acl_removed" {
		return ""
	}
	var d struct {
		Type    string `json:"resource_type"`
		Name    string `json:"resource_name"`
		Pattern string `json:"pattern"`
	}
	if json.Unmarshal(details, &d) != nil || d.Type == "" {
		return ""
	}
	if d.Pattern == "prefixed" {
		return d.Type + " " + d.Name + "* (prefixed)"
	}
	return d.Type + " " + d.Name
}

// Build puts items in order, newest first, ties a gesture to the change it made (same object, in the interval of the change
// widened by slack on both sides, and agree says that its kind is the one of the change), and cuts at MaxItems. A gesture that
// no change explains stays on its own line; a gesture is tied to one change only, the closest.
func Build(items []Item, slack int64, agree func(change, gesture Item) bool) (out []Item, partial bool) {
	return BuildSpan(items, func(c Item) (lo, hi int64) {
		lo = c.TsLo
		if lo == 0 {
			lo = c.Ts
		}
		return lo - slack, c.Ts + slack
	}, agree)
}

// BuildSpan is Build where span says, for a change, the stretch of time in which a gesture can explain it (the margins are not
// the same before and after). A change that says it was made outside Koncierge (details.by) is tied to no gesture.
func BuildSpan(items []Item, span func(change Item) (lo, hi int64), agree func(change, gesture Item) bool) (out []Item, partial bool) {
	out = []Item{}
	var gestures []Item
	for _, it := range items {
		if it.Source == "gesture" {
			gestures = append(gestures, it)
		} else {
			out = append(out, it)
		}
	}
	used := make([]bool, len(gestures))
	tied := make([]bool, len(out))
	tie := func(i, j int) {
		used[j], tied[i] = true, true
		out[i].GestureID, out[i].Actor = gestures[j].Ref, gestures[j].Actor
	}
	// A change that carries the entry of the audit trail that made it is tied to that gesture first.
	for i, c := range out {
		var d struct {
			AuditID int64 `json:"audit_id"`
		}
		if c.Source != "event" || len(c.Details) == 0 || json.Unmarshal(c.Details, &d) != nil || d.AuditID == 0 {
			continue
		}
		for j, g := range gestures {
			if !used[j] && g.Ref == d.AuditID && g.Object == c.Object {
				tie(i, j)
				break
			}
		}
	}
	// The others by distance: the closest pairs first, so that a gesture goes to the change it is nearest to, not to the first.
	type pair struct {
		i, j int
		gap  int64
	}
	var pairs []pair
	for i, c := range out {
		if c.Source != "event" || tied[i] || madeOutside(c) {
			continue
		}
		slo, shi := span(c)
		lo := c.TsLo
		if lo == 0 {
			lo = c.Ts
		}
		for j, g := range gestures {
			if used[j] || g.Object != c.Object || g.Ts < slo || g.Ts > shi || !agree(c, g) {
				continue
			}
			pairs = append(pairs, pair{i, j, max(lo-g.Ts, g.Ts-c.Ts, 0)})
		}
	}
	slices.SortStableFunc(pairs, func(a, b pair) int { return int(a.gap - b.gap) })
	for _, p := range pairs {
		if !used[p.j] && !tied[p.i] {
			tie(p.i, p.j)
		}
	}
	for j, g := range gestures {
		if !used[j] {
			out = append(out, g)
		}
	}
	slices.SortStableFunc(out, func(a, b Item) int {
		if a.Ts != b.Ts {
			return int(b.Ts - a.Ts)
		}
		return int(b.Ref - a.Ref)
	})
	if len(out) > MaxItems { // the newest, the changes of the object first: a neighbour or an ACL that covers it never takes their place
		room := MaxItems
		for _, it := range out {
			if it.Relation == RelSelf && it.Covers == "" {
				room--
			}
		}
		kept := out[:0:0]
		for _, it := range out {
			if it.Relation == RelSelf && it.Covers == "" {
				kept = append(kept, it)
			} else if room > 0 {
				kept, room = append(kept, it), room-1
			}
		}
		out, partial = kept[:min(len(kept), MaxItems)], true
	}
	return out, partial
}

// madeOutside says that the collection looked and said who made the change: somebody else than Koncierge.
func madeOutside(c Item) bool {
	var d struct {
		By string `json:"by"`
	}
	return len(c.Details) > 0 && json.Unmarshal(c.Details, &d) == nil && d.By != ""
}

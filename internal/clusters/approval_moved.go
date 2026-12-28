package clusters

import (
	"encoding/json"
	"reflect"
)

// comparedPlan is what of a plan the approver reads: the preview kept with a request and the one of now are compared on it.
type comparedPlan struct {
	Fingerprint  string `json:"fingerprint"`
	Before       any    `json:"before"`
	After        any    `json:"after"`
	Changes      any    `json:"changes"`
	ChangesTotal int    `json:"changes_total"`
}

// planMoved says whether the plan of a request is no more the one that was asked: its fingerprint, or what it shows.
// The fingerprint does not follow every number (those of a replay or of a purge grow with the log), so they are compared
// too. Only the size of a topic to delete is left out, which grows on a topic still written to. Nil when there is
// nothing to compare: no fingerprint was kept, or the preview of now did not compute.
func planMoved(kind string, kept json.RawMessage, pn *previewNow) *bool {
	if len(kept) == 0 || pn == nil || pn.planOut == nil {
		return nil
	}
	var then, now comparedPlan
	if json.Unmarshal(kept, &then) != nil || then.Fingerprint == "" {
		return nil
	}
	raw, err := json.Marshal(pn.planOut)
	if err != nil || json.Unmarshal(raw, &now) != nil {
		return nil
	}
	if kind == actTopicDelete {
		for _, before := range []any{then.Before, now.Before} {
			if m, ok := before.(map[string]any); ok {
				delete(m, "bytes")
				delete(m, "messages")
			}
		}
	}
	moved := !reflect.DeepEqual(then, now)
	return &moved
}

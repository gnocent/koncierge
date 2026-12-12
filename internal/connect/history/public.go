// Package history writes the history of the connectors of Kafka Connect: what changed between two readings, by whom,
// and what the journal keeps of it. Connect keeps only the last state of a connector; the history is made here, from
// the readings, and from the audit trail for the gestures of Koncierge. The package depends on neither the clusters
// nor the web, so that the seed of the end-to-end tests plays the very code that the server runs.
package history

import (
	"encoding/json"
	"strings"

	"koncierge/internal/store"
)

// IsConnect says whether an event of the journal is one of the history of Connect.
func IsConnect(typ string) bool {
	return strings.HasPrefix(typ, "connector.") || typ == store.EvConnectGap
}

// Public gives the details of an event of Connect as the export and the assistant may show them: without the whole
// trace of a failure (it may quote a message) and without the values of a configuration that changed, whose names
// alone are kept. The details of the other events are given as they are.
func Public(typ string, details json.RawMessage) json.RawMessage {
	if !IsConnect(typ) || len(details) == 0 {
		return details
	}
	var d map[string]any
	if json.Unmarshal(details, &d) != nil {
		return details
	}
	delete(d, "trace_full")
	if list, ok := d["changed"].([]any); ok {
		names := make([]any, 0, len(list))
		for _, x := range list {
			c, _ := x.(map[string]any)
			one := map[string]any{"key": c["key"]}
			if m, ok := c["masked"].(bool); ok && m {
				one["masked"] = true
			}
			names = append(names, one)
		}
		d["changed"] = names
	}
	out, err := json.Marshal(d)
	if err != nil {
		return details
	}
	return out
}

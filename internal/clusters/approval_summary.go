package clusters

import (
	"encoding/json"
	"slices"

	"koncierge/internal/store"
)

// summaryMax is how many facts a line of the list of requests shows.
const summaryMax = 4

// approvalFact is one thing that the preview kept with a request says it does: a value that moves (Before, After) or
// a number (N).
type approvalFact struct {
	Code   string `json:"code"`
	Before any    `json:"before,omitempty"`
	After  any    `json:"after,omitempty"`
	N      *int64 `json:"n,omitempty"`
}

// approvalFacts draws the facts of a request from the preview kept with it. It only takes numbers and, for the
// settings of a topic, their values: never the content of a message, nor anything of an account or of a connector,
// whose previews hold secrets. Nil when the preview says nothing of these.
func approvalFacts(a store.Approval) []approvalFact {
	var p struct {
		Before  json.RawMessage `json:"before"`
		After   json.RawMessage `json:"after"`
		Changes []struct {
			Group     string `json:"group"`
			Partition int32  `json:"partition"`
		} `json:"changes"`
		ChangesTotal int `json:"changes_total"`
	}
	if json.Unmarshal(a.Preview, &p) != nil {
		return nil
	}
	var out []approvalFact
	count := func(code string, n *int64) {
		if n != nil {
			out = append(out, approvalFact{Code: code, N: n})
		}
	}
	length := func(code string, list []json.RawMessage) {
		if list != nil {
			n := int64(len(list))
			count(code, &n)
		}
	}
	// The fields of before and after that are numbers or lists: a part of another shape is left out.
	type side struct {
		Partitions json.RawMessage   `json:"partitions"`
		Bytes      *int64            `json:"bytes"`
		Messages   json.RawMessage   `json:"messages"`
		Removed    *int64            `json:"removed"`
		Readers    []json.RawMessage `json:"readers"`
		Groups     []json.RawMessage `json:"groups"`
		Bindings   []json.RawMessage `json:"bindings"`
		// A copy of the rights of an account: its two ends and the ACLs the other one held.
		Copy *struct {
			From string `json:"from"`
			To   string `json:"to"`
			Held int64  `json:"held"`
		} `json:"copy"`
	}
	var before, after side
	_ = json.Unmarshal(p.Before, &before)
	_ = json.Unmarshal(p.After, &after)
	number := func(raw json.RawMessage) *int64 {
		var n int64
		if len(raw) == 0 || json.Unmarshal(raw, &n) != nil {
			return nil
		}
		return &n
	}
	rows := func(raw json.RawMessage) []json.RawMessage {
		var l []json.RawMessage
		_ = json.Unmarshal(raw, &l)
		return l
	}

	switch a.Kind {
	case actTopicDelete:
		count("partitions", number(before.Partitions))
		count("bytes", before.Bytes)
		count("messages", number(before.Messages))
		length("readers", before.Readers)
	case actTopicCreate, actTopicCopy:
		count("partitions", number(after.Partitions))
	case actTopicPartitions:
		if was, is := number(before.Partitions), number(after.Partitions); was != nil && is != nil {
			out = append(out, approvalFact{Code: "partitions", Before: *was, After: *is})
		}
	case actTopicConfig:
		var moves []configChange
		_ = json.Unmarshal(p.Before, &moves)
		for _, m := range moves {
			f := approvalFact{Code: "config:" + m.Key, Before: m.Before}
			if m.After != nil {
				f.After = *m.After
			}
			out = append(out, f)
		}
	case actTopicPurge:
		length("partitions", rows(after.Partitions))
		if held := number(after.Messages); held != nil && after.Removed != nil {
			out = append(out, approvalFact{Code: "messages", Before: *held, After: *held - *after.Removed})
		}
	case actTopicReplay:
		length("partitions", rows(after.Partitions))
		count("messages", number(after.Messages))
		count("bytes", after.Bytes)
		length("readers", after.Groups)
	case actProduce:
		length("messages", rows(after.Messages))
	case actACLCreate, actACLDelete:
		length("rights", after.Bindings)
		if c := after.Copy; c != nil {
			out = append(out, approvalFact{Code: "copy", Before: c.From, After: c.To, N: &c.Held})
		}
	case actOffsetsReset, actOffsetsAlign, actOffsetsDelete, actOffsetsClean, actOffsetsRestore, actOffsetsTransfer, actOffsetsSkip:
		if n := int64(max(p.ChangesTotal, len(p.Changes))); n > 0 {
			count("partitions", &n)
		}
		// The groups are all there only when the changes are not cut.
		if len(p.Changes) > 0 && p.ChangesTotal <= len(p.Changes) {
			groups := []string{}
			for _, ch := range p.Changes {
				groups = append(groups, ch.Group)
			}
			slices.Sort(groups)
			n := int64(len(slices.Compact(groups)))
			count("readers", &n)
		}
	}
	return out[:min(len(out), summaryMax)]
}

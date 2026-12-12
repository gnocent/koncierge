package clusters

import (
	"context"
	"maps"
	"slices"

	"koncierge/internal/masking"
	"koncierge/internal/source"
)

// What the approver of a request to produce reads of the messages: their content, once the masking of their own
// rights has been through it, as a reading of the topic would show it. The request holds the content until it is
// decided (see store.erases); this is the only place that gives it out, in the preview of now of a request that
// waits, and the audit trail and the logs never get it.

// producedContent is a message of a gesture as one reader reads it. Masked lists the fields that the masking
// hid for this reader, with the rule: a value hidden whole (a rule aims at a field in it and it cannot be
// decoded to reach it) has its Reason and the targets of the rules in its entry.
type producedContent struct {
	Key     shownValue        `json:"key"`
	Value   shownValue        `json:"value"`
	Headers map[string]string `json:"headers,omitempty"`
	Masked  []maskedOut       `json:"masked,omitempty"`
}

// readProduced gives the content of the messages of a gesture to a reader whose masking is mv, nil when nothing is
// hidden from them (the author, who reads what they typed; whoever is exempted; a topic with no rule): the text as
// typed. Otherwise the bytes that will be written are read as a reading of the topic reads them (decoded by the
// registry, then masked), so that a rule aims at the same fields in both. typed are the messages as asked, recs
// the records that they make, in the same order.
func readProduced(ctx context.Context, c *Cluster, topic string, typed []producedMessage, recs []source.Record, mv *maskView) []producedContent {
	out := make([]producedContent, len(typed))
	for i, m := range typed {
		var key, value shownValue
		var fields []masking.Field
		if mv == nil {
			if m.Key != "" {
				key = show([]byte(m.Key))
			}
			value = show([]byte(m.Value))
		} else {
			k := mv.onKey(c.see(ctx, recs[i].Key, topic+"-key"))
			v := mv.onValue(c.see(ctx, recs[i].Value, topic+"-value"))
			key, value = k.show(), v.show()
			// What is hidden from them has a length that the size of the whole would give: it is rounded (see coverProduced).
			key.Size, value.Size = roundSize(key.Size), roundSize(value.Size)
			fields = append(k.fields, v.fields...)
		}
		out[i] = producedContent{Key: key, Value: value}
		if len(m.Headers) > 0 {
			out[i].Headers = make(map[string]string, len(m.Headers))
		}
		for _, name := range slices.Sorted(maps.Keys(m.Headers)) {
			text, f := mv.headerOf(source.Header{Key: name, Value: []byte(m.Headers[name])})
			out[i].Headers[name] = text
			if f != nil {
				fields = append(fields, *f)
			}
		}
		for _, f := range fields {
			out[i].Masked = append(out[i].Masked, maskedOut{Path: f.Path, Rule: f.Rule, Method: f.Method, Category: f.Category, Targets: f.Targets})
		}
	}
	return out
}

// withContent is the plan of a message.produce with the content of its messages in it: in the message of the
// first form, or in each of the list, under "content". The key that the summary of a message carries is left out:
// it is in the content, where the masking has reached it. Any other plan is given back as it is.
func withContent(p planOut, content []producedContent) planOut {
	after, ok := p.After.(map[string]any)
	if !ok || p.Kind != actProduce || len(content) == 0 {
		return p
	}
	after = maps.Clone(after)
	delete(after, "key")
	if messages, ok := after["messages"].([]map[string]any); ok {
		if len(messages) != len(content) {
			return p
		}
		shown := make([]map[string]any, len(messages))
		for i, s := range messages {
			shown[i] = maps.Clone(s)
			delete(shown[i], "key")
			shown[i]["content"] = content[i]
		}
		after["messages"] = shown
	} else {
		after["content"] = content[0]
	}
	p.After = after
	return p
}

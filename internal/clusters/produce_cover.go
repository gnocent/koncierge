package clusters

import (
	"encoding/json"
	"maps"
	"math/bits"
	"net/http"
	"reflect"
	"slices"
	"strconv"

	"koncierge/internal/store"
)

// What the detail of a request to produce keeps back from whoever is not its author (see coverProduced): the fingerprint of
// the plan, which would let them test a guess of a masked field, and the exact sizes of the messages, which would give
// the length of a field that the masking hides.

// roundSize is a size rounded up to the next power of two: the sizes that a reader whom the masking hides something from
// is given. 0 stays 0.
func roundSize(n int) int {
	if n <= 1 {
		return max(n, 0)
	}
	return 1 << bits.Len(uint(n-1))
}

// number reads a size that a plan holds as an int, or a decoded JSON as a float64.
func number(v any) (int, bool) {
	switch n := v.(type) {
	case int:
		return n, true
	case float64:
		return int(n), true
	}
	return 0, false
}

// roundSummary rounds what a summary of a message, or of the whole gesture, says of its size: the sizes of its parts
// go, the total stays rounded.
func roundSummary(s map[string]any) {
	for _, k := range []string{"size", "key_size", "header_size"} {
		delete(s, k)
	}
	if n, ok := number(s["bytes"]); ok {
		s["bytes"] = roundSize(n)
	}
}

// roundedSizes gives the `after` of a plan of a message.produce with the sizes rounded (sizes_rounded says so). The
// plan given is not changed.
func roundedSizes(after any) any {
	a, ok := after.(map[string]any)
	if !ok {
		return after
	}
	a = maps.Clone(a)
	roundSummary(a)
	a["sizes_rounded"] = true
	switch list := a["messages"].(type) {
	case []map[string]any:
		out := make([]map[string]any, len(list))
		for i, m := range list {
			out[i] = maps.Clone(m)
			roundSummary(out[i])
		}
		a["messages"] = out
	case []any:
		out := make([]any, len(list))
		for i, v := range list {
			out[i] = v
			if m, ok := v.(map[string]any); ok {
				m = maps.Clone(m)
				roundSummary(m)
				out[i] = m
			}
		}
		a["messages"] = out
	}
	return a
}

// roundedWire is the detail of a message_too_large for a reader who is not the author: the size is rounded.
func roundedWire(wire, limit int) string {
	return strconv.Itoa(roundSize(wire)) + " bytes, max.message.bytes of the topic " + strconv.Itoa(limit)
}

// coverProduced covers, in the detail of a request to produce that is read by someone other than its author, what would
// let them test a guess of a masked field.
//   - The fingerprint of the plan, the stored one and the one of now, is replaced by a ticket (approvalTicket): the server
//     compares it with the plan it computes at the approval, so that what is approved is what was read; and the ticket
//     moves when the plan does, which is what the screen compares. The author reads the fingerprint of their own plan.
//   - When the masking hides something from the reader, the sizes of the messages are rounded up to a power of two
//     and the sizes of their parts are not given: the size of a value, less what shows of it, is the length of a field
//     that is masked. The reader still knows what is needed to decide (order of magnitude, partition, conformity).
func (h *handlers) coverProduced(r *http.Request, a store.Approval, d *approvalDetail) error {
	me := h.s.User(r).Name
	if a.Kind != actProduce || me == a.Author {
		return nil
	}
	ctx := r.Context()
	rounded := h.maskView(r, a.Target) != nil
	if len(d.Preview) > 0 {
		var kept map[string]any
		if json.Unmarshal(d.Preview, &kept) == nil && kept != nil {
			if fp, _ := kept["fingerprint"].(string); fp != "" {
				ticket, err := h.approvalTicket(ctx, a.Cluster, a.ID, me, fp)
				if err != nil {
					return err
				}
				kept["fingerprint"] = ticket
			}
			if rounded {
				kept["after"] = roundedSizes(kept["after"])
			}
			if b, err := json.Marshal(kept); err == nil {
				d.Preview = b
			}
		}
	}
	if pn := d.PreviewNow; pn != nil && pn.planOut != nil {
		if pn.Fingerprint != "" {
			ticket, err := h.approvalTicket(ctx, a.Cluster, a.ID, me, pn.Fingerprint)
			if err != nil {
				return err
			}
			pn.Fingerprint = ticket
		}
		if rounded {
			pn.After = roundedSizes(pn.After)
		}
	}
	return nil
}

// contentFields are what the plan of a gesture to produce says of a message and that is not the gesture itself: the content that the
// preview of now adds for who may read it, and what the preview that a request keeps has or has not of the key and of the digests
// according to the masking of the topic (see journalAfter). A rule of the masking added since the request, or a reader who is given
// the content, makes the two previews differ by these and by nothing else.
var contentFields = []string{"content", "key", "sha256", "content_withheld"}

// withoutContentFields gives a decoded JSON without contentFields, at every depth.
func withoutContentFields(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, e := range x {
			if !slices.Contains(contentFields, k) {
				out[k] = withoutContentFields(e)
			}
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = withoutContentFields(e)
		}
		return out
	}
	return v
}

// producePlanMoved says whether the gesture of a request to produce is no more what it was when it was asked: the fingerprint of the
// plan (the author's, whoever reads: the server compares what it computed, not what a reader was given) or what the plan shows of
// it (the limit of the topic, say) is not the same. The content is not part of it. Nil when the request kept no fingerprint to
// compare, or when the plan of now is not computed: the screen then says that it cannot tell. It reads the plan as it is before
// anything is covered or added for the reader (see coverProduced, showContent), so that the answer is the same for everyone.
func producePlanMoved(kept json.RawMessage, pn *previewNow) *bool {
	if len(kept) == 0 || pn == nil || pn.planOut == nil {
		return nil
	}
	var then struct {
		Fingerprint string `json:"fingerprint"`
		After       any    `json:"after"`
	}
	if json.Unmarshal(kept, &then) != nil || then.Fingerprint == "" {
		return nil
	}
	raw, err := json.Marshal(pn.After)
	if err != nil {
		return nil
	}
	var now any
	if json.Unmarshal(raw, &now) != nil {
		return nil
	}
	moved := then.Fingerprint != pn.Fingerprint || !reflect.DeepEqual(withoutContentFields(then.After), withoutContentFields(now))
	return &moved
}

package assistant

import (
	"bytes"
	"encoding/json"
)

// fitLists cuts the lists of an answer, the heaviest first and from their end, until it keeps within the bound of a tool. A list
// that is cut says how long it was (its name followed by _total): the lists put the worst first.
func fitLists(ans map[string]any) map[string]any {
	raw, err := json.Marshal(ans)
	if err != nil || len(raw) <= MaxResult-256 {
		return ans
	}
	var out map[string]any
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if d.Decode(&out) != nil {
		return ans
	}
	for len(raw) > MaxResult-256 {
		var in map[string]any
		var key string
		best := 0
		var walk func(v any)
		walk = func(v any) {
			switch v := v.(type) {
			case map[string]any:
				for k, e := range v {
					if l, ok := e.([]any); ok && len(l) > 2 {
						if b, _ := json.Marshal(l); len(b) > best || len(b) == best && k < key {
							in, key, best = v, k, len(b)
						}
					}
					walk(e)
				}
			case []any:
				for _, e := range v {
					walk(e)
				}
			}
		}
		walk(out)
		if in == nil {
			break
		}
		l := in[key].([]any)
		if _, ok := in[key+"_total"]; !ok {
			in[key+"_total"] = len(l)
		}
		in[key] = l[:len(l)*3/4]
		raw, _ = json.Marshal(out)
	}
	return out
}

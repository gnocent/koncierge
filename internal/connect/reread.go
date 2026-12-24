package connect

import (
	"bytes"
	"encoding/json"
)

// RereadFailure passes the details of a recorded event of a connector through the mask: the traces of a failure, and the
// values of the settings that changed. What was written under an older mask is read under this one. Nothing to hide, the
// details are given as they are.
func RereadFailure(details []byte) []byte {
	var d map[string]any
	dec := json.NewDecoder(bytes.NewReader(details))
	dec.UseNumber()
	if dec.Decode(&d) != nil {
		return details
	}
	changed := false
	clean := func(m map[string]any, key string, mask func(string) string) {
		if was, ok := m[key].(string); ok {
			if is := mask(was); is != was {
				m[key], changed = is, true
			}
		}
	}
	trace := func(was string) string { return scrub(was, nil) }
	clean(d, "trace", trace)
	clean(d, "trace_full", trace)
	each(d["tasks"], func(m map[string]any) { clean(m, "trace", trace) })
	each(d["changed"], func(m map[string]any) {
		name, _ := m["key"].(string)
		value := func(was string) string {
			is, _ := MaskConfig(map[string]string{name: was})
			return is[name]
		}
		clean(m, "before", value)
		clean(m, "after", value)
	})
	if !changed {
		return details
	}
	out, err := json.Marshal(d)
	if err != nil {
		return details
	}
	return out
}

func each(list any, do func(map[string]any)) {
	items, _ := list.([]any)
	for _, x := range items {
		if m, ok := x.(map[string]any); ok {
			do(m)
		}
	}
}

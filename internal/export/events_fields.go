package export

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"
)

// What an event carries beyond its words is flat, text and bounded: a target
// that indexes it is not given a tree of any depth or a value of any size.
const (
	maxFields     = 32
	maxFieldBytes = 256
	maxFieldDepth = 3
)

// Flatten turns the details of an event, a JSON object, into fields: a nested
// object becomes dotted keys, a list of scalars one comma-separated value and any
// other list its JSON. Values are cut at maxFieldBytes and the keys kept are the
// first maxFields in alphabetical order, so the same details give the same fields
// each time. The keys named in skip are left out, wherever they stand. Anything
// that is not an object gives no field.
func Flatten(raw json.RawMessage, skip ...string) map[string]string {
	if len(raw) == 0 {
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v map[string]any
	if err := dec.Decode(&v); err != nil || len(v) == 0 {
		return nil
	}
	all := map[string]string{}
	flattenInto("", v, 1, skip, all)
	if len(all) == 0 {
		return nil
	}
	keys := make([]string, 0, len(all))
	for k := range all {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	if len(keys) > maxFields {
		keys = keys[:maxFields]
	}
	out := make(map[string]string, len(keys))
	for _, k := range keys {
		out[k] = all[k]
	}
	return out
}

func flattenInto(prefix string, v map[string]any, depth int, skip []string, out map[string]string) {
	for k, x := range v {
		if slices.Contains(skip, k) {
			continue
		}
		key := prefix + k
		switch x := x.(type) {
		case nil:
		case map[string]any:
			if depth < maxFieldDepth {
				flattenInto(key+".", x, depth+1, skip, out)
			} else {
				out[key] = fieldCut(fieldJSON(x))
			}
		case []any:
			out[key] = fieldCut(fieldList(x))
		default:
			out[key] = fieldCut(fieldScalar(x))
		}
	}
}

// fieldList writes a list of scalars as one value, any other list as JSON.
func fieldList(l []any) string {
	parts := make([]string, 0, len(l))
	for _, x := range l {
		switch x.(type) {
		case map[string]any, []any:
			return fieldJSON(l)
		}
		parts = append(parts, fieldScalar(x))
	}
	return strings.Join(parts, ",")
}

func fieldScalar(x any) string {
	switch x := x.(type) {
	case string:
		return x
	case json.Number:
		return x.String()
	case nil:
		return ""
	}
	return fmt.Sprint(x)
}

func fieldJSON(x any) string {
	b, err := json.Marshal(x)
	if err != nil {
		return ""
	}
	return string(b)
}

// fieldCut keeps the first maxFieldBytes of a value, whole characters only.
func fieldCut(s string) string {
	if len(s) <= maxFieldBytes {
		return s
	}
	n := maxFieldBytes - len("…")
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n] + "…"
}

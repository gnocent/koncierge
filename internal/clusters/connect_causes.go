package clusters

import (
	"cmp"
	"maps"
	"slices"
	"strings"

	"koncierge/internal/connect"
)

// connectCauseOut is a probable cause, as the detail of a connector gives it.
type connectCauseOut struct {
	// Task is the task whose trace shows it, -1 for the connector itself.
	Task      int    `json:"task"`
	Code      string `json:"code"`
	Exception string `json:"exception"`
	// Rank is 1 for the deepest cause recognised in the trace.
	Rank int `json:"rank"`
	// Line is the line of the trace that was recognised, secrets masked: for the screen only.
	Line     string   `json:"line"`
	Gestures []string `json:"gestures"`
	// Setting is the key of the configuration that the line is about, never its value; empty when none is found.
	Setting string `json:"setting,omitempty"`
}

// causesOf classifies the trace of the connector itself and of each task that failed.
func causesOf(cn connect.Connector) []connectCauseOut {
	out := []connectCauseOut{}
	add := func(task int, trace string) {
		for _, c := range connect.Classify(trace) {
			out = append(out, connectCauseOut{Task: task, Code: c.Code, Exception: c.Exception, Rank: c.Rank, Line: c.Line, Gestures: c.Gestures, Setting: settingOf(cn, c)})
		}
	}
	if cn.State == connect.Failed && cn.Trace != "" {
		add(-1, cn.Trace)
	}
	for _, t := range cn.Tasks {
		if t.State == connect.Failed && t.Trace != "" {
			add(t.ID, t.Trace)
		}
	}
	return out
}

// failedTraces are the traces of what failed, the connector itself first, then its tasks.
func failedTraces(cn connect.Connector) []string {
	var out []string
	if cn.State == connect.Failed && cn.Trace != "" {
		out = append(out, cn.Trace)
	}
	for _, t := range cn.Tasks {
		if t.State == connect.Failed && t.Trace != "" {
			out = append(out, t.Trace)
		}
	}
	return out
}

// causeOf is the first cause of the first trace that shows one: what the list and the problem say. Nil for none.
func causeOf(cn connect.Connector) *connect.Cause {
	for _, trace := range failedTraces(cn) {
		if cs := connect.Classify(trace); len(cs) > 0 {
			return &cs[0]
		}
	}
	return nil
}

// causeCodeOf is its code, empty for none.
func causeCodeOf(cn connect.Connector) string {
	if c := causeOf(cn); c != nil {
		return c.Code
	}
	return ""
}

// causeTextOf is what the first trace of a failure says in its own words.
func causeTextOf(cn connect.Connector) string {
	if traces := failedTraces(cn); len(traces) > 0 {
		return connect.Words(traces[0])
	}
	return ""
}

// settingOf names the setting of the connector that the line of a cause cites, the longest key first. Only a dotted key is
// looked for: a word such as name or topics is in any sentence.
func settingOf(cn connect.Connector, c connect.Cause) string {
	keys := slices.DeleteFunc(slices.Collect(maps.Keys(cn.Config)), func(k string) bool { return !strings.Contains(k, ".") })
	slices.SortFunc(keys, func(a, b string) int { return cmp.Or(cmp.Compare(len(b), len(a)), strings.Compare(a, b)) })
	for _, k := range keys {
		if cites(c.Line, k) {
			return k
		}
	}
	// The service says that the bucket is missing without naming the setting that holds it.
	if _, ok := cn.Config["s3.bucket.name"]; ok && c.Code == "target_missing" {
		return "s3.bucket.name"
	}
	return ""
}

// cites says whether line holds key as a whole word: not a part of a longer key, and a full stop may follow it.
func cites(line, key string) bool {
	word := func(b byte) bool {
		return b == '_' || b == '-' || '0' <= b && b <= '9' || 'a' <= b|32 && b|32 <= 'z'
	}
	for from := 0; ; {
		i := strings.Index(line[from:], key)
		if i < 0 {
			return false
		}
		start, end := from+i, from+i+len(key)
		before := start > 0 && (word(line[start-1]) || line[start-1] == '.')
		after := end < len(line) && (word(line[end]) || line[end] == '.' && end+1 < len(line) && word(line[end+1]))
		if !before && !after {
			return true
		}
		from = start + 1
	}
}

package clusters

import "koncierge/internal/connect"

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
}

// causesOf classifies the trace of the connector itself and of each task that failed.
func causesOf(cn connect.Connector) []connectCauseOut {
	out := []connectCauseOut{}
	add := func(task int, trace string) {
		for _, c := range connect.Classify(trace) {
			out = append(out, connectCauseOut{Task: task, Code: c.Code, Exception: c.Exception, Rank: c.Rank, Line: c.Line, Gestures: c.Gestures})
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

// causeCodeOf is the code of the first cause of the first trace that shows one: what the list and the problem say.
func causeCodeOf(cn connect.Connector) string {
	if cn.State == connect.Failed && cn.Trace != "" {
		if cs := connect.Classify(cn.Trace); len(cs) > 0 {
			return cs[0].Code
		}
	}
	for _, t := range cn.Tasks {
		if t.State == connect.Failed && t.Trace != "" {
			if cs := connect.Classify(t.Trace); len(cs) > 0 {
				return cs[0].Code
			}
		}
	}
	return ""
}

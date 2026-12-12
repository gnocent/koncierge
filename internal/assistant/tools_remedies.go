package assistant

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	"koncierge/internal/remedy"
)

// remedyTools is the tool on what to do about a problem: the entries of the catalog of the remedies, as the screens show them.
func remedyTools() []*Tool {
	return []*Tool{{
		Name: "remedies",
		Description: "What to do about a problem that Koncierge recognises, as the \"what to do\" box of the screens says it: what to check, how to put the risk aside now (workaround), how to fix it for good, " +
			"each in a sentence, with the figures of the last pass of the diagnosis and, for the entries that Koncierge knows how to prepare, the objects that have a gesture (a consumer group, a topic, a broker: five at most, `more` counts the others) " +
			"and why a gesture is not ready (not_seen_yet, sizes_unknown, no_room). Give `issue` (the id of a problem from cluster_status or next_actions) for one problem of a cluster, or `problem_kind` alone for the catalog of a kind. " +
			"The list prepares nothing. With `code` and `item` (the object; empty for an entry with one gesture for the whole problem) it prepares that one gesture through the preview of the API and gives the link that opens the form filled with it: " +
			"nothing runs, the person checks and confirms on the page, and only an operator of the cluster gets the link. Gestures that weaken durability (lowering min.insync.replicas, an unclean election) are written, never prepared. The team's own links (wiki, on-call channel) are in `procedures`.",
		Params: object(nil, map[string]any{
			"cluster":      prop("string", "Id of the cluster (list_clusters)."),
			"issue":        prop("string", "The id of a problem, as the problems give it (retention_risk, disk_full, broker_mute:3...)."),
			"problem_kind": prop("string", "A kind of problem (disk_full, retention_risk...), for its catalog without figures."),
			"code":         prop("string", "The code of an entry, to prepare its gesture (with issue and item)."),
			"item":         prop("string", "The object of the gesture (a consumer group, a topic, a broker id); left out for a gesture of the whole problem."),
		}),
		run: remedyRun,
	}}
}

// remedyEntry is an entry of the catalog as the routes give it.
type remedyEntry struct {
	Code     string         `json:"code"`
	Layer    string         `json:"layer"`
	Gesture  string         `json:"gesture,omitempty"`
	Link     string         `json:"link,omitempty"`
	Outside  bool           `json:"outside,omitempty"`
	Params   map[string]any `json:"params,omitempty"`
	Gestures []struct {
		Item   string          `json:"item"`
		Body   json.RawMessage `json:"body"`
		Params map[string]any  `json:"params"`
		Reason string          `json:"reason"`
	} `json:"gestures"`
	More int `json:"more"`
}

type remedyObject struct {
	Item   string         `json:"item,omitempty"`
	Ready  bool           `json:"ready"`
	Reason string         `json:"reason,omitempty"`
	Params map[string]any `json:"params,omitempty"`
}

func remedyView(e remedyEntry) map[string]any {
	out := map[string]any{"code": e.Code, "layer": e.Layer, "text": remedy.ModelText[e.Code]}
	if e.Gesture != "" {
		out["gesture"] = e.Gesture
	}
	if e.Link != "" {
		out["screen"] = e.Link
	}
	if e.Outside {
		out["outside_koncierge"] = true
	}
	if len(e.Params) > 0 {
		out["params"] = e.Params
	}
	if len(e.Gestures) > 0 {
		objs := make([]remedyObject, 0, len(e.Gestures))
		for _, g := range e.Gestures {
			objs = append(objs, remedyObject{Item: g.Item, Ready: len(g.Body) > 0, Reason: g.Reason, Params: g.Params})
		}
		out["objects"] = objs
		if e.More > 0 {
			out["more_objects"] = e.More
		}
	}
	return out
}

func remedyRun(x *exec, a args) (any, error) {
	issue, kind, code := strings.TrimSpace(a.str("issue")), strings.TrimSpace(a.str("problem_kind")), strings.TrimSpace(a.str("code"))
	if issue == "" && kind == "" {
		return nil, fmt.Errorf("give issue (the id of a problem) or problem_kind")
	}
	if issue == "" {
		if code != "" {
			return nil, fmt.Errorf("a gesture is prepared for a problem of a cluster: give issue, code and item")
		}
		var cat struct {
			Items []struct {
				Kind    string        `json:"kind"`
				Entries []remedyEntry `json:"entries"`
			} `json:"items"`
		}
		if err := x.get("/remedies/catalog", url.Values{"kind": {kind}}, &cat); err != nil {
			return nil, err
		}
		var entries []map[string]any
		for _, k := range cat.Items {
			for _, e := range k.Entries {
				entries = append(entries, remedyView(e))
			}
		}
		return map[string]any{"kind": kind, "entries": entries, "note": "The catalog: no figures, no gestures. Give a cluster and an issue for the figures of the last pass."}, nil
	}
	id, err := x.cluster(a)
	if err != nil {
		return nil, err
	}
	if code != "" {
		return remedyGesture(x, id, issue, code, a.str("item"))
	}
	var r struct {
		Issue      string        `json:"issue"`
		Kind       string        `json:"kind"`
		Class      string        `json:"class"`
		PassAt     int64         `json:"pass_at"`
		Stale      bool          `json:"stale"`
		Entries    []remedyEntry `json:"entries"`
		More       int           `json:"more"`
		Procedures []struct {
			Kind  string `json:"kind"`
			Label string `json:"label"`
			URL   string `json:"url"`
		} `json:"procedures"`
		CanAct    bool   `json:"can_act"`
		ActReason string `json:"act_reason"`
	}
	if err := x.get("/clusters/"+esc(id)+"/remedies", url.Values{"issue": {issue}}, &r); err != nil {
		return nil, err
	}
	entries := make([]map[string]any, 0, len(r.Entries))
	for _, e := range r.Entries {
		entries = append(entries, remedyView(e))
	}
	out := map[string]any{"issue": r.Issue, "kind": r.Kind, "class": r.Class, "entries": entries, "procedures": r.Procedures, "can_prepare": r.CanAct}
	if r.PassAt > 0 {
		out["pass_at_ms"] = r.PassAt
	}
	if r.Stale {
		out["stale"] = "The cluster did not answer the last pass: these are the remedies of the last one that read it."
	}
	if r.ActReason != "" {
		out["cannot_prepare_because"] = r.ActReason
	}
	if r.More > 0 {
		out["more_objects"] = r.More
	}
	out["note"] = "Nothing was prepared. Ask for one gesture with code and item (and the same issue): it gives the link that opens it in its preview."
	return out, nil
}

// remedyGesture prepares the one gesture of an object, through the preview of the API, and gives the link of the page that opens it.
func remedyGesture(x *exec, id, issue, code, item string) (any, error) {
	var g struct {
		Kind string         `json:"kind"`
		Body map[string]any `json:"body"`
		Page string         `json:"page"`
	}
	q := url.Values{"issue": {issue}, "code": {code}, "item": {item}}
	if err := x.get("/clusters/"+esc(id)+"/remedies", q, &g); err != nil {
		return nil, err
	}
	page := "/c/" + esc(id)
	if g.Page != "" && g.Page != "cluster" {
		page += "/" + g.Page
	}
	return x.prepare(id, g.Body, page)
}

package assistant

import (
	"fmt"
	"net/url"
	"strconv"
)

// chronicleTools reads what happened around an object (the chronicle) and what people wrote about a cluster (the annotations).
// The rights are the ones of the routes: a reader gets no gesture of the journal without a change seen, no entry number and no
// author worked out from the journal (arbitrage 7), here as on the screen. No content of a message is ever in them.
func chronicleTools() []*Tool {
	return []*Tool{{
		Name: "chronicle",
		Description: "What happened around an object of a cluster (a topic, a consumer group, a broker, a connector, or the cluster itself) over a period: its changes seen, " +
			"the alerts, the operations and jobs, the gestures of people that made a change, the annotations, and the holes of the collection, each with its distance in time and its relation to the object. " +
			"With near: also what happened to its neighbours (a topic: its consumer groups, schema, connectors, brokers, the ACLs that cover it). With before (a date) and back (30m, 2h or 24h): what happened just before that moment, " +
			"to read an alert or a change \"near in time\" (never \"caused by\"). partial says that the answer is bounded or incomplete; pending, that the first capture is not made; " +
			"gestures false, that the person does not read the journal of audit, so no gesture is in it. With lanes (object cluster only): instead, the counts of the events of the cluster by level and kind, " +
			"its gravest moment (a broker lost, a disk, partitions), the alerts with the cause each follows (how: time means at the same moment, never \"caused by\"), the operations and the holes of the collection; dates in ms. Answers \"what changed on this topic yesterday\", \"what happened just before this alert\".",
		Params: object([]string{"object"}, map[string]any{
			"cluster": argCluster,
			"object":  enum("The kind of object.", "cluster", "broker", "topic", "group", "connector"),
			"name":    prop("string", "Its name (the number of a broker); not for the cluster."),
			"lanes":   prop("boolean", "True, with object cluster: the lanes of the screen events; only from and to apply."),
			"near":    prop("boolean", "True: add the neighbours of the object, one hop."),
			"from":    prop("string", "Period start: RFC 3339 with its offset, or a duration before now such as -6h; 24 hours before the end when left out."),
			"to":      prop("string", "Period end, same forms; now when left out."),
			"before":  prop("string", "A moment (RFC 3339 with its offset, or -2h): the period becomes the one just before it, with the counts of what happened elsewhere."),
			"back":    enum("With before: how far back, 30m by default.", "30m", "2h", "24h"),
		}),
		run: chronicleRead,
	}, {
		Name: "annotations",
		Description: "What people wrote about a cluster: remarks (note) and changes made by hand or by another tool that Koncierge cannot see (change), each on the cluster, a broker, a topic, a consumer group or a team, " +
			"with its dates, its text, its reference (a ticket) and its author. Plain text, as written. Answers \"what did the team note about this topic\", \"was a change declared on this cluster\". " +
			"Reading only: writing is for the operators, through plan_annotation and the form.",
		Params: object(nil, map[string]any{
			"cluster": argCluster,
			"from":    prop("string", "Period start: RFC 3339 with its offset, or a duration before now such as -7d; 7 days before the end when left out."),
			"to":      prop("string", "Period end; now when left out."),
		}),
		run: annotationsRead,
	}}
}

func chronicleRead(x *exec, a args) (any, error) {
	id, err := x.cluster(a)
	if err != nil {
		return nil, err
	}
	kind := a.str("object")
	q := url.Values{"kind": {kind}} // the route calls it kind; the tool says object
	if n := a.str("name"); n != "" {
		q.Set("name", n)
	}
	if v, _ := a["near"].(bool); v {
		q.Set("near", "near")
	}
	for _, k := range []string{"from", "to", "before"} {
		ms, err := x.when(a, k)
		if err != nil {
			return nil, err
		}
		if ms > 0 {
			q.Set(k, strconv.FormatInt(ms, 10))
		}
	}
	if b := a.str("back"); b != "" {
		q.Set("back", b)
	}
	if a.flag("lanes") {
		if kind != "cluster" {
			return nil, fmt.Errorf("lanes are those of the cluster: object is cluster")
		}
		q.Del("kind")
		return chronicleLanes(x, id, q)
	}
	var out map[string]any
	if err := x.get("/clusters/"+esc(id)+"/chronicle", q, &out); err != nil {
		return nil, err
	}
	out["link"] = x.link("/c/"+esc(id)+"/events", nil)
	return out, nil
}

func annotationsRead(x *exec, a args) (any, error) {
	id, err := x.cluster(a)
	if err != nil {
		return nil, err
	}
	q := url.Values{}
	for _, k := range []string{"from", "to"} {
		ms, err := x.when(a, k)
		if err != nil {
			return nil, err
		}
		if ms > 0 {
			q.Set(k, strconv.FormatInt(ms, 10))
		}
	}
	var out map[string]any
	if err := x.get("/clusters/"+esc(id)+"/annotations", q, &out); err != nil {
		return nil, err
	}
	out["link"] = x.link("/c/"+esc(id)+"/events", nil)
	return out, nil
}

// annotationPlanTools prepares an annotation, without writing it: it is added to the plan tools.
func annotationPlanTools() []*Tool {
	return []*Tool{{
		Name: "plan_annotation",
		Description: "Prepares an annotation on a cluster (a remark, or a change made by hand or by another tool), without writing it: checks what is given and returns the link of the form, filled, " +
			"where the person reads it, corrects it and saves it. Nothing is written. Plain text of 500 characters at most. Operators only.",
		Params: object([]string{"nature", "scope", "from", "text"}, map[string]any{
			"cluster": argCluster,
			"nature":  enum("note: a remark; change: a change made by hand or by another tool.", "note", "change"),
			"scope":   enum("What it is about.", "cluster", "broker", "topic", "group", "team"),
			"name":    prop("string", "The broker (a number), topic, group or team; none for the cluster."),
			"from":    prop("string", "When it happened or starts: RFC 3339 with its offset, or a duration before now such as -2h."),
			"to":      prop("string", "When it ends, if it lasted; left out for a moment."),
			"text":    prop("string", "The text, plain, 500 characters at most."),
			"ref":     prop("string", "A reference of 64 characters at most (a ticket)."),
		}),
		run: planAnnotation,
	}}
}

func planAnnotation(x *exec, a args) (any, error) {
	id, err := x.cluster(a)
	if err != nil {
		return nil, err
	}
	nature, scope, name, text, ref := a.str("nature"), a.str("scope"), a.str("name"), a.str("text"), a.str("ref")
	switch nature {
	case "note", "change":
	default:
		return nil, fmt.Errorf("nature is note or change")
	}
	switch scope {
	case "cluster":
		if name != "" {
			return nil, fmt.Errorf("an annotation of the cluster has no name")
		}
	case "broker", "topic", "group", "team":
		if name == "" {
			return nil, fmt.Errorf("name the %s", scope)
		}
	default:
		return nil, fmt.Errorf("scope is cluster, broker, topic, group or team")
	}
	if n := len([]rune(text)); n == 0 || n > 500 {
		return nil, fmt.Errorf("the text is 1 to 500 characters")
	}
	if len([]rune(ref)) > 64 {
		return nil, fmt.Errorf("a reference is 64 characters at most")
	}
	from, err := x.when(a, "from")
	if err != nil {
		return nil, err
	}
	if from <= 0 {
		return nil, fmt.Errorf("from is required: when it happened")
	}
	to, err := x.when(a, "to")
	if err != nil {
		return nil, err
	}
	if to != 0 && to < from {
		return nil, fmt.Errorf("the end is not before the start")
	}
	// The cluster is read, as the person: an unknown one, or one without a role, answers as unknown.
	var seen map[string]any
	if err := x.get("/clusters/"+esc(id)+"/annotations", url.Values{"from": {strconv.FormatInt(from, 10)}, "to": {strconv.FormatInt(from+1, 10)}}, &seen); err != nil {
		return nil, err
	}
	q := url.Values{"annotate": {"1"}, "nature": {nature}, "scope": {scope}, "from": {strconv.FormatInt(from, 10)}, "text": {text}}
	if name != "" {
		q.Set("name", name)
	}
	if to > 0 {
		q.Set("to", strconv.FormatInt(to, 10))
	}
	if ref != "" {
		q.Set("ref", ref)
	}
	return map[string]any{
		"cluster": id, "nature": nature, "scope": scope, "name": name, "from": from, "to": to, "text": text, "ref": ref,
		"link": x.link("/c/"+esc(id)+"/events", q),
		"note": "Nothing was written. The link opens the form filled with this annotation: the person checks and saves it there (operators only).",
	}, nil
}

package assistant

import (
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

// approvalStates are the states of a request that the route of the list takes (the same words).
var approvalStates = []string{"pending", "running", "executed", "failed", "refused", "withdrawn", "expired", "all"}

// approvalTools reads the requests of approval of a cluster: the gestures that wait for a second person, and what became of the
// others. It decides nothing: approving, refusing and withdrawing are clicks of a person.
func approvalTools() []*Tool {
	return []*Tool{{
		Name: "approvals",
		Description: "The requests of approval of a cluster: the gestures that an operator asked and that wait for a second person (the cluster asks for it for their family), then what became of them. " +
			"Without request: the requests in a state (pending by default, or running, executed, failed, refused, withdrawn, expired, all), the newest first, with their author, their target, whether they are destructive, their reason, " +
			"their dates, why the caller does not decide them (cannot: own, or target_role with cannot_cluster), a short summary of what each does (summary), " +
			"for each state the number of requests of the cluster (counts) and, when some were decided, the figures of the last 7 days (stats: decided, median_ms from the asking to the decision, failed). A failed request whose result starts with \"interrupted: \" (Koncierge stopped) or \"unknown: \" (Kafka did not answer) may have run in whole or in part: check the cluster; stats.failed does not count them. With request (its number, from the list): that request with the preview kept when it was asked " +
			"(the plan as it was then), its result or the reason of the refusal. The preview of now is not worked out and the cluster is not asked: the gesture, as the cluster allows it today, is told by the screen at the moment of the decision. " +
			"Reading only: approving, refusing and withdrawing are clicks of a person. Operators of the cluster only.",
		Params: object(nil, map[string]any{
			"cluster": argCluster,
			"state":   enum("For the list: the state of the requests; pending when left out.", approvalStates...),
			"request": prop("integer", "The number of a request (from the list): that request with its preview kept."),
		}),
		run: approvalsRead,
	}}
}

func approvalsRead(x *exec, a args) (any, error) {
	id, err := x.cluster(a)
	if err != nil {
		return nil, err
	}
	if a.given("request") {
		n, ok := a.num("request")
		if !ok || n < 1 || n != float64(int64(n)) {
			return nil, fmt.Errorf("request must be the number of a request, 1 or more")
		}
		num := strconv.FormatInt(int64(n), 10)
		var out map[string]any
		if err := x.get("/clusters/"+esc(id)+"/approvals/"+num, url.Values{"stored": {"1"}}, &out); err != nil {
			return nil, err
		}
		// stored=1: the route does not work out the preview of now (it would ask the cluster). What it says of it is dropped all the same,
		// should an older server ignore the parameter.
		for _, k := range []string{"preview_now", "can_approve", "plan_moved"} {
			delete(out, k)
		}
		// The preview kept of a message to produce says its size, where it goes and whether it conforms, and the digest of its value when
		// no rule of the masking aims at the topic: a digest of a value is still of its content, it is not given.
		// Only for the kinds that may carry a message: `key` and `value` are also the name and the value of a setting of configuration.
		if p, ok := out["preview"]; ok {
			kind, _ := out["kind"].(string)
			if !keepsPreviewWhole(kind) {
				out["preview"] = withoutContentOf(p)
			}
		}
		out["note"] = "The preview is the one kept when the request was asked; the screen works the gesture out again, on the cluster as it is, when someone decides."
		out["link"] = x.link("/c/"+esc(id)+"/approvals", url.Values{"approval": {num}})
		return out, nil
	}
	state := a.str("state")
	if state == "" {
		state = "pending"
	}
	var out map[string]any
	if err := x.get("/clusters/"+esc(id)+"/approvals", url.Values{"state": {state}}, &out); err != nil {
		return nil, err
	}
	out["state"] = state
	out["link"] = x.link("/c/"+esc(id)+"/approvals", nil)
	return out, nil
}

// keepsPreviewWhole says that the preview of a kind of request has no message in it, so nothing is dropped from it. An unknown kind, or none,
// is not one of them: when in doubt, the content is dropped.
func keepsPreviewWhole(kind string) bool {
	if slices.Contains([]string{"topic.config", "topic.create", "topic.partitions", "topic.delete", "topic.purge"}, kind) {
		return true
	}
	for _, p := range []string{"offsets.", "group.", "placement."} {
		if strings.HasPrefix(kind, p) {
			return true
		}
	}
	return false
}

// contentFields are the words of a preview that are, or are drawn from, the content of a message.
var contentFields = []string{"key", "value", "headers", "content", "sha256"}

// withoutContentOf gives a decoded preview without contentFields, at every depth.
func withoutContentOf(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, e := range x {
			if !slices.Contains(contentFields, k) {
				out[k] = withoutContentOf(e)
			}
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = withoutContentOf(e)
		}
		return out
	}
	return v
}

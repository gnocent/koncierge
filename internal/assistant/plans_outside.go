package assistant

import (
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strings"
)

// The three gestures of the end of the reassignments: run again what a job failed, cancel the reassignments that no job of Koncierge
// started, remove the throttles that none accounts for. Each prepares through the preview of the API and writes nothing.

func outsidePlanTools() []*Tool {
	return []*Tool{
		{
			Name: "plan_retry",
			Description: "Prepares the new run of the partitions that a reassignment job left in failure (placement.retry), without running it: each goes to the place the job wanted, " +
				"with the checks of an undo (a partition changed since, already in place, or whose place breaks a rule or stands on a lost broker is left and counted). " +
				"The job is over, not running. Its throttle is the job's own unless rate_mib says another. A job of replication factor is run again only if it was one; the preview asks to type the job number only if the job was destructive (its own name was typed). " +
				"Returns the preview and the link of the page of the job, with the form filled. Operators only.",
			Params: object([]string{"job"}, map[string]any{
				"cluster": argCluster, "job": prop("integer", "The number of the job that ended with failures."),
				"rate_mib": prop("number", "Throttle of the copy, in MiB/s; the job's own by default."),
			}),
			run: planRetry,
		},
		{
			Name: "plan_cancel_outside",
			Description: "Prepares the cancellation of the reassignments that no job of Koncierge started (see moves, outside), without running it: the partitions still moving " +
				"go back to their old replicas, what was copied is lost. A partition finished, sent elsewhere since or whose cancellation could lose messages is left and counted. " +
				"By default every reassignment seen; topics keeps those of some topics. Returns the preview and the link of the page of the reassignments, with the form filled. Operators only.",
			Params: object(nil, map[string]any{
				"cluster": argCluster, "topics": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Only the reassignments of these topics; all by default."},
			}),
			run: planCancelOutside,
		},
		{
			Name: "plan_unthrottle",
			Description: "Prepares the removal of the replication throttles that no job of Koncierge accounts for (see moves, outside), without running it: their values are read again on the cluster " +
				"at the preview, and the removal is checked by the cluster (plan.validated). By default every topic and broker throttled that the panel shows; topics and brokers narrow it. " +
				"Returns the preview and the link of the page of the reassignments, with the form filled. Operators only.",
			Params: object(nil, map[string]any{
				"cluster": argCluster, "topics": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Only the throttles of these topics."},
				"brokers": map[string]any{"type": "array", "items": map[string]any{"type": "integer"}, "description": "Only the throttles of these brokers."},
			}),
			run: planUnthrottle,
		},
	}
}

func movesPage(id string, extra ...string) string {
	p := "/c/" + esc(id) + "/moves"
	if len(extra) > 0 {
		p += "?" + strings.Join(extra, "&")
	}
	return p
}

func planRetry(x *exec, a args) (any, error) {
	id, err := x.cluster(a)
	if err != nil {
		return nil, err
	}
	job, ok := a.num("job")
	if !ok || job < 1 {
		return nil, fmt.Errorf("job is required: the number of the job that ended with failures")
	}
	body := map[string]any{"kind": "placement.retry", "job": int64(job)}
	if _, given := a.num("rate_mib"); given {
		body["rate"] = rateOf(a)
	}
	return x.prepare(id, body, movesPage(id, fmt.Sprintf("job=%d", int64(job))))
}

// outsideRead reads what the last capture shows that no job accounts for, in full (the limits of a form).
func (x *exec) outsideRead(id string) (*outsideSeen, error) {
	var o outsideSeen
	if err := x.get("/clusters/"+esc(id)+"/moves/outside", url.Values{"all": {"1"}}, &o); err != nil {
		return nil, err
	}
	return &o, nil
}

type outsideSeen struct {
	MovesAt         int64 `json:"moves_at"`
	MovesUnread     bool  `json:"moves_unread"`
	MovePartition   int   `json:"move_partitions"`
	MovesTruncated  bool  `json:"moves_truncated"`
	TopicsTruncated bool  `json:"topics_truncated"`
	ThrottleTopics  int   `json:"throttle_topics"`
	BrokersTotal    int   `json:"brokers_total"`
	Moves           []struct {
		Topic string `json:"topic"`
		Parts []struct {
			Partition int   `json:"partition"`
			To        []int `json:"to"`
		} `json:"parts"`
	} `json:"moves"`
	Topics []struct {
		Topic string `json:"topic"`
	} `json:"topics"`
	Brokers []struct {
		ID int `json:"id"`
	} `json:"brokers"`
}

func planCancelOutside(x *exec, a args) (any, error) {
	id, err := x.cluster(a)
	if err != nil {
		return nil, err
	}
	o, err := x.outsideRead(id)
	if err != nil {
		return nil, err
	}
	only := strs(a, "topics")
	type part struct {
		Partition int   `json:"partition"`
		To        []int `json:"to"`
	}
	type topic struct {
		Topic string `json:"topic"`
		Parts []part `json:"parts"`
	}
	var list []topic
	for _, m := range o.Moves {
		if len(only) > 0 && !slices.Contains(only, m.Topic) {
			continue
		}
		t := topic{Topic: m.Topic}
		for _, p := range m.Parts {
			t.Parts = append(t.Parts, part{p.Partition, p.To})
		}
		if len(t.Parts) > 0 {
			list = append(list, t)
		}
	}
	if len(list) == 0 {
		return nil, fmt.Errorf("no reassignment outside Koncierge to cancel in the last capture (moves, outside)")
	}
	// A body weighs 900 KiB at most (it is refused above 1 MiB): the rest waits for the next call, and the answer says so.
	total, sent, size := 0, 0, 0
	for _, t := range list {
		total += len(t.Parts)
	}
	if o.MovesTruncated && len(only) == 0 {
		total = max(total, o.MovePartition)
	}
	for i, t := range list {
		w, _ := json.Marshal(t)
		if size+len(w)+1 > outsideBodyBytes {
			list = list[:i]
			break
		}
		size += len(w) + 1
		sent += len(t.Parts)
	}
	out, err := x.prepare(id, map[string]any{"kind": "placement.cancel", "reassigned": list}, movesPage(id))
	return withCut(out, err, "partitions", sent, total)
}

// outsideBodyBytes is the JSON that a gesture of the panel takes from the list (see diag.OutsideBytesShown).
const outsideBodyBytes = 900 << 10

// withCut tells a prepared plan that it takes n of N objects: the rest is for a next call.
func withCut(out any, err error, what string, n, total int) (any, error) {
	if err != nil || n >= total {
		return out, err
	}
	if m, ok := out.(map[string]any); ok {
		m["cut"] = fmt.Sprintf("This plan takes %d %s of %d; the rest is not touched: prepare it again once this one is done.", n, what, total)
	}
	return out, nil
}

func planUnthrottle(x *exec, a args) (any, error) {
	id, err := x.cluster(a)
	if err != nil {
		return nil, err
	}
	topics, brokers := strs(a, "topics"), ints(a, "brokers")
	var o *outsideSeen
	if len(topics) == 0 && len(brokers) == 0 {
		var err error
		o, err = x.outsideRead(id)
		if err != nil {
			return nil, err
		}
		for _, t := range o.Topics {
			topics = append(topics, t.Topic)
		}
		for _, b := range o.Brokers {
			brokers = append(brokers, b.ID)
		}
	}
	if len(topics) == 0 && len(brokers) == 0 {
		return nil, fmt.Errorf("no throttle outside Koncierge in the last capture (moves, outside)")
	}
	total := len(topics) + len(brokers)
	if o != nil {
		if o.TopicsTruncated {
			total += o.ThrottleTopics - len(o.Topics)
		}
		if o.BrokersTotal > len(o.Brokers) {
			total += o.BrokersTotal - len(o.Brokers)
		}
	}
	// A gesture takes 200 topics and 200 brokers at most.
	topics, brokers = topics[:min(len(topics), 200)], brokers[:min(len(brokers), 200)]
	out, err := x.prepare(id, map[string]any{"kind": "placement.unthrottle", "topics": topics, "brokers": brokers}, movesPage(id))
	return withCut(out, err, "topics and brokers", len(topics)+len(brokers), total)
}

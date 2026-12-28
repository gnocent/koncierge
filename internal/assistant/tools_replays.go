package assistant

import (
	"fmt"
	"net/url"
	"strconv"
)

// replaysTools reads the replays of messages of a cluster: the list that the screen shows and one of them with its partitions.
// It starts, pauses, resumes and cancels none: those are clicks of a person on the screen.
func replaysTools() []*Tool {
	return []*Tool{{
		Name: "replays",
		Description: "The replays of messages of a cluster, as its screen of the replays shows them, from what Koncierge keeps (the cluster is not asked). " +
			"Without job: the list, the newest first, with for each the topic it reads, the topic it writes to, who started it, its state, its progress (partitions, messages and bytes planned and done, the offsets that the retention took) and its dates. " +
			"With job (its number, from the list): that one with its partitions, the range of each and how far it went, " +
			"past 14 partitions also in three rows (progress: before, current, after), and the partitions and the consumer groups of the target topic (absent when not known). " +
			"What a job looks for in the key or the value of the messages, and the messages themselves, are not given. " +
			"Reading only: nothing is started, paused, resumed or cancelled by this tool, those are clicks of a person on the screen.",
		Params: object(nil, map[string]any{
			"cluster": argCluster,
			"job":     prop("integer", "The number of a job (from the list): that one with its partitions."),
		}),
		run: replaysRead,
	}}
}

func replaysRead(x *exec, a args) (any, error) {
	id, err := x.cluster(a)
	if err != nil {
		return nil, err
	}
	var out map[string]any
	if a.given("job") {
		n, ok := a.num("job")
		if !ok || n < 1 || n != float64(int64(n)) {
			return nil, fmt.Errorf("job must be the number of a job, 1 or more")
		}
		num := strconv.FormatInt(int64(n), 10)
		// The route of one job reads what is kept (the store) and never the cluster.
		if err := x.get("/clusters/"+esc(id)+"/replays/"+num, nil, &out); err != nil {
			return nil, err
		}
		out = withoutContentOf(out).(map[string]any)
		out["link"] = x.link("/c/"+esc(id)+"/replays", url.Values{"job": {num}})
		return out, nil
	}
	if err := x.get("/clusters/"+esc(id)+"/replays", nil, &out); err != nil {
		return nil, err
	}
	out = withoutContentOf(out).(map[string]any)
	out["link"] = x.link("/c/"+esc(id)+"/replays", nil)
	return out, nil
}

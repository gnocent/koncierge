package assistant

import (
	"fmt"
	"net/url"
	"slices"
	"strconv"
)

// silenceMinutes are the durations the silence form of the screen offers: 1 h, 4 h, 24 h, 7 days. The plan keeps to them, so that
// the form opens with a block checked and what is shown is what is sent.
var silenceMinutes = []int{60, 240, 1440, 10080}

// alertGestureTools prepares the two gestures of the alerts screen that the web gives as buttons, without doing them:
// « Tout marquer comme vu » and « Mettre en sourdine » for the whole cluster. Each returns the link of the screen where the
// person does it; nothing is written here.
func alertGestureTools() []*Tool {
	return []*Tool{{
		Name: "plan_alerts_seen",
		Description: "Prepares « Tout marquer comme vu » on the alerts that go on of a cluster, without doing it: says how many the person has not opened and gives the link of the " +
			"screen, filtered on them, where its button marks them all seen at once. Nothing is written.",
		Params: object(nil, map[string]any{"cluster": argCluster}),
		run:    planAlertsSeen,
	}, {
		Name: "plan_silence_cluster",
		Description: "Prepares « Mettre en sourdine » for a whole cluster, without doing it: nothing is sent for any alert of the cluster until the silence ends. Checks the duration and " +
			"returns the link of the form, filled, where the person reads it, corrects it and confirms. Nothing is written. Operators only.",
		Params: object(nil, map[string]any{
			"cluster": argCluster,
			"minutes": map[string]any{"type": "integer", "enum": []int{60, 240, 1440, 10080}, "description": "How long the silence lasts, in minutes, as the form offers it: 60 (default), 240, 1440 or 10080 (1 h, 4 h, 24 h, 7 days)."},
			"reason":  prop("string", "Why, plain text (the silence says who and until when)."),
		}),
		run: planSilenceCluster,
	}}
}

func planAlertsSeen(x *exec, a args) (any, error) {
	id, err := x.cluster(a)
	if err != nil {
		return nil, err
	}
	var list struct {
		Items []struct {
			Episode *struct {
				Seen []struct {
					User string `json:"user"`
				} `json:"seen"`
			} `json:"episode"`
		} `json:"items"`
	}
	if err := x.get("/alerts", url.Values{"cluster": {id}}, &list); err != nil {
		return nil, err
	}
	unseen := 0
	for _, it := range list.Items {
		if it.Episode == nil {
			continue
		}
		seen := false
		for _, s := range it.Episode.Seen {
			seen = seen || s.User == x.env.User.Name
		}
		if !seen {
			unseen++
		}
	}
	return map[string]any{
		"cluster": id, "going_on": len(list.Items), "not_seen_by_you": unseen,
		"link": x.link("/c/"+esc(id)+"/alerts", url.Values{"status": {"not_seen"}}),
		"note": "Nothing was marked. The link opens the alerts going on that the person has not opened; « Tout marquer comme vu » in the bar marks them all.",
	}, nil
}

func planSilenceCluster(x *exec, a args) (any, error) {
	id, err := x.cluster(a)
	if err != nil {
		return nil, err
	}
	minutes := 60
	if n, ok := a.num("minutes"); ok {
		minutes = int(n)
	}
	if !slices.Contains(silenceMinutes, minutes) {
		return nil, fmt.Errorf("the form offers 60, 240, 1440 or 10080 minutes (1 h, 4 h, 24 h, 7 days): %d is not one of them", minutes)
	}
	reason := a.str("reason")
	if len([]rune(reason)) > 200 {
		return nil, fmt.Errorf("the reason is 200 characters at most")
	}
	// The cluster is read, as the person: an unknown one, or one without a role, answers as unknown.
	if err := x.get("/alerts", url.Values{"cluster": {id}}, nil); err != nil {
		return nil, err
	}
	q := url.Values{"view": {"rules"}, "silence": {"cluster"}, "minutes": {strconv.Itoa(minutes)}}
	if reason != "" {
		q.Set("reason", reason)
	}
	return map[string]any{
		"cluster": id, "minutes": minutes, "reason": reason,
		"link": x.link("/c/"+esc(id)+"/alerts", q),
		"note": "Nothing was silenced. The link opens the form filled for the whole cluster: the person checks and confirms it there (operators only).",
	}, nil
}

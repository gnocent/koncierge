package assistant

import (
	"errors"
	"fmt"
	"math"
	"net/url"
)

// metricsListed bounds the metrics an answer names: a host with many file systems, disks
// and interfaces has dozens.
const metricsListed = 60

// brokerMetrics answers "how is this broker doing inside?" and "how is this host?": the
// latest value of each metric its agent gives, with the mean of the last 15 minutes and
// where it goes. The API does the reading; the answer is boiled down to figures and the
// link of the screen, and holds neither an address with a credential nor a secret.
func brokerMetrics(x *exec, a args) (any, error) {
	id, err := x.cluster(a)
	if err != nil {
		return nil, err
	}
	n, isBroker := a.num("broker")
	host := a.str("host")
	if isBroker == (host != "") {
		return nil, errors.New("give a broker (its id) or a host (its name as the map shows it), one of the two")
	}
	q := url.Values{}
	if err := x.at(a, q); err != nil {
		return nil, err
	}
	path, screen, what := "", "", ""
	if isBroker {
		path = fmt.Sprintf("/clusters/%s/brokers/%d/metrics", esc(id), int(n))
		screen, what = fmt.Sprintf("/c/%s/b/%d", esc(id), int(n)), "brokers"
	} else {
		path = fmt.Sprintf("/clusters/%s/hosts/%s/metrics", esc(id), esc(host))
		screen, what = fmt.Sprintf("/c/%s/m/%s", esc(id), esc(host)), "hosts"
	}
	link := x.link(screen, q)
	var r struct {
		At     int64  `json:"at"`
		Live   bool   `json:"live"`
		Source string `json:"source"`
		State  *struct {
			OK      bool     `json:"ok"`
			Tried   bool     `json:"tried"`
			Since   int64    `json:"since"`
			OKAt    int64    `json:"ok_at"`
			Error   string   `json:"error"`
			Denied  bool     `json:"denied"`
			Missing []string `json:"missing"`
			Brokers []int32  `json:"brokers"`
			Control bool     `json:"controller"`
		} `json:"state"`
		Items []struct {
			Metric  string   `json:"metric"`
			Item    string   `json:"item"`
			Unit    string   `json:"unit"`
			Value   *float64 `json:"value"`
			Avg     *float64 `json:"avg_15m"`
			Trend   string   `json:"trend"`
			Missing bool     `json:"missing"`
		} `json:"items"`
		Lacking []struct {
			Metric string `json:"metric"`
		} `json:"lacking"`
	}
	if err := x.get(path, q, &r); err != nil {
		var f *apiFailure
		if errors.As(err, &f) && f.code == "no_metrics" {
			// The screen of the object exists all the same: its link, and the opening when asked.
			return opening(a, map[string]any{"cluster": id, "state": "none", "link": link,
				"problem": "This cluster does not read the metrics of its " + what + ": its configuration declares no agent for them. There is nothing to tell."}, link), nil
		}
		return nil, err
	}
	type metric struct {
		Metric string   `json:"metric"`
		Item   string   `json:"item,omitempty"`
		Unit   string   `json:"unit"`
		Value  *float64 `json:"value"`
		Avg15m *float64 `json:"avg_15m,omitempty"`
		Trend  string   `json:"trend,omitempty"`
	}
	var shown []metric
	var without []string
	for _, it := range r.Items {
		if it.Value == nil && it.Avg == nil {
			if it.Item == "" {
				without = append(without, it.Metric)
			}
			continue
		}
		shown = append(shown, metric{it.Metric, it.Item, it.Unit, sig(it.Value), sig(it.Avg), it.Trend})
	}
	ans := map[string]any{"cluster": id, "at": x.date(r.At), "live": r.Live, "source": r.Source, "link": link}
	if isBroker {
		ans["broker"] = int(n)
	} else {
		ans["host"] = host
	}
	if s := r.State; s != nil {
		ans["answering"] = s.OK
		if !s.OK && s.Tried {
			ans["silent_since"] = x.date(s.Since)
			ans["error"] = clip(s.Error, 300)
			ans["note"] = "The agent does not answer: the figures are the last ones it gave."
			if s.Denied {
				ans["denied"] = "The agent refuses the credentials."
			}
		}
		if len(s.Missing) > 0 {
			ans["missing_from_the_agent"] = s.Missing
		}
		if len(s.Brokers) > 0 {
			ans["brokers"] = s.Brokers
		}
		if s.Control {
			ans["controller"] = true
		}
	}
	if len(r.Lacking) > 0 {
		lacking := make([]string, len(r.Lacking))
		for i, l := range r.Lacking {
			lacking[i] = l.Metric
		}
		ans["missing_from_the_agent"] = lacking
	}
	if len(without) > 0 {
		ans["no_value"] = without
	}
	if len(shown) == 0 && len(without) == 0 {
		ans["note"] = "No value yet: the agent has not been read, or not for that date."
	}
	if !isBroker && a.str("at") == "" {
		if paces, err := x.diskPace(id, "host", host); err != nil {
			ans["disk_pace_unavailable"] = err.Error()
		} else if len(paces) > 0 {
			ans["disk_pace"] = top(paces, pacedMounts)
			if len(paces) > pacedMounts {
				ans["disk_pace_left_out"] = len(paces) - pacedMounts
			}
		}
	}
	return opening(a, fit(ans, "metrics", top(shown, metricsListed)), link), nil
}

// sig keeps four significant digits of a value, where a ratio of 0.0123 and a rate of 12,345,678
// both stay readable; nil stays nil.
func sig(v *float64) *float64 {
	if v == nil {
		return nil
	}
	x := *v
	if x == 0 || math.IsNaN(x) || math.IsInf(x, 0) {
		return &x
	}
	scale := math.Pow(10, 3-math.Floor(math.Log10(math.Abs(x))))
	x = math.Round(x*scale) / scale
	return &x
}

package assistant

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
)

// streamsTools are the tools of Kafka Streams: the applications deduced from the groups and the names of the topics, and the page of one.
// They read what the screens read (the route of the applications and that of one, never the cluster) and no message.
func streamsTools() []*Tool {
	return []*Tool{{
		Name: "streams_apps",
		Description: "The Kafka Streams applications of a cluster, as the Streams screen lists them (deduced from the consumer groups and the names of the internal topics, never read in the applications): " +
			"for each its confidence (certain or probable), state, members, lag, the age of the oldest unread message, the speeds read and written on the topics it reads, its steps (lag, age, stores with size and copies), " +
			"what is wrong with it (findings, bad before warn: stopped, behind, rising (the lag of a step doubles, unread_now), one_copy, instances_left, foreign_reader, repart_stuck, not_compacted), the largest lag and age of 24 hours, the machines now and the count of before, the time an instance would need to come back (about, from the last restoration retained) when it is known, " +
			"the anomalies (a repartition topic that another consumer group reads) and the findings on its internal topics. " +
			"Then what the applications left behind (internal topics judged abandoned, topics with a generated name whose application is gone): with the reason when nothing can be judged " +
			"(less than 7 days of history, a reading incomplete, no Describe right), which is not 'none'. Unknown is said as unknown with its reason, never 0. computing true: the calculation of the background is not over yet. " +
			"At a date (at) nothing is judged: no machines, no count of before, no orphans. Reads no message. For one application with its stores, restorations and changes of topology: streams_app.",
		Params: object(nil, map[string]any{
			"cluster": argCluster,
			"limit":   prop("integer", "How many applications at most (30 by default, 100 at most); the total is always given."),
			"at":      argAt,
		}),
		run: streamsApps,
	}, {
		Name: "streams_app",
		Description: "One Kafka Streams application, as its page shows it: its machines (instances) now with what each reads and the count of before with the date of the drop (between two readings), " +
			"the lag of each step (sub-topology) with the start and now, the state it keeps (by store, by instance a floor and a ceiling) and whether a store is attached to its step for sure or only supposed, " +
			"the restorations seen (one line by instance that received partitions) with whether each is retained for the estimate or the reason it is not, the estimates of the time to come back " +
			"(a range when stores are approximate; without a retained restoration there is no duration, said 'unknown'), the changes of topology, the internal topics left behind (silent, idle, abandoned), " +
			"the presence of its instances over 7 days from the history of the consumer group (when each was in the consumer group, the rebalances, 'history too short' when the history does not go back 7 days), the checks (one copy, not compacted, repartition not purged), the findings as streams_apps gives them, the age of the oldest unread message by step, the copies of each store, the instances gone with their address and what they carried, and what the deduction does not see (blind). Unknown is said with its reason, never 0. Reads no message. The list: streams_apps.",
		Params: object([]string{"app"}, map[string]any{
			"cluster": argCluster,
			"app":     prop("string", "The application, which is its consumer group (application.id)."),
			"limit":   prop("integer", "How many lines at most in each list (20 by default, 60 at most); the totals are always given."),
			"at":      argAt,
		}),
		run: streamsApp,
	}}
}

const (
	whyNotJudgedAtADate = "nothing is judged at a date of the past"
	whyComputing        = "the first calculation of the background is not over"

	streamsBehindNotJudged = "behind is not judged, a topic with unread messages has no age"
)

// streamsWhyNull says why a field that the pass fills is not there.
func streamsWhyNull(live, computing bool) string {
	if !live {
		return whyNotJudgedAtADate
	}
	if computing {
		return whyComputing
	}
	return "not known"
}

func streamsApps(x *exec, a args) (any, error) {
	id, err := x.cluster(a)
	if err != nil {
		return nil, err
	}
	q := url.Values{}
	if err := x.at(a, q); err != nil {
		return nil, err
	}
	var l struct {
		At        int64 `json:"at"`
		Live      bool  `json:"live"`
		PassAt    int64 `json:"pass_at"`
		NowMs     int64 `json:"now_ms"`
		Computing bool  `json:"computing"`
		Items     []struct {
			Name          string `json:"name"`
			Confidence    string `json:"confidence"`
			Basis         string `json:"basis"`
			State         string `json:"state"`
			Members       int    `json:"members"`
			Subtopologies int    `json:"subtopologies"`
			Stores        int    `json:"stores"`
			Sources       []string
			Lag           int64 `json:"lag"`
			LagKnown      bool  `json:"lag_known"`
			LagLeftOut    int64 `json:"lag_left_out"`
			// LagRising: the pass judged that the lag rises; null when it did not judge every step.
			LagRising *bool `json:"lag_rising"`
			Anomalies []struct {
				Topic string `json:"topic"`
				Group string `json:"group"`
				Lag   int64  `json:"lag"`
			} `json:"anomalies"`
			Instances    *streamsInstancesIn `json:"instances"`
			BehindMs     *int64              `json:"behind_ms"`
			BehindJudged *bool               `json:"behind_judged"`
			Read         *float64            `json:"read"`
			Produced     *float64            `json:"produced"`
			Steps        []struct {
				Index      int    `json:"index"`
				Partitions int    `json:"partitions"`
				Reads      string `json:"reads"`
				Lag        int64  `json:"lag"`
				LagKnown   bool   `json:"lag_known"`
				BehindMs   *int64 `json:"behind_ms"`
				Stores     []struct {
					Name   string `json:"name"`
					Bytes  *int64 `json:"bytes"`
					Copies *int   `json:"copies"`
					Approx bool   `json:"approx"`
				} `json:"stores"`
			} `json:"steps"`
			Findings  []streamsFindingIn `json:"findings"`
			Day       *streamsGridIn     `json:"day"`
			KeptTotal *int64             `json:"kept_total"`
			// KeptTotalWhy: why KeptTotal is null (broker_silent, describe_denied, unknown).
			KeptTotalWhy string `json:"kept_total_why"`
			Checks       []struct {
				Check string `json:"check"`
				Topic string `json:"topic"`
			} `json:"checks"`
			Back *struct {
				Lo int64 `json:"lo_ms"`
				Hi int64 `json:"hi_ms"`
			} `json:"back"`
		} `json:"items"`
		Orphans *struct {
			Judged      bool    `json:"judged"`
			Reason      *string `json:"reason"`
			HistoryDays int     `json:"history_days"`
			Items       []struct {
				Topic       string `json:"topic"`
				App         string `json:"app"`
				Repartition bool   `json:"repartition"`
				LastWrite   int64  `json:"last_write"`
				Abandoned   bool   `json:"abandoned"`
				Partitions  *int   `json:"partitions"`
				Bytes       *int64 `json:"bytes"`
			} `json:"items"`
		} `json:"orphans"`
	}
	if err := x.get("/clusters/"+esc(id)+"/streams", q, &l); err != nil {
		return nil, err
	}
	why := streamsWhyNull(l.Live, l.Computing)
	type check struct {
		Check string `json:"check"`
		Topic string `json:"topic"`
	}
	type anomaly struct {
		Topic       string `json:"repartition_topic"`
		ReadByGroup string `json:"read_by_group"`
		Lag         *int64 `json:"lag_of_that_group,omitempty"`
	}
	type stepStore struct {
		Name     string `json:"store"`
		Bytes    any    `json:"bytes"`
		Copies   any    `json:"copies"`
		Attached string `json:"attached"`
	}
	type step struct {
		Step       int         `json:"step"`
		Partitions int         `json:"partitions"`
		Reads      string      `json:"reads_repartition,omitempty"`
		Lag        any         `json:"lag"`
		Age        any         `json:"oldest_unread_age_s"`
		Stores     []stepStore `json:"stores,omitempty"`
	}
	type app struct {
		Name          string         `json:"name"`
		Confidence    string         `json:"confidence"`
		Basis         string         `json:"basis"`
		State         string         `json:"state"`
		Members       int            `json:"members"`
		Subtopologies int            `json:"subtopologies_at_least"`
		Stores        int            `json:"stores"`
		Lag           *int64         `json:"lag,omitempty"`
		LagLeftOut    *int64         `json:"lag_left_out_abandoned_topics,omitempty"`
		LagUnknown    string         `json:"lag_unknown,omitempty"`
		LagRising     any            `json:"lag_rising"`
		Instances     *int           `json:"instances,omitempty"`
		InstancesNote string         `json:"instances_unknown,omitempty"`
		Before        map[string]any `json:"before,omitempty"`
		StateKept     *int64         `json:"state_kept_bytes,omitempty"`
		Age           any            `json:"oldest_unread_age_s"`
		Read          any            `json:"read_msg_per_s"`
		Produced      any            `json:"written_to_sources_msg_per_s"`
		Steps         []step         `json:"steps"`
		Findings      []any          `json:"findings"`
		Last24h       string         `json:"last_24_hours"`
		StateKeptNote string         `json:"state_kept_unknown,omitempty"`
		BackS         []float64      `json:"time_to_come_back_about_s,omitempty"`
		BackUnknown   string         `json:"time_to_come_back_unknown,omitempty"`
		Anomalies     []anomaly      `json:"anomalies,omitempty"`
		Checks        []check        `json:"checks,omitempty"`
		Link          string         `json:"link"`
	}
	limit := a.limit(30, 100)
	items := []app{}
	var undated []string // the applications whose delay is not judged
	for _, it := range l.Items {
		if len(items) == limit {
			break
		}
		o := app{Name: it.Name, Confidence: it.Confidence, Basis: it.Basis, State: it.State, Members: it.Members, Subtopologies: it.Subtopologies, Stores: it.Stores,
			Link: x.link("/c/"+esc(id)+"/streams/"+esc(it.Name), q)}
		if it.LagKnown {
			lag := it.Lag
			o.Lag = &lag
			if it.LagLeftOut > 0 {
				left := it.LagLeftOut
				o.LagLeftOut = &left
			}
		} else {
			o.LagUnknown = "no position known for the group"
		}
		o.LagRising = streamsRisingSay(it.LagRising)
		o.Instances, o.InstancesNote, o.Before = streamsInstancesOf(x, it.Instances, why)
		o.StateKept = it.KeptTotal
		o.Age, o.Read, o.Produced = streamsAgeSay(it.BehindMs, why, l.Live && !l.Computing), streamsSpeedSay(it.Read), streamsSpeedSay(it.Produced)
		if it.BehindJudged != nil && !*it.BehindJudged {
			o.Age = "unknown: " + streamsBehindNotJudged
			undated = append(undated, it.Name)
		}
		o.Findings, o.Last24h = streamsFindingsSay(x, it.Findings), streamsDaySay(it.Day, why)
		o.Steps = []step{}
		for _, s := range it.Steps {
			st := step{Step: s.Index, Partitions: s.Partitions, Reads: s.Reads, Lag: streamsLagSay(s.Lag, s.LagKnown), Age: streamsAgeSay(s.BehindMs, why, l.Live && !l.Computing)}
			for _, sv := range s.Stores {
				p := stepStore{Name: sv.Name, Bytes: "unknown: " + why, Copies: "unknown: " + why, Attached: "sure"}
				if l.Live && !l.Computing && it.KeptTotalWhy != "" {
					p.Bytes = "unknown: " + streamsWhyCodes.say(it.KeptTotalWhy)
				}
				if sv.Bytes != nil {
					p.Bytes = *sv.Bytes
				}
				if sv.Copies != nil {
					p.Copies = *sv.Copies
				}
				if sv.Approx {
					p.Attached = "supposed"
				}
				st.Stores = append(st.Stores, p)
			}
			o.Steps = append(o.Steps, st)
		}
		if it.KeptTotal == nil && it.Instances != nil && it.KeptTotalWhy != "" {
			o.StateKeptNote = "unknown: " + streamsWhyCodes.say(it.KeptTotalWhy)
		}
		if it.Back != nil {
			o.BackS = []float64{round(float64(it.Back.Lo) / 1000), round(float64(it.Back.Hi) / 1000)}
		} else {
			o.BackUnknown = "unknown: no restoration retained to base it on, or a size of the state is missing (" + why + ")"
			if l.Live && !l.Computing {
				o.BackUnknown = "unknown: no restoration retained to base it on, or a size of the state is missing"
			}
		}
		for _, an := range it.Anomalies {
			an2 := anomaly{Topic: an.Topic, ReadByGroup: an.Group}
			if an.Lag > 0 {
				lag := an.Lag
				an2.Lag = &lag
			}
			o.Anomalies = append(o.Anomalies, an2)
		}
		for _, c := range it.Checks {
			o.Checks = append(o.Checks, check{c.Check, c.Topic})
		}
		items = append(items, o)
	}
	ans := map[string]any{"cluster": id, "at": x.date(l.At), "live": l.Live, "computing": l.Computing, "pass_at": streamsDateOrNull(x, l.PassAt), "now_ms": l.NowMs, "applications_total": len(l.Items),
		"link": x.link("/c/"+esc(id)+"/streams", q),
		"note": "Applications are deduced from the consumer groups and the names of the topics, never read in them. Unknown fields say why and are never 0. time_to_come_back_about_s is [floor, ceiling] in seconds, from the rate of the last retained restoration."}
	ans["findings_judged"] = streamsFindingsJudged(l.Live && !l.Computing)
	if len(undated) > 0 {
		ans["findings_judged"] = fmt.Sprintf("%s; %s: %s", ans["findings_judged"], streamsBehindNotJudged, strings.Join(undated, ", "))
	}
	if l.Orphans == nil {
		ans["orphans"] = map[string]any{"judged": false, "reason": why}
	} else {
		o := l.Orphans
		type orphan struct {
			Topic        string `json:"topic"`
			Application  string `json:"application"`
			Repartition  bool   `json:"repartition"`
			LastWrite    string `json:"last_write,omitempty"`
			NoLastWrite  bool   `json:"last_write_unknown,omitempty"`
			Abandoned    bool   `json:"abandoned"`
			Partitions   *int   `json:"partitions,omitempty"`
			BytesOneCopy *int64 `json:"bytes_one_copy,omitempty"`
		}
		m := map[string]any{"judged": o.Judged, "orphans_total": len(o.Items)}
		if !o.Judged {
			r := "unknown"
			if o.Reason != nil {
				r = *o.Reason
			}
			m["reason"] = streamsOrphanReason(r, o.HistoryDays)
			m["reason_code"] = r
		}
		os := []orphan{}
		for _, it := range o.Items {
			if len(os) == limit {
				break
			}
			p := orphan{Topic: it.Topic, Application: it.App, Repartition: it.Repartition, Abandoned: it.Abandoned, Partitions: it.Partitions, BytesOneCopy: it.Bytes,
				LastWrite: x.date(it.LastWrite), NoLastWrite: it.LastWrite <= 0}
			os = append(os, p)
		}
		m["items"] = os
		if len(os) < len(o.Items) {
			m["cut"] = fmt.Sprintf("%d more orphans left out: the total is given", len(o.Items)-len(os))
		}
		ans["orphans"] = m
	}
	return fit(ans, "applications", items), nil
}

// streamsFindingIn is one thing the server finds wrong with an application.
type streamsFindingIn struct {
	Code   string `json:"code"`
	Level  string `json:"level"`
	Topic  string `json:"topic"`
	Group  string `json:"group"`
	Step   *int   `json:"step"`
	Count  int    `json:"count"`
	Before int    `json:"before"`
	Since  int64  `json:"since"`
	Value  int64  `json:"value"`
}

// streamsGridIn is a curve of the server: a cell without a reading is nil.
type streamsGridIn struct {
	Lag    []*int64 `json:"lag"`
	Behind []*int64 `json:"behind"`
}

// streamsFindingsSay gives the findings in the order of the server, the value under the name of what it is.
func streamsFindingsSay(x *exec, fs []streamsFindingIn) []any {
	out := []any{}
	for _, f := range fs {
		m := map[string]any{"code": f.Code, "level": f.Level}
		if f.Topic != "" {
			m["topic"] = f.Topic
		}
		if f.Group != "" {
			m["read_by_group"] = f.Group
		}
		if f.Step != nil {
			m["step"] = *f.Step
		}
		if f.Count > 0 {
			m["count"] = f.Count
		}
		if f.Before > 0 {
			m["instances_before"] = f.Before
		}
		if f.Since > 0 {
			m["since"] = x.date(f.Since)
		}
		switch f.Code {
		case "behind":
			m["oldest_unread_age_s"] = round(float64(f.Value) / 1000)
		case "rising":
			m["unread_now"] = f.Value
		case "repart_stuck":
			m["bytes_gained"] = f.Value
		}
		out = append(out, m)
	}
	return out
}

// streamsFindingsJudged says what an empty list of findings stands for.
func streamsFindingsJudged(judged bool) string {
	if judged {
		return "findings is empty when nothing is found in what is judged: the internal topics only for a certain application, the departures only with enough history"
	}
	return "here only stopped, behind (on the topics read, not the repartitions) and foreign_reader are judged: an empty list does not say the rest is fine"
}

func streamsLagSay(lag int64, known bool) any {
	if !known {
		return "unknown: no position known"
	}
	return lag
}

// streamsAgeSay is the age of the oldest message not read; judged false: why says why the pass dates less.
func streamsAgeSay(ms *int64, why string, judged bool) any {
	switch {
	case ms != nil:
		return round(float64(*ms) / 1000)
	case !judged:
		return "unknown: not dated (" + why + ")"
	}
	return "unknown: not dated"
}

func streamsSpeedSay(r *float64) any {
	if r == nil {
		return "unknown: not measured on every topic it covers"
	}
	return round(*r)
}

// streamsDaySay stands for the curves of 24 hours: their largest lag and age.
func streamsDaySay(g *streamsGridIn, why string) string {
	if g == nil {
		return "unknown: " + why
	}
	largest := func(col []*int64) *int64 {
		var out *int64
		for _, v := range col {
			if v != nil && (out == nil || *v > *out) {
				out = v
			}
		}
		return out
	}
	lag, age := "unknown (nothing recorded)", "unknown (nothing recorded)"
	if v := largest(g.Lag); v != nil {
		lag = fmt.Sprintf("%d messages", *v)
	}
	if v := largest(g.Behind); v != nil {
		age = fmt.Sprintf("%d s", *v)
	}
	return "largest unread: " + lag + "; largest age of the oldest unread message: " + age
}

// streamsRisingSay is lag_rising as the pass judged it: true, false, or an unknown that says why (never false by default).
func streamsRisingSay(r *bool) any {
	if r == nil {
		return "unknown: a step has no curve, or its curve is not read now, or the pass has not judged it"
	}
	return *r
}

func streamsOrphanReason(code string, days int) string {
	switch code {
	case "short_history":
		return fmt.Sprintf("nothing is judged: %d whole days of captures read, 7 are needed", days)
	case "partial":
		return "nothing is judged: a coordinator did not answer or a reading of the period is incomplete"
	case "no_describe":
		return "nothing is judged: the account lacks the Describe right on the cluster, groups may be hidden"
	}
	return "nothing is judged: the reading does not allow to say"
}

// streamsInstancesIn is the instances of the list and of the page, the shared part: the count of before is the same.
type streamsInstancesIn struct {
	Known bool `json:"known"`
	// Why: why the members are unknown (describe_denied, coordinator_silent, describe_failed, unknown).
	Why   string `json:"why"`
	Items []struct {
		ID   string `json:"id"`
		Host string `json:"host"`
	} `json:"items"`
	Before streamsBeforeIn `json:"before"`
}

type streamsBeforeIn struct {
	State    string `json:"state"`
	Now      int    `json:"now"`
	Count    int    `json:"count"`
	DropFrom int64  `json:"drop_from"`
	DropTo   int64  `json:"drop_to"`
	Red      bool   `json:"red"`
	Why      string `json:"why"`
}

// streamsInstancesOf is the number of machines now (nil when unknown, with the reason) and the count of before, as the page of the application says it.
func streamsInstancesOf(x *exec, in *streamsInstancesIn, why string) (n *int, note string, before map[string]any) {
	if in == nil {
		return nil, why, nil
	}
	if !in.Known || in.Items == nil {
		return nil, "unknown: " + streamsWhyCodes.say(in.Why), nil
	}
	c := len(in.Items)
	return &c, "", streamsBefore(x, in.Before)
}

// streamsWhyCodes says in words the codes of the server for a value that is null.
type streamsWhyMap map[string]string

var streamsWhyCodes = streamsWhyMap{
	"broker_silent":      "a broker did not answer",
	"describe_denied":    "the right Describe is missing",
	"coordinator_silent": "the coordinator of the consumer group did not answer",
	"describe_failed":    "the members could not be read",
	"unknown":            "the cause is not known",
}

func (m streamsWhyMap) say(code string) string {
	if w, ok := m[code]; ok {
		return w
	}
	return "the members were refused or not read"
}

// streamsDateOrNull is the date of a pass, null when the server says none (0).
func streamsDateOrNull(x *exec, ms int64) any {
	if ms <= 0 {
		return nil
	}
	return x.date(ms)
}

func streamsBefore(x *exec, b streamsBeforeIn) map[string]any {
	m := map[string]any{"state": b.State, "now": b.Now, "red": b.Red}
	if b.State == "unknown" || b.Count == 0 {
		m["count_before"] = "unknown (refused, a reading missing, less than 24 h of history, or none above 0 in the 15 days)"
	} else {
		m["count_before"] = b.Count
	}
	if b.Why != "" {
		m["why"] = b.Why
	}
	if b.DropFrom > 0 || b.DropTo > 0 {
		m["drop_between"] = []string{x.date(b.DropFrom), x.date(b.DropTo)}
	} else if b.State == "dropped" {
		m["drop_date"] = "unknown"
	}
	return m
}

func streamsApp(x *exec, a args) (any, error) {
	id, err := x.cluster(a)
	if err != nil {
		return nil, err
	}
	name := a.str("app")
	if name == "" {
		return nil, errors.New("app is required: the application, which is its consumer group (streams_apps lists them)")
	}
	q := url.Values{}
	if err := x.at(a, q); err != nil {
		return nil, err
	}
	var p streamsAppIn
	if err := x.get("/clusters/"+esc(id)+"/streams/"+esc(name), q, &p); err != nil {
		var f *apiFailure
		if errors.As(err, &f) && f.code == "not_found" && f.msg == "unknown application" {
			return nil, fmt.Errorf("%s is not a Kafka Streams application of this cluster (streams_apps lists them)", name)
		}
		return nil, err
	}
	return streamsAppAnswer(x, id, name, q, a.limit(20, 60), &p), nil
}

// streamsAppIn is the page of one application, as the route gives it.
type streamsAppIn struct {
	At           int64 `json:"at"`
	Live         bool  `json:"live"`
	PassAt       int64 `json:"pass_at"`
	NowMs        int64 `json:"now_ms"`
	HistoryStart int64 `json:"history_start"`
	// Presence is the series of the 7 days from the history of the group; null when the history cannot say (PresenceWhy).
	Presence *struct {
		From, To, Since int64
		TooShort        bool `json:"too_short"`
		Instances       []struct {
			ID    string `json:"id"`
			Host  string `json:"host"`
			Spans []struct {
				From int64 `json:"from"`
				To   int64 `json:"to"`
			} `json:"spans"`
		} `json:"instances"`
		Rebalances []struct {
			At   int64  `json:"at"`
			Kind string `json:"kind"`
		} `json:"rebalances"`
		CountedAt []int64 `json:"counted_at"`
	} `json:"presence"`
	PresenceWhy   string `json:"presence_why"`
	Computing     bool   `json:"computing"`
	Name          string `json:"name"`
	Confidence    string `json:"confidence"`
	Basis         string `json:"basis"`
	State         string `json:"state"`
	Members       int    `json:"members"`
	Subtopologies []struct {
		Index      int      `json:"index"`
		Partitions int      `json:"partitions"`
		Reads      string   `json:"reads"`
		Stores     []string `json:"stores"`
	} `json:"subtopologies"`
	Repartitions []struct {
		Topic      string `json:"topic"`
		Partitions int    `json:"partitions"`
		From       int    `json:"from"`
		To         int    `json:"to"`
		Certain    bool   `json:"certain"`
		Lag        int64  `json:"lag"`
		LagKnown   bool   `json:"lag_known"`
		BehindMs   *int64 `json:"behind_ms"`
	} `json:"repartitions"`
	Stores []struct {
		Name        string `json:"name"`
		Changelog   string `json:"changelog"`
		Partitions  int    `json:"partitions"`
		Subtopology int    `json:"subtopology"`
		Approx      bool   `json:"approx"`
	} `json:"stores"`
	Sources []struct {
		Topic      string   `json:"topic"`
		Partitions int      `json:"partitions"`
		Lag        int64    `json:"lag"`
		LagKnown   bool     `json:"lag_known"`
		BehindMs   *int64   `json:"behind_ms"`
		Read       *float64 `json:"read"`
		Produced   *float64 `json:"produced"`
	} `json:"sources"`
	BehindMs     *int64             `json:"behind_ms"`
	BehindJudged *bool              `json:"behind_judged"`
	Read         *float64           `json:"read"`
	Produced     *float64           `json:"produced"`
	Findings     []streamsFindingIn `json:"findings"`
	Day          *streamsGridIn     `json:"day"`
	Written      []string           `json:"written"`
	WrittenSeen  bool               `json:"written_seen"`
	Lag          int64              `json:"lag"`
	LagKnown     bool               `json:"lag_known"`
	LagLeftOut   int64              `json:"lag_left_out"`
	Anomalies    []struct {
		Topic string `json:"topic"`
		Group string `json:"group"`
		Lag   int64  `json:"lag"`
	} `json:"anomalies"`
	Blind []string `json:"blind"`
	Lags  []struct {
		Index  int   `json:"index"`
		Known  bool  `json:"known"`
		First  int64 `json:"first"`
		Now    int64 `json:"now"`
		Rising bool  `json:"rising"`
		// NowKnown false: the last point is too old, the lag "now" is not known.
		NowKnown bool `json:"now_known"`
	} `json:"lags"`
	Instances *struct {
		Known bool   `json:"known"`
		Why   string `json:"why"`
		Items []struct {
			ID         string `json:"id"`
			Host       string `json:"host"`
			NoSuffix   bool   `json:"no_suffix"`
			AtLeast    bool   `json:"at_least"`
			Partitions int    `json:"partitions"`
			Threads    []struct {
				Name       string `json:"name"`
				Partitions int    `json:"partitions"`
			} `json:"threads"`
			Assigned []struct {
				Topic      string `json:"topic"`
				Partitions []int  `json:"partitions"`
			} `json:"assigned"`
		} `json:"items"`
		Before streamsBeforeIn `json:"before"`
		// Carried: the instances gone; null when the history does not give the assignment of before.
		Carried []struct {
			ID   string `json:"id"`
			Host string `json:"host"`
			Read int    `json:"read"`
			Rep  int    `json:"rep"`
		} `json:"carried"`
	} `json:"instances"`
	Changes []struct {
		At          int64    `json:"at"`
		Lo          int64    `json:"lo"`
		Appeared    []string `json:"appeared"`
		Disappeared []string `json:"disappeared"`
	} `json:"changes"`
	Restores []struct {
		Receiver   string `json:"receiver"`
		From       int64  `json:"from"`
		To         int64  `json:"to"`
		Bytes      int64  `json:"bytes"`
		Partitions int    `json:"partitions"`
		Verdict    string `json:"verdict"`
	} `json:"restores"`
	Estimates []struct {
		ID       string         `json:"id"`
		Host     string         `json:"host"`
		Known    bool           `json:"known"`
		Reason   string         `json:"reason"`
		Rate     float64        `json:"rate"`
		MinMs    int64          `json:"min_ms"`
		MaxMs    int64          `json:"max_ms"`
		Range    bool           `json:"range"`
		Others   []float64      `json:"others"`
		Excluded map[string]int `json:"excluded"`
	} `json:"estimates"`
	KeptState *struct {
		Complete  bool   `json:"complete"`
		AllApprox bool   `json:"all_approx"`
		Total     *int64 `json:"total"`
		Why       string `json:"why"`
		CopiesMin int    `json:"copies_min"`
		CopiesMax int    `json:"copies_max"`
		Stores    []struct {
			Name        string `json:"name"`
			Changelog   string `json:"changelog"`
			Bytes       *int64 `json:"bytes"`
			Why         string `json:"why"`
			Approx      bool   `json:"approx"`
			Subtopology int    `json:"subtopology"`
			Copies      *int   `json:"copies"`
		} `json:"stores"`
		ByInstance []struct {
			ID    string `json:"id"`
			Host  string `json:"host"`
			Floor int64  `json:"floor"`
			Ceil  int64  `json:"ceil"`
		} `json:"by_instance"`
	} `json:"kept_state"`
	Lives []struct {
		Topic       string `json:"topic"`
		Repartition bool   `json:"repartition"`
		Status      string `json:"status"`
		Appeared    int64  `json:"appeared"`
		LastWrite   int64  `json:"last_write"`
		OpenSince   int64  `json:"open_since"`
	} `json:"lives"`
	Checks []struct {
		Check   string  `json:"check"`
		Topic   string  `json:"topic"`
		Since   int64   `json:"since"`
		Value   int64   `json:"value"`
		Gesture bool    `json:"gesture"`
		Copies  int     `json:"copies"`
		Brokers []int32 `json:"brokers"`
	} `json:"checks"`
}

// streamsVerdictWhy says in words why a restoration is not retained for the estimate.
var streamsVerdictWhy = map[string]string{
	"kept":          "retained for the estimate",
	"open":          "still going on: not retained yet",
	"short":         "under 2 minutes: not retained",
	"full_restart":  "every instance restarted: not retained",
	"topology":      "within 30 minutes of a change of topology: not retained",
	"redeploy":      "half of the instances changed in 10 minutes (a redeployment): not retained",
	"no_sure_store": "no store attached for sure was received: not retained",
	"gap":           "a hole in the collection: not retained",
	"silent":        "too few messages during the return to see its end: nothing to measure, not retained",
}

var streamsEstimateWhy = map[string]string{
	"no_restore":        "duration unknown: no restoration retained",
	"all_approx":        "duration unknown: no store is attached for sure to its step",
	"state_unknown":     "duration unknown: the size of a changelog is missing",
	"instances_unknown": "duration unknown: the machines are not known",
	"stateless":         "no duration: the application keeps no state",
	"no_instance":       "no duration: no instance is running",
}

func streamsHostSay(h string) string {
	if h == "" {
		return "unknown"
	}
	return h
}

// streamsPresenceAnswer is the presence of the instances over 7 days. Unknown is said with its reason; a history that starts
// late says too_short, and nothing is told of what comes before.
func streamsPresenceAnswer(x *exec, p *streamsAppIn, limit int) any {
	if p.Presence == nil {
		return "unknown: " + p.PresenceWhy
	}
	type span struct {
		From string `json:"from"`
		To   string `json:"to"`
	}
	type inst struct {
		ID    string `json:"instance"`
		Host  string `json:"address"`
		Spans []span `json:"present"`
	}
	type reb struct {
		At   string `json:"at"`
		Kind string `json:"kind"`
	}
	ins := []inst{}
	for _, i := range top(p.Presence.Instances, limit) {
		o := inst{ID: i.ID, Host: streamsHostSay(i.Host), Spans: []span{}}
		for _, s := range top(i.Spans, limit) {
			o.Spans = append(o.Spans, span{x.date(s.From), x.date(s.To)})
		}
		ins = append(ins, o)
	}
	rebs := []reb{}
	for _, r := range top(p.Presence.Rebalances, limit) {
		rebs = append(rebs, reb{x.date(r.At), r.Kind})
	}
	m := map[string]any{"from": x.date(p.Presence.From), "to": x.date(p.Presence.To), "instances_total": len(p.Presence.Instances),
		"instances": ins, "rebalances_total": len(p.Presence.Rebalances), "rebalances": rebs,
		"note": "Outside its spans an instance was absent from the consumer group, from the date the history starts."}
	if at := p.Presence.CountedAt; at != nil {
		m["rebalances_counted"] = len(at) // the number the journal of the group gives, the one to quote; rebalances_total are changes seen
	}
	if p.Presence.Since > 0 {
		m["history_since"] = x.date(p.Presence.Since)
	}
	if p.Presence.TooShort {
		m["too_short"] = "history too short: what comes before history_since is not known, nothing is said of it"
	}
	return m
}

func streamsAppAnswer(x *exec, id, name string, q url.Values, limit int, p *streamsAppIn) map[string]any {
	why := streamsWhyNull(p.Live, p.Computing)
	ans := map[string]any{"cluster": id, "app": p.Name, "at": x.date(p.At), "live": p.Live, "pass_at": streamsDateOrNull(x, p.PassAt), "now_ms": p.NowMs, "history_start": streamsDateOrNull(x, p.HistoryStart), "computing": p.Computing, "confidence": p.Confidence, "basis": p.Basis,
		"state": p.State, "members": p.Members, "link": x.link("/c/"+esc(id)+"/streams/"+esc(name), q),
		"read_note": "read_msg_per_s is read from the source topics, not from the repartitions, so it is under the rate that the list of consumer groups gives for the same group. lag leaves out the abandoned topics (lag_left_out_abandoned_topics): lag + lag_left_out_abandoned_topics is the lag of the consumer group.",
		"note":      "Deduced from the consumer groups and the names of the topics, never read in the application. A store attached 'supposed' has its step only supposed. Unknown is said with its reason, never 0; without a retained restoration there is no duration."}
	if p.LagKnown {
		ans["lag"] = p.Lag
		if p.LagLeftOut > 0 {
			ans["lag_left_out_abandoned_topics"] = p.LagLeftOut
		}
	} else {
		ans["lag"] = "unknown: no position known for the group"
	}
	judged := p.Live && !p.Computing
	ans["oldest_unread_age_s"] = streamsAgeSay(p.BehindMs, why, judged)
	ans["read_msg_per_s"], ans["written_to_sources_msg_per_s"] = streamsSpeedSay(p.Read), streamsSpeedSay(p.Produced)
	ans["findings"], ans["findings_judged"] = streamsFindingsSay(x, p.Findings), streamsFindingsJudged(judged)
	if p.BehindJudged != nil && !*p.BehindJudged {
		ans["oldest_unread_age_s"] = "unknown: " + streamsBehindNotJudged
		ans["findings_judged"] = fmt.Sprintf("%s; %s", ans["findings_judged"], streamsBehindNotJudged)
	}
	ans["last_24_hours"] = streamsDaySay(p.Day, why)
	ans["presence"] = streamsPresenceAnswer(x, p, limit)
	ans["blind_spots"] = p.Blind
	ans["written_topics_seen"] = p.WrittenSeen
	if len(p.Written) > 0 {
		ans["written"] = top(p.Written, limit)
	}
	// The steps: what each reads and holds, its lag.
	type step struct {
		Step       int      `json:"step"`
		Partitions int      `json:"partitions"`
		Reads      string   `json:"reads_repartition,omitempty"`
		Stores     []string `json:"stores,omitempty"`
		Lag        any      `json:"lag"`
		Age        any      `json:"oldest_unread_age_s"`
		Rising     bool     `json:"lag_rising,omitempty"`
		Start      *int64   `json:"lag_15_days_ago,omitempty"`
	}
	steps := []step{}
	for _, s := range p.Subtopologies {
		o := step{Step: s.Index, Partitions: s.Partitions, Reads: s.Reads, Stores: s.Stores, Lag: "unknown: " + why}
		if p.Lags != nil {
			o.Lag = "unknown: no curve"
			for _, l := range p.Lags {
				if l.Index == s.Index && l.Known {
					now, first := l.Now, l.First
					o.Lag, o.Start, o.Rising = now, &first, l.Rising
					if !l.NowKnown {
						o.Lag = "unknown now: the last point of the curve is too old"
						o.Rising = false
					}
				}
			}
		}
		// the oldest of what the step reads: its repartition, or the topics read for the first
		var age *int64
		older := func(ms *int64) {
			if ms != nil && (age == nil || *ms > *age) {
				age = ms
			}
		}
		for _, r := range p.Repartitions {
			if s.Reads != "" && r.Topic == s.Reads {
				older(r.BehindMs)
			}
		}
		if s.Reads == "" && s.Index == 0 {
			for _, src := range p.Sources {
				older(src.BehindMs)
			}
		}
		o.Age = streamsAgeSay(age, why, judged)
		steps = append(steps, o)
	}
	ans["steps_total"] = len(steps)
	ans["steps"] = top(steps, limit)
	type repart struct {
		Topic   string `json:"topic"`
		From    int    `json:"written_by_step_supposed"`
		To      int    `json:"read_by_step"`
		Certain bool   `json:"group_has_positions"`
		Lag     any    `json:"lag"`
		Age     any    `json:"oldest_unread_age_s"`
	}
	rs := []repart{}
	for _, r := range p.Repartitions {
		rs = append(rs, repart{r.Topic, r.From, r.To, r.Certain, streamsLagSay(r.Lag, r.LagKnown), streamsAgeSay(r.BehindMs, why, judged)})
	}
	ans["repartitions_total"] = len(rs)
	ans["repartitions"] = top(rs, limit)
	type source struct {
		Topic      string `json:"topic"`
		Partitions int    `json:"partitions"`
		Lag        any    `json:"lag"`
		Age        any    `json:"oldest_unread_age_s"`
		Read       any    `json:"read_msg_per_s"`
		Produced   any    `json:"written_msg_per_s"`
	}
	ss := []source{}
	for _, s := range p.Sources {
		ss = append(ss, source{s.Topic, s.Partitions, streamsLagSay(s.Lag, s.LagKnown), streamsAgeSay(s.BehindMs, why, judged), streamsSpeedSay(s.Read), streamsSpeedSay(s.Produced)})
	}
	ans["sources_total"] = len(ss)
	ans["sources"] = top(ss, limit)
	if len(p.Anomalies) > 0 {
		type an struct {
			Topic string `json:"repartition_topic"`
			Group string `json:"read_by_group"`
		}
		as := []an{}
		for _, r := range p.Anomalies {
			as = append(as, an{r.Topic, r.Group})
		}
		ans["anomalies"] = top(as, limit)
	}
	// The machines.
	if p.Instances == nil {
		ans["instances"] = map[string]any{"known": false, "reason": why}
	} else if !p.Instances.Known || p.Instances.Items == nil {
		ans["instances"] = map[string]any{"known": false, "reason": streamsWhyCodes.say(p.Instances.Why), "before": streamsBefore(x, p.Instances.Before)}
	} else {
		type thread struct {
			Name       string `json:"thread"`
			Partitions int    `json:"partitions"`
		}
		type topicN struct {
			Topic      string `json:"topic"`
			Partitions int    `json:"partitions"`
		}
		type inst struct {
			ID         string   `json:"client_id"`
			Host       string   `json:"address"`
			Partitions int      `json:"partitions_assigned"`
			Threads    int      `json:"threads"`
			AtLeast    bool     `json:"at_least_one_instance,omitempty"`
			NoSuffix   bool     `json:"no_thread_suffix,omitempty"`
			Reads      []topicN `json:"reads"`
		}
		is := []inst{}
		for _, it := range p.Instances.Items {
			o := inst{ID: it.ID, Host: it.Host, Partitions: it.Partitions, Threads: len(it.Threads), AtLeast: it.AtLeast, NoSuffix: it.NoSuffix, Reads: []topicN{}}
			for _, as := range it.Assigned {
				o.Reads = append(o.Reads, topicN{as.Topic, len(as.Partitions)})
			}
			is = append(is, o)
		}
		m := map[string]any{"known": true, "now": len(is), "before": streamsBefore(x, p.Instances.Before), "items": top(is, limit),
			"note": "What an instance carries is its assigned partitions, a fact; no word of tasks."}
		if p.Instances.Carried != nil {
			type gone struct {
				ID   string `json:"client_id"`
				Host string `json:"address"`
				Read int    `json:"partitions_of_topics_read"`
				Rep  int    `json:"partitions_of_repartitions"`
			}
			gs := []gone{}
			for _, g := range p.Instances.Carried {
				gs = append(gs, gone{g.ID, streamsHostSay(g.Host), g.Read, g.Rep})
			}
			m["gone_total"], m["gone"] = len(gs), top(gs, limit)
		} else if s := p.Instances.Before.State; s == "dropped" || s == "absent" || !p.Live {
			r := "the history does not give the assignment of before"
			if !p.Live {
				r = whyNotJudgedAtADate
			}
			m["gone"] = "unknown: " + r
		}
		ans["instances"] = m
	}
	// The state kept.
	if p.KeptState == nil {
		ans["state_kept"] = map[string]any{"known": false, "reason": why}
	} else {
		k := p.KeptState
		type store struct {
			Name      string `json:"store"`
			Changelog string `json:"changelog"`
			Bytes     any    `json:"bytes"`
			Why       string `json:"why_unknown,omitempty"`
			Copies    any    `json:"copies"`
			Step      int    `json:"step"`
			Attached  string `json:"attached"`
		}
		sts := []store{}
		for _, s := range k.Stores {
			o := store{Name: s.Name, Changelog: s.Changelog, Bytes: "unknown", Copies: "unknown", Step: s.Subtopology, Attached: "sure"}
			if s.Copies != nil {
				o.Copies = *s.Copies
			}
			if s.Bytes != nil {
				o.Bytes = *s.Bytes
			} else if s.Why != "" {
				o.Why = streamsWhyCodes.say(s.Why)
			}
			if s.Approx {
				o.Attached = "supposed"
			}
			sts = append(sts, o)
		}
		type share struct {
			ID    string `json:"client_id"`
			Host  string `json:"address"`
			Floor int64  `json:"floor_bytes"`
			Ceil  int64  `json:"ceiling_bytes"`
		}
		ins := []share{}
		for _, b := range k.ByInstance {
			ins = append(ins, share{b.ID, b.Host, b.Floor, b.Ceil})
		}
		m := map[string]any{"known": true, "complete": k.Complete, "stores_total": len(sts), "stores": top(sts, limit)}
		if k.Total != nil {
			m["total_bytes"] = *k.Total
		} else {
			m["total_bytes"] = "unknown: a size of a changelog partition is missing (" + streamsWhyCodes.say(k.Why) + ")"
		}
		if k.AllApprox {
			m["share_by_instance"] = "none: every store is only supposed to its step"
		} else if k.ByInstance == nil && !p.Live {
			m["share_by_instance"] = "not told at a date: the total only"
		} else if k.ByInstance == nil {
			m["share_by_instance"] = "unknown: a size is missing"
		} else {
			m["share_by_instance"] = top(ins, limit)
		}
		if k.CopiesMax > 0 {
			m["copies_of_the_changelogs"] = map[string]int{"min": k.CopiesMin, "max": k.CopiesMax}
		}
		ans["state_kept"] = m
	}
	// The restorations and the estimates.
	if p.Restores == nil {
		ans["restorations"] = map[string]any{"known": false, "reason": why}
	} else {
		type rest struct {
			Receiver   string `json:"receiver_instance"`
			From       string `json:"from"`
			To         string `json:"to,omitempty"`
			Bytes      int64  `json:"bytes_of_sure_stores"`
			Partitions int    `json:"partitions"`
			Verdict    string `json:"verdict"`
			Retained   bool   `json:"retained"`
			Why        string `json:"why"`
		}
		rs := []rest{}
		for _, r := range p.Restores {
			rs = append(rs, rest{r.Receiver, x.date(r.From), x.date(r.To), r.Bytes, r.Partitions, r.Verdict, r.Verdict == "kept", streamsVerdictWhy[r.Verdict]})
		}
		ans["restorations"] = map[string]any{"known": true, "total": len(rs), "items": top(rs, limit),
			"note": "'from' is the first capture where the instance holds the partitions: the wait of its session is not in it."}
	}
	if p.Estimates == nil {
		ans["time_to_come_back"] = map[string]any{"known": false, "reason": why}
	} else {
		type est struct {
			ID      string         `json:"client_id,omitempty"`
			Host    string         `json:"address,omitempty"`
			Known   bool           `json:"known"`
			Why     string         `json:"why_unknown,omitempty"`
			MinS    *float64       `json:"floor_s,omitempty"`
			MaxS    *float64       `json:"ceiling_s,omitempty"`
			Range   bool           `json:"range,omitempty"`
			Rate    *float64       `json:"rate_bytes_per_s,omitempty"`
			Others  []float64      `json:"other_retained_rates_bytes_per_s,omitempty"`
			NotKept map[string]int `json:"restorations_not_retained,omitempty"`
		}
		es := []est{}
		for _, e := range p.Estimates {
			o := est{ID: e.ID, Host: e.Host, Known: e.Known, NotKept: e.Excluded}
			if e.Known {
				lo, hi, r := round(float64(e.MinMs)/1000), round(float64(e.MaxMs)/1000), round(e.Rate)
				o.MinS, o.MaxS, o.Range, o.Rate, o.Others = &lo, &hi, e.Range, &r, e.Others
			} else {
				o.Why = streamsEstimateWhy[e.Reason]
				if o.Why == "" {
					o.Why = "duration unknown"
				}
			}
			es = append(es, o)
		}
		ans["time_to_come_back"] = map[string]any{"known": true, "items": top(es, limit),
			"note": "Floor and ceiling in seconds at the rate of the last retained restoration; a range when stores are only supposed to their step. An entry unknown carries no number."}
	}
	// The changes of topology.
	if p.Changes == nil {
		ans["topology_changes"] = map[string]any{"known": false, "reason": why}
	} else {
		type chg struct {
			Between     []string `json:"between_two_readings"`
			Appeared    []string `json:"appeared"`
			Disappeared []string `json:"disappeared"`
		}
		cs := []chg{}
		for i := len(p.Changes) - 1; i >= 0; i-- { // the newest first
			c := p.Changes[i]
			cs = append(cs, chg{[]string{x.date(c.Lo), x.date(c.At)}, top(c.Appeared, limit), top(c.Disappeared, limit)})
		}
		ans["topology_changes"] = map[string]any{"known": true, "total": len(cs), "items": top(cs, limit), "note": "Over the 15 days, newest first; the date is bracketed between two readings."}
	}
	// What is left behind.
	if p.Lives != nil {
		type life struct {
			Topic       string `json:"topic"`
			Repartition bool   `json:"repartition"`
			Status      string `json:"status"`
			Appeared    string `json:"appeared,omitempty"`
			LastWrite   string `json:"last_write,omitempty"`
			OpenSince   string `json:"no_write_since_at_least,omitempty"`
		}
		ls, live := []life{}, 0
		counts := map[string]int{}
		for _, l := range p.Lives {
			counts[l.Status]++
			if l.Status == "live" {
				live++
				continue
			}
			ls = append(ls, life{l.Topic, l.Repartition, l.Status, x.date(l.Appeared), x.date(l.LastWrite), x.date(l.OpenSince)})
		}
		ans["internal_topics_left_behind"] = map[string]any{"by_status": counts, "total": len(ls), "items": top(ls, limit),
			"note": "silent: no write for a day or more, no change seen (counted, never said abandoned); idle: quiet since a change, not yet 7 days; abandoned: out of the topology and the state."}
	}
	// The checks.
	if p.Checks == nil {
		ans["checks"] = map[string]any{"judged": false, "reason": "an application that is not certain, a date of the past, or the first calculation not over"}
	} else {
		type chk struct {
			Check   string  `json:"check"`
			Topic   string  `json:"topic"`
			Since   string  `json:"since,omitempty"`
			Bytes   int64   `json:"end_advanced_bytes,omitempty"`
			Ready   bool    `json:"gesture_more_copies_ready,omitempty"`
			Copies  int     `json:"copies_proposed,omitempty"`
			Brokers []int32 `json:"brokers_holding_the_only_copy,omitempty"`
		}
		cs := []chk{}
		for _, c := range p.Checks {
			cs = append(cs, chk{c.Check, c.Topic, x.date(c.Since), c.Value, c.Gesture, c.Copies, c.Brokers})
		}
		ans["checks"] = map[string]any{"judged": true, "total": len(cs), "items": top(cs, limit)}
	}
	return ans
}

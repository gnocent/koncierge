package assistant

import (
	"cmp"
	"fmt"
	"net/url"
	"slices"
	"time"
)

// How many of each list the tool changes_between gives; the totals say what is left out.
const (
	changedBrokers = 30
	changedNames   = 30
)

func changesTools() []*Tool {
	return []*Tool{{
		Name: "changes_between",
		Description: "What changed on a cluster between two dates, as the screen Before and after shows it: the brokers that joined or left (and what the ones gone held), " +
			"the partitions whose leader, ISR or replicas changed, the replicas and leaders each changed broker held at both dates (a side is absent when the broker was not there), " +
			"the 10 topics that changed most, and the topics and consumer groups created or deleted. Read from the history Koncierge kept, nothing is asked of the cluster. " +
			"Answers \"what happened since this morning?\"; events gives when each thing happened.",
		Params: object(nil, map[string]any{
			"cluster": argCluster,
			"from":    prop("string", "The date before, RFC 3339 with its offset, or a duration before now such as -6h; one hour before to when left out."),
			"to":      prop("string", "The date after, same forms, or now; now when left out."),
			"open":    argOpen,
		}),
		run: changesBetween,
	}}
}

// named is a list of names with how many there are in all.
type named struct {
	Total int      `json:"total"`
	Items []string `json:"items,omitempty"`
}

func changesBetween(x *exec, a args) (any, error) {
	id, err := x.cluster(a)
	if err != nil {
		return nil, err
	}
	from, err := x.when(a, "from")
	if err != nil {
		return nil, err
	}
	to, err := x.when(a, "to")
	if err != nil {
		return nil, err
	}
	to = cmp.Or(to, x.env.Now.UnixMilli())
	from = cmp.Or(from, to-time.Hour.Milliseconds())
	if from >= to {
		return nil, fmt.Errorf("from must precede to")
	}
	q := url.Values{"from": {fmt.Sprint(from)}, "to": {fmt.Sprint(to)}}
	type held struct {
		Replicas int `json:"replicas"`
		Leaders  int `json:"leaders"`
	}
	type broker struct {
		ID   int32  `json:"id"`
		Host string `json:"host"`
		Rack string `json:"rack,omitempty"`
	}
	type list[T any] struct {
		Total int `json:"total"`
		Items []T `json:"items"`
	}
	type figure struct {
		broker
		Was    *held `json:"was"`
		Is     *held `json:"is"`
		LeftMs int64 `json:"left_ms"`
		Stale  int64 `json:"stale_since"`
	}
	var d struct {
		Joined list[broker] `json:"brokers_joined"`
		Left   list[broker] `json:"brokers_left"`
		Losses []struct {
			broker
			Replicas int `json:"replicas"`
			Leaders  int `json:"leaders"`
			Offline  int `json:"offline"`
			UnderMin int `json:"under_min"`
		} `json:"losses"`
		Partitions struct {
			Total int `json:"total"`
		} `json:"partitions"`
		Leaders  int      `json:"leaders"`
		ISRs     int      `json:"isrs"`
		Replicas int      `json:"replicas"`
		Figures  []figure `json:"figures"`
		Topics   list[struct {
			Name       string `json:"name"`
			Partitions int    `json:"partitions"`
			Changed    int    `json:"changed"`
		}] `json:"topics"`
		TopicsCreated   named          `json:"topics_created"`
		TopicsDeleted   named          `json:"topics_deleted"`
		Configs         list[struct{}] `json:"topic_configs"`
		TopicPartitions list[struct{}] `json:"topic_partitions"`
		GroupsCreated   named          `json:"groups_created"`
		GroupsDeleted   named          `json:"groups_deleted"`
		GroupStates     list[struct {
			Name string `json:"name"`
			From string `json:"from"`
			To   string `json:"to"`
		}] `json:"group_states"`
	}
	if err := x.get("/clusters/"+esc(id)+"/diff", q, &d); err != nil {
		return nil, err
	}

	// The brokers that changed, those that moved most first; one that came or went counts for all it holds.
	held0 := func(h *held) held {
		if h == nil {
			return held{}
		}
		return *h
	}
	weight := func(was, is *held) int {
		w, i := held0(was), held0(is)
		n := max(w.Replicas-i.Replicas, i.Replicas-w.Replicas) + max(w.Leaders-i.Leaders, i.Leaders-w.Leaders)
		if was == nil || is == nil {
			n += 1 << 30
		}
		return n
	}
	figures := d.Figures[:0]
	for _, f := range d.Figures {
		if weight(f.Was, f.Is) > 0 || f.LeftMs > 0 || f.Stale > 0 {
			figures = append(figures, f)
		}
	}
	slices.SortStableFunc(figures, func(a, b figure) int { return cmp.Compare(weight(b.Was, b.Is), weight(a.Was, a.Is)) })
	brokers := []map[string]any{}
	for _, f := range top(figures, changedBrokers) {
		m := map[string]any{"broker": f.ID, "host": f.Host, "rack": f.Rack}
		if f.Was != nil {
			m["was"] = f.Was
		}
		if f.Is != nil {
			m["is"] = f.Is
		}
		if f.LeftMs > 0 {
			m["left"] = x.date(f.LeftMs)
		}
		if f.Stale > 0 {
			m["silent_since"] = x.date(f.Stale) // its figures are the last it gave
		}
		brokers = append(brokers, m)
	}
	cut := func(n named) named {
		n.Items = top(n.Items, changedNames)
		return n
	}
	link := x.link("/c/"+esc(id)+"/compare", q)
	ans := map[string]any{
		"cluster": id, "from": x.date(from), "to": x.date(to), "link": link,
		"brokers_joined": d.Joined, "brokers_left": d.Left,
		"partitions_changed": d.Partitions.Total, "leaders_changed": d.Leaders, "isr_changed": d.ISRs, "replicas_changed": d.Replicas,
		"brokers": brokers, "brokers_total": len(figures),
		"topics":         d.Topics,
		"topics_created": cut(d.TopicsCreated), "topics_deleted": cut(d.TopicsDeleted),
		"topics_reconfigured": d.Configs.Total, "topics_with_more_partitions": d.TopicPartitions.Total,
		"consumer_groups_created": cut(d.GroupsCreated), "consumer_groups_deleted": cut(d.GroupsDeleted),
		"consumer_groups_state_changed": d.GroupStates.Total,
	}
	if len(d.Losses) > 0 {
		ans["brokers_lost"] = d.Losses
	}
	return opening(a, fitLists(ans), link), nil
}

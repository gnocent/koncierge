package clusters

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"strings"
	"sync"

	"koncierge/internal/api"
	"koncierge/internal/source"
)

// maxUnthrottle bounds the topics, and the brokers, that a placement.unthrottle names.
const maxUnthrottle = 200

// unthrottleReads is the number of configurations read at once.
const unthrottleReads = 8

// checkUnthrottle refuses a body that does not fit a placement.unthrottle: it names topics and brokers, nothing else.
func checkUnthrottle(b actionBody) error {
	if b.Kind != actUnthrottle {
		return nil
	}
	if b.Topic != "" || b.Parts != nil || b.Only != nil || b.Job != 0 || b.Rate != 0 || len(b.From) > 0 || b.Broker != nil || b.Reassigned != nil {
		return api.BadRequest("placement.unthrottle takes the topics and the brokers whose throttle to remove (topics, brokers), nothing else")
	}
	if len(b.Topics) == 0 && len(b.Brokers) == 0 {
		return api.BadRequest("placement.unthrottle names no topic and no broker")
	}
	if len(b.Topics) > maxUnthrottle || len(b.Brokers) > maxUnthrottle {
		return api.BadRequest("placement.unthrottle names " + strconv.Itoa(maxUnthrottle) + " topics and " + strconv.Itoa(maxUnthrottle) + " brokers at most")
	}
	for i, t := range b.Topics {
		if t == "" || slices.Contains(b.Topics[:i], t) {
			return api.BadRequest("topics names each topic once")
		}
	}
	for i, id := range b.Brokers {
		if id < 0 || slices.Contains(b.Brokers[:i], id) {
			return api.BadRequest("brokers names each broker once")
		}
	}
	return nil
}

// throttledTopic is a topic whose lists of throttled replicas the gesture removes.
type throttledTopic struct {
	Topic    string `json:"topic"`
	Leader   string `json:"leader,omitempty"`
	Follower string `json:"follower,omitempty"`
}

// throttledBroker is a broker whose rates the gesture removes.
type throttledBroker struct {
	ID       int32  `json:"id"`
	Leader   string `json:"leader,omitempty"`
	Follower string `json:"follower,omitempty"`
}

// unthrottleView is what the preview of the removal shows, read on the cluster at that moment.
type unthrottleView struct {
	At      int64             `json:"at"`
	Topics  []throttledTopic  `json:"topics"`
	Brokers []throttledBroker `json:"brokers"`
	// Clean counts the objects named that carry no throttle (any more); Gone the topics that no longer exist.
	Clean int `json:"clean"`
	Gone  int `json:"gone"`
	// Default are the brokers that carry only the rate that the cluster sets for all of them: Koncierge does not remove it,
	// so that the broker keeps that rate; Rates are the values it holds.
	Default []throttledBroker `json:"default,omitempty"`
}

// unthrottleRead is the configuration of one object, read live.
type unthrottleRead struct {
	entries []source.ConfigEntry
	err     error
}

// readConfigs reads the configuration of topics and brokers live, unthrottleReads at once (the cache of the collection
// may be late: what is removed is what the cluster holds now).
func (c *Cluster) readConfigs(ctx context.Context, topics []string, brokers []int32) (map[string]unthrottleRead, map[int32]unthrottleRead) {
	byTopic := map[string]unthrottleRead{}
	byBroker := map[int32]unthrottleRead{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, unthrottleReads)
	do := func(f func() func()) {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer func() { <-sem; wg.Done() }()
			store := f()
			mu.Lock()
			store()
			mu.Unlock()
		}()
	}
	for _, t := range topics {
		do(func() func() {
			e, err := c.src.TopicConfig(ctx, t)
			r := unthrottleRead{e, err}
			return func() { byTopic[t] = r }
		})
	}
	for _, id := range brokers {
		do(func() func() {
			e, err := c.src.BrokerConfig(ctx, id)
			r := unthrottleRead{e, err}
			return func() { byBroker[id] = r }
		})
	}
	wg.Wait()
	return byTopic, byBroker
}

// configValueOf gives the value and the source of a key, empty when the entry is absent.
func configValueOf(entries []source.ConfigEntry, key string) (value, from string) {
	for _, e := range entries {
		if e.Key == key {
			return e.Value, e.Source
		}
	}
	return "", ""
}

// defaultSynonym is the value that the cluster sets for every broker under key, when the entry shows another source.
func defaultSynonym(entries []source.ConfigEntry, key string) string {
	for _, e := range entries {
		if e.Key == key {
			for _, sy := range e.Synonyms {
				if sy.Name == key && sy.Source == source.ConfigDynamicDefault {
					return sy.Value
				}
			}
		}
	}
	return ""
}

// unthrottleSet is what a removal takes off, read on the cluster.
type unthrottleSet struct {
	View unthrottleView
	// Topics and Brokers are the objects to write.
	Topics  []string
	Brokers []int32
	// Basis is what the plan depends on: the values read.
	Basis []string
	// Err is the first object that could not be read.
	Err error
}

// unthrottleOf reads the throttles of the objects named and says which are removed.
func (c *Cluster) unthrottleOf(ctx context.Context, topo *source.Topology, b actionBody) unthrottleSet {
	var set unthrottleSet
	v := &set.View
	v.Topics, v.Brokers = []throttledTopic{}, []throttledBroker{}
	var live []string
	for _, t := range b.Topics {
		if topo.Topic(t) == nil {
			v.Gone++
			continue
		}
		live = append(live, t)
	}
	byTopic, byBroker := c.readConfigs(ctx, live, b.Brokers)
	for _, t := range live {
		r := byTopic[t]
		if r.err != nil {
			set.Err = cmp.Or(set.Err, r.err)
			continue
		}
		leader, _ := configValueOf(r.entries, source.ThrottleKeys[2])
		follower, _ := configValueOf(r.entries, source.ThrottleKeys[3])
		set.Basis = append(set.Basis, "t:"+t+":"+leader+"|"+follower)
		if leader == "" && follower == "" {
			v.Clean++
			continue
		}
		v.Topics = append(v.Topics, throttledTopic{t, leader, follower})
		set.Topics = append(set.Topics, t)
	}
	for _, id := range b.Brokers {
		r := byBroker[id]
		if r.err != nil {
			set.Err = cmp.Or(set.Err, r.err)
			continue
		}
		own, def := throttledBroker{ID: id}, throttledBroker{ID: id}
		for i, key := range source.ThrottleKeys[:2] {
			value, from := configValueOf(r.entries, key)
			// A rate of its own hides the one set for every broker: it is the synonym of the entry, and what stays
			// after the removal.
			fallback := defaultSynonym(r.entries, key)
			set.Basis = append(set.Basis, "b:"+strconv.Itoa(int(id))+":"+key+"="+value+"@"+from+"|"+fallback)
			ownValue, defValue := value, fallback
			if from == source.ConfigDynamicDefault {
				ownValue, defValue = "", value
			}
			if i == 0 {
				own.Leader, def.Leader = ownValue, defValue
			} else {
				own.Follower, def.Follower = ownValue, defValue
			}
		}
		if own.Leader != "" || own.Follower != "" {
			v.Brokers = append(v.Brokers, own)
			set.Brokers = append(set.Brokers, id)
		}
		switch {
		case def.Leader != "" || def.Follower != "":
			v.Default = append(v.Default, def)
		case own.Leader == "" && own.Follower == "":
			v.Clean++
		}
	}
	return set
}

// planUnthrottle computes the removal of the throttles that a move left, or another tool: the lists of throttled replicas of
// topics and the rates of brokers, by name. The values are read on the cluster now, at the preview and at the execution, and
// they are the basis of the plan: a value that changed makes the preview stale. Koncierge never writes the level that sets a
// rate for every broker: a broker that carries only that is left, said as such.
func planUnthrottle(ctx context.Context, c *Cluster, topo *source.Topology, b actionBody) (*prepared, error) {
	set := c.unthrottleOf(ctx, topo, b)
	set.View.At = c.clk.Now().UnixMilli()
	slices.SortFunc(set.View.Topics, func(x, y throttledTopic) int { return strings.Compare(x.Topic, y.Topic) })
	p := &prepared{plan: planOut{Target: c.Cfg.ID, After: set.View}, basis: set.Basis}
	if job, err := c.moves.Active(ctx); err != nil {
		p.plan.Blockers = append(p.plan.Blockers, note{Code: "jobs_unknown", Detail: err.Error()})
	} else if job != nil {
		p.plan.Blockers = append(p.plan.Blockers, note{Code: "move_job_running", Detail: strconv.FormatInt(job.ID, 10)})
	}
	switch {
	case set.Err != nil:
		p.plan.Blockers = append(p.plan.Blockers, note{Code: "config_unread", Detail: set.Err.Error()})
	case len(set.Topics) == 0 && len(set.Brokers) == 0:
		p.plan.Blockers = append(p.plan.Blockers, note{Code: "nothing_throttled"})
	}
	if n := movingCount(topo); n > 0 {
		// The throttle slows the copies in progress: without it they run at full speed.
		p.plan.Warnings = append(p.plan.Warnings, note{Code: "unthrottle_moving", Detail: strconv.Itoa(n)})
	}
	if topo.MovesUnread {
		// Kafka did not give the reassignments: the copies in progress, which the throttle slows, are unknown.
		p.plan.Warnings = append(p.plan.Warnings, note{Code: "unthrottle_moves_unread"})
	}
	if len(set.View.Default) > 0 {
		ids := make([]string, len(set.View.Default))
		for i, d := range set.View.Default {
			ids[i] = strconv.Itoa(int(d.ID))
		}
		p.plan.Warnings = append(p.plan.Warnings, note{Code: "unthrottle_default", Detail: strconv.Itoa(len(ids)), Names: namesOf(ids)})
	}
	if set.View.Clean+set.View.Gone > 0 {
		p.plan.Warnings = append(p.plan.Warnings, note{Code: "unthrottle_changed", Detail: strconv.Itoa(set.View.Clean + set.View.Gone)})
	}
	c.validateUnthrottle(ctx, p, b, set)
	p.run = c.unthrottleRun(set)
	// The entry of the journal is written before the writing and holds every object asked.
	p.journal = map[string]any{"view": set.View, "topics": set.Topics, "brokers": set.Brokers}
	p.runAudited = func(ctx context.Context, _ int64) (any, error) { return p.run(ctx) }
	return p, nil
}

// movingCount counts the partitions that the capture shows in movement.
func movingCount(topo *source.Topology) int {
	n := 0
	for i := range topo.Topics {
		for j := range topo.Topics[i].Partitions {
			if x := &topo.Topics[i].Partitions[j]; len(x.Adding) > 0 || len(x.Removing) > 0 {
				n++
			}
		}
	}
	return n
}

// validateUnthrottle has the cluster try the removal without writing it (ValidateOnly): a right missing or a policy of the
// cluster is a blocker, what could not be judged a warning.
func (c *Cluster) validateUnthrottle(ctx context.Context, p *prepared, b actionBody, set unthrottleSet) {
	v, ok := c.src.(source.Validator)
	if !b.validate || !ok || len(p.plan.Blockers) > 0 {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, validateBudget)
	defer cancel()
	topics := make(map[string]source.TopicThrottle, len(set.Topics))
	for _, t := range set.Topics {
		topics[t] = source.TopicThrottle{}
	}
	val, err := v.ThrottleValidate(ctx, topics, set.Brokers, 0)
	if err != nil {
		p.plan.Warnings = append(p.plan.Warnings, note{Code: "not_validated", Detail: err.Error()})
	}
	switch {
	case val != nil && val.Refused():
		p.plan.Blockers = append(p.plan.Blockers, refusalNotes(val)...)
	case err == nil && val != nil:
		p.plan.Validated = &validated{At: c.clk.Now(), Throttle: &validatedThrottle{Brokers: len(set.Brokers), Topics: len(set.Topics)}}
	}
}

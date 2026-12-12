package clusters

import (
	"net/http"
	"strconv"
	"time"

	"koncierge/internal/api"
	"koncierge/internal/config"
	"koncierge/internal/rules"
)

// The replay of a draft: what a rule that is being written would have done over the history kept, before it is saved.
// It is the same computation as for a saved rule (rules_replay.go), under the key of what the rule does, so that a
// draft that equals a saved rule, or an earlier draft, costs nothing more. It is never made in the request: the
// first one says "pending", and the screen asks again. An author has one draft at a time on a cluster: the next
// one takes the place of the previous one in the queue. A draft costs a read of the series of every object it is
// about (500 at most); the queue of a cluster is bounded, and a draft that does not fit is refused as busy.

// replayQueueMax is how many replays wait in the queue of a cluster at most before a draft is refused.
const replayQueueMax = 20

// draftBody is a rule written as in alerts.rules, in JSON (for is a duration such as "10m"), or, when it has types, a rule
// of alerts.events (name, types, match, except, clusters, off_in, severity).
type draftBody struct {
	Types    []string    `json:"types"`
	Name     string      `json:"name"`
	Metric   string      `json:"metric"`
	Op       string      `json:"op"`
	Value    *float64    `json:"value"`
	Vs       string      `json:"vs"`
	Floor    *float64    `json:"floor"`
	For      string      `json:"for"`
	Severity string      `json:"severity"`
	Clusters []string    `json:"clusters"`
	Brokers  []int32     `json:"brokers"`
	Match    string      `json:"match"`
	Except   string      `json:"except"`
	OffIn    []string    `json:"off_in"`
	And      []draftCond `json:"and"`
}

// draftCond is a condition added to the main one, as in alerts.rules[].and.
type draftCond struct {
	Metric string   `json:"metric"`
	Op     string   `json:"op"`
	Value  *float64 `json:"value"`
}

// Spec turns the body into a rule to check. A draft without a name takes one: only what the rule does counts.
func (b draftBody) spec() (rules.Spec, error) {
	s := rules.Spec{Name: b.Name, Metric: b.Metric, Op: b.Op, Value: b.Value, Vs: b.Vs, Floor: b.Floor, Severity: b.Severity,
		Clusters: b.Clusters, Brokers: b.Brokers, Match: b.Match, Except: b.Except, OffIn: b.OffIn}
	for _, c := range b.And {
		s.And = append(s.And, rules.Condition{Metric: c.Metric, Op: c.Op, Value: c.Value})
	}
	if s.Name == "" {
		s.Name = "draft"
	}
	if b.For != "" {
		d, err := time.ParseDuration(b.For)
		if err != nil {
			return s, rules.NewFieldError("for", "bad_duration", "for: %q is not a duration such as 10m", b.For)
		}
		s.For = d
	}
	return s, nil
}

// draftProblem is the answer to a draft that does not compile: the field at fault and its stable code.
type draftProblem struct {
	Error string `json:"error"`
	Code  string `json:"code"`
	Field string `json:"field"`
	// FieldCode is the stable code of the refusal (bad_pattern, unknown_metric...).
	FieldCode string `json:"field_code"`
}

func registerRuleDraft(s *api.Server, h *handlers) {
	s.Handle("POST /api/v1/clusters/{id}/rules/replay", api.Reader, h.ruleDraft)
}

func (h *handlers) ruleDraft(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	var body draftBody
	if err := api.DecodeJSON(r, &body); err != nil {
		h.s.Fail(w, r, err)
		return
	}
	refuse := func(err error) {
		if fe, ok := err.(*rules.FieldError); ok {
			api.WriteJSON(w, http.StatusBadRequest, draftProblem{Error: fe.Error(), Code: "invalid_rule", Field: fe.Field, FieldCode: fe.Code})
			return
		}
		h.s.Fail(w, r, api.BadRequest(err.Error()))
	}
	var out replayOut
	var busy bool
	if len(body.Types) > 0 {
		ev, err := h.compileEventDraft(body)
		if err != nil {
			refuse(err)
			return
		}
		out, busy = c.draftEventReplay(h.s.User(r).Name, ev)
	} else {
		rule, err := compileDraft(body)
		if err != nil {
			refuse(err)
			return
		}
		out, busy = c.draftReplay(h.s.User(r).Name, rule)
	}
	if busy {
		h.s.Fail(w, r, api.Error(http.StatusTooManyRequests, "busy", "the replays of this cluster are all taken: try again in a moment"))
		return
	}
	api.WriteJSON(w, http.StatusOK, out)
}

// compileEventDraft checks a draft of a rule on events as the file would: the fields, and the clusters that it names.
func (h *handlers) compileEventDraft(b draftBody) (*config.EventRule, error) {
	ev := config.EventRule{Name: b.Name, Types: b.Types, Match: b.Match, Except: b.Except, Clusters: b.Clusters, OffIn: b.OffIn, Severity: b.Severity}
	if ev.Name == "" {
		ev.Name = "draft"
	}
	if err := ev.Check("alerts.events " + strconv.Quote(ev.Name)); err != nil {
		return nil, err
	}
	for _, id := range ev.Clusters {
		if _, ok := h.reg.byID[id]; !ok {
			return nil, rules.NewFieldError("clusters", "unknown_cluster", "alerts.events %q: clusters: %q is not a cluster of the file", ev.Name, id)
		}
	}
	return &ev, nil
}

func compileDraft(b draftBody) (*rules.Rule, error) {
	spec, err := b.spec()
	if err != nil {
		return nil, err
	}
	return rules.Compile(spec)
}

// draftReplay gives the replay of a rule that is not saved, asked by an author: the result when there is one that is
// recent, else "pending" and the computation is queued. busy says that the queue of the cluster is full.
func (c *Cluster) draftReplay(author string, rule *rules.Rule) (out replayOut, busy bool) {
	if blocked, ok := replayBlocked(rule); ok {
		return blocked, false
	}
	return c.draftJob(author, thresholdJob(rule))
}

// draftEventReplay is draftReplay for a rule on events.
func (c *Cluster) draftEventReplay(author string, ev *config.EventRule) (out replayOut, busy bool) {
	return c.draftJob(author, eventJob(ev))
}

// draftJob gives the replay of a draft, or queues it.
func (c *Cluster) draftJob(author string, job replayJob) (out replayOut, busy bool) {
	m := &c.replay
	now := c.clk.Now()
	job.draft = true
	m.mu.Lock()
	defer m.mu.Unlock()
	// A draft is kept for replayKeep: the older ones go.
	for k, d := range m.done {
		if d.draft && (now.Sub(d.at) >= replayKeep || now.Before(d.at)) {
			delete(m.done, k)
		}
	}
	if d, have := m.done[job.key]; have && now.Sub(d.at) < replayKeep && !now.Before(d.at) {
		m.takeDraft(author, job.key)
		return d.out, false
	}
	if !c.replayReady() {
		return replayOut{State: replayPending}, false
	}
	// The draft of the author replaces their previous one before the queue is judged full: the one that goes frees
	// its place for this one.
	m.takeDraft(author, job.key)
	if !m.queued[job.key] {
		if len(m.queue) >= replayQueueMax {
			delete(m.drafts, author) // nothing of this one waits: the author has no draft in the queue
			return replayOut{}, true
		}
		if m.queued == nil {
			m.queued = map[string]bool{}
		}
		m.queued[job.key] = true
		m.queue = append(m.queue, job)
	}
	if !m.running && len(m.queue) > 0 {
		m.running = c.background(c.replayWorker)
	}
	return replayOut{State: replayPending}, false
}

// takeDraft notes the draft of an author, and takes their previous one out of the queue when it waits there for
// nothing else than them (a draft that is saved, or asked by someone else, keeps its place: only an unstarted draft
// goes). The lock of the memo is held.
func (m *replayMemo) takeDraft(author, key string) {
	if m.drafts == nil {
		m.drafts = map[string]string{}
	}
	prev := m.drafts[author]
	m.drafts[author] = key
	if prev == "" || prev == key || !m.queued[prev] {
		return
	}
	for _, other := range m.drafts {
		if other == prev {
			return // someone else asked for it too
		}
	}
	for i, j := range m.queue {
		if j.key == prev && j.draft {
			m.queue = append(m.queue[:i:i], m.queue[i+1:]...)
			delete(m.queued, prev)
			break
		}
	}
}

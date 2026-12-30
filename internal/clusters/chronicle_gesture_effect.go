package clusters

// What a gesture did, read when it is opened: the changes of the cluster that answer it and the alerts that closed after it.

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"koncierge/internal/api"
	"koncierge/internal/diag"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// Results of a gesture.
const (
	resultDone    = "done"
	resultPartial = "partial"
	resultFailed  = "failed"
	resultDenied  = "denied"
	resultUnknown = "unknown"
)

const (
	effectsListed = 200 // effects told
	effectsBudget = 20000
	// closedAfter is left after a capture for an alert to close.
	closedAfter = time.Minute
)

func gestureResult(e store.AuditEntry) string {
	var d struct {
		State string `json:"state"`
	}
	_ = json.Unmarshal(e.Details, &d)
	nature, _ := store.ClassifyAudit(e.Action, e.Details)
	switch {
	case strings.HasPrefix(e.Action, "action.failed.") && len(wroteGroups(e)) > 0:
		return resultPartial
	case nature == store.NatureDenied:
		return resultDenied
	case d.State == resultUnknown || strings.HasPrefix(e.Action, "action.started."):
		return resultUnknown
	case strings.HasPrefix(e.Action, "action.failed."):
		return resultFailed
	case strings.HasPrefix(e.Action, "action.partial."):
		return resultPartial
	}
	return resultDone
}

// wroteGroups are the consumer groups that a failed write of positions did write, in whole or in part.
func wroteGroups(e store.AuditEntry) []string {
	var d struct {
		Written []string `json:"written"`
		Partial []string `json:"partial"`
	}
	_ = json.Unmarshal(e.Details, &d)
	return append(d.Written, d.Partial...)
}

// Why the effects of a gesture are not told.
const (
	whyNotFollowed = "not_followed" // the collection ties no event to this kind of gesture
	whyCut         = "cut"          // the search stopped before it found any
)

// followedGesture says whether the events that a kind of gesture makes are tied back to it.
func followedGesture(kind string) bool {
	for _, prefix := range []string{"offsets.", "connector.", "acl."} {
		if strings.HasPrefix(kind, prefix) {
			return true
		}
	}
	for _, kinds := range gestureFor {
		if slices.Contains(kinds, kind) {
			return true
		}
	}
	return kind == actLeaders
}

// effectsRead is how many events one search reads; a variable for the tests.
var effectsRead = 5000

// EffectsOf keeps, of changes, those that answer one gesture: those that carry its number, and those on its target, of a type
// that its kind makes, whose interval holds it and that MatchGestures did not give to another. It starts from the gesture, so
// a write that was taken in part, or of which the answer was lost, has its effects too. The caller leaves refusals out.
func EffectsOf(ctx context.Context, src GestureReader, entry store.AuditEntry, changes []Change, interval func(cluster string) time.Duration) ([]Change, error) {
	tied, err := MatchGestures(ctx, src, changes, interval)
	if err != nil {
		return nil, err
	}
	kind := store.AuditActionKind(entry.Action)
	var out []Change
	for _, c := range changes {
		var d struct {
			By      string `json:"by"`
			AuditID int64  `json:"audit_id"`
		}
		_ = json.Unmarshal(c.Details, &d)
		if d.AuditID == entry.ID {
			out = append(out, c)
			continue
		}
		lo, hi := gestureSpan(c, interval(c.Cluster))
		if d.AuditID == 0 && d.By == "" && (tied[c.ID] == 0 || tied[c.ID] == entry.ID) &&
			entry.Target == c.Cluster+"/"+c.Subject && slices.Contains(gestureFor[c.Type], kind) && entry.Ts >= lo && entry.Ts <= hi {
			out = append(out, c)
		}
	}
	return out, nil
}

type gestureEffect struct {
	Ts       int64  `json:"ts"`
	Type     string `json:"type"`
	Severity string `json:"severity"`
	Subject  string `json:"subject"`
}

type gestureClosed struct {
	ID    int64  `json:"id"`
	Alert string `json:"alert"`
	Kind  string `json:"kind"`
	From  int64  `json:"from"`
	To    int64  `json:"to"`
}

type gestureDetail struct {
	Entry  lanesGesture   `json:"entry"`
	Result string         `json:"result"`
	Change *gestureChange `json:"change,omitempty"`
	// Effects is absent when the capture that follows the gesture has not come, empty when it was read and holds nothing.
	Effects      *[]gestureEffect `json:"effects,omitempty"`
	EffectsTotal int              `json:"effects_total,omitempty"` // when Effects is cut
	EffectsWhy   string           `json:"effects_why,omitempty"`   // why Effects is absent for good
	Partial      bool             `json:"partial,omitempty"`       // more events than one search reads: Effects misses some
	Closed       []gestureClosed  `json:"closed,omitempty"`
	Away         []int32          `json:"away,omitempty"`
	changes      []Change         // the events behind Effects
}

// chronicleGesture serves one gesture of the journal of a cluster to its operators.
func (h *handlers) chronicleGesture(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	rd, see := h.s.ClusterAuditReader(h.s.User(r), c.Cfg.ID)
	if !see {
		api.WriteError(w, http.StatusForbidden, "forbidden", "operator role required")
		return
	}
	id, err := strconv.ParseInt(r.PathValue("entry"), 10, 64)
	if err != nil {
		h.s.Fail(w, r, api.BadRequest("entry is the number of an entry of the journal"))
		return
	}
	ans, err := h.gestureDetail(r.Context(), rd, c, id)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, ans)
}

// openedGesture tells an entry and how it ended, its target as given.
func openedGesture(e store.AuditEntry, target string) *gestureDetail {
	nature, _ := store.ClassifyAudit(e.Action, e.Details)
	if gestureFailed(e) {
		nature = "failed"
	}
	return &gestureDetail{Result: gestureResult(e), Entry: lanesGesture{ID: e.ID, Ts: e.Ts, Actor: e.Actor, Action: e.Action, Leaders: leadersSaid(e),
		Target: target, Nature: nature, Failed: nature == "failed", Unsure: gestureUnsure(e)}}
}

// gestureEntry gives the entry id of the journal as the reader of the cluster may see it: the same reading as the list.
func (h *handlers) gestureEntry(ctx context.Context, rd api.AuditReader, id int64) (store.AuditEntry, error) {
	unknown := api.NotFound("unknown entry of the journal")
	st := h.s.Store()
	e, err := st.AuditByID(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return e, unknown
	}
	if err != nil {
		return e, err
	}
	q := rd.Query(store.AuditQuery{})
	q.From, q.To, q.Before, q.Limit = e.Ts, e.Ts, id+1, store.MaxAuditPage
	page, err := st.AuditsFind(ctx, q)
	if err != nil {
		return e, err
	}
	for _, seen := range page.Entries {
		if seen.ID == id && rd.Keep(seen) {
			return rd.Clean(seen), nil
		}
	}
	return e, unknown
}

func (h *handlers) gestureDetail(ctx context.Context, rd api.AuditReader, c *Cluster, id int64) (*gestureDetail, error) {
	e, err := h.gestureEntry(ctx, rd, id)
	if err != nil {
		return nil, err
	}
	_, target, _ := strings.Cut(e.Target, "/")
	out := openedGesture(e, target)
	if out.Result == resultDenied || out.Result == resultFailed {
		return out, nil // nothing was written
	}
	out.Change = entryChange(e)

	// A move of replicas or of leaders is done by a job: the gesture lasts as long as it does.
	var job *store.MoveJob
	var d struct {
		Result struct {
			Job int64 `json:"job"`
		} `json:"result"`
	}
	if json.Unmarshal(e.Details, &d); d.Result.Job > 0 && strings.HasPrefix(store.AuditActionKind(e.Action), "placement.") {
		j, err := h.s.Store().MoveJobByID(ctx, c.Cfg.ID, d.Result.Job)
		switch {
		case err == nil:
			job = &j
			out.Away = awayOfRequest(j.Kind, j.Request)
		case !errors.Is(err, store.ErrNotFound):
			return nil, err
		}
	}
	end := e.Ts
	if job != nil {
		if job.Ended == 0 {
			return out, nil // still working: nothing to conclude
		}
		end = job.Ended
	}
	kind := store.AuditActionKind(e.Action)
	if job == nil && !followedGesture(kind) {
		out.EffectsWhy = whyNotFollowed
		return out, nil
	}
	interval := captureInterval(c.Cfg.Collect)
	hist := c.History()
	if hist == nil || c.latestCaptureAt() <= end {
		return out, nil
	}

	var changes []Change
	if job != nil {
		changes, out.Change, out.Partial, err = h.jobEffects(ctx, hist, c, *job, interval, out.Change)
	} else if kind != actLeaders {
		changes, out.Partial, err = h.entryEffects(ctx, hist, c.Cfg.ID, e, interval)
	}
	if err != nil {
		return nil, err
	}
	// The elections made at once have no job: those of a balance are beside its job.
	var res struct {
		Result struct {
			Elected int `json:"elected"`
		} `json:"result"`
	}
	_ = json.Unmarshal(e.Details, &res)
	if kind == actLeaders && (job == nil || res.Result.Elected > 0) {
		elected, cut, err := h.electionEffects(ctx, hist, c, e, interval)
		if err != nil {
			return nil, err
		}
		out.Partial = out.Partial || cut
		for _, ch := range elected {
			if !slices.ContainsFunc(changes, func(x Change) bool { return x.ID == ch.ID }) {
				changes = append(changes, ch)
			}
		}
	}
	if len(changes) == 0 && out.Partial {
		out.EffectsWhy = whyCut
		return out, nil
	}
	out.changes = changes
	effects := []gestureEffect{}
	for _, ch := range changes {
		effects = append(effects, gestureEffect{Ts: ch.TsHi, Type: ch.Type, Severity: ch.Severity, Subject: ch.Subject})
	}
	slices.SortStableFunc(effects, func(a, b gestureEffect) int { return cmp.Compare(a.Ts, b.Ts) })
	if len(effects) > effectsListed {
		effects, out.EffectsTotal = effects[:effectsListed], len(effects)
	}
	out.Effects = &effects

	// Only a gesture on the leaders closes an alert on them, and only for the brokers it gave them to.
	if kind != actLeaders && (job == nil || job.Kind != actLeaders) {
		return out, nil
	}
	led := map[string]bool{}
	for _, ch := range changes {
		var d struct {
			To *int32 `json:"to"`
		}
		if ch.Type == store.EvLeaderChanged && json.Unmarshal(ch.Details, &d) == nil && d.To != nil {
			led[strconv.Itoa(int(*d.To))] = true
		}
	}
	concerned := func(ep store.Episode) bool {
		switch ep.Kind {
		case diag.KindLeadersNotPreferred:
			return slices.ContainsFunc(ep.Items, func(b string) bool { return led[b] })
		case diag.KindLeadershipAway: // its objects are the demotions
			return job != nil && slices.Contains(ep.Items, strconv.FormatInt(job.ID, 10))
		}
		return false
	}
	hi := end + (interval + closedAfter).Milliseconds()
	episodes, err := h.s.Store().EpisodesBetween(ctx, []string{c.Cfg.ID}, e.Ts, hi)
	if err != nil {
		return nil, err
	}
	for _, ep := range episodes {
		if concerned(ep) && ep.Closed >= e.Ts && ep.Closed > 0 && ep.Closed <= hi {
			out.Closed = append(out.Closed, gestureClosed{ID: ep.ID, Alert: ep.Alert, Kind: ep.Kind, From: ep.Opened, To: ep.Closed})
		}
	}
	return out, nil
}

// entryEffects reads the events that may answer a gesture that no job made: those of its target, of the types its kind makes,
// and those that carry its number.
func (h *handlers) entryEffects(ctx context.Context, hist *store.History, cluster string, e store.AuditEntry, interval time.Duration) ([]Change, bool, error) {
	from := e.Ts - (interval + gestureSlack).Milliseconds()
	to := e.Ts + (interval + gestureSlack + gestureLead).Milliseconds()
	// Across a hole of the collection, what the gesture did is dated by the first capture after it.
	gaps, err := readChronicleGaps(ctx, hist, e.Ts, e.Ts+(interval+gestureSlack).Milliseconds())
	if err != nil {
		return nil, false, err
	}
	for _, gap := range gaps.Items {
		to = max(to, gap.TsHi+gestureSlack.Milliseconds())
	}
	kind := store.AuditActionKind(e.Action)
	var types []string
	for typ, kinds := range gestureFor {
		if slices.Contains(kinds, kind) {
			types = append(types, typ)
		}
	}
	filters := []store.EventFilter{{Text: `"audit_id":` + strconv.FormatInt(e.ID, 10), Budget: effectsBudget}}
	if _, subject, ok := strings.Cut(e.Target, "/"); ok && len(types) > 0 {
		filters = append(filters, store.EventFilter{Types: types, Subjects: []string{subject}})
	}
	var changes []Change
	seen := map[string]bool{}
	partial := false
	for _, f := range filters {
		events, next, err := hist.SearchEvents(ctx, from, to, f, effectsRead, nil)
		if err != nil {
			return nil, false, err
		}
		partial = partial || next != nil
		for _, ev := range events {
			ch := Change{ID: cluster + "/" + ev.Ref().Week + "/" + strconv.FormatInt(ev.ID, 10), Cluster: cluster, Event: ev}
			if !seen[ch.ID] {
				seen[ch.ID] = true
				changes = append(changes, ch)
			}
		}
	}
	kept, err := EffectsOf(ctx, h.s.Store(), e, changes, func(string) time.Duration { return interval })
	return kept, partial, err
}

// jobEffects gives the events of the partitions that a job sent, while it worked: the elections to the favoured replica for a
// job of leaders, the replicas changed for the others, with the state before and after compared.
func (h *handlers) jobEffects(ctx context.Context, hist *store.History, c *Cluster, job store.MoveJob, interval time.Duration,
	change *gestureChange) ([]Change, *gestureChange, bool, error) {
	of, typ := changeReplicas, store.EvReplicasChanged
	if job.Kind == actLeaders {
		of, typ = changeLeaders, store.EvLeaderChanged
	}
	slack := (interval + gestureSlack).Milliseconds()
	before, _, err := hist.StateAt(ctx, job.Created-1)
	if err != nil {
		return nil, nil, false, err
	}
	after, _, err := hist.StateAt(ctx, job.Ended+slack)
	if err != nil {
		return nil, nil, false, err
	}
	events, next, err := hist.SearchEvents(ctx, job.Created-gestureLead.Milliseconds(), job.Ended+slack,
		store.EventFilter{Types: []string{typ}}, effectsRead, nil)
	if err != nil {
		return nil, nil, false, err
	}
	var refs []source.PartitionRef
	for _, ev := range events {
		if ref, ok := refOfSubject(ev.Subject); ok {
			refs = append(refs, ref)
		}
	}
	for ref := range partitionsOf(after) {
		refs = append(refs, ref)
	}
	sent, err := h.s.Store().MovedIn(ctx, job.ID, refs)
	if err != nil {
		return nil, nil, false, err
	}
	if before != nil && after != nil {
		change = movedChange(of, before, after, sent)
	}
	now := partitionsOf(after)
	var out []Change
	for _, ev := range events {
		ref, ok := refOfSubject(ev.Subject)
		if !ok || !sent[ref] {
			continue
		}
		if typ == store.EvLeaderChanged {
			var d struct {
				To int32 `json:"to"`
			}
			if p, known := now[ref]; json.Unmarshal(ev.Details, &d) != nil || !known || len(p.Replicas) == 0 || d.To != p.Replicas[0] {
				continue
			}
		}
		out = append(out, Change{ID: c.Cfg.ID + "/" + ev.Ref().Week + "/" + strconv.FormatInt(ev.ID, 10), Cluster: c.Cfg.ID, Event: ev})
	}
	return out, change, next != nil, nil
}

// electionEffects reads the elections to the favoured replica made around a gesture on the leaders that wrote them at
// once. The partitions are those of its plan when the entry lists them all, else those of its topic or of the cluster.
func (h *handlers) electionEffects(ctx context.Context, hist *store.History, c *Cluster, e store.AuditEntry, interval time.Duration) ([]Change, bool, error) {
	from := e.Ts - gestureLead.Milliseconds()
	to := e.Ts + (interval + gestureSlack + gestureLead).Milliseconds()
	after, _, err := hist.StateAt(ctx, to)
	if err != nil {
		return nil, false, err
	}
	var d struct {
		After struct {
			Partitions int        `json:"partitions"`
			Elections  []election `json:"elections"`
			Elected    int        `json:"elected"`
		} `json:"after"`
	}
	_ = json.Unmarshal(e.Details, &d) // without a plan, the target alone bounds
	f := store.EventFilter{Types: []string{store.EvLeaderChanged}}
	planned := d.After.Partitions
	if d.After.Elected > 0 { // a balance counts its moves in partitions, its elections apart
		planned = d.After.Elected
	}
	if planned > 0 && len(d.After.Elections) == planned {
		for _, x := range d.After.Elections {
			f.Subjects = append(f.Subjects, x.Topic+"/"+strconv.Itoa(int(x.Partition)))
		}
	} else if _, topic, _ := strings.Cut(e.Target, "/"); topic != "" {
		f.Subject = topic
	}
	events, next, err := hist.SearchEvents(ctx, from, to, f, effectsRead, nil)
	if err != nil {
		return nil, false, err
	}
	now := partitionsOf(after)
	var out []Change
	for _, ev := range events {
		var moved struct {
			To int32 `json:"to"`
		}
		ref, ok := refOfSubject(ev.Subject)
		p, known := now[ref]
		if !ok || !known || len(p.Replicas) == 0 || json.Unmarshal(ev.Details, &moved) != nil || moved.To != p.Replicas[0] {
			continue
		}
		out = append(out, Change{ID: c.Cfg.ID + "/" + ev.Ref().Week + "/" + strconv.FormatInt(ev.ID, 10), Cluster: c.Cfg.ID, Event: ev})
	}
	return out, next != nil, nil
}

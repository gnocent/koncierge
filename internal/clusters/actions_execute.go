package clusters

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/twmb/franz-go/pkg/kerr"

	"koncierge/internal/api"
	"koncierge/internal/connect"
	"koncierge/internal/kafkaclient"
	"koncierge/internal/registry"
	"koncierge/internal/security"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// ready checks that the cluster takes actions and that the caller reaches one.
func (h *handlers) ready(w http.ResponseWriter, r *http.Request) (*Cluster, bool) {
	c, ok := h.cluster(w, r)
	if !ok {
		return nil, false
	}
	if !c.Cfg.Actions.Enabled {
		h.s.Fail(w, r, api.Error(http.StatusForbidden, "actions_disabled", "this cluster is read-only: its configuration does not enable actions"))
		return nil, false
	}
	return c, true
}

// clusterChangedError is the refusal of whatever would write to a cluster whose address answers for another Kafka
// cluster id than the one its history keeps: the action would land on a cluster that is not the one it was
// prepared on. It says what to do.
func clusterChangedError(c *Cluster, expected, received string) error {
	return api.Error(http.StatusConflict, "cluster_changed", fmt.Sprintf(
		"the address of %s answers for the Kafka cluster %q while its history keeps %q: correct the address, or declare the new cluster under another name in the YAML",
		c.Cfg.ID, received, expected))
}

// changedNow refuses while the collector holds the state of the cluster change.
func (c *Cluster) changedNow() error {
	if c.coll == nil {
		return nil
	}
	if ch := c.coll.ClusterChange(); ch != nil {
		return clusterChangedError(c, ch.Expected, ch.Received)
	}
	return nil
}

// awaiting says that the collector has not yet had a verdict of its guard on the id of the cluster while its history keeps
// one: nothing says yet that the address answers for the cluster of the history (collector.AwaitingVerdict). It is the state
// of the first seconds after a start, and no job nor route writes to the cluster then.
func (c *Cluster) awaiting() bool {
	return c.coll != nil && c.coll.AwaitingVerdict(context.Background())
}

// unconfirmed is the refusal of what would write to a cluster that is awaiting: it answers as for a cluster that has not
// been read yet (no_reading), since for the writes nothing is known of the cluster before the first verdict.
func (c *Cluster) unconfirmed() error {
	if c.awaiting() {
		return api.Error(http.StatusServiceUnavailable, "no_reading", "no reading of this cluster has confirmed yet that its address answers for the cluster its history keeps: try again in a moment")
	}
	return nil
}

// changedBy compares the id of a topology that was just read, for an action, with the one the history keeps,
// without waiting for the next cycle of the collector. An id that Kafka does not give says nothing, as for the
// collector; an id kept that cannot be read refuses (nothing tells the clusters apart).
func (c *Cluster) changedBy(ctx context.Context, topo *source.Topology) error {
	if c.hist == nil || topo == nil || topo.ClusterID == "" {
		return nil
	}
	kept, err := c.hist.KafkaID(ctx)
	if err != nil {
		return err
	}
	if kept != "" && kept != topo.ClusterID {
		return clusterChangedError(c, kept, topo.ClusterID)
	}
	return nil
}

// notChanged answers 409 cluster_changed when the cluster is in the state of the cluster change, and says whether
// the route goes on. It is the check of what writes to a cluster without a preview to compare (the commands of
// the jobs, a cancel included: it writes to the brokers to take back the throttle and the reassignments).
func (h *handlers) notChanged(w http.ResponseWriter, r *http.Request, c *Cluster) bool {
	if err := c.unconfirmed(); err != nil {
		h.s.Fail(w, r, err)
		return false
	}
	if err := c.changedNow(); err != nil {
		h.s.Fail(w, r, err)
		return false
	}
	return true
}

// readyToWrite is ready for a route that writes to the cluster, or prepares what does: it refuses a cluster whose
// address answers for another one.
func (h *handlers) readyToWrite(w http.ResponseWriter, r *http.Request) (*Cluster, bool) {
	c, ok := h.ready(w, r)
	if !ok || !h.notChanged(w, r, c) {
		return nil, false
	}
	return c, true
}

// decodeAction reads the body of an action: 1 MiB at most, like every body of the API, except for a message.produce, which may
// weigh maxActionBody (its bytes, each of which JSON may write as an escape of six). The kind is only known once the
// body is read, so a body up to maxActionBody is read and a kind other than the production refuses what is over 1 MiB.
func decodeAction(r *http.Request, v any, kind func() string) error {
	raw, err := io.ReadAll(http.MaxBytesReader(nil, r.Body, maxActionBody))
	if err != nil {
		return api.BadRequest("invalid JSON body: " + err.Error())
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return api.BadRequest("invalid JSON body: " + err.Error())
	}
	if len(raw) > actionBodyDefault && kind() != actProduce {
		return api.Error(http.StatusBadRequest, "body_too_large", "invalid JSON body: the body of "+kind()+" is "+strconv.Itoa(actionBodyDefault)+" bytes at most (http: request body too large)")
	}
	return nil
}

func (h *handlers) actionPlan(w http.ResponseWriter, r *http.Request) {
	c, ok := h.readyToWrite(w, r)
	if !ok {
		return
	}
	var body actionBody
	if err := decodeAction(r, &body, func() string { return body.Kind }); err != nil {
		h.s.Fail(w, r, err)
		return
	}
	if !h.securityOpen(w, r, c, body.Kind) || !h.produceOpen(w, r, c, body.Kind) || !h.messagesOpen(w, r, c, body.Kind) || !h.replayTo(w, r, c, &body) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), c.budget())
	defer cancel()
	body.unmasked, body.fpPerson, body.validate = h.s.User(r).Unmasked, h.s.User(r).Name, !body.NoTry && !body.Draft
	p, err := h.prepare(ctx, c, body)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	plan := p.plan
	if p.forAuthor != nil {
		plan = p.forAuthor(plan)
	}
	plan = c.withKafka(plan, p)
	if plan.Kind == actProduce && !body.Draft {
		if plan.ExecutionToken, err = h.issueToken(ctx, c.Cfg.ID, h.s.User(r).Name, plan.Fingerprint); err != nil {
			h.s.Fail(w, r, err)
			return
		}
	}
	api.WriteJSON(w, http.StatusOK, plan)
}

func (h *handlers) actionExecute(w http.ResponseWriter, r *http.Request) {
	c, ok := h.readyToWrite(w, r)
	if !ok {
		return
	}
	var body executeBody
	if err := decodeAction(r, &body, func() string { return body.Kind }); err != nil {
		h.s.Fail(w, r, err)
		return
	}
	if !h.securityOpen(w, r, c, body.Kind) || !h.produceOpen(w, r, c, body.Kind) || !h.messagesOpen(w, r, c, body.Kind) || !h.replayTo(w, r, c, &body.actionBody) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), c.budget())
	defer cancel()
	// A body that is refused is refused before any lock: a target_cluster that nobody checked (an
	// invented id on another kind of action) must not make the lock of a cluster that does not exist.
	if err := checkFields(body.actionBody); err != nil {
		h.s.Fail(w, r, err)
		return
	}
	if body.Draft {
		h.s.Fail(w, r, api.Error(http.StatusBadRequest, "draft_plan", "a draft is neither run nor submitted to approval: preview the message without draft"))
		return
	}
	// The cluster of the source, and the one a replay writes to: both, in the order of their ids.
	unlock := lockActions(c.Cfg.ID, body.TargetCluster)
	defer unlock()
	body.actor, body.seen, body.unmasked, body.fpPerson = h.s.User(r).Name, body.Fingerprint, h.s.User(r).Unmasked, h.s.User(r).Name
	// A gesture of messages runs once: a token that an earlier call consumed answers with what that call recorded,
	// before anything is computed (the topic may have moved since), and never writes.
	var once *execToken
	if body.Kind == actProduce && body.ExecutionToken != "" {
		var err error
		if once, err = h.openToken(ctx, body.ExecutionToken, c.Cfg.ID, body.actor, body.Fingerprint); err != nil {
			h.s.Fail(w, r, err)
			return
		}
		switch rec, err := h.s.Store().ExecTokenOf(ctx, once.id); {
		case err == nil:
			replayExecution(w, rec)
			return
		case !errors.Is(err, store.ErrNotFound):
			h.s.Fail(w, r, err)
			return
		}
	}
	p, err := h.prepare(ctx, c, body.actionBody)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	if err := check(p, body.Fingerprint, body.Confirm); err != nil {
		h.s.Fail(w, r, err)
		return
	}
	// Every check has passed: an action that the cluster submits waits for a second operator.
	// A replay onto another cluster waits when a family of either cluster applies.
	if c.Cfg.Actions.NeedsApproval(p.plan.Kind, p.plan.Destructive) || (body.to != nil && body.to.Cfg.Actions.NeedsApproval(p.plan.Kind, p.plan.Destructive)) {
		h.submit(w, r, c, p, body.Reason, body.Password)
		return
	}
	if body.RequireApproval {
		h.s.Fail(w, r, api.Error(http.StatusConflict, "approval_not_required", "this cluster does not submit "+p.plan.Kind+" to approval: it would run at once, so nothing was run"))
		return
	}
	if p.plan.Kind == actProduce {
		switch {
		case once == nil:
			h.s.Fail(w, r, errTokenRequired)
			return
		case !h.s.Now().Before(once.expires):
			h.s.Fail(w, r, errTokenExpired)
			return
		}
		p.once = once
	}
	result, runErr := h.runAction(ctx, r, c, p, nil)
	if p.once != nil && p.entry != 0 {
		// The token is consumed: the calls after this one are answered by what it recorded, and every answer says that the plan is
		// finished (see consumedAnswer).
		var unsure *uncertainWrite
		switch {
		case runErr == nil:
			answer := executionAnswer{Result: result, Warning: partialWarning(result), PlanFinished: true, AuditID: p.entry}
			b, _ := json.Marshal(answer)
			h.finishToken(ctx, p.once, store.ExecDone, string(b))
			first := false
			answer.Replayed = &first
			api.WriteJSON(w, http.StatusOK, answer)
		case errors.As(runErr, &unsure):
			h.finishToken(ctx, p.once, store.ExecUnknown, runErr.Error())
			unknownResult(w, http.StatusBadGateway, p.entry, false)
		default:
			h.finishToken(ctx, p.once, store.ExecFailed, runErr.Error())
			consumedError(w, http.StatusBadGateway, "action_failed", runErr.Error(), p.entry, false)
		}
		return
	}
	if errors.Is(runErr, store.ErrTokenUsed) {
		// Another call consumed it between the check and the entry: it answers.
		if rec, err := h.s.Store().ExecTokenOf(ctx, p.once.id); err == nil {
			replayExecution(w, rec)
			return
		}
	}
	var refusedAll *allRefused
	if errors.As(runErr, &refusedAll) {
		// Everything was refused: the journal says it failed, the caller gets the groups to word them (a result "partial" with nothing done).
		api.WriteJSON(w, http.StatusOK, executionAnswer{Result: refusedAll.Result, Warning: partialWarning(refusedAll.Result)})
		return
	}
	if runErr != nil {
		code := runFailureCode(runErr)
		if pw := generatedPassword(p); code == "action_result_unknown" && pw != "" {
			// The write may have gone through: the password that Koncierge made is the only way in, and it is shown once, here.
			api.WriteJSON(w, http.StatusBadGateway, map[string]string{"error": runErr.Error(), "code": code, "generated_password": pw})
			return
		}
		h.s.Fail(w, r, api.Error(http.StatusBadGateway, code, runErr.Error()))
		return
	}
	api.WriteJSON(w, http.StatusOK, executionAnswer{Result: result, Warning: partialWarning(result)})
}

// generatedPassword is the password that Koncierge made for the account of this plan, "" when there is none (typed,
// or no account).
func generatedPassword(p *prepared) string {
	if p.reveal == nil {
		return ""
	}
	row, _ := p.reveal().(map[string]any)
	pw, _ := row["password"].(string)
	return pw
}

// writeUnanswered says that a write failed without a word of what became of it: it may have been applied.
func writeUnanswered(err error) bool {
	var unsure *uncertainWrite
	return errors.As(err, &unsure) || connect.StateUnknown(err) || registry.StateUnknown(err)
}

// sent marks the error of a write at the place where it leaves: an error that is not a refusal for good (a timeout, a
// cut, a text with no code) may have been applied, so it becomes an uncertainWrite. done lists the codes that Kafka may
// answer to a request that it received twice, because the first one did its work: they are not a proof of refusal.
func sent(err error, done ...*kerr.Error) error {
	if err == nil || refusedForGood(err, done) {
		return err
	}
	return &uncertainWrite{err}
}

// refusedForGood says that Kafka (or the check of Koncierge before it) refused the request, so that nothing was written.
func refusedForGood(err error, done []*kerr.Error) bool {
	switch u := err.(type) {
	case *kafkaclient.PartlyDone:
		return false
	case *kerr.Error:
		for _, d := range done {
			if u == d {
				return false
			}
		}
		if u == kerr.ThrottlingQuotaExceeded {
			return true
		}
		r := kafkaclient.NewRefusal(u.Code, nil)
		return r != nil && !r.Uncertain()
	case interface{ Unwrap() []error }:
		list := u.Unwrap()
		for _, e := range list {
			if !refusedForGood(e, done) {
				return false
			}
		}
		return len(list) > 0
	case interface{ Unwrap() error }:
		return refusedForGood(u.Unwrap(), done)
	}
	return errors.Is(err, security.ErrDenied) || errors.Is(err, security.ErrNoAuthorizer) || errors.Is(err, security.ErrUnsupported)
}

// lostOffsets is an error of a gesture on offsets of which at least one write got no answer.
type lostOffsets struct{ error }

func (e lostOffsets) Unwrap() error { return e.error }

// runFailureCode is the code of a failed run: a refusal says that nothing was written, an unanswered write does not.
func runFailureCode(err error) string {
	var lost lostOffsets
	if errors.As(err, &lost) || writeUnanswered(err) {
		return "action_result_unknown"
	}
	return "action_failed"
}

// check says why a plan does not run for what the caller saw and typed, nil when it does:
// the blockers, a cluster that moved since the preview (fingerprint), the name of a
// destructive action typed again. An execution and the approval of a request ask the same.
func check(p *prepared, fingerprint, confirm string) error {
	switch {
	case len(p.plan.Blockers) > 0:
		return api.Error(http.StatusConflict, "plan_blocked", p.plan.Blockers[0].Code+": "+p.plan.Blockers[0].Detail)
	case fingerprint == "" || fingerprint != p.plan.Fingerprint:
		return api.Error(http.StatusConflict, "plan_stale", "the cluster changed since this preview: review it again")
	case p.plan.Destructive && confirm != p.plan.Confirm:
		return api.Error(http.StatusBadRequest, "confirm_mismatch", "type the exact name to confirm")
	}
	return nil
}

// runAction runs a plan that passed its checks, under the lock of the cluster, and writes
// it to the audit trail under the caller of r: action.<kind>, or action.failed.<kind> with
// the error, which it returns. extra adds to the details (who asked, for an approved
// request). A new reading of the cluster follows a success, and the result is what the
// caller gets: the password that Koncierge made for an account, for one.
func (h *handlers) runAction(ctx context.Context, r *http.Request, c *Cluster, p *prepared, extra map[string]any) (any, error) {
	// An action that writes records says so in the journal first: the entry, state started, is what the
	// records carry the number of, and a write that is cut short leaves it as it is. When it cannot be
	// written, nothing is.
	var entry int64
	run := p.run
	if p.runAudited != nil {
		started := map[string]any{"after": p.journal, "state": "started"}
		maps.Copy(started, p.extra)
		maps.Copy(started, extra)
		var err error
		if p.once != nil {
			// The token is consumed with the entry, in one write: the plan runs once.
			entry, err = h.s.AuditBeginOnce(r, "action.started."+p.plan.Kind, c.Cfg.ID+"/"+p.plan.Target, started, p.once.id, c.Cfg.ID)
		} else {
			entry, err = h.s.AuditBegin(r, "action.started."+p.plan.Kind, c.Cfg.ID+"/"+p.plan.Target, started)
		}
		if err != nil {
			return nil, fmt.Errorf("the journal does not take the entry that precedes the writing, nothing was written: %w", err)
		}
		p.entry = entry
		p.child = func(action, target string, details map[string]any) {
			maps.Copy(details, extra)
			h.s.Audit(r, action, target, details)
		}
		run = func(ctx context.Context) (any, error) { return p.runAudited(ctx, entry) }
	}
	result, runErr := run(ctx)
	// The positions of those groups were written by Koncierge, a failure that went part of the way
	// included, and a write that went through for some partitions only: their consumers have not
	// moved them (see collector.ForgetAdvances). A group of which no write went through is left
	// alone: nothing of its positions changed.
	// A write of which the answer was lost may have been applied: its group is forgotten too, by prudence.
	if isOffsetsKind(p.plan.Kind) && len(p.wrote)+len(p.unknown) > 0 {
		c.coll.ForgetAdvances(slices.Concat(p.wrote, p.unknown))
	}
	// What was read of the security is stale, a failure that went part of the way included.
	if isSecurityKind(p.plan.Kind) {
		c.sec.invalidate(c.clk.Now())
	}
	details := map[string]any{"before": p.plan.Before, "after": p.plan.After, "changes": p.changes, "result": result}
	if p.journal != nil {
		details = map[string]any{"before": p.plan.Before, "after": p.journal, "result": result}
	}
	maps.Copy(details, p.extra)
	maps.Copy(details, extra)
	if runErr != nil && isOffsetsKind(p.plan.Kind) && len(p.changes) > 0 {
		// The audit holds every change of the plan: it must also say which went through.
		written, partial, not, unknown := p.writeOutcome()
		details["written"], details["partial"], details["not_written"], details["unknown"] = written, partial, not, unknown
		outcome := fmt.Sprintf("groups written: %s; written in part: %s; not written: %s", listOrNone(written), listOrNone(partial), listOrNone(not))
		if len(unknown) > 0 { // the answer of Kafka was lost: neither written nor not, the groups are to be read again
			outcome += "; unknown (no answer from Kafka, it may have applied the write): " + strings.Join(unknown, ", ")
		}
		runErr = fmt.Errorf("%w\n(%s)", runErr, outcome)
	}
	if runErr != nil && isOffsetsKind(p.plan.Kind) && len(p.unknown) > 0 {
		// A write of which the answer was lost, with or without positions to list: the gesture has no answer.
		runErr = lostOffsets{runErr}
	}
	if runErr != nil {
		details["error"] = runErr.Error()
		details["state"] = "failed"
		if runFailureCode(runErr) == "action_result_unknown" {
			// Kafka did not say whether it applied the record or the positions, or Connect whether it took the write: the entry says so, not that nothing
			// was written (the history of a connector matches it as a gesture that may have been made).
			details["state"] = "unknown"
		}
		h.audited(r, entry, "action.failed."+p.plan.Kind, c.Cfg.ID+"/"+p.plan.Target, details)
		c.coll.DoneWritingOffsets(p.attempted...)
		return result, runErr
	}
	action := "action." + p.plan.Kind
	if entry != 0 {
		details["state"] = "done"
	}
	// A gesture that Kafka took in part, or did not answer, is neither done nor failed: its entry says what was written and what was not.
	if e := partialOf(result); e != nil {
		action, details["state"], details["warning"] = "action.partial."+p.plan.Kind, e.State, e.Warning
		if e.Error != "" {
			details["error"] = e.Error
		}
	}
	h.audited(r, entry, action, c.Cfg.ID+"/"+p.plan.Target, details)
	if p.done != nil {
		p.done(schemaAuthor(h.s.User(r).Name, extra))
	}
	c.coll.DoneWritingOffsets(p.attempted...)
	if !p.quiet {
		c.coll.Refresh(refreshWait, p.shown)
	}
	if p.reveal != nil {
		result = p.reveal()
	}
	return result, nil
}

// audited writes the entry of an action that has run: the one that began it (entry, not 0) completed
// with the result, else a new entry. A begun entry that cannot be completed stays "started", and the
// result goes to a new entry that names it, so that the journal never loses it.
func (h *handlers) audited(r *http.Request, entry int64, action, target string, details map[string]any) {
	if entry == 0 {
		h.s.Audit(r, action, target, details)
		return
	}
	if err := h.s.AuditFinish(r, entry, action, details); err != nil {
		details["started_entry"] = entry
		h.s.Audit(r, action, target, details)
	}
}

// writeOutcome sorts the groups of the changes of a plan after its last run: those written, those written in
// part (a write refused for some of their partitions, or after another that went through), those of which
// nothing was written (the broker refused it), and those of which it is not known (no answer: Kafka may have
// applied the write).
func (p *prepared) writeOutcome() (written, partial, not, unknown []string) {
	written, partial, not, unknown = []string{}, []string{}, []string{}, []string{}
	var planned []string
	for _, ch := range p.changes {
		if !slices.Contains(planned, ch.Group) {
			planned = append(planned, ch.Group)
		}
	}
	slices.Sort(planned)
	for _, g := range planned {
		switch {
		case slices.Contains(p.unknown, g):
			unknown = append(unknown, g)
		case !slices.Contains(p.wrote, g):
			not = append(not, g)
		case slices.Contains(p.failed, g):
			partial = append(partial, g)
		default:
			written = append(written, g)
		}
	}
	return written, partial, not, unknown
}

func listOrNone(groups []string) string {
	if len(groups) == 0 {
		return "none"
	}
	return strings.Join(groups, ", ")
}

// isOffsetsKind says that the action writes the offsets of consumer groups.
func isOffsetsKind(kind string) bool {
	switch kind {
	case actOffsetsReset, actOffsetsAlign, actOffsetsDelete, actOffsetsClean, actOffsetsRestore, actOffsetsTransfer, actOffsetsSkip, actGroupDelete:
		return true
	}
	return false
}

// isGroupGesture says that the action is one of the gestures of the group page (B2a): a jump, a relative
// reset, a reset by partitions or by positions. They are refused for a group of the streams type, where
// the older resets of a whole group stay as they were.
func isGroupGesture(b actionBody) bool {
	return b.Kind == actOffsetsSkip || (b.Kind == actOffsetsReset && (b.Fresh || strings.HasPrefix(b.To, "shift:") || b.To == "positions" || len(b.Parts) > 0 || len(b.Positions) > 0))
}

// writeRecorder is the source of an action on offsets, noting the groups of which a write went
// through.
type writeRecorder struct {
	source.Source
	groups []string
	// failed are the groups of which a write was refused, wholly or in part.
	failed []string
	// unknown are the groups of which a write ended with no answer of the broker, and none that went through.
	unknown []string
	// attempted are the groups of which a write began, and began is told of each the first time.
	attempted []string
	began     func(group string)
}

func (w *writeRecorder) begin(group string) {
	if !slices.Contains(w.attempted, group) {
		w.attempted = append(w.attempted, group)
		if w.began != nil {
			w.began(group)
		}
	}
}

// note counts a group as written when a write went through, a write that went through for some partitions
// only included (a *kafkaclient.PartialOffsets): the positions of the group have changed. A failure that is
// not a refusal of the broker (the delay ended, the connection was cut) is no proof that nothing was written:
// the group is counted as unknown, unless a write went through for it. A refusal that Kafka gives to a timeout (the
// write is in the log of the coordinator, its replication was not confirmed), or one that it may give to a request
// received twice (maybe: the first did its work) is no proof either.
func (w *writeRecorder) note(group string, err error, maybe ...*kerr.Error) error {
	var part *kafkaclient.PartialOffsets
	var refusal *kerr.Error
	if (err == nil || errors.As(err, &part)) && !slices.Contains(w.groups, group) {
		w.groups = append(w.groups, group)
	}
	if err != nil && !slices.Contains(w.failed, group) {
		w.failed = append(w.failed, group)
	}
	if err != nil && part == nil && (!errors.As(err, &refusal) || refusal == kerr.RequestTimedOut || slices.Contains(maybe, refusal)) && !slices.Contains(w.unknown, group) {
		w.unknown = append(w.unknown, group)
	}
	return err
}

func (w *writeRecorder) OffsetsCommit(ctx context.Context, group string, o map[string]map[int32]int64) error {
	w.begin(group)
	return w.note(group, w.Source.OffsetsCommit(ctx, group, o))
}

func (w *writeRecorder) OffsetsDelete(ctx context.Context, group string, parts map[string][]int32) error {
	w.begin(group)
	return w.note(group, w.Source.OffsetsDelete(ctx, group, parts), kerr.GroupIDNotFound)
}

// GroupDelete is noted like a write of positions: the group is one of those written, and its rewinds wait for the entry of the journal.
func (w *writeRecorder) GroupDelete(ctx context.Context, group string) error {
	w.begin(group)
	return w.note(group, w.Source.GroupDelete(ctx, group), kerr.GroupIDNotFound)
}

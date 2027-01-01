package clusters

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"koncierge/internal/api"
	"koncierge/internal/auth"
	"koncierge/internal/security"
	"koncierge/internal/store"
)

// An action of a family that actions.approval lists does not run when an operator asks
// for it: it becomes a request, which a second operator of the cluster approves (and
// the action then runs under their name) or refuses, and which its author may withdraw.
// A request keeps the normalised body of the action (never the raw one: no password),
// and the preview as it was asked; the preview is computed again when it is read, since
// what is approved is what the cluster says now. These routes are for the operators of
// the cluster, in a session only (never a personal token): registered with Handle.

// maxApprovalReason bounds the reason of a request, in characters.
const maxApprovalReason = 200

func registerApprovals(s *api.Server, h *handlers) {
	memo := &checkMemo{}
	s.Handle("GET /api/v1/clusters/{id}/approvals", api.Operator, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("check") == "1" {
			h.approvalChecks(w, r, memo)
			return
		}
		h.approvals(w, r)
	})
	s.Handle("GET /api/v1/clusters/{id}/approvals/{approval}", api.Operator, h.approval)
	s.Handle("POST /api/v1/clusters/{id}/approvals/{approval}/withdraw", api.Operator, h.approvalWithdraw)
	s.Handle("POST /api/v1/clusters/{id}/approvals/{approval}/approve", api.Operator, s.WhenMaskingHolds(h.approvalApprove))
	s.Handle("POST /api/v1/clusters/{id}/approvals/{approval}/refuse", api.Operator, h.approvalRefuse)
}

// approvalOut is a request as the API gives it. CanDecide is true for an operator of the
// cluster who is not the author, while the request waits.
type approvalOut struct {
	store.Approval
	CanDecide bool `json:"can_decide"`
	// Away is the brokers a removal of leaders (placement.leaders with away) takes them from: the request is not given back, but its
	// name is not the election of the preferred leaders.
	Away []int32 `json:"away,omitempty"`
	// Balance says that a placement.leaders reorders the replicas first (a balance of the leaders): not the election of the preferred leaders either.
	Balance bool `json:"balance,omitempty"`
	// Cannot says why the caller does not decide a request that waits: own (they made it), or target_role (they do
	// not operate CannotCluster, which it writes to).
	Cannot        string `json:"cannot,omitempty"`
	CannotCluster string `json:"cannot_cluster,omitempty"`
	// Summary is drawn from the preview kept with the request (see approvalFacts).
	Summary []approvalFact `json:"summary,omitempty"`
}

// withAway adds the brokers of a removal of leaders to the details of an entry about its request, so that the journal names it as such.
func withAway(a store.Approval, d map[string]any) map[string]any {
	if away := awayOfRequest(a.Kind, a.Request); len(away) > 0 {
		d["away"] = away
	}
	if balanceOfRequest(a.Kind, a.Request) {
		d["balance"] = true
	}
	return d
}

// awayOfRequest is the brokers that a request to elect leaders takes them from, nil for any other request.
func awayOfRequest(kind string, request []byte) []int32 {
	var ask struct {
		Away []int32 `json:"away"`
	}
	if kind != actLeaders || json.Unmarshal(request, &ask) != nil {
		return nil
	}
	return ask.Away
}

// balanceOfRequest says that a request to elect leaders reorders the replicas first (a balance of the leaders).
func balanceOfRequest(kind string, request []byte) bool {
	var ask struct {
		Balance bool `json:"balance"`
	}
	return kind == actLeaders && json.Unmarshal(request, &ask) == nil && ask.Balance
}

// leadersGesture names the gesture that a request to elect leaders runs when it is not the election of the preferred ones, "" otherwise.
func leadersGesture(kind string, request []byte) string {
	switch {
	case len(awayOfRequest(kind, request)) > 0:
		return "placement.leadersAway"
	case balanceOfRequest(kind, request):
		return "placement.leadersBalance"
	}
	return ""
}

func (h *handlers) asOut(r *http.Request, a store.Approval) approvalOut {
	out := approvalOut{Approval: a, Away: awayOfRequest(a.Kind, a.Request), Balance: balanceOfRequest(a.Kind, a.Request), Summary: approvalFacts(a)}
	switch {
	case a.State != store.ApprovalPending:
	case a.Author == h.s.User(r).Name:
		out.Cannot = "own"
	case !h.operatesTarget(r, a):
		out.Cannot, out.CannotCluster = "target_role", requestTarget(a)
	default:
		out.CanDecide = true
	}
	return out
}

// requestTarget is the cluster that a request writes to when it is not the one it is listed under (a
// replay onto another cluster, which lives under the cluster of its source): empty for the others.
func requestTarget(a store.Approval) string {
	var ask struct {
		Kind          string `json:"kind"`
		TargetCluster string `json:"target_cluster"`
	}
	if json.Unmarshal(a.Request, &ask) != nil || ask.Kind != actTopicReplay || ask.TargetCluster == a.Cluster {
		return ""
	}
	return ask.TargetCluster
}

// errNotBoth is the answer to an operator of the cluster of a request who does not operate the other
// cluster that it writes to: the two are needed to decide it.
func errNotBoth(target string) error {
	return &api.HTTPError{Status: http.StatusForbidden, Code: "forbidden", Cluster: target, Msg: "deciding this request needs the operator role on " + target + ", which it writes to"}
}

// operatesTarget says that the caller may decide a request as far as the clusters go: it writes to no other
// cluster, or the caller operates that one too. A request of the cluster is read by every operator of it, and
// decided only by one of both.
func (h *handlers) operatesTarget(r *http.Request, a store.Approval) bool {
	target := requestTarget(a)
	return target == "" || h.s.User(r).RoleOn(target) == auth.RoleOperator
}

// cleanReason checks the reason of a request: a line of 200 characters at most.
func cleanReason(s string) (string, error) {
	s = strings.TrimSpace(s)
	switch {
	case strings.ContainsAny(s, "\r\n"):
		return "", api.BadRequest("reason is one line")
	case utf8.RuneCountInString(s) > maxApprovalReason:
		return "", api.BadRequest("reason is " + strconv.Itoa(maxApprovalReason) + " characters at most")
	}
	return s, nil
}

// submit turns an execution that has passed every check into a request, instead of running
// it. The caller holds the lock of the cluster and answers nothing before.
//
// A SCRAM account is the one case where the author gives a secret: the password is never kept.
// It is salted when the request is made (the password typed, else one that Koncierge makes,
// which the answer gives once as generated_password), and the request keeps the salted form
// apart from its body, until it leaves "pending". password is what the author typed, which the
// plan does not carry.
func (h *handlers) submit(w http.ResponseWriter, r *http.Request, c *Cluster, p *prepared, reason, password string) {
	reason, err := cleanReason(reason)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	var secret, generated string
	if p.derive != nil {
		derived, made, err := p.derive(password)
		if err != nil {
			h.s.Fail(w, r, err)
			return
		}
		b, err := json.Marshal(derived)
		if err != nil {
			h.s.Fail(w, r, err)
			return
		}
		// What is approved is what was salted.
		secret, generated = string(b), made
		p.request.Mechanism, p.request.Iterations = derived.Mechanism, derived.Iterations
	}
	request, err := json.Marshal(p.request)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	kept := p.plan
	if p.kept != nil {
		kept.After = p.kept
	}
	preview, err := json.Marshal(withoutContent(kept))
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	a, err := h.s.Store().AddApproval(context.WithoutCancel(r.Context()), store.Approval{
		Cluster: c.Cfg.ID, Kind: p.plan.Kind, Target: p.plan.Target, Request: request, Preview: preview,
		Destructive: p.plan.Destructive, Confirm: p.plan.Confirm, Author: h.s.User(r).Name, Reason: reason, Secret: secret,
		AuthorUnmasked: h.s.User(r).Unmasked,
	})
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	asked := map[string]any{"kind": a.Kind, "id": a.ID, "reason": reason}
	if away := awayOfRequest(a.Kind, request); len(away) > 0 {
		asked["away"] = away
	}
	if balanceOfRequest(a.Kind, request) {
		asked["balance"] = true
	}
	h.s.Audit(r, "approval.request", c.Cfg.ID+"/"+p.plan.Target, asked)
	h.tellApproval(r.Context(), a, store.ApprovalPending, "", "", "")
	a.Preview = nil // the preview is read at the detail of the request
	api.WriteJSON(w, http.StatusAccepted, struct {
		Approval approvalOut `json:"approval"`
		// GeneratedPassword is the password that Koncierge made for the account: this answer is
		// the only place that gives it, and nothing keeps it.
		GeneratedPassword string `json:"generated_password,omitempty"`
	}{h.asOut(r, a), generated})
}

// withoutContent is a plan as a request keeps it: the key of a message to produce is content,
// like its value and its headers, and goes with them. What is left says its size, where it goes and whether it conforms:
// no digest of it (see produce.go).
// The approver reads the content apart, through their own masking (see showContent). A reason why
// the message does not encode that cites the value that the schema refuses is said without it (see
// hideValues).
func withoutContent(p planOut) planOut {
	if after, ok := p.After.(map[string]any); ok && p.Kind == actProduce {
		after = maps.Clone(after)
		delete(after, "key")
		// A gesture of several messages: the key of each is content too.
		if messages, ok := after["messages"].([]map[string]any); ok {
			after["messages"] = withoutKeys(messages)
		}
		p.After = after
	}
	p.Blockers = hideValues(p.Blockers)
	return p
}

// hideValues gives the reasons not to go on with, for those that cite a value of the message,
// the form that does not: the side, the path of the field and what was expected stay, the value
// does not. The author of a message reads the whole text of the reasons of their own request; an
// approver reads the content apart, through their own masking (see showContent), and a reason that
// repeated a value would show them what that masking hides.
func hideValues(ns []note) []note {
	if !slices.ContainsFunc(ns, func(n note) bool { return n.safe != "" }) {
		return ns
	}
	out := slices.Clone(ns)
	for i := range out {
		if out[i].safe != "" {
			out[i].Detail, out[i].safe = out[i].safe, ""
		}
		if out[i].safeFields != nil {
			out[i].Fields, out[i].safeFields = out[i].safeFields, nil
		}
	}
	return out
}

// statsDays is the window of the figures of the decisions.
const statsDays = 7

// approvalStats is what became of the requests decided over statsDays: MedianMs is the median time from the asking to the
// decision, said only from medianFrom decisions: under it a median is one or two requests.
type approvalStats struct {
	Days     int    `json:"days"`
	Decided  int    `json:"decided"`
	MedianMs *int64 `json:"median_ms,omitempty"`
	Failed   int    `json:"failed"`
}

// medianFrom is the number of decisions from which their median time is told.
const medianFrom = 5

// statsOf is nil when nothing was decided over the window.
func (h *handlers) statsOf(ctx context.Context, cluster string) (*approvalStats, error) {
	since := h.reg.clk.Now().AddDate(0, 0, -statsDays).UnixMilli()
	decided, failed, median, err := h.s.Store().ApprovalStats(ctx, cluster, since)
	if err != nil || decided == 0 {
		return nil, err
	}
	out := &approvalStats{Days: statsDays, Decided: decided, Failed: failed}
	if decided >= medianFrom {
		out.MedianMs = &median
	}
	return out, nil
}

// approvalStates are the values of the state filter of the list, all included.
var approvalStates = []string{store.ApprovalPending, store.ApprovalRunning, store.ApprovalExecuted, store.ApprovalFailed, store.ApprovalRefused, store.ApprovalWithdrawn, store.ApprovalExpired, "all"}

// approvals lists the requests of the cluster, the latest first: state is one of the
// states or all (pending by default), limit and before page it (before is the id of the
// oldest request of the page before). counts gives the requests of each state.
func (h *handlers) approvals(w http.ResponseWriter, r *http.Request) {
	c, ok := h.ready(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	state := q.Get("state")
	if state == "" {
		state = store.ApprovalPending
	}
	if !slices.Contains(approvalStates, state) {
		h.s.Fail(w, r, api.BadRequest("state is one of "+strings.Join(approvalStates, ", ")))
		return
	}
	if state == "all" {
		state = ""
	}
	limit, err := api.IntParam(r, "limit", 50, 1, store.MaxApprovalPage)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	before, err := strconv.ParseInt(cmp.Or(q.Get("before"), "0"), 10, 64)
	if err != nil || before < 0 {
		h.s.Fail(w, r, api.BadRequest("before is the number of a request"))
		return
	}
	st := h.s.Store()
	list, err := st.Approvals(r.Context(), c.Cfg.ID, state, limit, before)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	counts, err := st.ApprovalCounts(r.Context(), c.Cfg.ID)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	stats, err := h.statsOf(r.Context(), c.Cfg.ID)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	items := make([]approvalOut, len(list))
	for i, a := range list {
		items[i] = h.asOut(r, a)
		items[i].Preview = nil // the detail carries it
	}
	api.WriteJSON(w, http.StatusOK, struct {
		Items  []approvalOut  `json:"items"`
		Counts map[string]int `json:"counts"`
		Stats  *approvalStats `json:"stats,omitempty"`
	}{items, counts, stats})
}

// previewNow is the preview of a pending request computed again: the plan of the action
// as the cluster allows it now, with its fingerprint, or the error that stopped the
// calculation. A plan with blockers forbids the approval.
type previewNow struct {
	*planOut
	Error *previewError `json:"error,omitempty"`
	// content reads the messages of a request to produce through a masking (see readProduced): it is never
	// sent as it is, only what showContent puts in the plan for who may read it.
	content func(ctx context.Context, mv *maskView) []producedContent
}

type previewError struct {
	Code  string `json:"code"`
	Error string `json:"error"`
	// status is the HTTP status of the refusal, 0 for a failure that is none (see checkOf).
	status int
}

// approvalDetail is a request with its preview of now, for the operator who may decide.
type approvalDetail struct {
	approvalOut
	// PreviewNow is only given for a request that waits.
	PreviewNow *previewNow `json:"preview_now,omitempty"`
	// CanApprove says that the request waits, that the caller may decide it and that the
	// preview of now computes and is not blocked.
	CanApprove bool `json:"can_approve"`
	// PlanMoved says, for a request that waits, whether its plan is no more the one that was asked (see planMoved, and
	// producePlanMoved for a request to produce): the server compares the two, for every reader alike, and the screen
	// says what it is told. Absent when there is nothing to compare.
	PlanMoved *bool `json:"plan_moved,omitempty"`
	// TargetCluster is the cluster that a replay onto another cluster writes to. Both clusters
	// of such a request are told in RequiredBy.
	TargetCluster string `json:"target_cluster,omitempty"`
	// TargetClusterName is the displayed name of that cluster (its id when it is no longer configured),
	// so that an operator of the source alone, who does not list the target, reads a name and not an id.
	TargetClusterName string `json:"target_cluster_name,omitempty"`
	// RequiredBy says, for a replay onto another cluster, which families of actions.approval of which
	// cluster (the one of the request, then the target) make it wait for an approval.
	RequiredBy []approvalRequirement `json:"required_by,omitempty"`
}

// approvalRequirement is what one cluster asks for a request: the families it lists that apply to it.
type approvalRequirement struct {
	Cluster  string   `json:"cluster"`
	Families []string `json:"families"`
}

// requirementsOf lists, for a request that writes to another cluster, the clusters that ask for an approval
// and the families that do: only those that do, in the order source then target.
func (h *handlers) requirementsOf(a store.Approval, target string) []approvalRequirement {
	var out []approvalRequirement
	for _, id := range []string{a.Cluster, target} {
		c, ok := h.reg.Get(id)
		if !ok {
			continue
		}
		if families := c.Cfg.Actions.ApprovalFamiliesOf(a.Kind, a.Destructive); len(families) > 0 {
			out = append(out, approvalRequirement{Cluster: id, Families: families})
		}
	}
	return out
}

// approvalNumber reads the number of the request of the path.
func (h *handlers) approvalNumber(w http.ResponseWriter, r *http.Request, c *Cluster) (store.Approval, bool) {
	id, err := strconv.ParseInt(r.PathValue("approval"), 10, 64)
	if err != nil {
		h.s.Fail(w, r, api.BadRequest("a request is a number"))
		return store.Approval{}, false
	}
	a, err := h.s.Store().Approval(r.Context(), c.Cfg.ID, id)
	if errors.Is(err, store.ErrNotFound) {
		err = api.NotFound("unknown request")
	}
	if err != nil {
		h.s.Fail(w, r, err)
		return a, false
	}
	return a, true
}

func (h *handlers) approval(w http.ResponseWriter, r *http.Request) {
	c, ok := h.ready(w, r)
	if !ok {
		return
	}
	a, ok := h.approvalNumber(w, r, c)
	if !ok {
		return
	}
	d := approvalDetail{approvalOut: h.asOut(r, a)}
	if target := requestTarget(a); target != "" {
		d.TargetCluster, d.RequiredBy = target, h.requirementsOf(a, target)
		d.TargetClusterName = target
		if tc, ok := h.reg.Get(target); ok && tc.Cfg.Name != "" {
			d.TargetClusterName = tc.Cfg.Name
		}
	}
	// stored=1 gives the request as it is kept: the preview of now is not computed, so nothing is asked of the cluster (the reading of
	// a tool, which must not make the cluster answer). can_approve is then false and plan_moved is not given.
	stored := r.URL.Query().Get("stored") == "1"
	// The preview of now reads the other cluster of a replay onto it: only for an operator of both.
	if !stored && a.State == store.ApprovalPending && h.operatesTarget(r, a) {
		d.PreviewNow = h.recompute(r.Context(), c, a, readsClear(a, h.s.User(r).Unmasked), h.s.User(r).Name == a.Author)
		d.CanApprove = d.CanDecide && d.PreviewNow.Error == nil && len(d.PreviewNow.Blockers) == 0
		if a.Kind == actProduce {
			d.PlanMoved = producePlanMoved(d.Preview, d.PreviewNow)
		} else {
			d.PlanMoved = planMoved(a.Kind, d.Preview, d.PreviewNow)
		}
		h.showContent(r, a, d.PreviewNow)
	}
	if err := h.coverProduced(r, a, &d); err != nil {
		h.s.Fail(w, r, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, d)
}

// readsClear says whether a request is judged on the clear value of the masked fields for an
// operator who looks at it or approves it: only when its author read them so when they made it
// and the operator does too. A masked author may not learn, through the approval of an
// exempted operator, what they could not read.
func readsClear(a store.Approval, operatorUnmasked bool) bool {
	return a.AuthorUnmasked && operatorUnmasked
}

// recompute computes the plan of the request again, on a fresh reading of the cluster. The author
// of the request reads in it the whole text of the reasons that cite what they wrote; another
// operator does not (see hideValues).
func (h *handlers) recompute(ctx context.Context, c *Cluster, a store.Approval, unmasked, author bool) *previewNow {
	var body actionBody
	if err := json.Unmarshal(a.Request, &body); err != nil {
		return &previewNow{Error: &previewError{Code: "internal", Error: "the request cannot be read"}}
	}
	// The fingerprint of a request is the author's whoever looks at it: an approver is given a ticket in its place.
	body.unmasked, body.fpPerson = unmasked, a.Author
	if target := requestTarget(a); target != "" {
		to, err := h.reg.openCluster(target)
		if err != nil {
			return &previewNow{Error: &previewError{Code: "replay_target_cluster", Error: "the cluster " + target + ", which the replay writes to: " + err.Error()}}
		}
		body.to = to
	}
	ctx, cancel := context.WithTimeout(ctx, c.budget())
	defer cancel()
	p, err := h.prepare(ctx, c, body)
	if err != nil {
		var he *api.HTTPError
		if errors.As(err, &he) {
			return &previewNow{Error: &previewError{Code: he.Code, Error: he.Msg, status: he.Status}}
		}
		return &previewNow{Error: &previewError{Code: "internal", Error: err.Error()}}
	}
	plan := withoutContent(p.plan)
	if author {
		plan.Blockers = p.plan.Blockers
	}
	return &previewNow{planOut: &plan, content: p.content}
}

// showContent puts the messages of a request to produce that waits in its preview of now, for the two who may
// read them: the author, who reads what they typed, and an operator of the cluster, who decides it and reads
// them through the masking of their own rights on the topic (nothing is hidden from one who is exempted, and the
// whole value is when a rule aims at a field in it that cannot be reached). Whoever else reads the request
// reads no content, and no other action has any: the preview is the one that withoutContent made.
func (h *handlers) showContent(r *http.Request, a store.Approval, pn *previewNow) {
	if a.Kind != actProduce || a.State != store.ApprovalPending || pn.planOut == nil || pn.content == nil {
		return
	}
	u := h.s.User(r)
	var mv *maskView
	switch {
	case u.Name == a.Author:
	case u.RoleOn(a.Cluster) == auth.RoleOperator:
		mv = h.maskView(r, a.Target)
	default:
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), actionBudget)
	defer cancel()
	*pn.planOut = withContent(*pn.planOut, pn.content(ctx, mv))
}

// approvalWithdraw lets the author take a request back. The write only takes a request
// that still waits: a decision made meanwhile (or the expiry) answers 409.
func (h *handlers) approvalWithdraw(w http.ResponseWriter, r *http.Request) {
	c, ok := h.ready(w, r)
	if !ok {
		return
	}
	a, ok := h.approvalNumber(w, r, c)
	if !ok {
		return
	}
	me := h.s.User(r).Name
	if a.Author != me {
		h.s.Fail(w, r, api.Error(http.StatusForbidden, "approval_not_author", "only the author withdraws a request"))
		return
	}
	// Under the lock of the cluster, like every decision: one that runs the action finishes first.
	lock := actionLock(c.Cfg.ID)
	lock.Lock()
	defer lock.Unlock()
	done, err := h.s.Store().DecideApproval(context.WithoutCancel(r.Context()), a.ID, store.ApprovalWithdrawn, me, "", "")
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	if !done {
		h.s.Fail(w, r, api.Error(http.StatusConflict, "approval_decided", "this request was decided, or expired, meanwhile"))
		return
	}
	h.s.Audit(r, "approval.withdraw", c.Cfg.ID+"/"+a.Target, withAway(a, map[string]any{"kind": a.Kind, "id": a.ID}))
	a, err = h.s.Store().Approval(r.Context(), c.Cfg.ID, a.ID)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	a.Preview = nil
	api.WriteJSON(w, http.StatusOK, struct {
		Approval approvalOut `json:"approval"`
	}{h.asOut(r, a)})
}

// errDecided is what a request already decided, withdrawn or expired answers to a decision.
var errDecided = api.Error(http.StatusConflict, "approval_decided", "this request was decided, or expired, meanwhile")

// errOwn is the answer to the author who decides their own request.
var errOwn = api.Error(http.StatusForbidden, "approval_own", "the author of a request does not decide it: another operator does")

// approvalApprove runs the action of a request for the operator who approves it. It does what
// an execution does (the same checks, on the request that was kept and a fresh reading of the
// cluster) and what is approved is the preview of now: fingerprint is the one that preview_now
// gave. Every decision on a cluster is taken under its lock, and the request is read again
// under it: a request that was withdrawn, refused, approved or expired while this one waited
// answers 409. The request is reserved (pending, then running) before the action runs, in one
// atomic write that only a pending request passes, and written executed or failed after it.
// A preview of now that fails because what the request is about is gone (404) is a blocked
// preview: 409 plan_blocked.
// The action goes to the audit trail as action.<kind> under the approver, with who asked.
func (h *handlers) approvalApprove(w http.ResponseWriter, r *http.Request) {
	c, ok := h.readyToWrite(w, r)
	if !ok {
		return
	}
	var body struct {
		Fingerprint string `json:"fingerprint"`
		Confirm     string `json:"confirm,omitempty"`
	}
	if err := api.DecodeJSON(r, &body); err != nil {
		h.s.Fail(w, r, err)
		return
	}
	a, ok := h.approvalNumber(w, r, c)
	if !ok {
		return
	}
	me := h.s.User(r).Name
	if a.Author == me {
		h.s.Fail(w, r, errOwn)
		return
	}
	// A request that writes to another cluster is decided by an operator of that one too, and holds its
	// lock with the one of the cluster of the request, in the order of their ids.
	target, to := requestTarget(a), (*Cluster)(nil)
	if target != "" {
		if !h.operatesTarget(r, a) {
			h.s.Fail(w, r, errNotBoth(target))
			return
		}
		var err error
		if to, err = h.reg.openCluster(target); err != nil {
			h.s.Fail(w, r, api.Error(http.StatusConflict, "plan_blocked", "the cluster "+target+", which the replay writes to: "+err.Error()))
			return
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), c.budget())
	defer cancel()
	unlock := lockActions(c.Cfg.ID, target)
	defer unlock()
	st := h.s.Store()
	a, err := st.Approval(ctx, c.Cfg.ID, a.ID)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	if a.State != store.ApprovalPending {
		h.s.Fail(w, r, errDecided)
		return
	}
	var ask actionBody
	if err := json.Unmarshal(a.Request, &ask); err != nil || ask.Kind != a.Kind {
		h.s.Fail(w, r, errors.New("the request cannot be read"))
		return
	}
	if !h.securityOpen(w, r, c, ask.Kind) || !h.produceOpen(w, r, c, ask.Kind) || !h.messagesOpen(w, r, c, ask.Kind) {
		return
	}
	ask.actor, ask.seen, ask.unmasked, ask.to, ask.fpPerson, ask.validate = me, body.Fingerprint, readsClear(a, h.s.User(r).Unmasked), to, a.Author, true
	if ask.Kind == actSCRAMUpsert {
		// The salted password of the account, kept for this: the action never makes a password.
		raw, err := st.ApprovalSecret(ctx, c.Cfg.ID, a.ID)
		var derived security.SCRAMSecret
		if err == nil {
			err = json.Unmarshal([]byte(raw), &derived)
		}
		if err != nil || len(derived.SaltedPassword) == 0 {
			h.s.Fail(w, r, errors.New("the request holds no salted password"))
			return
		}
		ask.derived = &derived
	}
	p, err := h.prepare(ctx, c, ask)
	if err != nil {
		// What the request is about is gone (a topic deleted since): the cluster blocks the preview of now.
		var he *api.HTTPError
		if errors.As(err, &he) && he.Status == http.StatusNotFound {
			err = api.Error(http.StatusConflict, "plan_blocked", he.Msg)
		}
		h.s.Fail(w, r, err)
		return
	}
	// A request that is relative (a jump, a move by n) was resolved into the positions that its author saw, and the approver
	// reads and approves those: where it resolves to now is another plan, and nothing is written (see relativeMoved).
	if relativeMoved(ask, a.Preview, p) {
		h.s.Fail(w, r, api.Error(http.StatusConflict, "plan_stale", "the positions this request resolves to are no more those it was asked with: ask it again"))
		return
	}
	// The refusal of a plan that is blocked says why to the one who decides: without the value of
	// the message that the schema refuses.
	seen := *p
	seen.plan.Blockers = hideValues(p.plan.Blockers)
	if ask.Kind == actProduce {
		// The approver was given a ticket in place of the fingerprint (see approvalTicket).
		if seen.plan.Fingerprint, err = h.approvalTicket(ctx, c.Cfg.ID, a.ID, me, p.plan.Fingerprint); err != nil {
			h.s.Fail(w, r, err)
			return
		}
	}
	if err := check(&seen, body.Fingerprint, body.Confirm); err != nil {
		h.s.Fail(w, r, err)
		return
	}
	// The request is taken before the action starts: whatever happens next, it is not pending
	// any more and cannot be approved a second time.
	reserved, err := st.ReserveApproval(context.WithoutCancel(r.Context()), a.ID, me)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	if !reserved {
		h.s.Fail(w, r, errDecided)
		return
	}
	result, runErr := h.runAction(ctx, r, c, p, map[string]any{"requested_by": a.Author, "approval": a.ID})
	result, state, kept, runErr := approvalEnd(result, runErr)
	// The action ran: it is written down whatever the client does meanwhile. A request whose
	// outcome could not be written stays running, and the sweep fails it.
	done, err := st.FinishApproval(context.WithoutCancel(r.Context()), a.ID, state, me, kept)
	if err != nil || !done {
		h.reg.log.Error("approval: the outcome of a request was not written", "cluster", c.Cfg.ID, "approval", a.ID, "state", state, "err", err)
	}
	if err == nil && done {
		h.tellApproval(r.Context(), a, state, me, "", kept)
	}
	if runErr != nil {
		h.s.Fail(w, r, api.Error(http.StatusBadGateway, runFailureCode(runErr), runErr.Error()))
		return
	}
	a, err = st.Approval(r.Context(), c.Cfg.ID, a.ID)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	a.Preview = nil
	api.WriteJSON(w, http.StatusOK, struct {
		Approval approvalOut `json:"approval"`
		Result   any         `json:"result,omitempty"`
		Warning  *note       `json:"warning,omitempty"`
	}{h.asOut(r, a), result, partialWarning(result)})
}

// approvalEnd says how a request ends: its state and what it keeps. A gesture of which Kafka refused everything is a failure that
// keeps the groups as JSON, as the journal does, in place of an English line (too long for a request, the line stays), and answers
// with them as the execution does: no error.
func approvalEnd(result any, runErr error) (any, string, string, error) {
	state, kept := store.ApprovalExecuted, shortResult(result)
	var refusedAll *allRefused
	switch {
	case errors.As(runErr, &refusedAll):
		result, runErr = refusedAll.Result, nil
		state, kept = store.ApprovalFailed, shortResult(result)
		if kept == "" {
			kept = refusedAll.Error()
		}
	case runErr != nil:
		state, kept = store.ApprovalFailed, runErr.Error()
		if runFailureCode(runErr) == "action_result_unknown" {
			kept = store.UnknownResult + kept
		}
	default:
		if o, ok := result.(*electOutcome); ok && o.Job != 0 {
			// An even-out whose job started: what was asked is running. The refusals stay in the kept result.
			break
		}
		if e := partialOf(result); e != nil {
			// What was approved was written in part, or not known to be: the request did not do what it was approved for.
			state, kept = store.ApprovalFailed, e.kept()
			if e.State == "unknown" {
				kept = store.UnknownResult + kept
			}
		}
	}
	return result, state, kept, runErr
}

// maxStoredResult bounds what a request keeps of the result of its action.
const maxStoredResult = 2048

// maxStoredBulk is what the request of a bulk keeps: a line for each of its 200 connectors, which the balance shown from the request needs.
const maxStoredBulk = 64 << 10

// shortResult is the result of an action as a request keeps it: its JSON when short.
func shortResult(result any) string {
	if result == nil {
		return ""
	}
	if o, ok := result.(*producedOutcome); ok {
		return o.short()
	}
	b, err := json.Marshal(result)
	limit := maxStoredResult
	switch result.(type) {
	case bulkResult, *cancelOutcome, *electOutcome, *unthrottleOutcome:
		// The groups of a gesture that Kafka refused are kept as JSON, not as the English line of allRefused (too long for 2 KiB).
		limit = maxStoredBulk
	}
	if err != nil || len(b) > limit {
		return ""
	}
	return string(b)
}

// approvalRefuse turns a request down, for a reason (one line, required) that its author reads.
func (h *handlers) approvalRefuse(w http.ResponseWriter, r *http.Request) {
	c, ok := h.ready(w, r)
	if !ok {
		return
	}
	var body struct {
		Reason string `json:"reason"`
	}
	if err := api.DecodeJSON(r, &body); err != nil {
		h.s.Fail(w, r, err)
		return
	}
	a, ok := h.approvalNumber(w, r, c)
	if !ok {
		return
	}
	me := h.s.User(r).Name
	if a.Author == me {
		h.s.Fail(w, r, errOwn)
		return
	}
	if !h.operatesTarget(r, a) {
		h.s.Fail(w, r, errNotBoth(requestTarget(a)))
		return
	}
	reason, err := cleanReason(body.Reason)
	if err == nil && reason == "" {
		err = api.BadRequest("reason is required to refuse a request")
	}
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	lock := actionLock(c.Cfg.ID)
	lock.Lock()
	defer lock.Unlock()
	done, err := h.s.Store().DecideApproval(context.WithoutCancel(r.Context()), a.ID, store.ApprovalRefused, me, reason, "")
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	if !done {
		h.s.Fail(w, r, errDecided)
		return
	}
	h.s.Audit(r, "approval.refuse", c.Cfg.ID+"/"+a.Target, withAway(a, map[string]any{"kind": a.Kind, "id": a.ID, "reason": reason, "requested_by": a.Author}))
	h.tellApproval(r.Context(), a, store.ApprovalRefused, me, reason, "")
	a, err = h.s.Store().Approval(r.Context(), c.Cfg.ID, a.ID)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	a.Preview = nil
	api.WriteJSON(w, http.StatusOK, struct {
		Approval approvalOut `json:"approval"`
	}{h.asOut(r, a)})
}

// approvalSweepEvery is how often the requests past their date are written expired.
const approvalSweepEvery = time.Minute

// runApprovals has the registry sweep the requests that expire: the store they are in.
func (r *Registry) runApprovals(st *store.Store) {
	r.approvals = st
	for _, c := range r.list {
		c.streamsStore = st
	}
}

// sweepApprovals expires, until ctx ends, the requests that waited past their date.
func (r *Registry) sweepApprovals(ctx context.Context) {
	for {
		r.expireApprovals(ctx)
		select {
		case <-ctx.Done():
			return
		case <-r.clk.After(approvalSweepEvery):
		}
	}
}

// expireApprovals writes "expired" on the requests of every cluster that waited past their
// date, and the audit trail says so (approval.expire, by system). It also fails the requests that
// stay "running" (approval.interrupted): an approval holds the lock of the cluster from the
// reservation to the outcome, so a running request found under the lock is one that Koncierge
// stopped in the middle of (the first sweep, at the start) or whose outcome was not written. Each
// cluster is swept under its lock: a request that an approval is running is not touched. The clusters
// are the ones that have a request waiting or running in the database, not the ones that are
// configured: a request of a cluster that was removed from the configuration holds its content all the same.
func (r *Registry) expireApprovals(ctx context.Context) {
	ids, err := r.approvals.ApprovalClusters(ctx)
	if err != nil && ctx.Err() == nil {
		r.log.Error("approvals: the clusters to sweep cannot be listed", "err", err)
	}
	for _, id := range ids {
		lock := actionLock(id)
		lock.Lock()
		expired, err := r.approvals.ExpireApprovals(ctx, id)
		interrupted, ierr := r.approvals.FailInterrupted(ctx, id)
		lock.Unlock()
		if err = errors.Join(err, ierr); err != nil && ctx.Err() == nil {
			r.log.Error("approvals: the sweep of the expiry failed", "cluster", id, "err", err)
		}
		for _, a := range interrupted {
			err := r.approvals.Audit(context.WithoutCancel(ctx), "system", "approval.interrupted", id+"/"+a.Target,
				withAway(a, map[string]any{"kind": a.Kind, "id": a.ID, "requested_by": a.Author, "approved_by": a.DecidedBy}))
			if err != nil {
				r.log.Error("approvals: the audit of an interrupted run failed", "cluster", id, "err", err)
			}
		}
		for _, a := range expired {
			err := r.approvals.Audit(context.WithoutCancel(ctx), "system", "approval.expire", id+"/"+a.Target,
				withAway(a, map[string]any{"kind": a.Kind, "id": a.ID, "requested_by": a.Author}))
			if err != nil {
				r.log.Error("approvals: the audit of an expiry failed", "cluster", id, "err", err)
			}
		}
	}
}

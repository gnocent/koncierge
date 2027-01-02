package clusters

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"koncierge/internal/api"
	"koncierge/internal/security"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// securityTTL is how long a reading of the ACLs, the accounts or the quotas
// serves: they are read when a screen asks, never by the collection, and a
// screen opened twice in a row does not ask the cluster twice.
const securityTTL = 30 * time.Second

// securitySettle is how long, after a change of the security, a reading is not
// kept: the brokers apply a change a moment after they answer it (an IP quota
// made on Kafka 3.9.2 was read back without itself), and a reading made too
// early, kept for securityTTL, would hide the change that was just made.
const securitySettle = 3 * time.Second

// maxAccess bounds the principals or the patterns that a question of access
// answers; the total is told.
const maxAccess = 500

// reading is what a part of the security came to when it was read: at is when the reading began, done when it ended.
type reading[T any] struct {
	at, done time.Time
	val      T
	err      error
	// pending says that the reading is not over: the caller stopped waiting (the budget of its route ended) and the reading goes on in
	// the background. err then says so, and val is the last value that was kept (the zero value when none), at its date.
	pending bool
	// kept says, with pending, that val is the last value that was kept.
	kept bool
}

// usable says whether val may be read: the reading came, or it is still under way and an older one was kept.
func (r reading[T]) usable() bool { return r.err == nil || (r.pending && r.kept) }

// readBudget bounds a route that reads the cluster while a page is drawn (the security, the teams, the configuration of a topic or
// of a broker): the three readings of /security share it, and the wait behind a reading in progress counts in it. Past it the block
// answers on its own that the reading is under way (with the last value kept, if any): the page does not wait for the cluster, and the
// reading goes on in the background (see readDetached). A variable so that a test shortens it.
var readBudget = 5 * time.Second

// readDetached bounds a reading that goes on after its caller stopped waiting: it is not tied to the request, so that the next call
// finds its result, and it ends there at the latest. A variable so that a test shortens it.
var readDetached = 60 * time.Second

// budgetError says that the budget of a route ended: the cluster did not answer in time.
func budgetError() error {
	return fmt.Errorf("the cluster did not answer within %d s", int(readBudget.Round(time.Second)/time.Second))
}

// errReadPending is why a block carries no fresh reading: the cluster did not answer within the budget of the route, the reading goes
// on in the background and the next call gets its result.
var errReadPending = errors.New("reading in progress")

// pendingError is the error of a reading that is still under way when the budget of the route ends.
func pendingError() error {
	return fmt.Errorf("%w; %w: ask again in a moment", budgetError(), errReadPending)
}

// readOnce keeps the last reading of one part of the security of a cluster for
// securityTTL. A reading that failed for another reason than a state of the
// cluster (no authorizer, a right missing, an unknown request) is not kept: the
// next call asks again. The reading itself runs apart from the caller, in a context of its own bounded
// by readDetached: concurrent calls wait for it as long as their own context allows, then answer that it is
// in progress, and the call that follows gets its result.
type readOnce[T any] struct {
	mu   sync.Mutex // the fields below, briefly
	last *reading[T]
	// tried is the last reading that was made to its end, kept or not: the health of Koncierge says what the last attempt came to. A
	// reading that a caller left is not an attempt that failed: the caller's departure never reaches it.
	tried *reading[T]
	// settling is the date before which a reading is not kept, after a change.
	settling time.Time
	// flight is the reading under way, if any.
	flight *readFlight[T]
}

// readFlight is a reading under way: done is closed when res is set.
type readFlight[T any] struct {
	at   time.Time // when it began
	done chan struct{}
	res  reading[T]
}

func (o *readOnce[T]) get(ctx context.Context, now func() time.Time, read func(context.Context) (T, error)) reading[T] {
	return o.getSince(ctx, time.Time{}, now, read)
}

// getSince is get, where a reading that began before since is made again.
func (o *readOnce[T]) getSince(ctx context.Context, since time.Time, now func() time.Time, read func(context.Context) (T, error)) reading[T] {
	o.mu.Lock()
	if o.last != nil && now().Sub(o.last.at) < securityTTL && !o.last.at.Before(since) {
		r := *o.last
		o.mu.Unlock()
		return r
	}
	f := o.flight
	if f == nil || f.at.Before(since) {
		f = &readFlight[T]{at: now(), done: make(chan struct{})}
		o.flight = f
		go o.run(f, now, read)
	}
	o.mu.Unlock()
	select {
	case <-f.done:
		return f.res
	case <-ctx.Done():
	}
	// The caller stops waiting: what it gets is the last value kept, with the word that the reading goes on. A refusal that was
	// kept is no value: it is given as it came.
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.last != nil {
		r := *o.last
		if r.err == nil {
			r.err, r.pending, r.kept = pendingError(), true, true
		}
		return r
	}
	return reading[T]{at: now(), err: pendingError(), pending: true}
}

// run makes a reading in a context of its own and keeps its result.
func (o *readOnce[T]) run(f *readFlight[T], now func() time.Time, read func(context.Context) (T, error)) {
	ctx, cancel := context.WithTimeout(context.Background(), readDetached)
	defer cancel()
	r := reading[T]{at: f.at}
	r.val, r.err = read(ctx)
	r.done = now()
	if r.err != nil && errors.Is(ctx.Err(), context.DeadlineExceeded) {
		r.err = fmt.Errorf("the cluster did not answer within %d s", int(readDetached.Round(time.Second)/time.Second))
	}
	o.mu.Lock()
	// A reading that was abandoned (its context cancelled) says nothing of the cluster: it marks no failure and keeps nothing.
	if !errors.Is(r.err, context.Canceled) {
		o.tried = &r
		// One that began before the last kept, and ends after it, tells an older state.
		if (r.err == nil || security.StateOf(r.err) != security.StateError) && !r.at.Before(o.settling) && (o.last == nil || !r.at.Before(o.last.at)) {
			o.last = &r
		}
	}
	if o.flight == f { // a change made meanwhile (forget), or a caller that wanted one from later, may have given the place to a newer reading
		o.flight = nil
	}
	o.mu.Unlock()
	f.res = r
	close(f.done)
}

// ctxFailure says why a reading stopped for its context: the budget of the route that ended, or the caller that went away.
func ctxFailure(ctx context.Context) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return budgetError()
	}
	return ctx.Err()
}

// peek gives the last reading kept, without waiting for the one in progress.
func (o *readOnce[T]) peek() *reading[T] {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.last
}

// attempt gives the last reading that was made, kept or not, without waiting for the one in progress.
func (o *readOnce[T]) attempt() *reading[T] {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.tried
}

// forget drops the last reading: the next call reads again, and what is read
// before the date settling is not kept.
func (o *readOnce[T]) forget(settling time.Time) {
	o.mu.Lock()
	o.last = nil
	o.settling = settling
	// A reading under way began before the change: whoever asks now does not join it, it would give what was before the change.
	o.flight = nil
	o.mu.Unlock()
}

// securityCache holds the readings of the security of a cluster.
type securityCache struct {
	acls   readOnce[*security.Index]
	users  readOnce[[]security.SCRAMUser]
	quotas readOnce[[]security.Quota]
	// settings is the settings of the brokers, read again before a name is said never given.
	settings readOnce[settingsSet]
	// named is the origin of the accounts and the names that the listeners give them, kept with the readings it comes from, judged on
	// the settings of the collection; proven is the judgement of the same readings on the settings that the brokers gave again.
	named, proven namedCache
}

// invalidate drops the readings, after a change of the security: the screens
// show what was written at once, not 30 s later.
func (s *securityCache) invalidate(now time.Time) {
	settling := now.Add(securitySettle)
	s.acls.forget(settling)
	s.users.forget(settling)
	s.quotas.forget(settling)
	s.named.forget()
	s.proven.forget()
}

func (c *Cluster) readACLs(ctx context.Context) reading[*security.Index] {
	return c.sec.acls.get(ctx, c.clk.Now, func(ctx context.Context) (*security.Index, error) {
		acls, err := c.src.ACLs(ctx)
		if err != nil {
			return nil, err
		}
		return security.NewIndex(acls), nil
	})
}

func (c *Cluster) readUsers(ctx context.Context) reading[[]security.SCRAMUser] {
	return c.readUsersSince(ctx, time.Time{})
}

func (c *Cluster) readUsersSince(ctx context.Context, since time.Time) reading[[]security.SCRAMUser] {
	return c.sec.users.getSince(ctx, since, c.clk.Now, func(ctx context.Context) ([]security.SCRAMUser, error) {
		users, err := c.src.SCRAMUsers(ctx)
		if err != nil {
			return nil, err
		}
		users = slices.Clone(users)
		slices.SortFunc(users, func(a, b security.SCRAMUser) int { return strings.Compare(a.Name, b.Name) })
		return users, nil
	})
}

func (c *Cluster) readQuotas(ctx context.Context) reading[[]security.Quota] {
	return c.sec.quotas.get(ctx, c.clk.Now, func(ctx context.Context) ([]security.Quota, error) {
		quotas, err := c.src.Quotas(ctx)
		if err != nil {
			return nil, err
		}
		quotas = slices.Clone(quotas)
		slices.SortFunc(quotas, security.CompareQuotas)
		return quotas, nil
	})
}

// toldSettings reads from the configuration of the brokers what the ACLs mean
// beyond themselves, and the class of the authorizer: what the brokers say, and
// only that. The guards, the previews and the cleanups read it, never a declaration.
func toldSettings(t *source.Topology) (s security.Settings, authorizer string) {
	if t == nil {
		return s, ""
	}
	for _, b := range t.Brokers {
		if v, ok := b.Config["super.users"]; ok && !s.SuperUsersKnown {
			s.SuperUsersKnown = true
			for _, p := range strings.Split(v, ";") {
				if p = strings.TrimSpace(p); p != "" {
					s.SuperUsers = append(s.SuperUsers, p)
				}
			}
		}
		if v, ok := b.Config["allow.everyone.if.no.acl.found"]; ok && s.AllowEveryone == nil {
			if yes, err := strconv.ParseBool(strings.TrimSpace(v)); err == nil {
				s.AllowEveryone = &yes
			}
		}
		if v := b.Config["authorizer.class.name"]; v != "" && authorizer == "" {
			authorizer = v
		}
	}
	return s, authorizer
}

// declared says what a super administrator declared of the settings that the brokers do not tell, as the screens say it.
type declared struct {
	SuperUsers    bool   `json:"super_users"`
	AllowEveryone bool   `json:"allow_everyone"`
	By            string `json:"by"`
	At            int64  `json:"at"`
}

// shownSettings is what the screens show: by setting, the answer of a broker first, else the declaration (Declared, nil when
// nothing is taken from it). It is another type than security.Settings so that a guard cannot be handed it by mistake.
type shownSettings struct {
	security.Settings
	Declared *declared `json:"declared,omitempty"`
	// DeclaredUnread says that the base did not answer: there may be a declaration that the screens do not show.
	DeclaredUnread bool `json:"declared_unread,omitempty"`
}

// shownSettings gives the settings for the screens, and the class of the authorizer.
// A setting that a broker answers is never replaced; an empty list of super users is "not said", not "there is none". A
// declaration that cannot be read is left out and said so: the screens then show what the brokers tell, and no more.
// ctx is that of the request, not the budget of the reading of the cluster: a slow cluster says nothing of the base.
func (c *Cluster) shownSettings(ctx context.Context, st *store.Store) (s shownSettings, authorizer string) {
	s.Settings, authorizer = toldSettings(c.coll.Latest().Topology)
	if s.SuperUsersKnown && s.AllowEveryone != nil {
		return s, authorizer
	}
	d, err := st.SecurityDeclared(ctx, c.Cfg.ID)
	if err != nil {
		s.DeclaredUnread = !errors.Is(err, store.ErrNotFound)
		return s, authorizer
	}
	from := declared{By: d.Author, At: d.Updated}
	if !s.SuperUsersKnown && len(d.SuperUsers) > 0 {
		s.SuperUsersKnown, s.SuperUsers, from.SuperUsers = true, slices.Clone(d.SuperUsers), true
	}
	if s.AllowEveryone == nil && d.AllowEveryone != nil {
		v := *d.AllowEveryone
		s.AllowEveryone, from.AllowEveryone = &v, true
	}
	if from.SuperUsers || from.AllowEveryone {
		s.Declared = &from
	}
	return s, authorizer
}

// names lists the topics and the groups of the last reading: what a prefix or
// a wildcard of an ACL covers.
func (c *Cluster) names() security.Names {
	t := c.coll.Latest().Topology
	if t == nil {
		return security.Names{}
	}
	return security.Names{Topics: t.TopicNames(), Groups: t.GroupNames()}
}

// readState says how the reading of a part of the security ended and when.
type readState struct {
	State   security.State `json:"state"`
	Message string         `json:"message,omitempty"`
	// At is when it was read (Unix ms): the security is not in the captures,
	// it is as it is now.
	At int64 `json:"at"`
}

func stateOf(err error, at time.Time) readState {
	s := readState{State: security.StateOf(err), At: at.UnixMilli()}
	if errors.Is(err, errReadPending) {
		s.State = security.StatePending
	}
	if err != nil {
		s.Message = err.Error()
	}
	return s
}

func registerSecurity(s *api.Server, h *handlers) {
	s.Handle("GET /api/v1/clusters/{id}/security", api.Reader, h.securityOverview)
	s.Handle("GET /api/v1/clusters/{id}/security/acls", api.Reader, h.securityACLs)
	s.Handle("GET /api/v1/clusters/{id}/security/flow", api.Reader, h.securityFlow)
	s.Handle("GET /api/v1/clusters/{id}/security/rights", api.Reader, h.securityRights)
	s.Handle("GET /api/v1/clusters/{id}/security/teams", api.Reader, h.securityTeams)
	s.Handle("GET /api/v1/clusters/{id}/security/access", api.Reader, h.securityAccess)
	// A test, not a change: nothing is kept, so a reader may ask.
	s.Handle("POST /api/v1/clusters/{id}/security/certificate", api.Reader, h.securityCertificate)
	s.Handle("GET /api/v1/clusters/{id}/security/users", api.Reader, h.securityUsers)
	s.Handle("GET /api/v1/clusters/{id}/security/quotas", api.Reader, h.securityQuotas)
	s.Handle("PUT /api/v1/clusters/{id}/security/declared", api.Super, h.securityDeclare)
}

type countSection struct {
	readState
	Count int `json:"count"`
}

// usersSection counts the SCRAM accounts, and the accounts that the certificates name (security_names.go).
type usersSection struct {
	countSection
	Certificate int `json:"certificate"`
}

type aclSection struct {
	readState
	Count  int                           `json:"count"`
	ByType map[security.ResourceType]int `json:"by_type"`
	// ByOperation counts the ACLs by operation, as ByType does by type of resource.
	ByOperation map[security.Operation]int `json:"by_operation"`
	// Hosts counts the ACLs by machine (* first, then the most frequent, and the one asked by host=); HostsTotal counts the machines, * left out.
	Hosts      []security.HostCount `json:"hosts"`
	HostsTotal int                  `json:"hosts_total"`
	Denies     int                  `json:"denies"`
	// Tracking says whether the changes of the ACLs are followed (the journal tells those made outside Koncierge).
	Tracking aclTracking `json:"tracking"`
}

// aclTracking is how the collection follows the ACLs, which the screens do not read: State is ok when it does,
// else why not (no_authorizer, denied, unsupported), or pending before its first reading.
type aclTracking struct {
	State security.State `json:"state"`
	// At is when the ACLs were last read for it (Unix ms).
	At int64 `json:"at,omitempty"`
}

// aclTrackingOf reads from the collector how the changes of the ACLs are followed.
func (c *Cluster) aclTrackingOf() aclTracking {
	t := c.coll.ACLTracking()
	if t.State == "" {
		return aclTracking{State: "pending"}
	}
	return aclTracking{State: t.State, At: t.At}
}

// securityOut is the state of the security of a cluster, part by part.
type securityOut struct {
	ACLs   aclSection   `json:"acls"`
	Users  usersSection `json:"users"`
	Quotas countSection `json:"quotas"`
	// Settings are super.users and allow.everyone.if.no.acl.found, as the brokers say them or, when
	// they do not, as a super administrator declared them; Authorizer is the class that the brokers name.
	Settings   shownSettings `json:"settings"`
	Authorizer string        `json:"authorizer,omitempty"`
}

func (h *handlers) securityOverview(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), readBudget)
	defer cancel()
	acls, users, quotas := c.readNaming(ctx)
	out := securityOut{
		ACLs:   aclSection{readState: stateOf(acls.err, acls.at), ByType: map[security.ResourceType]int{}, ByOperation: map[security.Operation]int{}, Hosts: []security.HostCount{}, Tracking: c.aclTrackingOf()},
		Users:  usersSection{countSection: countSection{readState: stateOf(users.err, users.at), Count: len(users.val)}},
		Quotas: countSection{readState: stateOf(quotas.err, quotas.at), Count: len(quotas.val)},
	}
	out.Users.Certificate = c.namedAccounts(ctx, acls, users, quotas).Origins[originCertificate]
	if acls.usable() {
		out.ACLs.Count = acls.val.Len()
		out.ACLs.ByType, out.ACLs.Denies = acls.val.Counts()
		out.ACLs.ByOperation = acls.val.OperationCounts()
		out.ACLs.Hosts, out.ACLs.HostsTotal = acls.val.HostCounts(r.URL.Query().Get("host"))
	}
	out.Settings, out.Authorizer = c.shownSettings(r.Context(), h.s.Store())
	api.WriteJSON(w, http.StatusOK, out)
}

// aclFilter reads the filters of the list of ACLs: principal and name are
// text, found anywhere in the principal or the name; with match=resource, name
// is a resource and the list keeps the ACLs that cover it, by its name, by the
// wildcard or by a prefix. account is a principal to the letter, q is found in
// the principal or the name, everyone=1 keeps those of User:*, and
// exact=<literal|prefixed>:<name> those of that resource alone, host=<address> those limited to that machine (host=* those
// without a limit) and host_text=<part of an address> those whose machine contains it.
func aclFilter(r *http.Request) (security.Filter, error) {
	q := r.URL.Query()
	everyone, err := choiceParam(r, "everyone", "1")
	f := security.Filter{Principal: q.Get("principal"), Name: q.Get("name"), Account: q.Get("account"), Text: q.Get("q"), Everyone: everyone == "1", Host: q.Get("host"), HostText: q.Get("host_text")}
	if err != nil {
		return f, err
	}
	if f.Exact, err = rowParam(r, "exact"); err != nil {
		return f, err
	}
	switch q.Get("match") {
	case "", "text":
	case "resource":
		f.Covering = true
	default:
		return f, api.BadRequest("invalid match=" + q.Get("match") + " (expected text or resource)")
	}
	for _, v := range api.ListParam(r, "type") {
		t := security.ResourceType(v)
		if !t.Valid() {
			return f, api.BadRequest("invalid type=" + v)
		}
		f.Types = append(f.Types, t)
	}
	for _, v := range api.ListParam(r, "operation") {
		i := slices.IndexFunc(security.Operations, func(op security.Operation) bool { return strings.EqualFold(string(op), v) })
		if i < 0 {
			return f, api.BadRequest("invalid operation=" + v)
		}
		f.Operations = append(f.Operations, security.Operations[i])
	}
	switch p := security.Permission(q.Get("permission")); p {
	case "", security.Allow, security.Deny:
		f.Permission = p
	default:
		return f, api.BadRequest("invalid permission=" + string(p) + " (expected allow or deny)")
	}
	return f, nil
}

// aclOut is an ACL with the team of its principal; the team is left out when it has none.
type aclOut struct {
	security.ACL
	Team string `json:"team,omitempty"`
}

// aclsOut is a page of ACLs.
type aclsOut struct {
	readState
	api.Page[aclOut]
}

func (h *handlers) securityACLs(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	f, err := aclFilter(r)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	team, byTeam := teamParam(r)
	ctx, cancel := context.WithTimeout(r.Context(), readBudget)
	defer cancel()
	acls := c.readACLs(ctx)
	out := aclsOut{readState: stateOf(acls.err, acls.at), Page: api.Page[aclOut]{Items: []aclOut{}}}
	if acls.usable() {
		ids := acls.val.Select(f)
		if byTeam {
			// The team is that of the principal: asked before the page is cut.
			ids = slices.DeleteFunc(ids, func(id int32) bool { return h.reg.teamsNow().Principal(acls.val.ACL(id).Principal) != team })
		}
		page, err := api.Paginate(r, ids)
		if err != nil {
			h.s.Fail(w, r, err)
			return
		}
		out.Total, out.Offset = page.Total, page.Offset
		for _, id := range page.Items {
			a := acls.val.ACL(id)
			out.Items = append(out.Items, aclOut{a, h.reg.teamsNow().Principal(a.Principal)})
		}
	}
	api.WriteJSON(w, http.StatusOK, out)
}

// flowOut is the ACLs the filters keep, gathered by principal, operation and resource.
type flowOut struct {
	readState
	security.Flow
}

// securityFlow gathers the ACLs of security/acls (same filters, same reading
// kept 30 seconds) for the drawing of the flow.
func (h *handlers) securityFlow(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	f, err := aclFilter(r)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	team, byTeam := teamParam(r)
	ctx, cancel := context.WithTimeout(r.Context(), readBudget)
	defer cancel()
	acls := c.readACLs(ctx)
	out := flowOut{readState: stateOf(acls.err, acls.at), Flow: security.BuildFlow(nil)}
	if acls.usable() {
		ids := acls.val.Select(f)
		kept := make([]security.ACL, 0, len(ids))
		for _, id := range ids {
			a := acls.val.ACL(id)
			if byTeam && h.reg.teamsNow().Principal(a.Principal) != team {
				continue
			}
			kept = append(kept, a)
		}
		out.Flow = security.BuildFlow(kept)
	}
	api.WriteJSON(w, http.StatusOK, out)
}

// accessOut answers who may do what on a resource, or what a principal may do.
type accessOut struct {
	readState
	// Settings tell whether super.users, who may do anything, is known.
	Settings shownSettings `json:"settings"`
	// Total counts the principals of a resource or the patterns of a principal;
	// only the first ones come back when there are more than maxAccess.
	Total     int                      `json:"total"`
	Truncated bool                     `json:"truncated,omitempty"`
	Resource  *security.ResourceAccess `json:"resource,omitempty"`
	Principal *principalOut            `json:"principal,omitempty"`
	// Touches is the "touch ≈" of a principal over the last 24 hours; absent
	// for a resource, and for a principal when TouchesAbsent says why.
	Touches       *touchesOut `json:"touches,omitempty"`
	TouchesAbsent string      `json:"touches_absent,omitempty"`
}

// The reasons that the touches of a principal are not given.
const (
	touchesNoACLs       = "acls_unreadable"
	touchesNoCollection = "no_collection"
	touchesNotAsked     = "not_asked"
)

// touchesOut is what the patterns of a principal reach among the objects used
// over [From, To], the 24 hours that end now; Last is the date of the last
// measure that the collection holds (epoch ms).
type touchesOut struct {
	security.Touches
	From int64 `json:"from"`
	To   int64 `json:"to"`
	Last int64 `json:"last"`
}

// principalOut is what a principal may do, with its team.
type principalOut struct {
	security.PrincipalReport
	Team string `json:"team,omitempty"`
}

func (h *handlers) securityAccess(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	resource, principal := r.URL.Query().Get("resource"), r.URL.Query().Get("principal")
	if (resource == "") == (principal == "") {
		h.s.Fail(w, r, api.BadRequest("give resource (topic:orders) or principal (User:alice), one of them"))
		return
	}
	var (
		rt   security.ResourceType
		name string
	)
	if resource != "" {
		var err error
		if rt, name, err = security.ParseResource(resource); err != nil {
			h.s.Fail(w, r, api.BadRequest(err.Error()))
			return
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), readBudget)
	defer cancel()
	acls := c.readACLs(ctx)
	out := accessOut{readState: stateOf(acls.err, acls.at)}
	out.Settings, _ = c.shownSettings(r.Context(), h.s.Store())
	if acls.usable() {
		if resource != "" {
			ra := acls.val.Resource(rt, name, out.Settings.Settings)
			out.Total = len(ra.Principals)
			if out.Truncated = len(ra.Principals) > maxAccess; out.Truncated {
				ra.Principals = ra.Principals[:maxAccess]
			}
			out.Resource = &ra
		} else {
			pr := acls.val.Principal(principal, c.names(), out.Settings.Settings)
			out.Total = len(pr.Patterns)
			if out.Truncated = len(pr.Patterns) > maxAccess; out.Truncated {
				pr.Patterns = pr.Patterns[:maxAccess]
			}
			out.Principal = &principalOut{pr, h.reg.teamsNow().Principal(principal)}
			now := c.clk.Now()
			// The activity of 24 h is by far the slowest part: touches=0 does without it.
			if r.URL.Query().Get("touches") == "0" {
				out.TouchesAbsent = touchesNotAsked
			} else if tab, err := c.touchTable(ctx, now); err != nil || tab.Last == 0 {
				out.TouchesAbsent = touchesNoCollection
			} else {
				out.Touches = &touchesOut{
					Touches: acls.val.TouchesOf(principal, c.names(), tab.Written, tab.Active),
					From:    now.Add(-touchPeriod).UnixMilli(), To: now.UnixMilli(), Last: tab.Last,
				}
			}
		}
	} else if principal != "" {
		out.TouchesAbsent = touchesNoACLs
	}
	api.WriteJSON(w, http.StatusOK, out)
}

// isSuper says whether a principal is known to be in super.users.
func isSuper(s security.Settings, principal string) bool {
	su := s.SuperUser(principal)
	return su != nil && *su
}

// userOut is a SCRAM account with the team of its principal (User:name).
type userOut struct {
	security.SCRAMUser
	Team string `json:"team,omitempty"`
	// SuperUser is absent when neither the brokers nor a declaration tell super.users.
	SuperUser *bool `json:"super_user,omitempty"`
	// AccountReview is absent when the ACLs are not read.
	*security.AccountReview
	// Weak are the mechanisms at the least number of iterations.
	Weak []string `json:"weak"`
	// ACLCount is the number of ACLs that name the principal (those on User:* are not counted: wildcard_acls says them); left
	// out when the ACLs could not be read.
	ACLCount *int `json:"acl_count,omitempty"`
	// Quotas are the limits that apply to the account whatever its client-id, by limit, with the entry of the precedence of
	// Kafka that sets each (security.EffectiveQuotas); left out when the quotas could not be read.
	// An empty map says that no quota applies (served as {}), not that the quotas are unknown (absent).
	Quotas map[string]security.QuotaValue `json:"quotas,omitzero"`
	// What the listeners make of the name (security_names.go): CN and OU are those of a name written as a certificate's; Never says
	// that no listener gives the name, and why; Why says why the origin is not known; Names holds, for an account of a certificate, the
	// name that each listener that asks for one gives it.
	CN       string          `json:"cn,omitempty"`
	OU       string          `json:"ou,omitempty"`
	Never    bool            `json:"never"`
	NeverWhy string          `json:"never_why,omitempty"`
	Why      string          `json:"why,omitempty"`
	Names    []listenerGives `json:"names,omitzero"`
}

// usersSummary is the summary of the accounts of an origin, with the count of the names that no listener gives and of the ACLs that
// name them; NeverElsewhere counts those of the other origins, which the page of this one does not hold. NeverKnown is false when the
// names of this origin could not be judged (a listener may give any name, or is not read): a count of 0 then says nothing.
type usersSummary struct {
	security.UsersSummary
	Never          int  `json:"never"`
	NeverACLs      int  `json:"never_acls"`
	NeverElsewhere int  `json:"never_elsewhere"`
	NeverKnown     bool `json:"never_known"`
}

type usersOut struct {
	readState
	api.Page[userOut]
	// ACLs says how the reading of the ACLs ended, which the counts, the review and the families rest on; TopologyAt dates the
	// topics it was compared with.
	ACLs       *readState `json:"acls,omitempty"`
	TopologyAt int64      `json:"topology_at,omitempty"`
	// Declared is what the super users and the default owe to a declaration, when the page shows it; DeclaredUnread says that there
	// may be one which could not be read.
	Declared       *declared `json:"declared,omitempty"`
	DeclaredUnread bool      `json:"declared_unread,omitempty"`
	// WildcardACLs is, with no_acl=1, the number of ACLs on User:* (everyone): the accounts
	// kept are named by no ACL, but these ACLs apply to them too, which the page says by this count.
	WildcardACLs *int `json:"wildcard_acls,omitempty"`
	// Summary counts every account, whatever the filters.
	Summary *usersSummary `json:"summary,omitempty"`
	// Origins counts every account of the cluster by where it comes from, whatever the origin asked for; Listeners are the listeners
	// that the columns of the names are drawn from.
	Origins   map[string]int `json:"origins"`
	Listeners []listenerOut  `json:"listeners"`
	// Families are absent when the ACLs are not read.
	Families     []security.Family `json:"families,omitzero"`
	FamiliesMore int               `json:"families_more,omitempty"`
}

func (h *handlers) securityUsers(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	q := strings.ToLower(r.URL.Query().Get("q"))
	only, err := accountFiltersOf(r)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	origin, err := choiceParam(r, "origin", originPassword, originCertificate, originUnknown)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	if origin == "" {
		origin = originPassword
	}
	team, byTeam := teamParam(r)
	// account is a name to the letter; the effective quotas, computed for the page served, are spared by quotas=0 unless it names one.
	account := r.URL.Query().Get("account")
	spared, err := choiceParam(r, "quotas", "0")
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	withQuotas := spared == "" || account != ""
	ctx, cancel := context.WithTimeout(r.Context(), readBudget)
	defer cancel()
	acls, users, quotas := c.readNaming(ctx)
	names := c.namedAccounts(ctx, acls, users, quotas)
	// The SCRAM accounts are those of the password origin. The others are named by the ACLs and the quotas only: the state of the
	// page is that of the one of them that was read (the ACLs first), and `acls` says how the other ended.
	list, ready, from := users.val, users.usable(), stateOf(users.err, users.at)
	if origin != originPassword {
		list, ready = accountsOfOrigin(names, origin), acls.usable() || quotas.usable()
		if from = stateOf(acls.err, acls.at); !acls.usable() && quotas.usable() {
			from = stateOf(quotas.err, quotas.at)
		}
	}
	out := usersOut{readState: from, Page: api.Page[userOut]{Items: []userOut{}}, Origins: names.Origins, Listeners: names.Listeners}
	shown, _ := c.shownSettings(r.Context(), h.s.Store())
	settings := shown.Settings
	out.Declared, out.DeclaredUnread = shown.Declared, shown.DeclaredUnread
	// Without ACL: the accounts that no ACL names, the known super users aside. The ACLs on User:* (everyone) do not name
	// them and do not empty the list, since nearly every cluster has a narrow one; their
	// number is given, as they apply to these accounts too. Without the ACLs there is
	// nothing to tell the accounts by, and the list says why, as the ACLs do, rather than
	// keep every account.
	var named map[string]bool
	if only.noACL && ready {
		if !acls.usable() {
			out.readState = stateOf(acls.err, acls.at)
			out.ACLs = &out.readState
			api.WriteJSON(w, http.StatusOK, out)
			return
		}
		named = map[string]bool{}
		for _, p := range acls.val.Principals() {
			named[p] = true
		}
		everyone := acls.val.CountOf(security.WildcardPrincipal)
		out.WildcardACLs = &everyone
	}
	if ready {
		kept := make([]userOut, 0, len(list))
		for _, u := range list {
			principal := security.Principal(u.Name)
			owner := h.reg.teamsNow().Principal(principal)
			if (account == "" || u.Name == account) && (q == "" || strings.Contains(strings.ToLower(u.Name), q)) && only.keep(u) && (!byTeam || owner == team) && (!only.noACL || !named[principal] && !isSuper(settings, principal)) {
				kept = append(kept, userOut{SCRAMUser: u, Team: owner})
			}
		}
		page, err := api.Paginate(r, kept)
		if err != nil {
			h.s.Fail(w, r, err)
			return
		}
		// The ACL count and the quotas of the page served only: not of every account of a large cluster.
		aclState := stateOf(acls.err, acls.at)
		out.ACLs = &aclState
		var reviews *security.Reviews
		seesGone := false
		if acls.usable() {
			t := c.coll.Latest().Topology
			all := c.seesAllTopics(acls.val)
			current := topicsCurrent(c.coll.Health(), t, acls.at, c.Cfg.Collect.TopologyInterval)
			query := security.TopicRightsQuery{Topology: t != nil, Settings: settings, AllTopics: all != nil && *all && current}
			if t != nil {
				out.TopologyAt = t.At
				query.Topics, query.Internal = splitTopics(t)
			}
			found := acls.val.ReviewAccounts(security.AccountRightsQuery{TopicRightsQuery: query, Users: list, UsersRead: true})
			reviews, seesGone = &found, query.Topology && query.AllTopics
			out.Families, out.FamiliesMore = found.Families, found.FamiliesMore
		}
		out.Summary = &usersSummary{UsersSummary: security.SummarizeUsers(list, settings, reviews, seesGone), Never: names.Never[origin], NeverACLs: names.NeverACLs[origin], NeverKnown: names.Judged[origin]}
		for other, n := range names.Never {
			if other != origin {
				out.Summary.NeverElsewhere += n
			}
		}
		for i := range page.Items {
			u := &page.Items[i]
			u.Weak = security.WeakMechanisms(u.SCRAMUser)
			if reviews != nil {
				review := reviews.Accounts[security.Principal(u.Name)]
				u.AccountReview = &review
			}
			u.SuperUser = settings.SuperUser(security.Principal(u.Name))
			if a := names.Accounts[u.Name]; a != nil {
				u.CN, u.OU, u.Never, u.NeverWhy, u.Why, u.Names = a.CN, a.OU, a.Never, a.NeverWhy, a.Why, a.Names
			}
			if acls.usable() {
				n := acls.val.CountOf(security.Principal(u.Name))
				u.ACLCount = &n
			}
			if withQuotas && quotas.usable() {
				u.Quotas = security.EffectiveQuotas(quotas.val, u.Name, nil)
			}
		}
		out.Page = page
	}
	api.WriteJSON(w, http.StatusOK, out)
}

// accountsOfOrigin lists the accounts of an origin that the ACLs and the quotas name, without mechanism (an empty list, never null):
// the names that no listener gives come first, since a screen shows the first of a long list, then the alphabetical order.
func accountsOfOrigin(n *named, origin string) []security.SCRAMUser {
	var names []string
	for name, a := range n.Accounts {
		if a.Origin == origin {
			names = append(names, name)
		}
	}
	slices.SortFunc(names, func(x, y string) int {
		if nx, ny := n.Accounts[x].Never, n.Accounts[y].Never; nx != ny {
			if nx {
				return -1
			}
			return 1
		}
		return cmp.Compare(x, y)
	})
	out := make([]security.SCRAMUser, 0, len(names))
	for _, name := range names {
		out = append(out, security.SCRAMUser{Name: name, Mechanisms: []security.SCRAMMechanism{}})
	}
	return out
}

// quotaOut is a quota and whom it applies to, computed on the whole list of the cluster, not on the page.
type quotaOut struct {
	security.Quota
	Applies security.QuotaScope            `json:"applies"`
	Limits  map[string]security.QuotaLimit `json:"limits"`
}

type quotasOut struct {
	readState
	api.Page[quotaOut]
	// Summary is over every quota, absent when they are not read.
	Summary *security.QuotaSummary `json:"summary,omitempty"`
}

func (h *handlers) securityQuotas(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	q, types := strings.ToLower(r.URL.Query().Get("q")), api.ListParam(r, "type")
	for _, t := range types {
		if !slices.Contains([]string{security.QuotaUser, security.QuotaClientID, security.QuotaIP}, t) {
			h.s.Fail(w, r, api.BadRequest("invalid type="+t))
			return
		}
	}
	team, byTeam := teamParam(r)
	ctx, cancel := context.WithTimeout(r.Context(), readBudget)
	defer cancel()
	quotas := c.readQuotas(ctx)
	out := quotasOut{readState: stateOf(quotas.err, quotas.at), Page: api.Page[quotaOut]{Items: []quotaOut{}}}
	if quotas.usable() {
		// The scopes are computed before the filter and the page: an exception may be on another page.
		scopes := security.QuotaScopes(quotas.val)
		limits := security.QuotaLimits(quotas.val, scopes)
		users := c.readUsers(ctx)
		summary := security.SummarizeQuotas(quotas.val, scopes, users.val, users.usable())
		out.Summary = &summary
		kept := make([]quotaOut, 0, len(quotas.val))
		for i, quota := range quotas.val {
			if (len(types) == 0 || slices.ContainsFunc(quota.Entity, func(e security.QuotaEntity) bool { return slices.Contains(types, e.Type) })) &&
				(q == "" || slices.ContainsFunc(quota.Entity, func(e security.QuotaEntity) bool { return strings.Contains(strings.ToLower(e.Name), q) })) &&
				(!byTeam || h.quotaTeam(quota) == team) {
				kept = append(kept, quotaOut{Quota: quota, Applies: scopes[i], Limits: limits[i]})
			}
		}
		page, err := api.Paginate(r, kept)
		if err != nil {
			h.s.Fail(w, r, err)
			return
		}
		out.Page = page
	}
	api.WriteJSON(w, http.StatusOK, out)
}

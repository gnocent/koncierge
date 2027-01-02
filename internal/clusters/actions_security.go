package clusters

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"maps"
	"math"
	"math/big"
	"net/http"
	"slices"
	"strings"
	"unicode"

	"github.com/twmb/franz-go/pkg/kerr"

	"koncierge/internal/api"
	"koncierge/internal/kafkaclient"
	"koncierge/internal/security"
	"koncierge/internal/source"
)

// The changes of the security of Kafka: ACLs, SCRAM accounts and quotas. They
// take the same road as the other actions (a plan that writes nothing, a
// confirmation, an audit), behind one more permission of the cluster, because a
// mistake here locks an application out, or Koncierge itself.

// isSecurityKind says whether an action changes the security.
func isSecurityKind(kind string) bool {
	switch kind {
	case actACLCreate, actACLDelete, actSCRAMUpsert, actSCRAMDelete, actQuotaSet, actQuotaDelete:
		return true
	}
	return false
}

// securityOpen refuses the actions on the security on a cluster that did not
// open them: the answer of a closed cluster, with a code that says which door.
func (h *handlers) securityOpen(w http.ResponseWriter, r *http.Request, c *Cluster, kind string) bool {
	if isSecurityKind(kind) && !c.Cfg.Actions.Security {
		h.s.Fail(w, r, api.Error(http.StatusForbidden, "security_actions_disabled", "this cluster does not open changes to its security: its configuration does not set actions.security"))
		return false
	}
	return true
}

// Limits of what a plan of the security shows or accepts.
const (
	// previewRows bounds the rows of rights that a plan shows; the total is told.
	previewRows = 60
	// maxACLs bounds the ACLs of one action.
	maxACLs = 500
	// SCRAM iterations: Kafka takes 4096 to 16384, and Koncierge proposes 8192.
	minIterations     = 4096
	maxIterations     = 16384
	defaultIterations = 8192
	defaultMechanism  = "SCRAM-SHA-512"
	passwordLength    = 24
)

// blocked is what runs when a plan is blocked: nothing, the execution refusing
// a plan with blockers before.
func blocked(context.Context) (any, error) { return nil, errors.New("the plan is blocked") }

// principal is the one Koncierge signs in as, "" when it cannot be told: the user of its SASL,
// else the principal key of the cluster (the name Kafka gives its client certificate, which
// Koncierge does not guess), and nothing without either.
func (c *Cluster) principal() string {
	switch p := c.Cfg.Principal; {
	case c.Cfg.SASL.Mechanism != "" && c.Cfg.SASL.Username != "":
		return security.Principal(c.Cfg.SASL.Username)
	case p == "":
		return ""
	case strings.HasPrefix(p, "User:"):
		return p
	default:
		return security.Principal(p)
	}
}

// keyMissing says whether the principal of Koncierge cannot be told for want of the key that a
// cluster reached by a client certificate must give.
func (c *Cluster) keyMissing() bool { return c.principal() == "" && c.Cfg.ByCertificate() }

// readFailure turns a part of the security that cannot be read into a blocker.
// Other errors are the cluster's.
func readFailure(err error) (note, error) {
	switch security.StateOf(err) {
	case security.StateNoAuthorizer:
		return note{Code: "no_authorizer"}, nil
	case security.StateDenied, security.StateUnsupported:
		return note{Code: "security_unreadable", Detail: err.Error()}, nil
	}
	return note{}, api.Error(http.StatusBadGateway, "cluster_unreachable", err.Error())
}

// --- ACLs -------------------------------------------------------------------------------

// aclView is what a plan on ACLs shows: the exact entries it writes or removes,
// those it leaves because the cluster already holds them (or does not hold
// them), and the difference it makes to the rights.
type aclView struct {
	Bindings []security.ACL `json:"bindings"`
	Skipped  []security.ACL `json:"skipped,omitempty"`
	// Rights is absent from a copy that is blocked by what it would write: nothing of it is computed.
	Rights *security.Preview `json:"rights,omitempty"`
	// Copy is there for a copy of the rights of an account.
	Copy *aclCopyView `json:"copy,omitempty"`
}

// aclsOf lists the exact ACLs an action asks for, without the duplicates.
func aclsOf(b actionBody) ([]security.ACL, []note, error) {
	var notes []note
	wanted := slices.Clone(b.ACLs)
	switch {
	case b.Copy != nil:
		// Its ACLs are those of the source: planACLs lists them once it has read the cluster.
		return nil, copyProblems(*b.Copy), nil
	case b.Recipe != nil && len(b.ACLs) > 0:
		return nil, nil, api.BadRequest("acls or recipe, not both")
	case b.Recipe != nil && b.Kind != actACLCreate:
		return nil, nil, api.BadRequest("a recipe applies to acl.create")
	case b.Recipe != nil:
		acls, code, detail := b.Recipe.ACLs()
		if code != "" {
			return nil, []note{{Code: code, Detail: detail}}, nil
		}
		wanted = acls
	case len(wanted) == 0:
		return nil, nil, api.BadRequest("acls or recipe is required")
	case len(wanted) > maxACLs:
		return nil, nil, api.BadRequest(fmt.Sprintf("at most %d ACLs at once", maxACLs))
	}
	var out []security.ACL
	for _, a := range wanted {
		if code, detail := a.Problem(); code != "" {
			if n := (note{Code: code, Detail: detail}); !slices.Contains(notes, n) {
				notes = append(notes, n)
			}
			continue
		}
		if !slices.Contains(out, a) {
			out = append(out, a)
		}
	}
	return out, notes, nil
}

// planACLs plans a creation or a deletion of ACLs: the entries, then what they
// make of the rights of whom they name, and of Koncierge.
func planACLs(ctx context.Context, c *Cluster, topo *source.Topology, b actionBody) (*prepared, error) {
	p := &prepared{plan: planOut{}, run: blocked, quiet: true}
	wanted, problems, err := aclsOf(b)
	if err != nil {
		return nil, err
	}
	p.plan.Blockers = problems
	if len(problems) > 0 {
		return p, nil
	}
	current, err := c.src.ACLs(ctx)
	if err != nil {
		n, err := readFailure(err)
		if err != nil {
			return nil, err
		}
		p.plan.Blockers = append(p.plan.Blockers, n)
		return p, nil
	}
	settings, _ := toldSettings(topo)
	var cp *copying
	if b.Copy != nil {
		var n *note
		if cp, n = aclCopyOf(current, *b.Copy, settings); n != nil {
			p.plan.Blockers = append(p.plan.Blockers, *n)
			return p, nil
		}
		wanted = cp.wanted
		// The request keeps the source as it is seen now, and one that waited for it is blocked when it moved.
		seen := cp.sourceSeen()
		if b.Copy.Seen != "" && b.Copy.Seen != seen {
			p.plan.Blockers = append(p.plan.Blockers, note{Code: "copy_source_changed"})
			return p, nil
		}
		p.copySeen = seen
	}
	before := security.NewIndex(current)
	held := map[security.ACL]bool{}
	for i := range before.Len() {
		held[before.ACL(int32(i))] = true
	}
	// A creation writes the entries that are not there, a deletion removes those that are.
	var apply, skip []security.ACL
	for _, a := range wanted {
		if held[a] == (b.Kind == actACLDelete) {
			apply = append(apply, a)
		} else {
			skip = append(skip, a)
		}
	}
	if len(apply) == 0 {
		p.plan.Blockers = append(p.plan.Blockers, note{Code: "no_change"})
	}
	// A copy says what is held in its drawing.
	if len(skip) > 0 && cp == nil {
		code := "acl_exists"
		if b.Kind == actACLDelete {
			code = "acl_missing"
		}
		p.plan.Warnings = append(p.plan.Warnings, note{Code: code, Detail: fmt.Sprint(len(skip))})
	}
	var drawn *aclCopyView
	if cp != nil {
		drawn = cp.view(held, before.CountOf(cp.req.To))
		p.plan.Target = targetOf(p, []string{cp.req.To})
		p.extra = map[string]any{"copied_from": cp.req.From, "left_out": drawn.Counts.Removed}
		if su := settings.SuperUser(cp.req.From); su != nil && *su {
			p.plan.Warnings = append(p.plan.Warnings, note{Code: "copy_super_user"})
			drawn.SourceSuper = true
		}
		if stops := copyStops(apply); len(stops) > 0 {
			// Its drawing stays, for ACLs to be taken out of the copy.
			p.plan.Blockers = append(p.plan.Blockers, stops...)
			p.plan.After = aclView{Bindings: []security.ACL{}, Copy: drawn}
			return p, nil
		}
	} else {
		p.plan.Target = targetOf(p, principalsOf(wanted))
	}

	var remaining []security.ACL
	if b.Kind == actACLDelete {
		gone := map[security.ACL]bool{}
		for _, a := range apply {
			gone[a] = true
		}
		for i := range before.Len() {
			if a := before.ACL(int32(i)); !gone[a] {
				remaining = append(remaining, a)
			}
		}
	} else {
		remaining = append(slices.Clone(current), apply...)
	}
	after := security.NewIndex(remaining)

	kon := c.principal()
	var also []string
	if kon != "" {
		also = []string{kon}
	}
	names := security.Names{Topics: topo.TopicNames(), Groups: topo.GroupNames()}
	pv := security.Compute(before, after, apply, names, settings, also...)
	aclWarnings(p, apply, settings, pv)
	protectKoncierge(p, c, settings, pv, apply)
	if b.Kind == actACLDelete {
		unnamedKoncierge(p, c, settings, current)
	}
	pv.Cap(previewRows)

	view := aclView{Bindings: nonNilACLs(apply), Skipped: skip, Rights: &pv, Copy: drawn}
	if cp != nil {
		// A denial left out gives what it would have taken, from the ACLs that the account has and from those of the copy.
		if denied := slices.DeleteFunc(slices.Clone(cp.denied), func(a security.ACL) bool { return held[a] }); len(denied) > 0 {
			withDenials := security.NewIndex(slices.Concat(remaining, denied))
			back := security.Compute(withDenials, after, denied, names, settings)
			rows := gives(back)
			if len(rows) > 0 || back.Unnamed {
				p.plan.Warnings = append(p.plan.Warnings, note{Code: "acl_copy_more", Detail: moreText(rows, back.Unnamed)})
			}
			drawn.More, drawn.MoreTotal, drawn.MoreUnnamed = rows[:min(len(rows), previewRows)], len(rows), back.Unnamed
		}
	}
	p.plan.After = view
	p.basis = struct {
		Apply, Skip []security.ACL
		Held        string
	}{apply, skip, before.Digest()}
	p.kafka = func(broker string) kafkaOut {
		if b.Recipe != nil {
			if cmd, ok := security.RecipeCommand(broker, *b.Recipe); ok {
				return kafkaOut{Command: cmd}
			}
		}
		return kafkaOut{Command: security.Chain(security.ACLCommands(broker, apply, b.Kind == actACLDelete))}
	}
	p.run = func(ctx context.Context) (any, error) {
		if b.Kind == actACLDelete {
			n, err := c.src.ACLsDelete(ctx, apply)
			return map[string]int{"deleted": n}, sent(err)
		}
		if cp != nil {
			return writeCopy(ctx, c, apply)
		}
		return map[string]int{"created": len(apply)}, sent(c.src.ACLsCreate(ctx, apply))
	}
	return p, nil
}

// writeCopy writes the denials of a copy in a first request, and the rights in a second, when the
// first went through: Kafka answers each ACL of a request alone, so a denial that it refuses would
// leave the rights that it takes. A copy run again writes what is missing (the rest is held).
func writeCopy(ctx context.Context, c *Cluster, apply []security.ACL) (any, error) {
	denials := slices.DeleteFunc(slices.Clone(apply), func(a security.ACL) bool { return a.Permission != security.Deny })
	rights := slices.DeleteFunc(slices.Clone(apply), func(a security.ACL) bool { return a.Permission == security.Deny })
	written := 0
	for _, part := range [][]security.ACL{denials, rights} {
		if len(part) == 0 {
			continue
		}
		if err := c.src.ACLsCreate(ctx, part); err != nil {
			var half *kafkaclient.PartlyDone
			if errors.As(err, &half) {
				written, err = written+half.Done, half.Err
			}
			if written > 0 {
				// A refusal of the rest does not say that nothing was written: the denials are there.
				err = &kafkaclient.PartlyDone{Done: written, Total: len(apply), Err: err}
			}
			return nil, sent(err)
		}
		written += len(part)
	}
	return map[string]int{"created": len(apply)}, nil
}

func nonNilACLs(l []security.ACL) []security.ACL {
	if l == nil {
		return []security.ACL{}
	}
	return l
}

// targetOf names what an audit entry is about: the principal, or the first of several with how
// many follow. A list joined by a character would run DNs together (they hold commas, and any
// other separator may be in one), so the whole list goes to the details of the entry.
func targetOf(p *prepared, principals []string) string {
	if len(principals) < 2 {
		return strings.Join(principals, "")
	}
	if p.extra == nil {
		p.extra = map[string]any{}
	}
	p.extra["principals"] = principals
	return fmt.Sprintf("%s (+%d)", principals[0], len(principals)-1)
}

// principalsOf lists the principals of ACLs once each, sorted.
func principalsOf(acls []security.ACL) []string {
	var out []string
	for _, a := range acls {
		if !slices.Contains(out, a.Principal) {
			out = append(out, a.Principal)
		}
	}
	slices.Sort(out)
	return out
}

// aclWarnings notes what an ACL does beyond what it says: a denial, a wildcard,
// a resource that was open and is closed by its first ACL (the cluster, to the brokers
// too), and what the brokers do not tell.
func aclWarnings(p *prepared, apply []security.ACL, settings security.Settings, pv security.Preview) {
	warn := func(code, detail string) { p.plan.Warnings = append(p.plan.Warnings, note{Code: code, Detail: detail}) }
	count := func(f func(security.ACL) bool) int {
		n := 0
		for _, a := range apply {
			if f(a) {
				n++
			}
		}
		return n
	}
	if n := count(func(a security.ACL) bool { return a.Permission == security.Deny }); n > 0 {
		warn("acl_deny", fmt.Sprint(n))
	}
	if n := count(func(a security.ACL) bool { return a.Pattern == security.Literal && a.Name == security.Wildcard }); n > 0 {
		warn("acl_wildcard_resource", fmt.Sprint(n))
	}
	if n := count(func(a security.ACL) bool { return a.Principal == security.WildcardPrincipal }); n > 0 {
		warn("acl_wildcard_principal", fmt.Sprint(n))
	}
	if n := count(func(a security.ACL) bool { return a.Operation == security.All }); n > 0 {
		warn("acl_all_operations", fmt.Sprint(n))
	}
	if pv.Closes.Count > 0 {
		switch settings.Fallback() {
		case security.FallbackAllow:
			warn("first_acl_closes", fmt.Sprintf("%d: %s", pv.Closes.Count, strings.Join(pv.Closes.Sample, ", ")))
		case security.FallbackUnknown:
			warn("first_acl_unknown", fmt.Sprintf("%d: %s", pv.Closes.Count, strings.Join(pv.Closes.Sample, ", ")))
		}
	}
	// The brokers ask the controllers, and each other, for ClusterAction on the cluster: shut out of it, they stop.
	if settings.Fallback() != security.FallbackDeny && slices.Contains(pv.Wide, string(security.Cluster)+":"+security.ClusterName) {
		warn("first_acl_brokers", "")
	}
	if !settings.SuperUsersKnown {
		warn("super_users_unknown", "")
	}
}

// protectKoncierge refuses a change that takes a right from the account of
// Koncierge, unless it is a super user of the brokers, and says when it cannot
// tell who Koncierge is. On a cluster reached by a client certificate, without
// the principal key, it refuses instead any change that takes a right from
// anyone on the cluster or on every resource of a type (the wildcard *): one of
// those principals may be Koncierge, and nothing says which. A first ACL on the
// cluster or on a wildcard, where the brokers allow everyone without an ACL, takes
// the right of everyone it does not name: it is refused the same way.
func protectKoncierge(p *prepared, c *Cluster, settings security.Settings, pv security.Preview, apply []security.ACL) {
	kon := c.principal()
	if kon == "" {
		p.plan.Warnings = append(p.plan.Warnings, note{Code: "koncierge_unknown"})
		if !c.Cfg.ByCertificate() {
			return
		}
		for _, r := range pv.Rows {
			if len(r.Losses) > 0 && (r.ResourceType == security.Cluster || wildcardOf(apply, r.ResourceType)) {
				p.plan.Blockers = append(p.plan.Blockers, note{Code: "koncierge_principal_missing", Detail: lossText(r.Principal, r)})
				return
			}
		}
		if settings.Fallback() == security.FallbackAllow && len(pv.Wide) > 0 {
			p.plan.Blockers = append(p.plan.Blockers, note{Code: "koncierge_principal_missing", Detail: "everyone it does not name, on " + strings.Join(pv.Wide, ", ") + " (first ACL)"})
		}
		return
	}
	if su := settings.SuperUser(kon); su != nil && *su {
		return
	}
	for _, r := range pv.Lost(kon) {
		p.plan.Blockers = append(p.plan.Blockers, note{Code: "koncierge_loses_right", Detail: lossText(kon, r)})
		return
	}
}

// unnamedKoncierge warns of a deletion while no ACL names the account of Koncierge, on a cluster
// reached by a client certificate with the principal key: the key is then probably misspelt (and
// protectKoncierge guards nothing), unless that account is a super user. It never blocks: the brokers often hide their
// super users, and an account that is one needs no ACL.
func unnamedKoncierge(p *prepared, c *Cluster, settings security.Settings, current []security.ACL) {
	kon := c.principal()
	if !c.Cfg.ByCertificate() || kon == "" {
		return
	}
	if su := settings.SuperUser(kon); su != nil && *su {
		return
	}
	if slices.ContainsFunc(current, func(a security.ACL) bool { return a.Principal == kon }) {
		return
	}
	p.plan.Warnings = append(p.plan.Warnings, note{Code: "koncierge_unnamed", Detail: kon})
}

// wildcardOf says whether one of the ACLs is on every resource of the type (the literal *).
func wildcardOf(acls []security.ACL, t security.ResourceType) bool {
	return slices.ContainsFunc(acls, func(a security.ACL) bool {
		return a.ResourceType == t && a.Pattern == security.Literal && a.Name == security.Wildcard
	})
}

// lossText words what a principal loses on a row: "User:x: Alter, Describe on cluster:kafka-cluster".
func lossText(principal string, r security.Row) string {
	ops := make([]string, len(r.Losses))
	for i, g := range r.Losses {
		ops[i] = string(g.Operation)
	}
	what := r.Name
	if r.Count > 1 {
		what = fmt.Sprintf("%s (%d)", r.Name, r.Count)
	}
	return fmt.Sprintf("%s: %s on %s:%s", principal, strings.Join(ops, ", "), r.ResourceType, what)
}

// --- SCRAM accounts -----------------------------------------------------------------------

// scramView is what a plan on an account shows: the credentials it has now.
type scramView struct {
	Exists     bool                      `json:"exists"`
	Mechanisms []security.SCRAMMechanism `json:"mechanisms"`
}

// plainName says whether a name is shown as it is written.
func plainName(s string) bool {
	return s != "" && len(s) <= 255 && s == strings.TrimSpace(s) && !strings.ContainsFunc(s, unicode.IsControl)
}

const passwordAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789"

// newPassword makes a password from the random source of the system, without
// the characters that look alike.
func newPassword() (string, error) {
	out := make([]byte, passwordLength)
	max := big.NewInt(int64(len(passwordAlphabet)))
	for i := range out {
		n, err := rand.Int(rand.Reader, max)
		if err != nil {
			return "", err
		}
		out[i] = passwordAlphabet[n.Int64()]
	}
	return string(out), nil
}

// planSCRAM plans the creation of an account or the change of its password
// (scram.upsert) and the removal of a credential (scram.delete). The password
// is nowhere in the plan, the fingerprint or the trail: it is made at the
// execution and given once in its answer, or taken from its body when typed.
func planSCRAM(ctx context.Context, c *Cluster, b actionBody) (*prepared, error) {
	p := &prepared{plan: planOut{Target: b.User}, run: blocked, quiet: true}
	block := func(code, detail string) { p.plan.Blockers = append(p.plan.Blockers, note{Code: code, Detail: detail}) }
	mechanism, iterations := b.Mechanism, b.Iterations
	if b.Kind == actSCRAMUpsert {
		mechanism, iterations = cmp.Or(mechanism, defaultMechanism), cmp.Or(iterations, defaultIterations)
		// An approved request carries the salted password made when it was submitted: its
		// mechanism and its iterations are those of what the cluster will get.
		if b.derived != nil {
			mechanism, iterations = b.derived.Mechanism, b.derived.Iterations
		}
	}
	switch {
	case !plainName(b.User):
		block("scram_user", b.User)
	case mechanism != "SCRAM-SHA-256" && mechanism != "SCRAM-SHA-512":
		block("scram_mechanism", mechanism)
	}
	if b.Kind == actSCRAMUpsert {
		switch {
		case iterations < minIterations:
			block("scram_iterations_low", fmt.Sprint(minIterations))
		case iterations > maxIterations:
			block("scram_iterations_high", fmt.Sprint(maxIterations))
		}
		if len(b.Password) > 256 || strings.ContainsFunc(b.Password, unicode.IsControl) {
			block("password_invalid", "")
		}
	}
	kon := c.principal()
	switch {
	case kon == "":
		p.plan.Warnings = append(p.plan.Warnings, note{Code: "koncierge_unknown"})
	case security.Principal(b.User) == kon:
		block("koncierge_account", b.User)
	}
	if len(p.plan.Blockers) > 0 {
		return p, nil
	}
	users, err := c.src.SCRAMUsers(ctx)
	if err != nil {
		n, err := readFailure(err)
		if err != nil {
			return nil, err
		}
		p.plan.Blockers = append(p.plan.Blockers, n)
		return p, nil
	}
	view := scramView{Mechanisms: []security.SCRAMMechanism{}}
	for _, u := range users {
		if u.Name == b.User {
			view.Exists, view.Mechanisms = true, u.Mechanisms
		}
	}
	p.plan.Before, p.basis = view, view
	has := slices.ContainsFunc(view.Mechanisms, func(m security.SCRAMMechanism) bool { return m.Mechanism == mechanism })
	if b.Kind == actSCRAMDelete {
		p.plan.Destructive, p.plan.Confirm = true, b.User
		if !has {
			block("scram_missing", mechanism)
			return p, nil
		}
		if len(view.Mechanisms) == 1 {
			p.plan.Warnings = append(p.plan.Warnings, note{Code: "scram_last"})
		}
		// The ACLs of the account stay: they are kept apart from its credentials.
		if acls, err := c.src.ACLs(ctx); err == nil {
			n := 0
			for _, a := range acls {
				if a.Principal == security.Principal(b.User) {
					n++
				}
			}
			if n > 0 {
				p.plan.Warnings = append(p.plan.Warnings, note{Code: "scram_acls_remain", Detail: fmt.Sprint(n)})
			}
		}
		rest := slices.DeleteFunc(slices.Clone(view.Mechanisms), func(m security.SCRAMMechanism) bool { return m.Mechanism == mechanism })
		p.plan.After = scramView{Exists: len(rest) > 0, Mechanisms: rest}
		p.kafka = func(broker string) kafkaOut {
			return kafkaOut{Command: security.SCRAMCommand(broker, b.User, mechanism, 0, true).Text}
		}
		p.run = func(ctx context.Context) (any, error) {
			return map[string]string{"user": b.User, "mechanism": mechanism}, sent(c.src.SCRAMDelete(ctx, b.User, mechanism), kerr.ResourceNotFound)
		}
		return p, nil
	}
	switch {
	case has:
		p.plan.Warnings = append(p.plan.Warnings, note{Code: "scram_replaces", Detail: mechanism})
	case view.Exists:
		p.plan.Warnings = append(p.plan.Warnings, note{Code: "scram_adds_mechanism", Detail: mechanism})
	}
	next := slices.DeleteFunc(slices.Clone(view.Mechanisms), func(m security.SCRAMMechanism) bool { return m.Mechanism == mechanism })
	next = append(next, security.SCRAMMechanism{Mechanism: mechanism, Iterations: iterations})
	slices.SortFunc(next, func(x, y security.SCRAMMechanism) int { return strings.Compare(x.Mechanism, y.Mechanism) })
	p.plan.After = scramView{Exists: true, Mechanisms: next}
	p.kafka = func(broker string) kafkaOut {
		cmd := security.SCRAMCommand(broker, b.User, mechanism, iterations, false)
		return kafkaOut{Command: cmd.Text, File: cmd.File}
	}
	if b.derived != nil {
		secret := *b.derived
		p.run = func(ctx context.Context) (any, error) {
			if err := sent(c.src.SCRAMUpsertDerived(ctx, b.User, secret)); err != nil {
				return nil, err
			}
			return map[string]any{"user": b.User, "mechanism": mechanism, "iterations": iterations, "password": "derived"}, nil
		}
		return p, nil
	}
	p.derive = func(password string) (security.SCRAMSecret, string, error) {
		generated := ""
		if password == "" {
			var err error
			if generated, err = newPassword(); err != nil {
				return security.SCRAMSecret{}, "", err
			}
			password = generated
		}
		secret, err := security.DeriveSCRAM(mechanism, password, iterations)
		return secret, generated, err
	}
	password := b.Password
	typed := password != ""
	var revealed any
	p.run = func(ctx context.Context) (any, error) {
		if !typed {
			var err error
			if password, err = newPassword(); err != nil {
				return nil, err
			}
		}
		if err := c.src.SCRAMUpsert(ctx, b.User, mechanism, iterations, password); err != nil {
			// Whatever the cluster says, the password stays out of it. The error is sorted before it is masked: the text
			// loses the code of Kafka.
			masked := errors.New(strings.ReplaceAll(err.Error(), password, "…"))
			if refusedForGood(err, nil) {
				return nil, masked
			}
			if !typed {
				// The write may have been applied: the password is the only way in, so the answer carries it.
				revealed = map[string]any{"user": b.User, "mechanism": mechanism, "iterations": iterations, "password": password}
			}
			return nil, &uncertainWrite{masked}
		}
		how := "generated"
		if typed {
			how = "typed"
		} else {
			revealed = map[string]any{"user": b.User, "mechanism": mechanism, "iterations": iterations, "password": password}
		}
		return map[string]any{"user": b.User, "mechanism": mechanism, "iterations": iterations, "password": how}, nil
	}
	p.reveal = func() any { return revealed }
	return p, nil
}

// --- quotas -------------------------------------------------------------------------------

// quotaKeys are the limits that an entity takes: addresses take the rate of
// their connections, the others the rates of their bytes, of their requests and
// of their changes to the topics.
func quotaKeys(entity []security.QuotaEntity) []string {
	if len(entity) == 1 && entity[0].Type == security.QuotaIP {
		return []string{"connection_creation_rate"}
	}
	return []string{"producer_byte_rate", "consumer_byte_rate", "request_percentage", "controller_mutation_rate"}
}

// wholeKeys are the limits that Kafka counts in whole numbers.
var wholeKeys = []string{"producer_byte_rate", "consumer_byte_rate", "connection_creation_rate"}

// entityProblem says what is wrong with the entity of a quota: a user, a
// client, an address, or a user and a client together; each with a name or the
// default (an empty name).
func entityProblem(e []security.QuotaEntity) (code, detail string) {
	types := make([]string, len(e))
	for i, part := range e {
		types[i] = part.Type
		if part.Type != security.QuotaUser && part.Type != security.QuotaClientID && part.Type != security.QuotaIP {
			return "quota_entity", part.Type
		}
		if part.Name != "" && !plainName(part.Name) {
			return "quota_entity_name", part.Name
		}
	}
	slices.Sort(types)
	switch strings.Join(types, "+") {
	case "user", "client-id", "ip", "client-id+user":
		return "", ""
	}
	return "quota_entity", strings.Join(types, " + ")
}

// entityName writes an entity short: user=alice+client-id=<default>.
func entityName(e []security.QuotaEntity) string {
	parts := make([]string, len(e))
	for i, part := range e {
		parts[i] = part.Type + "=" + cmp.Or(part.Name, "<default>")
	}
	return strings.Join(parts, "+")
}

// quotaView is the limits of an entity.
type quotaView struct {
	Entity []security.QuotaEntity `json:"entity"`
	Values map[string]float64     `json:"values"`
}

// quotaChain lists the entities whose quota can apply to a client that signs in
// as user and names itself client, the most specific first: the order in which
// the brokers look one up, the first that has a quota being the one they use.
// Without a user (no SASL) only the entities of the client id are left.
func quotaChain(user, client string) [][]security.QuotaEntity {
	u := func(name string) security.QuotaEntity {
		return security.QuotaEntity{Type: security.QuotaUser, Name: name}
	}
	id := func(name string) security.QuotaEntity {
		return security.QuotaEntity{Type: security.QuotaClientID, Name: name}
	}
	chain := [][]security.QuotaEntity{
		{u(user), id(client)}, {u(user), id("")}, {u(user)},
		{u(""), id(client)}, {u(""), id("")}, {u("")},
		{id(client)}, {id("")},
	}
	if user == "" {
		return chain[3:]
	}
	return chain
}

// quotaReaches says whether limits set on an entity can throttle the account of
// Koncierge: the entity names its user or its client id, or is a default that
// applies to it because no quota that is more specific is set for it.
func quotaReaches(user, client string, entity []security.QuotaEntity, quotas []security.Quota) bool {
	chain := quotaChain(user, client)
	at := slices.IndexFunc(chain, func(e []security.QuotaEntity) bool { return slices.Equal(e, entity) })
	if at < 0 {
		return false
	}
	if slices.ContainsFunc(entity, func(e security.QuotaEntity) bool { return e.Name != "" }) {
		return true
	}
	for _, q := range quotas {
		e := slices.Clone(q.Entity)
		slices.SortFunc(e, security.CompareEntities)
		if len(q.Values) > 0 && slices.ContainsFunc(chain[:at], func(c []security.QuotaEntity) bool { return slices.Equal(c, e) }) {
			return false // a quota of its own is set, which the brokers use instead
		}
	}
	return true
}

// planQuota plans the setting of limits on an entity, or their removal.
func planQuota(ctx context.Context, c *Cluster, b actionBody) (*prepared, error) {
	entity := slices.Clone(b.Entity)
	slices.SortFunc(entity, security.CompareEntities)
	p := &prepared{plan: planOut{Target: entityName(entity)}, run: blocked, quiet: true}
	block := func(code, detail string) { p.plan.Blockers = append(p.plan.Blockers, note{Code: code, Detail: detail}) }
	if len(entity) == 0 {
		block("quota_entity", "")
		return p, nil
	}
	if code, detail := entityProblem(entity); code != "" {
		block(code, detail)
		return p, nil
	}
	valid := quotaKeys(entity)
	if b.Kind == actQuotaSet {
		if len(b.Limits) == 0 {
			block("quota_none", "")
		}
		for _, key := range slices.Sorted(maps.Keys(b.Limits)) {
			v := b.Limits[key]
			switch {
			case !slices.Contains(valid, key):
				block("quota_key", fmt.Sprintf("%s: %s", key, strings.Join(valid, ", ")))
			case math.IsNaN(v) || math.IsInf(v, 0) || v <= 0:
				block("quota_value", key)
			case slices.Contains(wholeKeys, key) && v != math.Trunc(v):
				block("quota_whole", key)
			}
		}
	} else {
		for _, key := range b.Keys {
			if !slices.Contains(valid, key) {
				block("quota_key", fmt.Sprintf("%s: %s", key, strings.Join(valid, ", ")))
			}
		}
	}
	if len(p.plan.Blockers) > 0 {
		return p, nil
	}
	quotas, err := c.src.Quotas(ctx)
	if err != nil {
		n, err := readFailure(err)
		if err != nil {
			return nil, err
		}
		p.plan.Blockers = append(p.plan.Blockers, n)
		return p, nil
	}
	now := map[string]float64{}
	for _, q := range quotas {
		e := slices.Clone(q.Entity)
		slices.SortFunc(e, security.CompareEntities)
		if slices.Equal(e, entity) {
			now = q.Values
		}
	}
	p.plan.Before = quotaView{Entity: entity, Values: now}
	p.basis = p.plan.Before
	if slices.ContainsFunc(entity, func(e security.QuotaEntity) bool { return e.Name == "" }) {
		p.plan.Warnings = append(p.plan.Warnings, note{Code: "quota_default"})
	}
	// Koncierge reads and acts on the cluster with its account: a low limit on it
	// slows every screen down, and the change is made through that very account.
	if user, client := strings.TrimPrefix(c.principal(), "User:"), cmp.Or(c.Cfg.ClientID, "koncierge"); b.Kind == actQuotaSet && quotaReaches(user, client, entity, quotas) {
		who := "client-id=" + client
		if user != "" {
			who = "user=" + user + " " + who
		}
		p.plan.Warnings = append(p.plan.Warnings, note{Code: "koncierge_quota", Detail: who})
	}
	// A user quota may be the one of Koncierge: without its principal, which a cluster reached by a
	// certificate must give, that cannot be seen.
	if b.Kind == actQuotaSet && c.keyMissing() && slices.ContainsFunc(entity, func(e security.QuotaEntity) bool { return e.Type == "user" }) {
		p.plan.Warnings = append(p.plan.Warnings, note{Code: "koncierge_unknown"})
	}
	next := map[string]float64{}
	for k, v := range now {
		next[k] = v
	}
	if b.Kind == actQuotaSet {
		changed := 0
		for k, v := range b.Limits {
			if old, ok := now[k]; !ok || old != v {
				changed++
			}
			next[k] = v
		}
		if changed == 0 {
			block("no_change", "")
		}
		p.plan.After = quotaView{Entity: entity, Values: next}
		limits := b.Limits
		p.kafka = func(broker string) kafkaOut {
			return kafkaOut{Command: security.QuotaCommand(broker, entity, limits, nil)}
		}
		p.run = func(ctx context.Context) (any, error) {
			return map[string]any{"entity": entityName(entity), "values": limits}, sent(c.src.QuotaSet(ctx, entity, limits))
		}
		p.what = "quota"
		p.try = func(ctx context.Context, w source.WriteValidator) error {
			return w.QuotaValidate(ctx, entity, limits, nil)
		}
		return p, nil
	}
	keys := slices.Clone(b.Keys)
	if len(keys) == 0 {
		keys = slices.Sorted(maps.Keys(now))
	}
	var gone, absent []string
	for _, k := range slices.Compact(slices.Sorted(slices.Values(keys))) {
		if _, ok := now[k]; ok {
			gone = append(gone, k)
			delete(next, k)
		} else {
			absent = append(absent, k)
		}
	}
	if len(gone) == 0 {
		block("no_change", "")
	}
	if len(absent) > 0 && len(gone) > 0 {
		p.plan.Warnings = append(p.plan.Warnings, note{Code: "quota_absent", Detail: strings.Join(absent, ", ")})
	}
	p.plan.After = quotaView{Entity: entity, Values: next}
	p.kafka = func(broker string) kafkaOut {
		return kafkaOut{Command: security.QuotaCommand(broker, entity, nil, gone)}
	}
	p.run = func(ctx context.Context) (any, error) {
		return map[string]any{"entity": entityName(entity), "removed": gone}, sent(c.src.QuotaRemove(ctx, entity, gone))
	}
	p.what = "quota"
	p.try = func(ctx context.Context, w source.WriteValidator) error {
		return w.QuotaValidate(ctx, entity, nil, gone)
	}
	return p, nil
}

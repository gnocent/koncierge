package clusters

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"koncierge/internal/security"
	"koncierge/internal/source"
)

// The shapes of the answers, as the tests read them.
type securityBody struct {
	ACLs struct {
		State       string         `json:"state"`
		Count       int            `json:"count"`
		ByType      map[string]int `json:"by_type"`
		ByOperation map[string]int `json:"by_operation"`
		Denies      int            `json:"denies"`
		At          int64          `json:"at"`
	} `json:"acls"`
	Users struct {
		State string `json:"state"`
		Count int    `json:"count"`
	} `json:"users"`
	Quotas struct {
		State string `json:"state"`
		Count int    `json:"count"`
	} `json:"quotas"`
	Settings   security.Settings `json:"settings"`
	Authorizer string            `json:"authorizer"`
}

type aclPage struct {
	State   string         `json:"state"`
	Message string         `json:"message"`
	At      int64          `json:"at"`
	Total   int            `json:"total"`
	Offset  int            `json:"offset"`
	Items   []security.ACL `json:"items"`
}

type accessBody struct {
	State     string                    `json:"state"`
	Settings  security.Settings         `json:"settings"`
	Total     int                       `json:"total"`
	Truncated bool                      `json:"truncated"`
	Resource  *security.ResourceAccess  `json:"resource"`
	Principal *security.PrincipalReport `json:"principal"`
}

const securitySim = "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n"

// worded renders the rights of a principal as the tests compare them.
func worded(rs []security.Right) string {
	var out []string
	for _, r := range rs {
		s := string(r.Operation) + "=" + string(r.Effect)
		for _, h := range r.Hosts {
			s += fmt.Sprintf("{%s:%s}", h.Host, h.Effect)
		}
		out = append(out, s)
	}
	return strings.Join(out, " ")
}

func TestTheSecurityOfACluster(t *testing.T) {
	r := rigWith(t, securitySim)
	r.run(2)
	var s securityBody
	if status := r.get("/api/v1/clusters/demo/security", &s); status != 200 {
		t.Fatalf("security: %d", status)
	}
	if s.ACLs.State != "ok" || s.ACLs.Count < 20 || s.ACLs.Denies == 0 || s.ACLs.ByType["topic"] == 0 || s.ACLs.ByType["group"] == 0 || s.ACLs.ByType["cluster"] == 0 || s.ACLs.ByType["transactional_id"] == 0 {
		t.Errorf("ACLs: %+v", s.ACLs)
	}
	total := 0
	for _, n := range s.ACLs.ByOperation {
		total += n
	}
	if total != s.ACLs.Count || s.ACLs.ByOperation["Read"] == 0 {
		t.Errorf("the operations count %d of %d ACLs: %v", total, s.ACLs.Count, s.ACLs.ByOperation)
	}
	if s.Users.State != "ok" || s.Users.Count < 5 || s.Quotas.State != "ok" || s.Quotas.Count < 5 {
		t.Errorf("accounts %+v, quotas %+v", s.Users, s.Quotas)
	}
	// Read now: the date of the reading is the one of the cluster.
	if s.ACLs.At != r.clk.Now().UnixMilli() {
		t.Errorf("read at %d, now %d", s.ACLs.At, r.clk.Now().UnixMilli())
	}
	// small tells super.users and allow.everyone.if.no.acl.found.
	if !s.Settings.SuperUsersKnown || !slices.Contains(s.Settings.SuperUsers, "User:koncierge") || s.Settings.AllowEveryone == nil || *s.Settings.AllowEveryone {
		t.Errorf("settings: %+v", s.Settings)
	}
	if !strings.Contains(s.Authorizer, "StandardAuthorizer") {
		t.Errorf("authorizer %q", s.Authorizer)
	}
}

func TestTheACLsAreFilteredAndPaged(t *testing.T) {
	r := rigWith(t, securitySim)
	r.run(2)
	var all aclPage
	if status := r.get("/api/v1/clusters/demo/security/acls?limit=1000", &all); status != 200 || all.State != "ok" || all.Total != len(all.Items) || all.Total < 20 {
		t.Fatalf("all: %d %+v", status, all.Total)
	}
	// By resource type, then by name.
	for i := 1; i < len(all.Items); i++ {
		a, b := all.Items[i-1], all.Items[i]
		if rank := func(t security.ResourceType) int { return slices.Index(security.ResourceTypes, t) }; rank(a.ResourceType) > rank(b.ResourceType) {
			t.Fatalf("ACL %d (%s) after %d (%s)", i, b.ResourceType, i-1, a.ResourceType)
		}
	}
	// Pages.
	var page aclPage
	r.get("/api/v1/clusters/demo/security/acls?limit=7&offset=3", &page)
	if page.Total != all.Total || page.Offset != 3 || len(page.Items) != 7 || page.Items[0] != all.Items[3] {
		t.Errorf("page: %d at %d, %d items", page.Total, page.Offset, len(page.Items))
	}
	count := func(query string) (int, aclPage) {
		var p aclPage
		if status := r.get("/api/v1/clusters/demo/security/acls?limit=1000&"+query, &p); status != 200 {
			t.Fatalf("%s: %d", query, status)
		}
		return p.Total, p
	}
	// A principal by a part of its name, case aside.
	if n, p := count("principal=CONTRACTOR"); n < 3 || slices.ContainsFunc(p.Items, func(a security.ACL) bool { return a.Principal != "User:contractor" }) {
		t.Errorf("contractor: %d", n)
	}
	if n, _ := count("type=group"); n == 0 || n >= all.Total {
		t.Errorf("groups: %d", n)
	}
	if n, p := count("type=cluster,transactional_id"); n == 0 || slices.ContainsFunc(p.Items, func(a security.ACL) bool {
		return a.ResourceType != security.Cluster && a.ResourceType != security.TransactionalID
	}) {
		t.Errorf("cluster and transactional IDs: %d", n)
	}
	if n, p := count("permission=deny"); n == 0 || slices.ContainsFunc(p.Items, func(a security.ACL) bool { return a.Permission != security.Deny }) {
		t.Errorf("denials: %d", n)
	}
	if n, p := count("operation=read,write"); n == 0 || slices.ContainsFunc(p.Items, func(a security.ACL) bool { return a.Operation != security.Read && a.Operation != security.Write }) {
		t.Errorf("read and write: %d", n)
	}
	// A name as text: found anywhere.
	if n, p := count("name=lick"); n == 0 || slices.ContainsFunc(p.Items, func(a security.ACL) bool { return !strings.Contains(a.Name, "lick") }) {
		t.Errorf("text: %d", n)
	}
	// A name as a resource: the ACLs that cover it, by name, by prefix or by wildcard.
	n, covering := count("match=resource&type=topic&name=clickstream")
	if n < 4 || slices.ContainsFunc(covering.Items, func(a security.ACL) bool {
		return a.Name != "clickstream" && a.Name != security.Wildcard && !strings.HasPrefix("clickstream", a.Name)
	}) || !slices.ContainsFunc(covering.Items, func(a security.ACL) bool { return a.Principal == security.WildcardPrincipal }) ||
		!slices.ContainsFunc(covering.Items, func(a security.ACL) bool { return a.Name == security.Wildcard }) {
		t.Errorf("covering clickstream: %d %+v", n, covering.Items)
	}
	if n, _ := count("match=resource&type=topic&name=clic"); n >= covering.Total {
		t.Errorf("a prefix of the name is not it: %d", n)
	}
	// Filters combine.
	if n, _ := count("principal=contractor&permission=deny&type=topic"); n != 1 {
		t.Errorf("combined: %d", n)
	}
	for _, bad := range []string{"type=queue", "operation=Fly", "permission=maybe", "match=fuzzy", "limit=0"} {
		if status := r.get("/api/v1/clusters/demo/security/acls?"+bad, nil); status != 400 {
			t.Errorf("%s: %d", bad, status)
		}
	}
}

func TestWhoHasAccessToATopic(t *testing.T) {
	r := rigWith(t, securitySim)
	r.run(2)
	rights := func(a accessBody) map[string]string {
		out := map[string]string{}
		for _, p := range a.Resource.Principals {
			out[p.Principal] = worded(p.Rights)
		}
		return out
	}
	var a accessBody
	if status := r.get("/api/v1/clusters/demo/security/access?resource=topic:clickstream", &a); status != 200 || a.State != "ok" || a.Resource == nil || a.Principal != nil {
		t.Fatalf("clickstream: %d %+v", status, a)
	}
	got := rights(a)
	// Everyone reads this one: the producer too.
	if got["User:clickstream-producer"] != "Read=allow Write=allow Create=allow Describe=allow" || got["User:clickstream-consumer"] != "Read=allow Describe=allow" {
		t.Errorf("its services: %v", got)
	}
	// The wildcard Describe of the operator covers it too.
	if got["User:*"] != "Read=allow Describe=allow" || got["User:ops"] == "" {
		t.Errorf("everyone: %v", got)
	}
	if got["User:contractor"] != "" {
		t.Errorf("the contractor reads another topic: %v", got)
	}
	if a.Total != len(a.Resource.Principals) || a.Truncated || a.Resource.NoACL {
		t.Errorf("total %d, %d principals, no ACL %v", a.Total, len(a.Resource.Principals), a.Resource.NoACL)
	}
	// A denial beats the allowance of the same account, and a right from one host only is told.
	r.get("/api/v1/clusters/demo/security/access?resource=topic:audit-log", &a)
	got = rights(a)
	if !strings.HasPrefix(got["User:contractor"], "Read=deny") || !strings.Contains(got["User:contractor"], "Write=none{10.1.2.3:allow}") {
		t.Errorf("contractor on audit-log: %q", got["User:contractor"])
	}
	for _, p := range a.Resource.Principals {
		if p.Principal != "User:contractor" || p.Rights[0].Operation != security.Read {
			continue
		}
		if p.Rights[0].Effect != security.EffectDeny || len(p.Rights[0].ACLs) != 1 || p.Rights[0].ACLs[0].Permission != security.Deny {
			t.Errorf("the denial decides: %+v", p.Rights[0])
		}
	}
	// Nobody deletes from the last family.
	r.get("/api/v1/clusters/demo/security/access?resource=topic:payments", &a)
	if !strings.Contains(rights(a)["User:*"], "Delete=deny") {
		t.Errorf("payments: %v", rights(a))
	}
	// A group, the cluster, a topic nobody names but the wildcard of the operator.
	r.get("/api/v1/clusters/demo/security/access?resource=group:billing", &a)
	if a.Resource == nil || a.Resource.ResourceType != security.Group || !strings.Contains(rights(a)["User:ops"], "Describe=allow") {
		t.Errorf("group: %+v", a.Resource)
	}
	r.get("/api/v1/clusters/demo/security/access?resource=cluster", &a)
	if a.Resource == nil || a.Resource.Name != security.ClusterName || !strings.Contains(rights(a)["User:ops"], "DescribeConfigs=allow") {
		t.Errorf("cluster: %+v", a.Resource)
	}
	r.get("/api/v1/clusters/demo/security/access?resource=transactional_id:audit-log-tx-7", &a)
	if a.Resource == nil || a.Resource.NoACL {
		t.Errorf("transactional ID: %+v", a.Resource)
	}
	// A topic that does not exist is asked all the same.
	r.get("/api/v1/clusters/demo/security/access?resource=topic:nope", &a)
	if a.Resource == nil || a.Resource.ACLs != 2 || len(a.Resource.Principals) != 1 {
		t.Errorf("unknown topic: %+v", a.Resource)
	}
	for _, bad := range []string{"", "resource=queue:q", "resource=topic:", "resource=topic:a&principal=User:b", "principal="} {
		if status := r.get("/api/v1/clusters/demo/security/access?"+bad, nil); status != 400 {
			t.Errorf("%q: %d", bad, status)
		}
	}
}

func TestWhatAPrincipalCanDo(t *testing.T) {
	r := rigWith(t, securitySim)
	r.run(2)
	principal := func(name string) *security.PrincipalReport {
		t.Helper()
		var a accessBody
		if status := r.get("/api/v1/clusters/demo/security/access?principal="+url.QueryEscape(name), &a); status != 200 || a.Principal == nil || a.Resource != nil {
			t.Fatalf("%s: %d %+v", name, status, a)
		}
		return a.Principal
	}
	patterns := func(p *security.PrincipalReport) map[string]security.PatternAccess {
		out := map[string]security.PatternAccess{}
		for _, pa := range p.Patterns {
			out[fmt.Sprintf("%s %s %s", pa.ResourceType, pa.Pattern, pa.Name)] = pa
		}
		return out
	}

	contractor := principal("User:contractor")
	if contractor.SuperUser == nil || *contractor.SuperUser {
		t.Errorf("super user: %v", contractor.SuperUser)
	}
	got := patterns(contractor)
	// It reads a family, which is one topic here, and is denied it too: a denial wins.
	audit := got["topic literal audit-log"]
	if !strings.Contains(worded(audit.Rights), "Read=deny") || audit.Covers == nil || audit.Covers.Count != 1 || audit.Covers.Sample[0] != "audit-log" {
		t.Errorf("audit-log: %+v", audit)
	}
	// What everyone has counts for it too.
	if clicks := got["topic literal clickstream"]; !strings.Contains(worded(clicks.Rights), "Read=allow") {
		t.Errorf("what User:* reads: %v", got)
	}
	if deletes := got["topic literal payments"]; !strings.Contains(worded(deletes.Rights), "Delete=deny") {
		t.Errorf("what User:* may not delete: %v", got)
	}

	// A service of the cluster: a prefix, a wildcard, a cluster.
	ops := patterns(principal("User:ops"))
	if wild := ops["topic literal *"]; wild.Covers == nil || wild.Covers.Count < 6 || len(wild.Covers.Sample) != security.SampleSize {
		t.Errorf("the wildcard covers every topic: %+v", wild.Covers)
	}
	if c := ops["cluster literal kafka-cluster"]; !strings.Contains(worded(c.Rights), "AlterConfigs=allow") || c.Covers != nil {
		t.Errorf("cluster: %+v", c)
	}

	// Everyone alone, and a super user, who has what everyone has and, here, all the rest.
	everyone := principal("User:*")
	if everyone.SuperUser == nil || *everyone.SuperUser || len(everyone.Patterns) < 2 {
		t.Errorf("everyone: %+v", everyone)
	}
	admin := principal("User:koncierge")
	if admin.SuperUser == nil || !*admin.SuperUser || len(admin.Patterns) != len(everyone.Patterns) {
		t.Errorf("a super user: %+v", admin)
	}
	if stranger := principal("User:stranger"); len(stranger.Patterns) != len(everyone.Patterns) {
		t.Errorf("a stranger: %+v", stranger)
	}
}

func TestAClusterWithoutAnAuthorizer(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: wide\n")
	r.c.coll.CollectTopology(r.ctx)
	var s securityBody
	if status := r.get("/api/v1/clusters/demo/security", &s); status != 200 {
		t.Fatalf("security: %d", status)
	}
	if s.ACLs.State != "no_authorizer" || s.ACLs.Count != 0 || s.Users.State != "ok" || s.Quotas.State != "ok" {
		t.Errorf("%+v", s)
	}
	if s.Settings.SuperUsersKnown || s.Settings.AllowEveryone != nil {
		t.Errorf("settings: %+v", s.Settings)
	}
	var page aclPage
	r.get("/api/v1/clusters/demo/security/acls", &page)
	if page.State != "no_authorizer" || page.Total != 0 || page.Items == nil || len(page.Items) != 0 || page.Message == "" {
		t.Errorf("ACLs: %+v", page)
	}
	var a accessBody
	for _, q := range []string{"resource=topic:ingest.orders.0000", "principal=User:x"} {
		a = accessBody{}
		if status := r.get("/api/v1/clusters/demo/security/access?"+q, &a); status != 200 || a.State != "no_authorizer" || a.Resource != nil || a.Principal != nil {
			t.Errorf("%s: %d %+v", q, status, a)
		}
	}
}

// States other than the absence of an authorizer: the right to read is missing,
// the request is not known, the cluster does not answer.
type refusingRead struct {
	source.Source
	err   error
	calls atomic.Int32
}

func (s *refusingRead) ACLs(context.Context) ([]security.ACL, error) {
	s.calls.Add(1)
	return nil, s.err
}

func (s *refusingRead) SCRAMUsers(context.Context) ([]security.SCRAMUser, error) {
	s.calls.Add(1)
	return nil, s.err
}

func (s *refusingRead) Quotas(context.Context) ([]security.Quota, error) {
	s.calls.Add(1)
	return nil, s.err
}

func TestTheReasonsAReadingIsRefused(t *testing.T) {
	for name, tc := range map[string]struct {
		err   error
		state string
		kept  bool
	}{
		"denied":      {fmt.Errorf("describe ACLs: %w (CLUSTER_AUTHORIZATION_FAILED)", security.ErrDenied), "denied", true},
		"unsupported": {fmt.Errorf("describe: %w", security.ErrUnsupported), "unsupported", true},
		"other":       {errors.New("the broker went away"), "error", false},
	} {
		r := rigWith(t, securitySim)
		src := &refusingRead{Source: r.c.src, err: tc.err}
		r.c.src = src
		var s securityBody
		r.get("/api/v1/clusters/demo/security", &s)
		if s.ACLs.State != tc.state || s.Users.State != tc.state || s.Quotas.State != tc.state {
			t.Errorf("%s: %+v", name, s)
		}
		var page aclPage
		r.get("/api/v1/clusters/demo/security/acls", &page)
		if page.State != tc.state || !strings.Contains(page.Message, tc.err.Error()) || len(page.Items) != 0 {
			t.Errorf("%s: %+v", name, page)
		}
		// A state of the cluster is kept for a while; a failure is asked again.
		before := src.calls.Load()
		r.get("/api/v1/clusters/demo/security/acls", &page)
		again := src.calls.Load() - before
		if tc.kept && again != 0 || !tc.kept && again == 0 {
			t.Errorf("%s: %d requests for the second reading", name, again)
		}
	}
}

// What a screen opened twice in a row reads once: the cluster is asked again
// after 30 seconds.
type counting struct {
	source.Source
	acls atomic.Int32
}

func (c *counting) ACLs(ctx context.Context) ([]security.ACL, error) {
	c.acls.Add(1)
	return c.Source.ACLs(ctx)
}

func TestTheReadingsAreKept30Seconds(t *testing.T) {
	r := rigWith(t, securitySim)
	src := &counting{Source: r.c.src}
	r.c.src = src
	for _, path := range []string{"security", "security/acls", "security/access?resource=topic:orders", "security/access?principal=User:ops", "security/acls?type=group"} {
		if status := r.get("/api/v1/clusters/demo/"+path, nil); status != 200 {
			t.Fatalf("%s: %d", path, status)
		}
	}
	if n := src.acls.Load(); n != 1 {
		t.Errorf("%d readings of the ACLs for five requests", n)
	}
	r.clk.Advance(29 * time.Second)
	r.get("/api/v1/clusters/demo/security/acls", nil)
	if n := src.acls.Load(); n != 1 {
		t.Errorf("after 29 s: %d", n)
	}
	r.clk.Advance(2 * time.Second)
	var page aclPage
	r.get("/api/v1/clusters/demo/security/acls", &page)
	if n := src.acls.Load(); n != 2 {
		t.Errorf("after 31 s: %d", n)
	}
	if page.At != r.clk.Now().UnixMilli() {
		t.Errorf("read at %d, now %d", page.At, r.clk.Now().UnixMilli())
	}
}

func TestTheAccountsAndTheQuotas(t *testing.T) {
	r := rigWith(t, securitySim)
	var users struct {
		State string `json:"state"`
		Total int    `json:"total"`
		Items []security.SCRAMUser
	}
	if status := r.get("/api/v1/clusters/demo/security/users", &users); status != 200 || users.State != "ok" || users.Total < 5 {
		t.Fatalf("users: %d %+v", status, users)
	}
	if !slices.IsSortedFunc(users.Items, func(a, b security.SCRAMUser) int { return strings.Compare(a.Name, b.Name) }) {
		t.Errorf("not sorted")
	}
	both := false
	for _, u := range users.Items {
		if len(u.Mechanisms) == 0 {
			t.Errorf("%s has no mechanism", u.Name)
		}
		for _, m := range u.Mechanisms {
			if m.Iterations < 4096 {
				t.Errorf("%s: %+v", u.Name, m)
			}
		}
		both = both || len(u.Mechanisms) == 2
	}
	if !both {
		t.Errorf("no account has both mechanisms")
	}
	var some struct {
		Total int `json:"total"`
		Items []security.SCRAMUser
	}
	r.get("/api/v1/clusters/demo/security/users?q=CONTRA", &some)
	if some.Total != 1 || some.Items[0].Name != "contractor" {
		t.Errorf("q: %+v", some)
	}
	// No secret anywhere in what is told: « password » is there as the name of an origin only, with the count of its accounts.
	var raw map[string]any
	r.get("/api/v1/clusters/demo/security/users", &raw)
	if origins, _ := raw["origins"].(map[string]any); origins["password"] != float64(users.Total) {
		t.Errorf("origins: %v", raw["origins"])
	}
	delete(raw, "origins")
	if text := fmt.Sprint(raw); strings.Contains(text, "password") || strings.Contains(text, "salt") || strings.Contains(text, "secret") {
		t.Errorf("a secret? %s", text)
	}

	type quotaPage struct {
		State string `json:"state"`
		Total int    `json:"total"`
		Items []security.Quota
	}
	var q quotaPage
	if status := r.get("/api/v1/clusters/demo/security/quotas", &q); status != 200 || q.State != "ok" || q.Total < 5 {
		t.Fatalf("quotas: %d %+v", status, q)
	}
	if !slices.IsSortedFunc(q.Items, security.CompareQuotas) {
		t.Errorf("not sorted")
	}
	defaults, both2 := 0, false
	for _, quota := range q.Items {
		for _, e := range quota.Entity {
			if e.Name == "" {
				defaults++
			}
		}
		both2 = both2 || len(quota.Entity) == 2
	}
	if defaults < 3 || !both2 {
		t.Errorf("%d defaults, entities of two parts: %v", defaults, both2)
	}
	r.get("/api/v1/clusters/demo/security/quotas?type=ip", &q)
	if q.Total != 2 || q.Items[0].Entity[0].Type != "ip" || q.Items[0].Entity[0].Name != "" {
		t.Errorf("ip: %+v", q)
	}
	r.get("/api/v1/clusters/demo/security/quotas?type=user,client-id&q=etl", &q)
	if q.Total != 1 || len(q.Items[0].Entity) != 2 {
		t.Errorf("etl: %+v", q)
	}
	r.get("/api/v1/clusters/demo/security/quotas?limit=2&offset=1", &q)
	if len(q.Items) != 2 || q.Total < 5 {
		t.Errorf("page: %+v", q)
	}
	if status := r.get("/api/v1/clusters/demo/security/quotas?type=queue", nil); status != 400 {
		t.Errorf("bad type: %d", status)
	}
}

// Tens of thousands of ACLs and 25,000 topics: the screens answer within 3 s.
func TestTheSecurityOfALargeCluster(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: large\n")
	r.c.coll.CollectTopology(r.ctx)
	topo := r.topology()
	if len(topo.Topics) < 25_000 {
		t.Fatalf("%d topics", len(topo.Topics))
	}
	var s securityBody
	begin := time.Now()
	if status := r.get("/api/v1/clusters/demo/security", &s); status != 200 {
		t.Fatalf("security: %d", status)
	}
	t.Logf("%d ACLs read and indexed in %s", s.ACLs.Count, time.Since(begin))
	if s.ACLs.Count < 15_000 {
		t.Errorf("%d ACLs: not enough to try the scale", s.ACLs.Count)
	}
	// large keeps its settings out of the broker configuration.
	if s.Settings.SuperUsersKnown || s.Settings.AllowEveryone != nil {
		t.Errorf("settings: %+v", s.Settings)
	}
	var topic string
	for _, tp := range topo.Topics {
		if strings.HasPrefix(tp.Name, "iot.orders.") {
			topic = tp.Name
			break
		}
	}
	if topic == "" {
		t.Fatal("no iot.orders topic")
	}
	within := func(what, path string, into any) {
		t.Helper()
		begin := time.Now()
		if status := r.get(path, into); status != 200 {
			t.Fatalf("%s: %d", what, status)
		}
		took := time.Since(begin)
		t.Logf("%s: %s", what, took)
		if took > 3*time.Second {
			t.Errorf("%s: %s", what, took)
		}
	}
	var page aclPage
	within("filtered list", "/api/v1/clusters/demo/security/acls?type=topic&principal=app-4&operation=Read&permission=allow&limit=100", &page)
	if page.Total == 0 || len(page.Items) != min(100, page.Total) {
		t.Errorf("list: %d, %d", page.Total, len(page.Items))
	}
	within("ACLs covering a topic", "/api/v1/clusters/demo/security/acls?match=resource&type=topic&name="+topic, &page)
	if page.Total < 3 {
		t.Errorf("covering: %d", page.Total)
	}
	var a accessBody
	within("who has access to a topic", "/api/v1/clusters/demo/security/access?resource=topic:"+topic, &a)
	if a.Resource == nil || len(a.Resource.Principals) < 3 || a.Resource.NoACL {
		t.Errorf("topic: %+v", a.Resource)
	}
	within("what a principal can do", "/api/v1/clusters/demo/security/access?principal="+url.QueryEscape("User:iot-orders-consumer"), &a)
	if a.Principal == nil || len(a.Principal.Patterns) < 3 {
		t.Fatalf("principal: %+v", a.Principal)
	}
	covered := 0
	for _, p := range a.Principal.Patterns {
		if p.ResourceType == security.Topic && p.Pattern == security.Prefixed && p.Covers != nil {
			covered += p.Covers.Count
		}
	}
	if covered < 100 {
		t.Errorf("a family prefix covers %d topics", covered)
	}
	within("everyone", "/api/v1/clusters/demo/security/access?principal="+url.QueryEscape("User:*"), &a)
}

// A source that holds the quotas it is given.
type quotasOf struct {
	source.Source
	quotas []security.Quota
}

func (s quotasOf) Quotas(context.Context) ([]security.Quota, error) { return s.quotas, nil }

// The scope of a quota is computed on the whole list: a row of the second page counts an exception of the first.
func TestTheScopeOfAQuotaCountsTheExceptionsOfAnotherPage(t *testing.T) {
	r := rigWith(t, securitySim)
	user := func(name string) []security.QuotaEntity {
		return []security.QuotaEntity{{Type: security.QuotaUser, Name: name}}
	}
	limit := map[string]float64{"producer_byte_rate": 1}
	r.c.src = quotasOf{Source: r.c.src, quotas: []security.Quota{
		{Entity: user("alice"), Values: limit},
		{Entity: user("bob"), Values: limit},
		{Entity: user(""), Values: limit},
	}}
	type row struct {
		Entity  []security.QuotaEntity `json:"entity"`
		Applies security.QuotaScope    `json:"applies"`
	}
	var page struct {
		Total int   `json:"total"`
		Items []row `json:"items"`
	}
	// The default of the users is alone on a page of one row, and the users that are its exceptions are on other pages.
	if status := r.get("/api/v1/clusters/demo/security/quotas?limit=10", &page); status != 200 || page.Total != 3 {
		t.Fatalf("all: %d %+v", status, page)
	}
	at := slices.IndexFunc(page.Items, func(x row) bool { return x.Entity[0].Name == "" })
	if status := r.get(fmt.Sprintf("/api/v1/clusters/demo/security/quotas?limit=1&offset=%d", at), &page); status != 200 || len(page.Items) != 1 {
		t.Fatalf("page: %d %+v", status, page)
	}
	got := page.Items[0].Applies
	if got.Level != security.LevelUserDefault || !got.Default || len(got.Except) != 2 || got.Nobody {
		t.Errorf("scope: %+v", got)
	}
}

// Each quota comes with what its limits come to, and the list with its figures, over every quota whatever the page.
func TestQuotasServeTheirLimits(t *testing.T) {
	r := rigWith(t, securitySim)
	ent := func(name string) []security.QuotaEntity {
		return []security.QuotaEntity{{Type: security.QuotaUser, Name: name}}
	}
	client := []security.QuotaEntity{{Type: security.QuotaClientID, Name: "web"}}
	r.c.src = quotasOf{Source: r.c.src, quotas: []security.Quota{
		{Entity: ent("alice"), Values: map[string]float64{"producer_byte_rate": 10}},
		{Entity: ent(""), Values: map[string]float64{"consumer_byte_rate": 20}},
		{Entity: client, Values: map[string]float64{"consumer_byte_rate": 30}},
	}}
	var page struct {
		Items []struct {
			Entity []security.QuotaEntity         `json:"entity"`
			Limits map[string]security.QuotaLimit `json:"limits"`
		} `json:"items"`
		Summary *security.QuotaSummary `json:"summary"`
	}
	if status := r.get("/api/v1/clusters/demo/security/quotas?limit=1&q=alice", &page); status != 200 || len(page.Items) != 1 {
		t.Fatalf("quotas: %d %+v", status, page)
	}
	l := page.Items[0].Limits["consumer_byte_rate"]
	if l.Value != nil || l.Fallback == nil || l.Fallback.Value != 20 || l.Fallback.Level != security.LevelUserDefault {
		t.Errorf("alice, consumer: %+v", l)
	}
	s := page.Summary
	if s == nil || s.Quotas != 3 || s.Limits != 3 || s.Masked != 1 || s.Own != 1 || s.Lowest == nil || s.Lowest.Value != 10 {
		t.Fatalf("summary: %+v", s)
	}
	if s.AtDefault == nil || !s.AtDefault.Limited || s.AtDefault.Count == 0 || len(s.AtDefault.Names) == 0 {
		t.Errorf("at default: %+v", s.AtDefault)
	}
}

func TestSecurityCountsHosts(t *testing.T) {
	r := rigWith(t, securitySim)
	r.run(2)
	var all aclPage
	r.get("/api/v1/clusters/demo/security/acls?limit=1000", &all)
	byHost := map[string]int{}
	for _, a := range all.Items {
		byHost[a.Host]++
	}
	var s struct {
		ACLs struct {
			Hosts      []security.HostCount `json:"hosts"`
			HostsTotal int                  `json:"hosts_total"`
		} `json:"acls"`
	}
	if status := r.get("/api/v1/clusters/demo/security", &s); status != 200 {
		t.Fatalf("security: %d", status)
	}
	if len(s.ACLs.Hosts) == 0 || s.ACLs.Hosts[0].Host != "*" {
		t.Fatalf("hosts: %v", s.ACLs.Hosts)
	}
	for _, h := range s.ACLs.Hosts {
		var kept aclPage
		r.get("/api/v1/clusters/demo/security/acls?limit=1000&host="+url.QueryEscape(h.Host), &kept)
		if h.Count != byHost[h.Host] || kept.Total != h.Count {
			t.Errorf("%s: counted %d, listed %d, read %d", h.Host, h.Count, kept.Total, byHost[h.Host])
		}
	}
	if s.ACLs.HostsTotal != len(byHost)-1 && byHost["*"] > 0 || byHost["*"] == 0 && s.ACLs.HostsTotal != len(byHost) {
		t.Errorf("%d machines told, %d read", s.ACLs.HostsTotal, len(byHost))
	}
	var part aclPage
	r.get("/api/v1/clusters/demo/security/acls?limit=1000&host_text=%2A", &part)
	if part.Total != byHost["*"] {
		t.Errorf("host_text=* keeps %d, %d without a limit", part.Total, byHost["*"])
	}
}

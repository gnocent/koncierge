package clusters

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"koncierge/internal/config"
	"koncierge/internal/security"
)

// The filters of the lists: each one alone, with another, and what the page and the total say.

// filtersYAML is the simulated demo cluster, whose machine kafka-b is lost for a few minutes,
// with the teams of teamsYAML.
const filtersYAML = `
teams:
  - name: sales
    topics: ['^(orders|clickstream)$']
    groups: ['^(billing|analytics|clickstream)']
    principals: ['^User:(orders|clickstream)-']
  - name: payments
    topics: ['^payments$']
    groups: ['^payments-']
    principals: ['^User:payments-']
clusters:
  - {id: demo, name: Demo, sim: demo}
`

func filtersRig(t *testing.T, steps int) *rig {
	t.Helper()
	r := rigWith(t, filtersYAML)
	cfg, err := config.Parse([]byte(filtersYAML))
	if err != nil {
		t.Fatal(err)
	}
	r.reg.SetTeams(cfg.Teams)
	r.run(steps)
	return r
}

type listPage[T any] struct {
	State  string `json:"state"`
	Total  int    `json:"total"`
	Offset int    `json:"offset"`
	Items  []T    `json:"items"`
}

func fetchPage[T any](t *testing.T, r *rig, path string) listPage[T] {
	t.Helper()
	var p listPage[T]
	if status := r.get(path, &p); status != 200 {
		t.Fatalf("GET %s: %d", path, status)
	}
	if p.Total != len(p.Items) && !strings.Contains(path, "limit=") {
		t.Errorf("GET %s: total %d for %d items", path, p.Total, len(p.Items))
	}
	return p
}

// filtered checks one query against the whole list: the items kept are those that the
// predicate keeps, in the same order, and the total says so; a page cut in the same list
// is the same slice of it. It returns what was kept.
func filtered[T any](t *testing.T, r *rig, route string, all []T, name func(T) string, query string, keep func(T) bool) []string {
	t.Helper()
	var want []string
	for _, it := range all {
		if keep(it) {
			want = append(want, name(it))
		}
	}
	names := func(p listPage[T]) []string {
		var out []string
		for _, it := range p.Items {
			out = append(out, name(it))
		}
		return out
	}
	p := fetchPage[T](t, r, route+"?"+query+"&limit=10000")
	if got := names(p); !slices.Equal(got, want) || p.Total != len(want) {
		t.Errorf("GET %s?%s: %v (total %d), want %v", route, query, got, p.Total, want)
	}
	if len(want) > 2 {
		cut := fetchPage[T](t, r, route+"?"+query+"&limit=2&offset=1")
		if got := names(cut); !slices.Equal(got, want[1:3]) || cut.Total != len(want) || cut.Offset != 1 {
			t.Errorf("GET %s?%s page: %v (total %d), want %v of %d", route, query, got, cut.Total, want[1:3], len(want))
		}
	}
	return want
}

func refused(t *testing.T, r *rig, route string, queries ...string) {
	t.Helper()
	for _, q := range queries {
		if status := r.get(route+"?"+q, nil); status != 400 {
			t.Errorf("GET %s?%s: %d, want 400", route, q, status)
		}
	}
}

type topicRow struct {
	Name            string   `json:"name"`
	Partitions      int      `json:"partitions"`
	Offline         int      `json:"offline"`
	UnderReplicated int      `json:"under_replicated"`
	UnderMinISR     int      `json:"under_min_isr"`
	Bytes           int64    `json:"bytes"`
	Lag             int64    `json:"lag"`
	Readers         int      `json:"readers"`
	NoReader        *bool    `json:"no_reader"`
	Team            string   `json:"team"`
	Read            *float64 `json:"read"`
}

// has says whether a topic is in a health, by inclusion: a partition offline is also under its
// minimum ISR and under-replicated; ok is none of the three.
func (r topicRow) has(health string) bool {
	switch health {
	case "offline":
		return r.Offline > 0
	case "under_min_isr":
		return r.UnderMinISR > 0 || r.Offline > 0
	case "under_replicated":
		return r.UnderReplicated > 0 || r.UnderMinISR > 0 || r.Offline > 0
	}
	return r.Offline == 0 && r.UnderMinISR == 0 && r.UnderReplicated == 0
}

// A topic with a partition offline comes out of under_replicated, under_min_isr and offline, not
// of ok; one only under-replicated comes out of under_replicated alone.
func TestTheHealthOfATopicIsKeptByInclusion(t *testing.T) {
	cases := []struct {
		name string
		o    topicOut
		want map[string]bool
	}{
		{"offline", topicOut{Offline: 1}, map[string]bool{"ok": false, "under_replicated": true, "under_min_isr": true, "offline": true}},
		{"under min isr", topicOut{UnderMinISR: 2}, map[string]bool{"ok": false, "under_replicated": true, "under_min_isr": true, "offline": false}},
		{"under-replicated", topicOut{UnderReplicated: 3}, map[string]bool{"ok": false, "under_replicated": true, "under_min_isr": false, "offline": false}},
		{"all three", topicOut{Offline: 1, UnderMinISR: 1, UnderReplicated: 1}, map[string]bool{"ok": false, "under_replicated": true, "under_min_isr": true, "offline": true}},
		{"healthy", topicOut{}, map[string]bool{"ok": true, "under_replicated": false, "under_min_isr": false, "offline": false}},
	}
	for _, c := range cases {
		for health, want := range c.want {
			if got := (topicFilters{health: health}).keep(&c.o); got != want {
				t.Errorf("%s with health=%s: kept %v, want %v", c.name, health, got, want)
			}
		}
	}
}

func TestTheTopicsAreFilteredByWhatTheyAre(t *testing.T) {
	r := filtersRig(t, 24) // six minutes: kafka-b is down
	const route = "/api/v1/clusters/demo/topics"
	all := fetchPage[topicRow](t, r, route+"?limit=10000").Items
	name := func(x topicRow) string { return x.Name }
	if len(all) < 6 {
		t.Fatalf("only %d topics", len(all))
	}
	// The rig must hold what the filters tell apart: a degraded topic, one read, one not.
	kinds := map[string]int{}
	for _, x := range all {
		for _, h := range []string{"ok", "under_replicated", "under_min_isr", "offline"} {
			if x.has(h) {
				kinds[h]++
			}
		}
	}
	if kinds["ok"] == 0 || kinds["ok"] == len(all) {
		t.Fatalf("no topic is degraded: %v", kinds)
	}

	for _, h := range []string{"ok", "under_replicated", "under_min_isr", "offline"} {
		filtered(t, r, route, all, name, "health="+h, func(x topicRow) bool { return x.has(h) })
	}
	any := filtered(t, r, route, all, name, "readers=any", func(x topicRow) bool { return x.Readers > 0 })
	none := filtered(t, r, route, all, name, "readers=none", func(x topicRow) bool { return x.NoReader != nil && *x.NoReader })
	if len(any) == 0 || len(none) == 0 {
		t.Errorf("readers: %v, none %v", any, none)
	}
	filtered(t, r, route, all, name, "min_partitions=6", func(x topicRow) bool { return x.Partitions >= 6 })
	filtered(t, r, route, all, name, "min_bytes=1", func(x topicRow) bool { return x.Bytes >= 1 })
	var mid int64
	for _, x := range all {
		mid = max(mid, x.Bytes)
	}
	mid /= 2
	if big := filtered(t, r, route, all, name, fmt.Sprintf("min_bytes=%d", mid), func(x topicRow) bool { return x.Bytes >= mid }); len(big) == 0 || len(big) == len(all) {
		t.Errorf("min_bytes=%d keeps %v of %d", mid, big, len(all))
	}
	if lagging := filtered(t, r, route, all, name, "min_lag=1", func(x topicRow) bool { return x.Lag >= 1 }); len(lagging) == 0 {
		t.Errorf("no topic with a lag")
	}
	filtered(t, r, route, all, name, "min_lag=0", func(x topicRow) bool { return true })

	// Together, and with the filters of before.
	filtered(t, r, route, all, name, "team=-&readers=any", func(x topicRow) bool { return x.Team == "" && x.Readers > 0 })
	filtered(t, r, route, all, name, "team=sales&min_partitions=7", func(x topicRow) bool { return x.Team == "sales" && x.Partitions >= 7 })
	filtered(t, r, route, all, name, "readers=any&min_lag=1&min_partitions=3", func(x topicRow) bool { return x.Readers > 0 && x.Lag >= 1 && x.Partitions >= 3 })
	filtered(t, r, route, all, name, "health=ok&q=e&sort=bytes&desc=true", func(x topicRow) bool { return x.has("ok") && strings.Contains(x.Name, "e") })
	// A sort changes the order, not the set; the helper keeps the order of the name, so only the set is compared here.
	byBytes := fetchPage[topicRow](t, r, route+"?readers=any&sort=bytes&desc=true&limit=10000")
	if byBytes.Total != len(any) {
		t.Errorf("sorted: total %d, want %d", byBytes.Total, len(any))
	}

	refused(t, r, route, "health=great", "readers=some", "min_bytes=-1", "min_bytes=lots", "min_lag=1.5", "min_partitions=x")
}

type groupRow struct {
	Name   string `json:"name"`
	State  string `json:"state"`
	Health string `json:"health"`
	Lag    *int64 `json:"lag"`
	Team   string `json:"team"`
	Topics []string
}

func TestTheGroupsAreFilteredByWhatTheyAre(t *testing.T) {
	r := filtersRig(t, 24)
	const route = "/api/v1/clusters/demo/groups"
	all := fetchPage[groupRow](t, r, route+"?limit=10000").Items
	name := func(x groupRow) string { return x.Name }
	lag := func(x groupRow) int64 {
		if x.Lag == nil {
			return 0
		}
		return *x.Lag
	}
	states, healths := map[string]int{}, map[string]int{}
	for _, x := range all {
		states[x.State]++
		healths[x.Health]++
	}
	if len(states) < 2 || len(healths) < 2 {
		t.Fatalf("groups too alike: %v %v", states, healths)
	}
	for s := range states {
		filtered(t, r, route, all, name, "state="+s, func(x groupRow) bool { return x.State == s })
	}
	// The state is told as Kafka does, and found whatever its case.
	filtered(t, r, route, all, name, "state=stable", func(x groupRow) bool { return strings.EqualFold(x.State, "Stable") })
	for _, h := range []string{"ok", "warn", "bad"} {
		filtered(t, r, route, all, name, "health="+h, func(x groupRow) bool { return x.Health == h })
	}
	if some := filtered(t, r, route, all, name, "min_lag=400", func(x groupRow) bool { return lag(x) >= 400 }); len(some) == 0 {
		t.Errorf("no group is 400 behind")
	}
	filtered(t, r, route, all, name, "min_lag=1", func(x groupRow) bool { return lag(x) >= 1 })
	filtered(t, r, route, all, name, "state=Empty&min_lag=100&team=sales", func(x groupRow) bool { return x.State == "Empty" && lag(x) >= 100 && x.Team == "sales" })
	filtered(t, r, route, all, name, "health=ok&topic=orders", func(x groupRow) bool { return x.Health == "ok" && slices.Contains(x.Topics, "orders") })
	filtered(t, r, route, all, name, "team=-&state=Stable", func(x groupRow) bool { return x.Team == "" && x.State == "Stable" })

	refused(t, r, route, "state=Sleeping", "health=great", "min_lag=-3", "min_lag=many")
}

type familyRow struct {
	Name  string `json:"name"`
	State string `json:"state"`
	Lag   int64  `json:"lag"`
	Bytes int64  `json:"bytes"`
}

func TestTheFamiliesAreFilteredByWhatTheyAre(t *testing.T) {
	r := filtersRig(t, 24)
	const route = "/api/v1/clusters/demo/families"
	all := fetchPage[familyRow](t, r, route+"?limit=10000").Items
	name := func(x familyRow) string { return x.Name }
	if len(all) < 3 {
		t.Fatalf("%d families", len(all))
	}
	states := map[string]int{}
	for _, x := range all {
		states[x.State]++
	}
	for s := range states {
		if s != "" {
			filtered(t, r, route, all, name, "health="+s, func(x familyRow) bool { return x.State == s })
		}
	}
	var lagMax, bytesMax int64
	for _, x := range all {
		lagMax, bytesMax = max(lagMax, x.Lag), max(bytesMax, x.Bytes)
	}
	if lagMax == 0 || bytesMax == 0 {
		t.Fatalf("no lag or no bytes: %d %d", lagMax, bytesMax)
	}
	if got := filtered(t, r, route, all, name, fmt.Sprintf("min_lag=%d", lagMax), func(x familyRow) bool { return x.Lag >= lagMax }); len(got) == 0 || len(got) == len(all) {
		t.Errorf("min_lag=%d keeps %v", lagMax, got)
	}
	filtered(t, r, route, all, name, fmt.Sprintf("min_bytes=%d", bytesMax), func(x familyRow) bool { return x.Bytes >= bytesMax })
	filtered(t, r, route, all, name, fmt.Sprintf("min_bytes=%d&min_lag=1", bytesMax/2), func(x familyRow) bool { return x.Bytes >= bytesMax/2 && x.Lag >= 1 })
	filtered(t, r, route, all, name, "q=c&min_lag=1", func(x familyRow) bool { return strings.Contains(x.Name, "c") && x.Lag >= 1 })
	// Sorted, the answer keeps its set.
	if p := fetchPage[familyRow](t, r, route+"?min_lag=1&sort=bytes&limit=10000"); p.Total == 0 {
		t.Errorf("sorted and filtered: %+v", p)
	}
	refused(t, r, route, "health=great", "min_lag=-1", "min_bytes=big")
}

type aclRow struct {
	security.ACL
	Team string `json:"team"`
}

func aclName(x aclRow) string {
	return fmt.Sprintf("%s|%s|%s|%s|%s|%s|%s", x.ResourceType, x.Pattern, x.Name, x.Principal, x.Host, x.Operation, x.Permission)
}

func TestTheACLsAreFilteredByTheTeamOfTheirPrincipal(t *testing.T) {
	r := filtersRig(t, 2)
	const route = "/api/v1/clusters/demo/security/acls"
	all := fetchPage[aclRow](t, r, route+"?limit=10000").Items
	teams := map[string]int{}
	for _, x := range all {
		teams[x.Team]++
	}
	if teams["sales"] == 0 || teams["payments"] == 0 || teams[""] == 0 {
		t.Fatalf("the ACLs hold too few teams: %v", teams)
	}
	for _, team := range []string{"sales", "payments", "ghost"} {
		filtered(t, r, route, all, aclName, "team="+team, func(x aclRow) bool { return x.Team == team })
	}
	filtered(t, r, route, all, aclName, "team=-", func(x aclRow) bool { return x.Team == "" })
	filtered(t, r, route, all, aclName, "team=-&permission=deny", func(x aclRow) bool { return x.Team == "" && x.Permission == security.Deny })
	filtered(t, r, route, all, aclName, "team=sales&type=topic&operation=Read", func(x aclRow) bool {
		return x.Team == "sales" && x.ResourceType == security.Topic && x.Operation == security.Read
	})
	filtered(t, r, route, all, aclName, "team=payments&principal=PRODUCER", func(x aclRow) bool {
		return x.Team == "payments" && strings.Contains(strings.ToLower(x.Principal), "producer")
	})
}

type userRow struct {
	Name       string `json:"name"`
	Team       string `json:"team"`
	Mechanisms []struct {
		Mechanism string `json:"mechanism"`
	} `json:"mechanisms"`
}

func (u userRow) has(mechanism string) bool {
	return slices.ContainsFunc(u.Mechanisms, func(m struct {
		Mechanism string `json:"mechanism"`
	}) bool {
		return m.Mechanism == mechanism
	})
}

func TestTheAccountsAreFilteredByMechanismTeamAndRights(t *testing.T) {
	r := filtersRig(t, 2)
	const route = "/api/v1/clusters/demo/security/users"
	all := fetchPage[userRow](t, r, route+"?limit=10000").Items
	name := func(x userRow) string { return x.Name }
	named := map[string]bool{}
	for _, a := range fetchPage[aclRow](t, r, "/api/v1/clusters/demo/security/acls?limit=10000").Items {
		named[a.Principal] = true
	}
	bare := 0
	for _, u := range all {
		if !named["User:"+u.Name] {
			bare++
		}
	}
	if bare == 0 || bare == len(all) {
		t.Fatalf("%d accounts of %d have no ACL", bare, len(all))
	}
	for _, m := range []string{"SCRAM-SHA-256", "SCRAM-SHA-512"} {
		if got := filtered(t, r, route, all, name, "mechanism="+m, func(x userRow) bool { return x.has(m) }); len(got) == 0 {
			t.Errorf("no account with %s", m)
		}
	}
	filtered(t, r, route, all, name, "team=sales", func(x userRow) bool { return x.Team == "sales" })
	filtered(t, r, route, all, name, "team=-", func(x userRow) bool { return x.Team == "" })
	supers := superUsers(t, r)
	unnamed := func(x userRow) bool { return !named["User:"+x.Name] && !slices.Contains(supers, "User:"+x.Name) }
	filtered(t, r, route, all, name, "no_acl=1", unnamed)
	filtered(t, r, route, all, name, "no_acl=0", func(x userRow) bool { return true })
	filtered(t, r, route, all, name, "mechanism=SCRAM-SHA-512&team=-&no_acl=1", func(x userRow) bool {
		return x.has("SCRAM-SHA-512") && x.Team == "" && unnamed(x)
	})
	filtered(t, r, route, all, name, "team=payments&q=consumer", func(x userRow) bool { return x.Team == "payments" && strings.Contains(x.Name, "consumer") })
	refused(t, r, route, "mechanism=PLAIN", "mechanism=scram", "no_acl=maybe")
}

func TestTheAccountsWithoutACLsNeedTheACLsToBeRead(t *testing.T) {
	r := rigWith(t, "clusters:\n  - {id: demo, name: Demo, sim: wide}\n") // no authorizer: no ACL to tell the accounts apart by
	r.c.coll.CollectTopology(r.ctx)
	var p struct {
		State string `json:"state"`
		Total int    `json:"total"`
		Items []any  `json:"items"`
	}
	if status := r.get("/api/v1/clusters/demo/security/users?no_acl=1", &p); status != 200 || p.State == "ok" || p.State == "" || len(p.Items) != 0 {
		t.Errorf("accounts without ACLs, ACLs unreadable: %d %+v", status, p)
	}
}

// addBareAccount adds a SCRAM account that no ACL names, before the accounts are first read.
func addBareAccount(t *testing.T, r *rig) {
	t.Helper()
	if err := r.sim.SCRAMUpsert(r.ctx, "newcomer", "SCRAM-SHA-512", 4096, ""); err != nil {
		t.Fatal(err)
	}
}

// superUsers are those that the brokers of the simulated cluster tell.
func superUsers(t *testing.T, r *rig) []string {
	t.Helper()
	var s securityBody
	if status := r.get("/api/v1/clusters/demo/security", &s); status != 200 || !s.Settings.SuperUsersKnown {
		t.Fatalf("settings: %d %+v", status, s.Settings)
	}
	return s.Settings.SuperUsers
}

// everyoneACLs are the ACLs of the simulated cluster whose principal is User:*.
func everyoneACLs(t *testing.T, r *rig) []security.ACL {
	t.Helper()
	acls, err := r.sim.ACLs(r.ctx)
	if err != nil {
		t.Fatal(err)
	}
	return slices.DeleteFunc(acls, func(a security.ACL) bool { return a.Principal != security.WildcardPrincipal })
}

// dropEveryone removes them, and lets the cached reading of the ACLs expire.
func dropEveryone(t *testing.T, r *rig) {
	t.Helper()
	if _, err := r.sim.ACLsDelete(r.ctx, everyoneACLs(t, r)); err != nil {
		t.Fatal(err)
	}
	r.clk.Advance(securityTTL + time.Second)
}

// The ACLs on User:* name no account: the accounts that no other ACL names stay in the list
// of those without ACL, and the page says how many ACLs of everyone apply to them too.
func TestAnACLOfEveryoneDoesNotEmptyTheAccountsWithoutACL(t *testing.T) {
	r := filtersRig(t, 2)
	// The one account of the simulator that no ACL names is a super user.
	addBareAccount(t, r)
	const route = "/api/v1/clusters/demo/security/users"
	wildcards := everyoneACLs(t, r)
	if len(wildcards) == 0 {
		t.Fatal("the simulated ACLs hold no User:* ACL")
	}
	named := map[string]bool{}
	for _, a := range fetchPage[aclRow](t, r, "/api/v1/clusters/demo/security/acls?limit=10000").Items {
		named[a.Principal] = true
	}
	supers := superUsers(t, r)
	bare := func(x userRow) bool { return !named["User:"+x.Name] && !slices.Contains(supers, "User:"+x.Name) }
	type page struct {
		listPage[userRow]
		Wildcard *int `json:"wildcard_acls"`
	}
	get := func(query string) page {
		t.Helper()
		var p page
		if status := r.get(route+"?limit=10000&"+query, &p); status != 200 {
			t.Fatalf("GET %s: %d", query, status)
		}
		return p
	}
	all := get("").Items
	var want []string
	for _, u := range all {
		if bare(u) {
			want = append(want, u.Name)
		}
	}
	if len(want) == 0 {
		t.Fatal("every account is named by an ACL")
	}
	names := func(p page) (out []string) {
		for _, u := range p.Items {
			out = append(out, u.Name)
		}
		return out
	}
	if p := get("no_acl=1"); p.State != "ok" || !slices.Equal(names(p), want) || p.Total != len(want) || p.Wildcard == nil || *p.Wildcard != len(wildcards) {
		t.Errorf("no_acl=1 with %d ACLs of everyone: %v (%d), want %v; wildcard_acls=%v", len(wildcards), names(p), p.Total, want, p.Wildcard)
	}
	// The filters of the team and of the mechanism still narrow it, and the count stays.
	if p := get("mechanism=SCRAM-SHA-512&team=-&no_acl=1"); p.Wildcard == nil || *p.Wildcard != len(wildcards) {
		t.Errorf("no_acl=1 with a mechanism and a team: %+v wildcard_acls=%v", p, p.Wildcard)
	} else {
		var narrow []string
		for _, u := range all {
			if bare(u) && u.has("SCRAM-SHA-512") && u.Team == "" {
				narrow = append(narrow, u.Name)
			}
		}
		if !slices.Equal(names(p), narrow) {
			t.Errorf("no_acl=1 with a mechanism and a team: %v, want %v", names(p), narrow)
		}
	}
	if p := get("no_acl=0"); len(p.Items) == 0 || p.Wildcard != nil {
		t.Errorf("no_acl=0: %d accounts, wildcard_acls=%v", len(p.Items), p.Wildcard)
	}
	if p := get(""); len(p.Items) == 0 || p.Wildcard != nil {
		t.Errorf("no filter: %d accounts, wildcard_acls=%v", len(p.Items), p.Wildcard)
	}

	// Without the ACLs of everyone, the same accounts are listed, and the count is 0.
	dropEveryone(t, r)
	if p := get("no_acl=1"); !slices.Equal(names(p), want) || p.Wildcard == nil || *p.Wildcard != 0 {
		t.Errorf("no_acl=1 without an ACL of everyone: %v, want %v; wildcard_acls=%v", names(p), want, p.Wildcard)
	}
}

type quotaRow struct {
	Entity []security.QuotaEntity `json:"entity"`
}

func quotaName(x quotaRow) string {
	var parts []string
	for _, e := range x.Entity {
		parts = append(parts, e.Type+"="+e.Name)
	}
	return strings.Join(parts, "+")
}

func TestTheQuotasAreFilteredByTheTeamOfTheirEntity(t *testing.T) {
	r := filtersRig(t, 2)
	const route = "/api/v1/clusters/demo/security/quotas"
	all := fetchPage[quotaRow](t, r, route+"?limit=10000").Items
	// Only a user is owned: the principal User:<name> belongs to the team of the configuration.
	team := func(x quotaRow) string {
		for _, e := range x.Entity {
			if e.Type == security.QuotaUser && e.Name != "" {
				if strings.HasPrefix(e.Name, "payments-") {
					return "payments"
				}
				if strings.HasPrefix(e.Name, "orders-") || strings.HasPrefix(e.Name, "clickstream-") {
					return "sales"
				}
			}
		}
		return ""
	}
	owned := 0
	for _, x := range all {
		if team(x) != "" {
			owned++
		}
	}
	if owned == 0 || owned == len(all) {
		t.Fatalf("%d quotas of %d belong to a team", owned, len(all))
	}
	for _, want := range []string{"sales", "payments"} {
		filtered(t, r, route, all, quotaName, "team="+want, func(x quotaRow) bool { return team(x) == want })
	}
	filtered(t, r, route, all, quotaName, "team=-", func(x quotaRow) bool { return team(x) == "" })
	filtered(t, r, route, all, quotaName, "team=-&type=user", func(x quotaRow) bool {
		return team(x) == "" && slices.ContainsFunc(x.Entity, func(e security.QuotaEntity) bool { return e.Type == security.QuotaUser })
	})
}

// The families of a team are those of the topics it owns, each counting only them: what the families add up to is
// what the topics of the team list, and what no team owns is asked with a dash.
func TestTheFamiliesAreOfATeam(t *testing.T) {
	r := filtersRig(t, 24)
	type row struct {
		Name       string  `json:"name"`
		Topics     int     `json:"topics"`
		Partitions int     `json:"partitions"`
		Rate       float64 `json:"rate"`
	}
	type topic struct {
		Partitions int    `json:"partitions"`
		Nature     string `json:"nature"`
	}
	sums := func(team string) (fams listPage[row], topics, partitions int, rate float64) {
		fams = fetchPage[row](t, r, "/api/v1/clusters/demo/families?limit=10000&team="+team)
		for _, f := range fams.Items {
			topics, partitions, rate = topics+f.Topics, partitions+f.Partitions, rate+f.Rate
		}
		return
	}
	var teamsRate float64
	for _, team := range []string{"sales", "payments", "-"} {
		fams, topics, partitions, rate := sums(team)
		// The families count the topics that were listed before the nature (all but the internal topics of Kafka, which the list
		// then hid by default): the technical ones of Streams and Connect are in them. The list at nature=all gives them, with Kafka's own apart.
		owned := fetchPage[topic](t, r, "/api/v1/clusters/demo/topics?limit=10000&nature=all&team="+team)
		var wantParts, wantTopics int
		for _, tp := range owned.Items {
			if tp.Nature != "kafka" {
				wantParts += tp.Partitions
				wantTopics++
			}
		}
		if len(fams.Items) == 0 || topics != wantTopics || partitions != wantParts {
			t.Errorf("team %s: %d families, %d topics (want %d), %d partitions (want %d)", team, len(fams.Items), topics, wantTopics, partitions, wantParts)
		}
		teamsRate += rate
		if fams.Total != len(fams.Items) {
			t.Errorf("team %s: total %d for %d items", team, fams.Total, len(fams.Items))
		}
	}
	all := fetchPage[row](t, r, "/api/v1/clusters/demo/families?limit=10000")
	// The teams and what no team owns share the topics: their rates add up to the rate of every family.
	var allRate float64
	for _, f := range all.Items {
		allRate += f.Rate
	}
	if math.Abs(teamsRate-allRate) > 0.001*allRate {
		t.Errorf("the teams produce %v msg/s, the families %v", teamsRate, allRate)
	}
	if sales, _, _, _ := sums("sales"); sales.Total >= all.Total {
		t.Errorf("the families of sales are all the families: %d of %d", sales.Total, all.Total)
	}
	if none, _, _, _ := sums("nobody"); none.Total != 0 {
		t.Errorf("a team that owns nothing: %d families", none.Total)
	}
	// The team and the other filters go together: the total is that of the team's families.
	if p := fetchPage[row](t, r, "/api/v1/clusters/demo/families?team=sales&q=zzzz"); p.Total != 0 {
		t.Errorf("team and q: %d", p.Total)
	}
}

func TestTheAccountsCarryTheirNumberOfACLs(t *testing.T) {
	r := filtersRig(t, 2)
	var users struct {
		Items []struct {
			Name     string `json:"name"`
			ACLCount *int   `json:"acl_count"`
		} `json:"items"`
	}
	r.get("/api/v1/clusters/demo/security/users?limit=10000", &users)
	per := map[string]int{}
	for _, a := range fetchPage[aclRow](t, r, "/api/v1/clusters/demo/security/acls?limit=10000").Items {
		per[a.Principal]++
	}
	some := false
	for _, u := range users.Items {
		if u.ACLCount == nil || *u.ACLCount != per["User:"+u.Name] {
			t.Fatalf("%s: acl_count %v, want %d", u.Name, u.ACLCount, per["User:"+u.Name])
		}
		some = some || *u.ACLCount > 0
	}
	if len(users.Items) == 0 || !some {
		t.Errorf("%d accounts, none with an ACL", len(users.Items))
	}
}

// quotas is served as {} for an account that no quota reaches (nothing applies), and left out only when the quotas could not be read.
func TestTheAccountsSayWhetherNoQuotaAppliesOrTheQuotasAreUnknown(t *testing.T) {
	r := filtersRig(t, 2)
	var users struct {
		Items []map[string]json.RawMessage `json:"items"`
	}
	r.get("/api/v1/clusters/demo/security/users?limit=10000", &users)
	if len(users.Items) == 0 {
		t.Fatal("no account")
	}
	for _, u := range users.Items {
		raw, ok := u["quotas"]
		if !ok {
			t.Fatalf("%s: no quotas field though the quotas are read", u["name"])
		}
		if string(raw) == "null" {
			t.Errorf("%s: quotas null", u["name"])
		}
	}
}

// The search of the topics finds them by the name of the team that owns them, as its field says.
func TestTheSearchOfTopicsFindsATeam(t *testing.T) {
	r := filtersRig(t, 24)
	type topic struct {
		Name string `json:"name"`
	}
	owned := fetchPage[topic](t, r, "/api/v1/clusters/demo/topics?limit=10000&nature=all&team=sales")
	found := fetchPage[topic](t, r, "/api/v1/clusters/demo/topics?limit=10000&q=SALES")
	got := map[string]bool{}
	for _, tp := range found.Items {
		got[tp.Name] = true
	}
	if len(owned.Items) == 0 {
		t.Fatal("no topic of sales")
	}
	for _, tp := range owned.Items {
		if !got[tp.Name] {
			t.Errorf("q=SALES does not find %s", tp.Name)
		}
	}
}

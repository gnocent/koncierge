package clusters

import (
	"cmp"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"koncierge/internal/auth"
	"koncierge/internal/store"
)

// The unusual moment of the journal: somebody gets in (after refused attempts, or with an account never served), a right is
// given, and whoever got it acts outside its usual hours. Pure: it reads only the entries it is given, which are those that
// the reader may see.

const (
	momentRefusals = 3
	momentEnter    = 15 * time.Minute // from the first refusal counted to the entry
	momentGive     = time.Hour        // from the entry to the right given
	momentThen     = 24 * time.Hour   // from the right given to the gesture
)

// The links between the steps of a moment: established when the journal says that one made the other possible, time when it
// only followed.
const (
	linkEstablished = "established"
	linkTime        = "time"
)

// AuditMoment is one unusual moment. Entered is absent for a reader who does not read the connections, Gives and Then when
// nothing followed.
type AuditMoment struct {
	From        int64        `json:"from"`
	To          int64        `json:"to"`
	Actor       string       `json:"actor"`
	New         bool         `json:"new"`
	Refused     int          `json:"refused"`
	RefusedFrom *int64       `json:"refused_from,omitempty"`
	Entered     *MomentEntry `json:"entered,omitempty"`
	Gives       *MomentGive  `json:"gives,omitempty"`
	Then        *MomentThen  `json:"then,omitempty"`
	Links       []MomentLink `json:"links"`
	Others      int          `json:"others"` // the other moments of the period
}

// MomentEntry is the connection; Rescue says that it was by the rescue account.
type MomentEntry struct {
	Entry  int64  `json:"entry"`
	At     int64  `json:"at"`
	IP     string `json:"ip,omitempty"` // absent: not kept
	Rescue bool   `json:"rescue,omitempty"`
}

// MomentGive is the right given.
type MomentGive struct {
	Entry  int64       `json:"entry"`
	At     int64       `json:"at"`
	To     string      `json:"to"`
	By     string      `json:"by"`
	Change *RoleChange `json:"change,omitempty"` // of an account only
}

// RoleSet is the role of an account, and its own roles on clusters.
type RoleSet struct {
	Role     string            `json:"role,omitempty"`
	Clusters map[string]string `json:"clusters,omitempty"`
}

func (r RoleSet) on(cluster string) string { return cmp.Or(r.Clusters[cluster], r.Role) }

// givesRight says whether an entry gave a right: a change of role only when it raised one, which an entry that did not keep
// what was before cannot tell.
func givesRight(e store.AuditEntry) bool {
	if e.Action != "user.role" {
		return slices.Contains(store.AuditRights, e.Action)
	}
	var c RoleChange
	if json.Unmarshal(e.Details, &c) != nil || c.Before == nil {
		return false
	}
	rank := map[string]int{string(auth.RoleReader): 1, string(auth.RoleOperator): 2}
	after := RoleSet{c.Role, c.Clusters}
	up := rank[after.Role] > rank[c.Before.Role]
	for _, roles := range []map[string]string{c.Clusters, c.Before.Clusters} {
		for id := range roles {
			up = up || rank[after.on(id)] > rank[c.Before.on(id)]
		}
	}
	return up
}

// RoleChange is the roles given, and those from before when the entry kept them.
type RoleChange struct {
	Role     string            `json:"role,omitempty"`
	Clusters map[string]string `json:"clusters,omitempty"`
	Before   *RoleSet          `json:"before,omitempty"`
}

// MomentThen is the gesture that followed.
type MomentThen struct {
	Entry   int64  `json:"entry"`
	At      int64  `json:"at"`
	Actor   string `json:"actor"`
	Action  string `json:"action"`
	Target  string `json:"target,omitempty"`
	Cluster string `json:"cluster,omitempty"`
}

// MomentLink links two steps: "entered", "gives", "then".
type MomentLink struct {
	From string `json:"from"`
	To   string `json:"to"`
	Link string `json:"link"`
}

// momentRank orders the moments: the whole chain (refusals, right given, gesture) before refusals and a right, then whatever
// else, the mere arrival of a new account last.
func momentRank(m AuditMoment) int {
	switch {
	case m.Refused > 0 && m.Gives != nil && m.Then != nil:
		return 3
	case m.Refused > 0 && m.Gives != nil:
		return 2
	case m.Refused > 0 || m.Gives != nil:
		return 1
	}
	return 0
}

// auditMoment gives the unusual moment of the entries that ranks first, the newest of them, nil when there is none. isNew says that an account had never
// written anything before the period; Off must be set on the entries outside the usual hours. Without logins (a reader who
// does not read the connections), only the first gesture of a new account makes a moment.
func auditMoment(entries []store.AuditEntry, isNew func(string) bool, logins bool) *AuditMoment {
	entries = slices.Clone(entries)
	slices.SortFunc(entries, func(a, b store.AuditEntry) int { return cmp.Or(cmp.Compare(a.Ts, b.Ts), cmp.Compare(a.ID, b.ID)) })
	refused := map[string][]int64{} // by name without the case, as the local login compares them
	rescue := map[string]bool{}
	seen := map[string]bool{}
	var found []AuditMoment
	for i, e := range entries {
		if store.IsTechnicalActor(e.Actor) {
			continue
		}
		name := strings.ToLower(e.Actor)
		if !logins {
			if !seen[name] && momentGesture(e) && isNew(e.Actor) {
				seen[name] = true
				found = append(found, AuditMoment{From: e.Ts, To: e.Ts, Actor: e.Actor, New: true, Then: momentAct(e), Links: []MomentLink{}})
			}
			continue
		}
		switch e.Action {
		case "login.failure":
			refused[name] = append(refused[name], e.Ts)
		case "login.rescue": // written just before the login that it is part of
			rescue[name] = true
		case "login":
			tries := slices.DeleteFunc(refused[name], func(at int64) bool { return at < e.Ts-momentEnter.Milliseconds() })
			byRescue, fresh := rescue[name], isNew(e.Actor)
			delete(refused, name)
			delete(rescue, name)
			if len(tries) < momentRefusals && (!fresh || seen[name]) {
				seen[name] = true
				continue
			}
			seen[name] = true
			var d struct {
				IP string `json:"ip"`
			}
			_ = json.Unmarshal(e.Details, &d)
			m := AuditMoment{From: e.Ts, To: e.Ts, Actor: e.Actor, New: fresh, Links: []MomentLink{},
				Entered: &MomentEntry{Entry: e.ID, At: e.Ts, IP: d.IP, Rescue: byRescue}}
			if len(tries) >= momentRefusals {
				m.Refused, m.RefusedFrom, m.From = len(tries), &tries[0], tries[0]
			}
			m.follow(entries[i+1:])
			found = append(found, m)
		}
	}
	if len(found) == 0 {
		return nil
	}
	m := found[0]
	for _, other := range found[1:] { // oldest first: the newest of a rank wins
		if momentRank(other) >= momentRank(m) {
			m = other
		}
	}
	m.Others = len(found) - 1
	return &m
}

// follow adds the right given after the entry, then what whoever got it did outside its hours.
func (m *AuditMoment) follow(after []store.AuditEntry) {
	i := slices.IndexFunc(after, func(e store.AuditEntry) bool { return givesRight(e) })
	if i < 0 || after[i].Ts > m.Entered.At+momentGive.Milliseconds() {
		return
	}
	give := after[i]
	m.Gives = &MomentGive{Entry: give.ID, At: give.Ts, To: give.Target, By: give.Actor}
	m.To = give.Ts
	if give.Action == "user.add" || give.Action == "user.role" {
		var c RoleChange
		if json.Unmarshal(give.Details, &c) == nil {
			m.Gives.Change = &c
		}
	}
	link := linkTime
	if strings.EqualFold(give.Actor, m.Actor) {
		link = linkEstablished
	}
	m.Links = append(m.Links, MomentLink{From: "entered", To: "gives", Link: link})
	for _, e := range after[i+1:] {
		if e.Ts > give.Ts+momentThen.Milliseconds() {
			return
		}
		if !strings.EqualFold(e.Actor, give.Target) || e.Off == nil || !*e.Off || !momentGesture(e) {
			continue
		}
		m.Then, m.To = momentAct(e), e.Ts
		link = linkTime
		if opened(give.Action, m.Gives.Change, m.Then.Cluster) {
			link = linkEstablished
		}
		m.Links = append(m.Links, MomentLink{From: "gives", To: "then", Link: link})
		return
	}
}

// opened says whether the roles given are what let their account act on the cluster: operator after, not before.
func opened(action string, c *RoleChange, cluster string) bool {
	if c == nil || (RoleSet{c.Role, c.Clusters}).on(cluster) != "operator" {
		return false
	}
	// A new account had nothing; an older line of a change of role did not keep what it had.
	return action == "user.add" || c.Before != nil && c.Before.on(cluster) != "operator"
}

// momentGesture leaves out the readings, the refusals and the connections.
func momentGesture(e store.AuditEntry) bool {
	nature, _ := store.ClassifyAudit(e.Action, e.Details)
	return nature == store.NatureGesture && !strings.HasPrefix(e.Action, "login")
}

func momentAct(e store.AuditEntry) *MomentThen {
	t := &MomentThen{Entry: e.ID, At: e.Ts, Actor: e.Actor, Action: e.Action, Target: e.Target}
	if cluster, _, ok := store.CutTarget(e.Action, e.Target); ok {
		t.Cluster = cluster
	}
	return t
}

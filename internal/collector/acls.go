package collector

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"koncierge/internal/security"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// The ACLs that change outside Koncierge (the tools of Kafka, another console) are seen by reading them all at the
// pace of the configurations, one request, and comparing them with the reading before (essai B3 of the v17:
// 48 ms for 20 000 ACLs; no other source says who changed them, or even that they changed). An ACL that
// appeared is the event acl_added, one that went acl_removed; `by` says koncierge when an action of
// Koncierge on the ACLs (acl.create, acl.delete) stands in the audit trail and holds that very ACL, outside
// otherwise.
//
// What is not seen: the first reading after a start is the reference, it writes nothing (or every restart would
// flood the journal), so a change made while Koncierge is stopped is not seen; and the ACLs of a cluster that
// refuses the reading (the right Describe on Cluster, no authorizer, an old broker) are not followed, which
// ACLTracking says, without an error nor a problem.

const (
	// aclRetry is how often an account that may not read the ACLs tries again.
	aclRetry = 10 * time.Minute
	// aclEventsMax bounds the events one reading writes, one by ACL: the others are told by one more event
	// of the type, with their count (others). 20 000 ACLs created at once are not 20 000 lines.
	aclEventsMax = 1000
	// aclAuditSlack is how long before the previous reading an entry of the audit trail may stand: the audit
	// entry of an action is written after the ACLs, and a broker takes a moment to show them.
	aclAuditSlack = 5 * time.Second
	// aclAuditPage and aclAuditPages bound the reading of the audit trail for the ACLs: pages of entries, read
	// back to the previous reading and no further than this many (50,000 entries) within auditBudget.
	aclAuditPage  = 1000
	aclAuditPages = 50
)

// aclSettle is how long a change that no audit entry explains waits before it is told outside: the entry of an
// action of Koncierge is written after its ACLs, and a reading may fall between the two.
var aclSettle = 5 * time.Second

// ACLTracking says whether the changes of the ACLs of a cluster are followed.
type ACLTracking struct {
	// State is how the last reading ended: security.StateOK (followed), StateDenied (the account may not
	// describe the cluster), StateNoAuthorizer, StateUnsupported (not followed), "" before the first one.
	// A reading that failed for another reason does not change it.
	State security.State
	// At is the date of the last reading that answered (ms), Count the ACLs it held.
	At    int64
	Count int
}

// Followed says that the changes are seen.
func (t ACLTracking) Followed() bool { return t.State == security.StateOK }

// aclWatch is what the collector remembers of the ACLs.
type aclWatch struct {
	mu sync.Mutex
	// held is the reference: the ACLs of the last reading that was compared; nil while there is none.
	held map[security.ACL]struct{}
	// at is the date the reference was read (ms).
	at    int64
	state ACLTracking
}

// ACLTracking gives how the ACLs are followed.
func (c *Cluster) ACLTracking() ACLTracking {
	c.acl.mu.Lock()
	defer c.acl.mu.Unlock()
	return c.acl.state
}

// aclLoop reads the ACLs at the pace of the configurations once the first capture stands (the journal dates
// its events by the captures), and again after aclRetry when the account may not.
func (c *Cluster) aclLoop(ctx context.Context) {
	for c.Latest().Topology == nil {
		select {
		case <-ctx.Done():
			return
		case <-c.clk.After(time.Second):
		}
	}
	for {
		c.guard(ctx, c.CollectACLs)
		select {
		case <-ctx.Done():
			return
		case <-c.clk.After(c.aclEvery()):
		}
	}
}

// aclEvery is the wait before the next reading: the period at which the configurations are read (the one the
// source works at), or aclRetry when the ACLs may not be read.
func (c *Cluster) aclEvery() time.Duration {
	if s := c.ACLTracking().State; s != "" && s != security.StateOK {
		return aclRetry
	}
	every := c.cfg.Collect.ConfigInterval
	if topo := c.Latest().Topology; topo != nil {
		if every == 0 {
			every = time.Duration(topo.Config.EveryMs) * time.Millisecond
		}
		if every == 0 {
			every = source.ConfigAdvice(len(topo.Topics))
		}
	}
	return max(every, time.Second)
}

// CollectACLs reads the ACLs once, and writes into the journal those that appeared or went since the reading
// before. The first reading is only the reference.
func (c *Cluster) CollectACLs(ctx context.Context) {
	// Another cluster at the address: nothing is asked of it, and no event of its ACLs is written.
	gen, changed := c.begin() // before anything is read: see admit
	if changed {
		return
	}
	w := &c.acl
	at := c.clk.Now().UnixMilli()
	acls, err := c.src.ACLs(ctx)
	if ctx.Err() != nil {
		return
	}
	state := security.StateOf(err)
	if state == security.StateError {
		// A delay, a broker that does not answer: the reference stands, and nothing is told.
		c.log.Debug("the ACLs were not read", "err", err)
		return
	}
	// What was read, the reference, the way of reading it and the events, is kept once the id is confirmed after the reading.
	if ok, _ := c.admit(ctx, gen); !ok {
		return
	}
	w.mu.Lock()
	if state != security.StateOK {
		// Not followed, and what was held is no reference any more: when the right comes back, the ACLs
		// that stand then are read as the first reading is.
		w.held, w.state = nil, ACLTracking{State: state, At: at}
		w.mu.Unlock()
		return
	}
	cur := make(map[security.ACL]struct{}, len(acls))
	for _, a := range acls {
		cur[a] = struct{}{}
	}
	held, since := w.held, w.at
	w.state = ACLTracking{State: security.StateOK, At: at, Count: len(cur)}
	if held == nil {
		w.held, w.at = cur, at
		w.mu.Unlock()
		return
	}
	w.mu.Unlock()

	var added, removed []security.ACL
	for a := range cur {
		if _, ok := held[a]; !ok {
			added = append(added, a)
		}
	}
	for a := range held {
		if _, ok := cur[a]; !ok {
			removed = append(removed, a)
		}
	}
	if len(added)+len(removed) > 0 && !c.journalACLs(ctx, added, removed, since) {
		return // the reference stands: the next reading tells them again
	}
	w.mu.Lock()
	w.held, w.at = cur, at
	w.mu.Unlock()
}

// aclAuthor is the entry of the audit trail that wrote an ACL.
type aclAuthor struct {
	id    int64
	actor string
}

// aclEvent is one event to write: an ACL, or the count of those that the bound left out.
type aclEvent struct {
	typ, subject string
	by           string
	details      map[string]any
}

// journalACLs writes the events of the ACLs that appeared and went since the reference, read at since (ms),
// and tells whether they are all written.
func (c *Cluster) journalACLs(ctx context.Context, added, removed []security.ACL, since int64) bool {
	sortACLs(added)
	sortACLs(removed)
	c.rw.mu.Lock()
	audits := c.rw.audits
	c.rw.mu.Unlock()

	created, deleted := c.aclAuthors(ctx, audits, since)
	if audits != nil && (unexplained(added, created) || unexplained(removed, deleted)) {
		// The entry of an action is written after its ACLs: the reading may have come between the two.
		select {
		case <-ctx.Done():
			return false
		case <-c.clk.After(aclSettle):
		}
		created, deleted = c.aclAuthors(ctx, audits, since)
	}

	budget := aclEventsMax
	var events []aclEvent
	for _, part := range []struct {
		typ     string
		acls    []security.ACL
		authors map[security.ACL]aclAuthor
	}{{store.EvACLAdded, added, created}, {store.EvACLRemoved, removed, deleted}} {
		listed := part.acls[:min(len(part.acls), budget)]
		budget -= len(listed)
		for _, a := range listed {
			events = append(events, aclEventOf(part.typ, a, part.authors))
		}
		if others := part.acls[len(listed):]; len(others) > 0 {
			events = append(events, aclOthers(part.typ, others, part.authors))
		}
	}
	// One transaction: a write that fails keeps the reference, and the next reading tells them all again, so
	// none of them may be written by then.
	batch := make([]store.NewEvent, 0, len(events))
	for _, e := range events {
		sev := store.SevWarn
		if e.by == store.RewoundByKoncierge {
			sev = store.SevInfo
		}
		batch = append(batch, store.NewEvent{Type: e.typ, Severity: sev, Subject: e.subject, Details: e.details})
	}
	written, err := c.hist.RecordEvents(ctx, since, batch)
	if err != nil {
		if ctx.Err() == nil && !errors.Is(err, store.ErrSuspended) {
			c.log.Error("the ACL events were not written", "err", err)
		}
		return false
	}
	return written // false: no capture yet to date them by
}

func sortACLs(l []security.ACL) {
	slices.SortFunc(l, func(a, b security.ACL) int {
		return cmp.Or(
			cmp.Compare(a.ResourceType, b.ResourceType), strings.Compare(a.Name, b.Name), cmp.Compare(a.Pattern, b.Pattern),
			strings.Compare(a.Principal, b.Principal), strings.Compare(a.Host, b.Host),
			cmp.Compare(a.Operation, b.Operation), cmp.Compare(a.Permission, b.Permission))
	})
}

func unexplained(acls []security.ACL, authors map[security.ACL]aclAuthor) bool {
	for _, a := range acls {
		if _, ok := authors[a]; !ok {
			return true
		}
	}
	return false
}

// aclSubject is what an ACL is about: the topic or the group it protects, else the principal.
func aclSubject(a security.ACL) string {
	if a.ResourceType == security.Topic || a.ResourceType == security.Group {
		return a.Name
	}
	return a.Principal
}

func aclEventOf(typ string, a security.ACL, authors map[security.ACL]aclAuthor) aclEvent {
	by := store.RewoundOutside
	d := map[string]any{
		"principal": a.Principal, "permission": string(a.Permission), "operation": string(a.Operation),
		"resource_type": string(a.ResourceType), "resource_name": a.Name, "pattern": string(a.Pattern), "host": a.Host,
	}
	if au, ok := authors[a]; ok {
		by = store.RewoundByKoncierge
		d["audit_id"] = au.id
		if au.actor != "" {
			d["actor"] = au.actor
		}
	}
	d["by"] = by
	return aclEvent{typ: typ, subject: aclSubject(a), by: by, details: d}
}

// aclOthers is the event of the ACLs that the bound left out: their count, and who made them when it is the
// same for all.
func aclOthers(typ string, others []security.ACL, authors map[security.ACL]aclAuthor) aclEvent {
	d := map[string]any{"others": len(others)}
	e := aclEvent{typ: typ, subject: security.ClusterName, details: d}
	known := 0
	for _, a := range others {
		if _, ok := authors[a]; ok {
			known++
		}
	}
	switch known {
	case len(others):
		e.by = store.RewoundByKoncierge
	case 0:
		e.by = store.RewoundOutside
	}
	if e.by != "" {
		d["by"] = e.by
	}
	return e
}

// aclAuthors reads from the audit trail the ACLs that Koncierge created and deleted since the reference (since,
// ms): the bindings of the entries of acl.create and acl.delete, failed or not, that stand after it, the newest
// entry first.
func (c *Cluster) aclAuthors(ctx context.Context, audits AuditReader, since int64) (created, deleted map[security.ACL]aclAuthor) {
	if audits == nil {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(ctx, auditBudget)
	defer cancel()
	lo := since - aclAuditSlack.Milliseconds()
	created, deleted = map[security.ACL]aclAuthor{}, map[security.ACL]aclAuthor{}
	// The trail is read back in time to the previous reading, page after page: a count of entries would be
	// pushed out by the other actions of the cluster and by every alert sent, which the trail holds too.
	before := int64(0)
	for pages := 0; pages < aclAuditPages; pages++ {
		entries, err := audits.AuditsOf(ctx, c.cfg.ID+"/", aclAuditPage, before)
		if err != nil {
			if !errors.Is(err, context.Canceled) {
				c.log.Warn("the audit trail was not read for the ACLs", "err", err)
			}
			return created, deleted // what was read stands
		}
		for _, e := range entries { // the newest first
			if e.Ts < lo {
				return created, deleted
			}
			var into map[security.ACL]aclAuthor
			switch e.Action {
			// An action that failed part of the way has written the ACLs that went through, and lists all it meant to.
			case "action.acl.create", "action.failed.acl.create":
				into = created
			case "action.acl.delete", "action.failed.acl.delete":
				into = deleted
			default:
				continue
			}
			var d struct {
				After struct {
					Bindings []security.ACL `json:"bindings"`
				} `json:"after"`
			}
			if json.Unmarshal(e.Details, &d) != nil {
				continue
			}
			for _, a := range d.After.Bindings {
				if _, ok := into[a]; !ok {
					into[a] = aclAuthor{id: e.ID, actor: e.Actor}
				}
			}
		}
		if len(entries) < aclAuditPage {
			break
		}
		before = entries[len(entries)-1].ID
	}
	return created, deleted
}

// ACLsHeld gives the ACLs of the last reading that was compared (the reference), nil while there is none or when they are not followed.
func (c *Cluster) ACLsHeld() []security.ACL {
	c.acl.mu.Lock()
	defer c.acl.mu.Unlock()
	out := make([]security.ACL, 0, len(c.acl.held))
	for a := range c.acl.held {
		out = append(out, a)
	}
	return out
}

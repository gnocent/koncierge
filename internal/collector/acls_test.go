package collector

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"
	"github.com/twmb/franz-go/pkg/sasl/scram"

	"koncierge/internal/clock"
	"koncierge/internal/config"
	"koncierge/internal/security"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

func aclOf(t security.ResourceType, name, principal string, op security.Operation, perm security.Permission) security.ACL {
	return security.ACL{ResourceType: t, Pattern: security.Literal, Name: name, Principal: principal, Host: "*", Operation: op, Permission: perm}
}

// aclSim gives the ACLs that the test says over the simulator, or the error it says.
type aclSim struct {
	source.Source
	mu   sync.Mutex
	acls []security.ACL
	err  error
}

func (s *aclSim) set(acls []security.ACL, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.acls, s.err = acls, err
}

func (s *aclSim) ACLs(context.Context) ([]security.ACL, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]security.ACL(nil), s.acls...), s.err
}

type aclRig struct {
	*rig
	src *aclSim
	st  *store.Store
}

// newACLRig is a collector over the simulator whose ACLs are the ones the test says, with the audit trail, and a
// first capture (the journal dates its events by the captures). Nothing waits for an audit entry.
func newACLRig(t *testing.T, acls ...security.ACL) *aclRig {
	t.Helper()
	was := aclSettle
	aclSettle = 0
	t.Cleanup(func() { aclSettle = was })
	r := newRig(t)
	src := &aclSim{Source: r.sim, acls: acls}
	r.coll = New(r.cfg, src, r.hist, Options{Clock: r.clk})
	st, err := store.Open(r.ctx, t.TempDir(), r.clk)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	r.coll.SetAudits(st)
	r.capture()
	return &aclRig{rig: r, src: src, st: st}
}

// aclRead is a reading of the ACLs, then a capture 30 s later that dates what it wrote.
func (r *aclRig) read() {
	r.t.Helper()
	r.coll.CollectACLs(r.ctx)
	r.capture()
}

// aclEvents are the events of the ACLs of the journal, oldest first.
func (r *rig) aclEvents() []store.Event {
	r.t.Helper()
	evs, _, err := r.hist.Events(r.ctx, start.UnixMilli()-1, r.clk.Now().UnixMilli()+1000, []string{store.EvACLAdded, store.EvACLRemoved}, 5000, nil)
	if err != nil {
		r.t.Fatal(err)
	}
	for i, j := 0, len(evs)-1; i < j; i, j = i+1, j-1 {
		evs[i], evs[j] = evs[j], evs[i]
	}
	return evs
}

func detailsOfACL(t *testing.T, e store.Event) map[string]any {
	t.Helper()
	var d map[string]any
	if err := json.Unmarshal(e.Details, &d); err != nil {
		t.Fatal(err)
	}
	return d
}

// auditACLs writes the audit entry of an action of Koncierge on the ACLs.
func (r *aclRig) auditACLs(actor, action string, acls ...security.ACL) {
	r.t.Helper()
	body := map[string]any{"after": map[string]any{"bindings": acls}}
	if err := r.st.Audit(r.ctx, actor, action, "demo/"+acls[0].Principal, body); err != nil {
		r.t.Fatal(err)
	}
}

var (
	aclRead   = aclOf(security.Topic, "prod.paiements.ordres-v2", "User:appli-a", security.Read, security.Allow)
	aclWrite  = aclOf(security.Topic, "prod.logistique.colis-v1", "User:batch-nuit", security.Write, security.Allow)
	aclMember = aclOf(security.Group, "billing", "User:appli-a", security.Read, security.Deny)
	aclAdmin  = aclOf(security.Cluster, security.ClusterName, "User:ops", security.Alter, security.Allow)
)

// The first reading is the reference: the ACLs that are there are not news, and a restart makes a first reading
// again. An ACL added then another removed outside Koncierge are two events, of the object and the details they
// say.
func TestACLsAddedAndRemovedOutsideAreTwoEvents(t *testing.T) {
	r := newACLRig(t, aclWrite, aclMember)
	r.read()
	if got := r.aclEvents(); len(got) != 0 {
		t.Fatalf("the first reading wrote: %+v", got)
	}
	if s := r.coll.ACLTracking(); !s.Followed() || s.Count != 2 {
		t.Errorf("tracking: %+v", s)
	}

	r.src.set([]security.ACL{aclWrite, aclMember, aclRead}, nil)
	r.read()
	r.src.set([]security.ACL{aclMember, aclRead}, nil)
	r.read()
	got := r.aclEvents()
	if len(got) != 2 || got[0].Type != store.EvACLAdded || got[1].Type != store.EvACLRemoved {
		t.Fatalf("events: %+v", got)
	}
	if got[0].Subject != "prod.paiements.ordres-v2" || got[1].Subject != "prod.logistique.colis-v1" || got[0].Severity != store.SevWarn {
		t.Errorf("subjects or severity: %+v", got)
	}
	d := detailsOfACL(t, got[0])
	want := map[string]any{"principal": "User:appli-a", "permission": "allow", "operation": "Read", "resource_type": "topic",
		"resource_name": "prod.paiements.ordres-v2", "pattern": "literal", "host": "*", "by": "outside"}
	for k, v := range want {
		if d[k] != v {
			t.Errorf("details %s = %v, want %v (%v)", k, d[k], v, d)
		}
	}
	if _, ok := d["audit_id"]; ok {
		t.Errorf("an author for what no one wrote: %v", d)
	}
	if d := detailsOfACL(t, got[1]); d["by"] != "outside" || d["principal"] != "User:batch-nuit" || d["operation"] != "Write" {
		t.Errorf("the removal: %v", d)
	}
	// The object of an ACL that is neither of a topic nor of a group is its principal.
	r.src.set([]security.ACL{aclMember, aclRead, aclAdmin}, nil)
	r.read()
	if got := r.aclEvents(); len(got) != 3 || got[2].Subject != "User:ops" {
		t.Errorf("an ACL of the cluster: %+v", got)
	}
}

// An ACL that the audit trail holds, written by an action of Koncierge, is by Koncierge, with the entry and the
// actor, an action that failed part of the way included (its ACLs that appeared are its own: v17 I3, it said
// outside before). Another ACL, an entry before the reading that came before or the other action (a creation does
// not explain a removal) are no proof.
func TestAnACLOfAnActionOfKonciergeIsByKoncierge(t *testing.T) {
	r := newACLRig(t, aclMember)
	r.read()
	// The action: its ACLs, then its entry.
	r.src.set([]security.ACL{aclMember, aclRead, aclWrite}, nil)
	r.auditACLs("alice", "action.acl.create", aclRead)
	r.auditACLs("alice", "action.failed.acl.create", aclWrite)
	r.read()
	got := r.aclEvents()
	if len(got) != 2 {
		t.Fatalf("events: %+v", got)
	}
	by := map[string]map[string]any{}
	for _, e := range got {
		by[e.Subject] = detailsOfACL(t, e)
	}
	if d := by[aclRead.Name]; d["by"] != "koncierge" || d["actor"] != "alice" || d["audit_id"] == nil {
		t.Errorf("the ACL of the action: %v", d)
	}
	if d := by[aclWrite.Name]; d["by"] != "koncierge" || d["audit_id"] == nil {
		t.Errorf("the ACL of an action that failed: %v", d)
	}
	for _, e := range got {
		if sev := map[string]string{aclRead.Name: store.SevInfo, aclWrite.Name: store.SevInfo}[e.Subject]; e.Severity != sev {
			t.Errorf("%s: severity %s, want %s", e.Subject, e.Severity, sev)
		}
	}

	// Its deletion, by the action of deletion: by Koncierge. The same ACL, deleted again outside after
	// the creation of the action, is not explained by the creation.
	r.src.set([]security.ACL{aclMember, aclWrite}, nil)
	r.auditACLs("bob", "action.acl.delete", aclRead)
	r.read()
	r.src.set([]security.ACL{aclMember}, nil)
	r.auditACLs("bob", "action.acl.create", aclWrite) // a creation does not say a removal
	r.read()
	got = r.aclEvents()
	if len(got) != 4 || detailsOfACL(t, got[2])["by"] != "koncierge" || detailsOfACL(t, got[2])["actor"] != "bob" || detailsOfACL(t, got[3])["by"] != "outside" {
		t.Errorf("deletions: %+v", got[2:])
	}
}

// An entry that stands before the previous reading is not the author of what appeared since.
func TestAnOldAuditEntryIsNoProof(t *testing.T) {
	r := newACLRig(t)
	r.auditACLs("alice", "action.acl.create", aclRead)
	r.clk.Advance(10 * time.Minute)
	r.read() // the reference, without it
	r.src.set([]security.ACL{aclRead}, nil)
	r.read()
	got := r.aclEvents()
	if len(got) != 1 || detailsOfACL(t, got[0])["by"] != "outside" {
		t.Errorf("events: %+v", got)
	}
}

// lateAudits is an audit trail whose entries come in after the first time it is read: the entry of an action is written
// after its ACLs, and the reading that saw them may come in between.
type lateAudits struct {
	AuditReader
	mu    sync.Mutex
	calls int
}

func (l *lateAudits) AuditsOf(ctx context.Context, target string, limit int, before int64) ([]store.AuditEntry, error) {
	l.mu.Lock()
	l.calls++
	first := l.calls == 1
	l.mu.Unlock()
	if first {
		return nil, nil
	}
	return l.AuditReader.AuditsOf(ctx, target, limit, before)
}

// An action of Koncierge whose entry is written after the reading that saw its ACLs is told by Koncierge, not
// outside: the reading that finds a change that no entry explains waits a moment and reads the trail once more.
func TestAnEntryWrittenAfterTheReadingIsStillFound(t *testing.T) {
	r := newACLRig(t)
	late := &lateAudits{AuditReader: r.st}
	r.coll.SetAudits(late)
	r.read()
	r.src.set([]security.ACL{aclRead}, nil)
	r.auditACLs("alice", "action.acl.create", aclRead)
	r.read()
	got := r.aclEvents()
	if len(got) != 1 || detailsOfACL(t, got[0])["by"] != "koncierge" {
		t.Errorf("events: %+v", got)
	}
	if late.calls != 2 {
		t.Errorf("the trail was read %d times for the change", late.calls)
	}
}

// A restart reads again: the ACLs that were there are the reference of the new run, and what changed while Koncierge
// was stopped is not told.
func TestARestartTellsNothingOfTheACLsThatWereThere(t *testing.T) {
	r := newACLRig(t, aclRead, aclWrite)
	r.read()
	r.src.set([]security.ACL{aclRead, aclWrite, aclMember}, nil) // while stopped
	r.coll = New(r.cfg, r.src, r.hist, Options{Clock: r.clk})
	r.read()
	if got := r.aclEvents(); len(got) != 0 {
		t.Fatalf("a restart wrote: %+v", got)
	}
	r.src.set([]security.ACL{aclRead, aclWrite, aclMember, aclAdmin}, nil)
	r.read()
	if got := r.aclEvents(); len(got) != 1 || got[0].Subject != "User:ops" {
		t.Errorf("after the restart: %+v", got)
	}
}

// A right that is missing, no authorizer, an old broker: not followed, said by the state, and no error, no event, no
// problem; aclRead again after ten minutes, and what is there when the right comes back is a reference.
func TestACLsOfAnAccountThatMayNotReadThemAreNotFollowed(t *testing.T) {
	for name, tc := range map[string]struct {
		err   error
		state security.State
	}{
		"right missing": {fmt.Errorf("describe ACLs: %w (CLUSTER_AUTHORIZATION_FAILED)", security.ErrDenied), security.StateDenied},
		"no authorizer": {fmt.Errorf("describe ACLs: %w (SECURITY_DISABLED)", security.ErrNoAuthorizer), security.StateNoAuthorizer},
		"old broker":    {fmt.Errorf("describe ACLs: %w", security.ErrUnsupported), security.StateUnsupported},
	} {
		t.Run(name, func(t *testing.T) {
			r := newACLRig(t, aclRead)
			r.read()
			if r.coll.aclEvery() != r.coll.aclEvery() || r.coll.aclEvery() == aclRetry {
				t.Fatalf("pace of a followed cluster: %v", r.coll.aclEvery())
			}
			r.src.set(nil, tc.err)
			r.read()
			if s := r.coll.ACLTracking(); s.State != tc.state || s.Followed() {
				t.Errorf("tracking: %+v", s)
			}
			if r.coll.aclEvery() != aclRetry {
				t.Errorf("retry after %v", r.coll.aclEvery())
			}
			if h := r.coll.Health(); h.TopologyError != "" || len(h.OffsetsErrors) != 0 {
				t.Errorf("an error of the collection: %+v", h)
			}
			if got := r.aclEvents(); len(got) != 0 {
				t.Errorf("events: %+v", got)
			}
			// The right comes back, with an ACL that appeared meanwhile: a reference, not an event.
			r.src.set([]security.ACL{aclRead, aclWrite}, nil)
			r.read()
			if s := r.coll.ACLTracking(); !s.Followed() || s.Count != 2 {
				t.Errorf("tracking after: %+v", s)
			}
			if got := r.aclEvents(); len(got) != 0 {
				t.Errorf("events after the right came back: %+v", got)
			}
		})
	}
}

// A reading that fails for another reason (a delay) keeps the reference and tells nothing; the next one tells what changed.
func TestACLsNotReadForAMomentKeepTheReference(t *testing.T) {
	r := newACLRig(t, aclRead)
	r.read()
	r.src.set(nil, context.DeadlineExceeded)
	r.read()
	if s := r.coll.ACLTracking(); !s.Followed() || s.Count != 1 {
		t.Errorf("tracking: %+v", s)
	}
	if got := r.aclEvents(); len(got) != 0 {
		t.Fatalf("a delay wrote: %+v", got)
	}
	r.src.set([]security.ACL{aclRead, aclWrite}, nil)
	r.read()
	if got := r.aclEvents(); len(got) != 1 || got[0].Type != store.EvACLAdded {
		t.Errorf("events: %+v", got)
	}
}

func manyACLs(n int, principal string) []security.ACL {
	out := make([]security.ACL, n)
	for i := range out {
		out[i] = aclOf(security.Topic, fmt.Sprintf("bulk.%05d", i), principal, security.Read, security.Allow)
	}
	return out
}

// A burst is bound: 1 000 events, then one that carries the count of the others.
func TestABurstOfACLsIsBoundAndSummed(t *testing.T) {
	r := newACLRig(t, aclRead)
	r.read()
	r.src.set(append(manyACLs(1200, "User:bulk"), aclRead), nil)
	r.read()
	got := r.aclEvents()
	if len(got) != aclEventsMax+1 {
		t.Fatalf("%d events", len(got))
	}
	for _, e := range got {
		if e.Type != store.EvACLAdded {
			t.Fatalf("event: %+v", e)
		}
	}
	rest := detailsOfACL(t, got[len(got)-1])
	if rest["others"] != float64(200) || rest["by"] != "outside" || rest["principal"] != nil {
		t.Errorf("the summary: %v", rest)
	}
	if first := detailsOfACL(t, got[0]); first["others"] != nil || first["principal"] != "User:bulk" {
		t.Errorf("an event of the burst: %v", first)
	}
	// All of them are told once: the next reading finds nothing new, and the removal of the whole is bound too.
	r.read()
	if n := len(r.aclEvents()); n != aclEventsMax+1 {
		t.Errorf("%d events after another reading", n)
	}
	r.src.set([]security.ACL{aclRead}, nil)
	r.read()
	var added, removed, summed int
	for _, e := range r.aclEvents() {
		switch {
		case e.Type == store.EvACLAdded:
			added++
		case detailsOfACL(t, e)["others"] != nil:
			summed++
		default:
			removed++
		}
	}
	if added != aclEventsMax+1 || removed != aclEventsMax || summed != 1 {
		t.Errorf("added %d, removed %d, summed %d", added, removed, summed)
	}
}

// Read and compared: 20 000 ACLs, and a change among them, well inside half a second on this machine.
func TestTwentyThousandACLsAreComparedFast(t *testing.T) {
	if testing.Short() {
		t.Skip("long")
	}
	r := newACLRig(t)
	acls := manyACLs(20_000, "User:bulk")
	r.src.set(acls, nil)
	r.coll.CollectACLs(r.ctx) // the reference
	r.src.set(append(acls[1:len(acls):len(acls)], aclRead), nil)
	began := time.Now()
	r.coll.CollectACLs(r.ctx)
	took := time.Since(began)
	if got := r.aclEvents(); len(got) != 2 {
		t.Fatalf("events: %d", len(got))
	}
	if took > 500*time.Millisecond {
		t.Errorf("the comparison of 20 000 ACLs took %v", took)
	}
	t.Logf("20 000 ACLs compared and written in %v", took)
}

// The same over a broker that holds them: the reading of 20 000 ACLs by the request, and the comparison.
func TestTwentyThousandACLsAreReadFromABrokerFast(t *testing.T) {
	if testing.Short() {
		t.Skip("long")
	}
	if raceDetector {
		// Measured (v19): the fake broker checks each ACL it is given against all those it holds, and under the race
		// detector the request that creates the 20 000 times out after 30 s, before anything is read.
		t.Skip("the fake broker cannot be given 20 000 ACLs under the race detector: the reading is never reached")
	}
	f := newFakeACLs(t, "root")
	ctx := context.Background()
	f.capture(t)
	f.create(t, manyACLs(20_000, "User:bulk")...)
	f.c.CollectACLs(ctx) // the reference
	if s := f.c.ACLTracking(); s.Count != 20_000 {
		t.Fatalf("tracking: %+v", s)
	}
	f.create(t, aclRead)
	f.remove(t, manyACLs(1, "User:bulk")[0])
	began := time.Now()
	f.c.CollectACLs(ctx)
	took := time.Since(began)
	if got := f.events(t); len(got) != 2 {
		t.Fatalf("events: %d", len(got))
	}
	if took > 500*time.Millisecond {
		t.Errorf("the reading and the comparison of 20 000 ACLs took %v", took)
	}
	t.Logf("20 000 ACLs read, compared and written in %v", took)
}

// What a pace says: the period of the configurations that the source works at, or the one configured.
func TestACLsAreReadAtThePaceOfTheConfigurations(t *testing.T) {
	r := newACLRig(t, aclRead)
	r.read()
	if every := r.coll.aclEvery(); every != 30*time.Second {
		t.Errorf("the pace of the simulator: %v", every)
	}
	r.coll.cfg.Collect.ConfigInterval = 2 * time.Minute
	if every := r.coll.aclEvery(); every != 2*time.Minute {
		t.Errorf("the pace configured: %v", every)
	}
}

// --- over a broker that checks the ACLs ---

// fakeACLs is a collector over a fake broker that checks ACLs, signed in as the account given, with the
// captures of the simulator... of the broker itself, and the audit trail.
type fakeACLs struct {
	c    *Cluster
	fc   *kfake.Cluster
	root *kgo.Client
	st   *store.Store
}

func newFakeACLs(t *testing.T, as string, opts ...kfake.Opt) *fakeACLs {
	t.Helper()
	was := aclSettle
	aclSettle = 0
	t.Cleanup(func() { aclSettle = was })
	fc := newFake(t, append([]kfake.Opt{kfake.NumBrokers(1), kfake.SeedTopics(2, "t"), kfake.EnableSASL(), kfake.EnableACLs(),
		kfake.Superuser("SCRAM-SHA-256", "root", "root")}, opts...)...)
	c, _ := onFake(t, fc, func(cfg *config.Cluster) {
		cfg.SASL = config.SASL{Mechanism: "SCRAM-SHA-256", Username: as, Password: as}
	})
	root, err := kgo.NewClient(kgo.SeedBrokers(fc.ListenAddrs()...), kgo.SASL(scram.Auth{User: "root", Pass: "root"}.AsSha256Mechanism()), kgo.DisableIdempotentWrite())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(root.Close)
	st, err := store.Open(context.Background(), t.TempDir(), clock.Real{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	c.SetAudits(st)
	return &fakeACLs{c: c, fc: fc, root: root, st: st}
}

// capture is a reading of the topology, from a source that may describe it: the journal dates by it.
func (f *fakeACLs) capture(t *testing.T) {
	t.Helper()
	f.c.CollectTopology(context.Background())
	time.Sleep(2 * time.Millisecond) // a capture is dated by the clock: the next one stands after
}

func (f *fakeACLs) events(t *testing.T) []store.Event {
	t.Helper()
	evs, _, err := f.c.hist.Events(context.Background(), 0, time.Now().UnixMilli()+1000, []string{store.EvACLAdded, store.EvACLRemoved}, 5000, nil)
	if err != nil {
		t.Fatal(err)
	}
	for i, j := 0, len(evs)-1; i < j; i, j = i+1, j-1 {
		evs[i], evs[j] = evs[j], evs[i]
	}
	return evs
}

func (f *fakeACLs) create(t *testing.T, acls ...security.ACL) {
	t.Helper()
	req := kmsg.NewPtrCreateACLsRequest()
	for _, a := range acls {
		c := kmsg.NewCreateACLsRequestCreation()
		c.ResourceType, _ = kmsg.ParseACLResourceType(string(a.ResourceType))
		c.ResourcePatternType, _ = kmsg.ParseACLResourcePatternType(string(a.Pattern))
		c.Operation, _ = kmsg.ParseACLOperation(string(a.Operation))
		c.PermissionType, _ = kmsg.ParseACLPermissionType(string(a.Permission))
		c.ResourceName, c.Principal, c.Host = a.Name, a.Principal, a.Host
		req.Creations = append(req.Creations, c)
	}
	resp, err := req.RequestWith(context.Background(), f.root)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range resp.Results {
		if r.ErrorCode != 0 {
			t.Fatalf("create ACLs: %v", kerr.ErrorForCode(r.ErrorCode))
		}
	}
}

func (f *fakeACLs) remove(t *testing.T, a security.ACL) {
	t.Helper()
	req := kmsg.NewPtrDeleteACLsRequest()
	d := kmsg.NewDeleteACLsRequestFilter()
	d.ResourceType, _ = kmsg.ParseACLResourceType(string(a.ResourceType))
	d.ResourcePatternType, _ = kmsg.ParseACLResourcePatternType(string(a.Pattern))
	d.Operation, _ = kmsg.ParseACLOperation(string(a.Operation))
	d.PermissionType, _ = kmsg.ParseACLPermissionType(string(a.Permission))
	d.ResourceName, d.Principal, d.Host = &a.Name, &a.Principal, &a.Host
	req.Filters = append(req.Filters, d)
	if _, err := req.RequestWith(context.Background(), f.root); err != nil {
		t.Fatal(err)
	}
}

// Over a broker that checks the ACLs: an ACL created then removed by someone else is two events, each by outside
// with the details that the broker gave; one that Koncierge created, by Koncierge.
func TestACLsAreFollowedOnABrokerThatChecksThem(t *testing.T) {
	f := newFakeACLs(t, "root")
	ctx := context.Background()
	f.capture(t)
	f.c.CollectACLs(ctx)
	f.create(t, aclRead)
	f.capture(t)
	f.c.CollectACLs(ctx)
	f.remove(t, aclRead)
	f.capture(t)
	f.c.CollectACLs(ctx)
	got := f.events(t)
	if len(got) != 2 || got[0].Type != store.EvACLAdded || got[1].Type != store.EvACLRemoved || got[0].Subject != aclRead.Name {
		t.Fatalf("events: %+v", got)
	}
	for _, e := range got {
		d := detailsOfACL(t, e)
		if d["by"] != "outside" || d["principal"] != "User:appli-a" || d["operation"] != "Read" || d["permission"] != "allow" || d["resource_type"] != "topic" || d["pattern"] != "literal" || d["host"] != "*" {
			t.Errorf("details: %v", d)
		}
	}

	f.create(t, aclWrite)
	if err := f.st.Audit(ctx, "alice", "action.acl.create", f.c.cfg.ID+"/User:batch-nuit", map[string]any{"after": map[string]any{"bindings": []security.ACL{aclWrite}}}); err != nil {
		t.Fatal(err)
	}
	f.capture(t)
	f.c.CollectACLs(ctx)
	got = f.events(t)
	if len(got) != 3 || detailsOfACL(t, got[2])["by"] != "koncierge" || detailsOfACL(t, got[2])["actor"] != "alice" {
		t.Errorf("by Koncierge: %+v", got)
	}
}

// Without the right Describe on Cluster the broker answers CLUSTER_AUTHORIZATION_FAILED: not followed, no error of
// the collection, nothing written.
func TestACLsWithoutTheRightToDescribeTheClusterAreNotFollowed(t *testing.T) {
	topics := func(op kmsg.ACLOperation) kfake.ACL {
		return kfake.ACL{Resource: kmsg.ACLResourceTypeTopic, Name: "*", Pattern: kmsg.ACLResourcePatternTypeLiteral, Operation: op, Allow: true}
	}
	f := newFakeACLs(t, "watch", kfake.User("SCRAM-SHA-256", "watch", "watch", topics(kmsg.ACLOperationDescribe), topics(kmsg.ACLOperationDescribeConfigs)))
	f.capture(t)
	ctx := context.Background()
	f.c.CollectACLs(ctx)
	f.create(t, aclRead)
	f.capture(t)
	f.c.CollectACLs(ctx)
	s := f.c.ACLTracking()
	if s.State != security.StateDenied || s.Followed() {
		t.Errorf("tracking: %+v", s)
	}
	if h := f.c.Health(); !h.LastTopologyOK || h.TopologyError != "" {
		t.Errorf("an error of the collection: %+v", h)
	}
	if got := f.events(t); len(got) != 0 {
		t.Errorf("events: %+v", got)
	}
	if every := f.c.aclEvery(); every != aclRetry {
		t.Errorf("retry after %v", every)
	}
	var denied bool
	if _, err := f.c.src.ACLs(ctx); err != nil {
		denied = errors.Is(err, security.ErrDenied) && strings.Contains(err.Error(), "CLUSTER_AUTHORIZATION_FAILED")
	}
	if !denied {
		t.Errorf("the source did not say the right is missing")
	}
}

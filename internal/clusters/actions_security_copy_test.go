package clusters

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kmsg"

	"koncierge/internal/security"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// The source of the copies of these tests, as its ACLs and the ones of the drawing of the mockup: a
// read and a write, a denial, and a right of a group that holds for one machine.
var (
	copyRead  = aclOf(security.Topic, security.Literal, "orders", "User:contractor", security.Read, security.Allow)
	copyWrite = aclOf(security.Topic, security.Literal, "orders", "User:contractor", security.Write, security.Allow)
	copyDeny  = aclOf(security.Topic, security.Literal, "audit.v1", "User:contractor", security.Read, security.Deny)
	copyGroup = security.ACL{ResourceType: security.Group, Pattern: security.Prefixed, Name: "batch-", Principal: "User:contractor", Host: "10.1.2.3", Operation: security.Read, Permission: security.Allow}
)

// inNameOf is an ACL of the source, given to another account.
func inNameOf(a security.ACL, principal string) security.ACL {
	a.Principal = principal
	return a
}

func kfakeACL(rt kmsg.ACLResourceType, name string, pattern kmsg.ACLResourcePatternType, op kmsg.ACLOperation, allow bool, host string) kfake.ACL {
	return kfake.ACL{Resource: rt, Name: name, Pattern: pattern, Operation: op, Allow: allow, Host: host}
}

// copyRig is a cluster that Koncierge reads as kon (all rights on topics and groups), with the
// account contractor (the four ACLs above), the account p (a read of the topics audit.*, and the
// write on orders that the source has too) and the topics orders and audit.v1.
func copyRig(t *testing.T, opts ...kfake.Opt) *rig {
	t.Helper()
	lit, pre := kmsg.ACLResourcePatternTypeLiteral, kmsg.ACLResourcePatternTypePrefixed
	topic, group := kmsg.ACLResourceTypeTopic, kmsg.ACLResourceTypeGroup
	r, _ := secureRig(t, "kon", append([]kfake.Opt{
		kfake.SeedTopics(1, "orders", "audit.v1"),
		kfake.User("SCRAM-SHA-256", "kon", "kon",
			kfakeACL(kmsg.ACLResourceTypeCluster, security.ClusterName, lit, kmsg.ACLOperationAll, true, ""),
			kfakeACL(topic, "*", lit, kmsg.ACLOperationAll, true, ""),
			kfakeACL(group, "*", lit, kmsg.ACLOperationAll, true, "")),
		kfake.User("SCRAM-SHA-256", "contractor", "c",
			kfakeACL(topic, "orders", lit, kmsg.ACLOperationRead, true, ""),
			kfakeACL(topic, "orders", lit, kmsg.ACLOperationWrite, true, ""),
			kfakeACL(topic, "audit.v1", lit, kmsg.ACLOperationRead, false, ""),
			kfakeACL(group, "batch-", pre, kmsg.ACLOperationRead, true, "10.1.2.3")),
		kfake.User("SCRAM-SHA-256", "p", "p",
			kfakeACL(topic, "audit.", pre, kmsg.ACLOperationRead, true, ""),
			kfakeACL(topic, "orders", lit, kmsg.ACLOperationWrite, true, "")),
	}, opts...)...)
	return r
}

func copyBody(to string, without ...security.ACL) actionBody {
	return actionBody{Kind: actACLCreate, Copy: &aclCopy{From: "User:contractor", To: to, Without: without}}
}

func aclCopyViewOf(t *testing.T, p planIn) *aclCopyView {
	t.Helper()
	v := aclViewOf(t, p)
	if v.Copy == nil {
		t.Fatalf("no copy in the plan: %+v", p)
	}
	return v.Copy
}

func entriesText(c *aclCopyView) []string {
	var out []string
	for _, e := range c.Entries {
		out = append(out, fmt.Sprintf("%s %s:%s %s %s", e.State, e.ACL.ResourceType, e.ACL.Name, e.ACL.Operation, e.ACL.Permission))
	}
	return out
}

// A copy to an account that holds nothing (it may not exist yet) plans every ACL of the source under
// the name of the other, the denial and the one of a machine included, in the order of the drawing.
func TestCopyRightsPlansEveryACL(t *testing.T) {
	r := copyRig(t)
	to := "User:prestataire-2"
	p := r.plan(copyBody(to))
	if len(p.Blockers) != 0 || p.Target != to {
		t.Fatalf("plan: %+v", p)
	}
	view := aclViewOf(t, p)
	want := []security.ACL{inNameOf(copyGroup, to), inNameOf(copyRead, to), inNameOf(copyWrite, to), inNameOf(copyDeny, to)}
	if !slices.Equal(view.Bindings, want) {
		t.Errorf("bindings: %+v", view.Bindings)
	}
	c := view.Copy
	if c == nil || c.From != "User:contractor" || c.To != to || c.Held != 0 {
		t.Fatalf("copy: %+v", c)
	}
	if got := entriesText(c); !slices.Equal(got, []string{
		"create group:batch- Read allow", "create topic:orders Read allow", "create topic:orders Write allow", "create topic:audit.v1 Read deny",
	}) {
		t.Errorf("entries: %v", got)
	}
	if c.Entries[3].ACL != copyDeny {
		t.Errorf("an entry is written under the name of the source: %+v", c.Entries[3].ACL)
	}
	if p.warns("acl_exists") || !p.warns("acl_deny") || p.warns("acl_copy_more") {
		t.Errorf("warnings: %+v", p.Warnings)
	}
	r.execDone(copyBody(to))
	got, _ := r.c.src.ACLs(r.ctx)
	for _, a := range want {
		if !slices.Contains(got, a) {
			t.Errorf("not written: %+v", a)
		}
	}
	if n := len(slices.DeleteFunc(slices.Clone(got), func(a security.ACL) bool { return a.Principal != "User:contractor" })); n != 4 {
		t.Errorf("the source lost ACLs: %d", n)
	}
}

// What the other account already holds is not written twice, and the drawing says how many it held.
func TestCopySkipsWhatIsHeld(t *testing.T) {
	r := copyRig(t)
	p := r.plan(copyBody("User:p"))
	if len(p.Blockers) != 0 {
		t.Fatalf("plan: %+v", p)
	}
	view := aclViewOf(t, p)
	if !slices.Equal(view.Skipped, []security.ACL{inNameOf(copyWrite, "User:p")}) || len(view.Bindings) != 3 {
		t.Errorf("skipped %+v, bindings %+v", view.Skipped, view.Bindings)
	}
	if view.Copy.Held != 2 {
		t.Errorf("held: %d", view.Copy.Held)
	}
	if got := entriesText(view.Copy); !slices.Equal(got, []string{
		"create group:batch- Read allow", "create topic:orders Read allow", "held topic:orders Write allow", "create topic:audit.v1 Read deny",
	}) {
		t.Errorf("entries: %v", got)
	}
	if p.warns("acl_exists") {
		t.Errorf("the drawing says what is held: %+v", p.Warnings)
	}
	// The denial takes the read of audit.v1 from the account: it is said as a loss.
	var rows []string
	for _, row := range view.Rights.Rows {
		rows = append(rows, rowText(row))
	}
	if !slices.Contains(rows, "User:p topic:audit.v1 loses Read") {
		t.Errorf("rows: %v", rows)
	}
	if view.Copy.More == nil || len(view.Copy.More) != 0 || p.warns("acl_copy_more") {
		t.Errorf("nothing was left out, yet: %+v %+v", view.Copy.More, p.Warnings)
	}
	r.execDone(copyBody("User:p"))
	if again := r.plan(copyBody("User:p")); !again.blockedBy("no_change") {
		t.Errorf("the copy again: %+v", again)
	}
}

// Leaving out a denial opens what the account had from its own ACLs: the plan says it, and only for
// a denial that is left out.
func TestCopyWithoutADenialSaysWhatItGives(t *testing.T) {
	r := copyRig(t)
	bogus := aclOf(security.Topic, security.Literal, "nowhere", "User:contractor", security.Read, security.Allow)
	p := r.plan(copyBody("User:p", copyDeny, bogus))
	if len(p.Blockers) != 0 {
		t.Fatalf("plan: %+v", p)
	}
	view := aclViewOf(t, p)
	if len(view.Bindings) != 2 || slices.Contains(view.Bindings, inNameOf(copyDeny, "User:p")) {
		t.Errorf("bindings: %+v", view.Bindings)
	}
	if got := entriesText(view.Copy); !slices.Contains(got, "removed topic:audit.v1 Read deny") || len(got) != 4 {
		t.Errorf("entries: %v", got)
	}
	var more []string
	for _, row := range view.Copy.More {
		more = append(more, rowText(row))
	}
	if !slices.Equal(more, []string{"User:p topic:audit.v1 gains Read"}) || view.Copy.MoreTotal != 1 {
		t.Errorf("more: %v of %d", more, view.Copy.MoreTotal)
	}
	var said *note
	for i, n := range p.Warnings {
		if n.Code == "acl_copy_more" {
			said = &p.Warnings[i]
		}
	}
	if said == nil || !strings.Contains(said.Detail, "User:p: Read on topic:audit.v1") {
		t.Errorf("warnings: %+v", p.Warnings)
	}
	// Leaving out another ACL says nothing of the kind.
	other := r.plan(copyBody("User:p", copyRead))
	if other.warns("acl_copy_more") || len(aclCopyViewOf(t, other).More) != 0 {
		t.Errorf("a read left out: %+v", other.Warnings)
	}
}

// What the copy gives is not laid to the denial left out: only what the denial would have taken is.
func TestCopyWithoutADenialSaysOnlyWhatTheDenialTook(t *testing.T) {
	topic, pre := kmsg.ACLResourceTypeTopic, kmsg.ACLResourcePatternTypePrefixed
	r := copyRig(t, kfake.User("SCRAM-SHA-256", "narrow", "n",
		kfakeACL(topic, "audit.", pre, kmsg.ACLOperationRead, true, ""),
		kfakeACL(topic, "audit.", pre, kmsg.ACLOperationWrite, true, ""),
		kfakeACL(topic, "audit.v1", kmsg.ACLResourcePatternTypeLiteral, kmsg.ACLOperationWrite, false, "")))
	deny := aclOf(security.Topic, security.Literal, "audit.v1", "User:narrow", security.Write, security.Deny)
	p := r.plan(actionBody{Kind: actACLCreate, Copy: &aclCopy{From: "User:narrow", To: "User:new", Without: []security.ACL{deny}}})
	var more []string
	for _, row := range aclCopyViewOf(t, p).More {
		more = append(more, rowText(row))
	}
	if !slices.Equal(more, []string{"User:new topic:audit.v1 gains Write"}) {
		t.Errorf("more: %v", more)
	}
}

// A denial left out of a copy to everyone gives back rights to the accounts that it would have hit: they are named, not User:*.
func TestCopyToEveryoneSaysWhoGains(t *testing.T) {
	p := copyRig(t).plan(copyBody("User:*", copyDeny))
	var said string
	for _, n := range p.Warnings {
		if n.Code == "acl_copy_more" {
			said = n.Detail
		}
	}
	if said != "User:kon: Read on topic:audit.v1; User:p: Read on topic:audit.v1" {
		t.Errorf("said %q", said)
	}
}

// Past the accounts that are compared, the copy to everyone says that others may gain too, in the plan and in the drawing.
func TestCopyToEveryoneSaysThatOthersMayGain(t *testing.T) {
	var many []kfake.Opt
	for i := range 51 {
		name := fmt.Sprintf("app-%02d", i)
		many = append(many, kfake.User("SCRAM-SHA-256", name, name, kfakeACL(kmsg.ACLResourceTypeTopic, "audit.v1", kmsg.ACLResourcePatternTypeLiteral, kmsg.ACLOperationRead, true, "")))
	}
	for _, c := range []struct {
		opts []kfake.Opt
		want bool
	}{{nil, false}, {many, true}} {
		p := copyRig(t, c.opts...).plan(copyBody("User:*", copyDeny))
		said := slices.ContainsFunc(p.Warnings, func(n note) bool {
			return n.Code == "acl_copy_more" && strings.Contains(n.Detail, "accounts that other ACLs name, too many to compare")
		})
		if got := aclCopyViewOf(t, p).MoreUnnamed; got != c.want || said != c.want {
			t.Errorf("%d more accounts: unnamed %v, said %v", len(c.opts), got, said)
		}
	}
}

// The ACLs of a super user are not what it may do: the copy says that it gives them alone.
func TestCopyOfASuperUserWarns(t *testing.T) {
	r := copyRig(t, kfake.BrokerConfigs(map[string]string{"super.users": "User:contractor"}))
	if p := r.plan(copyBody("User:p")); len(p.Blockers) != 0 || !p.warns("copy_super_user") {
		t.Errorf("a super user: %+v", p)
	} else if !aclViewOf(t, p).Copy.SourceSuper {
		t.Errorf("the drawing does not say that the source is a super user")
	}
	if p := r.plan(actionBody{Kind: actACLCreate, Copy: &aclCopy{From: "User:p", To: "User:prestataire-2"}}); p.warns("copy_super_user") {
		t.Errorf("another account: %+v", p.Warnings)
	} else if aclViewOf(t, p).Copy.SourceSuper {
		t.Errorf("another account is no super user")
	}
}

// A copy that cannot be made says why, and a malformed one is a bad request.
func TestCopyBlocks(t *testing.T) {
	many := []kfake.ACL{}
	for i := range maxACLs + 1 {
		many = append(many, kfakeACL(kmsg.ACLResourceTypeTopic, fmt.Sprintf("big-%d", i), kmsg.ACLResourcePatternTypeLiteral, kmsg.ACLOperationRead, true, ""))
	}
	r := copyRig(t, kfake.User("SCRAM-SHA-256", "big", "b", many...),
		kfake.BrokerConfigs(map[string]string{"super.users": "User:root;User:boss"}))
	from := func(principal string) actionBody {
		return actionBody{Kind: actACLCreate, Copy: &aclCopy{From: principal, To: "User:p"}}
	}
	for name, c := range map[string]struct {
		body   actionBody
		code   string
		detail string
	}{
		"the same account":            {copyBody("User:contractor"), "copy_same", ""},
		"everyone":                    {from("User:*"), "copy_everyone", ""},
		"an account no ACL names":     {from("User:nobody"), "copy_nothing", ""},
		"a super user, no ACL":        {from("User:boss"), "copy_nothing", "super_user"},
		"more than the limit to make": {from("User:big"), "copy_too_many", fmt.Sprint(maxACLs + 1)},
	} {
		p := r.plan(c.body)
		if !p.blockedBy(c.code) {
			t.Errorf("%s: %+v", name, p.Blockers)
			continue
		}
		for _, n := range p.Blockers {
			if n.Code == c.code && n.Detail != c.detail {
				t.Errorf("%s: detail %q", name, n.Detail)
			}
		}
		if status, _ := r.execute(c.body, p.Fingerprint, ""); status != 409 {
			t.Errorf("%s: executed %d", name, status)
		}
	}
	for name, body := range map[string]actionBody{
		"an account not written":   {Kind: actACLCreate, Copy: &aclCopy{From: "contractor", To: "User:p"}},
		"no destination":           {Kind: actACLCreate, Copy: &aclCopy{From: "User:contractor"}},
		"with ACLs":                {Kind: actACLCreate, Copy: &aclCopy{From: "User:contractor", To: "User:p"}, ACLs: []security.ACL{copyRead}},
		"with a recipe":            {Kind: actACLCreate, Copy: &aclCopy{From: "User:contractor", To: "User:p"}, Recipe: &security.Recipe{Kind: security.Producer, Principal: "User:p", Topic: "t-0"}},
		"on a deletion":            {Kind: actACLDelete, Copy: &aclCopy{From: "User:contractor", To: "User:p"}},
		"on another kind of write": {Kind: actSCRAMDelete, User: "p", Copy: &aclCopy{From: "User:contractor", To: "User:p"}},
	} {
		if status, out := r.post("/api/v1/clusters/demo/actions/plan", body); status != 400 {
			t.Errorf("%s: %d %s", name, status, out)
		}
	}
}

// A copy of more ACLs than a request takes is blocked with its drawing: taking one out of it lets it through. No right is told of it.
func TestACopyTooLargeIsStillDrawn(t *testing.T) {
	many := []kfake.ACL{}
	for i := range maxACLs + 1 {
		many = append(many, kfakeACL(kmsg.ACLResourceTypeTopic, fmt.Sprintf("big-%d", i), kmsg.ACLResourcePatternTypeLiteral, kmsg.ACLOperationRead, true, ""))
	}
	r := copyRig(t, kfake.User("SCRAM-SHA-256", "big", "b", many...))
	body := actionBody{Kind: actACLCreate, Copy: &aclCopy{From: "User:big", To: "User:p"}}
	p := r.plan(body)
	v := aclViewOf(t, p)
	if !p.blockedBy("copy_too_many") || v.Copy == nil || len(v.Copy.Entries) != maxACLs+1 || v.Copy.Counts != (aclCopyCounts{Create: maxACLs + 1}) || v.Copy.EntriesMore != 0 {
		t.Fatalf("the drawing of a blocked copy: %v, %+v", p.Blockers, v.Copy)
	}
	if v.Rights != nil || p.Target != "User:p" {
		t.Errorf("rights %+v, target %+v", v.Rights, p.Target)
	}
	body.Copy.Without = []security.ACL{v.Copy.Entries[0].ACL}
	p = r.plan(body)
	if v = aclViewOf(t, p); len(p.Blockers) != 0 || len(v.Bindings) != maxACLs || v.Copy.Counts != (aclCopyCounts{Create: maxACLs, Removed: 1}) || v.Rights == nil {
		t.Errorf("one taken out: %v, %d ACLs, %+v", p.Blockers, len(v.Bindings), v.Copy.Counts)
	}
}

// The drawing of a source of thousands of ACLs holds the first of them, those that the copy writes before those that are held, and
// counts them all.
func TestTheDrawingOfACopyIsBounded(t *testing.T) {
	cp := copying{req: aclCopy{From: "User:big", To: "User:p"}}
	held := map[security.ACL]bool{}
	for i := range copyShown + 200 {
		a := security.ACL{ResourceType: security.Topic, Pattern: security.Literal, Name: fmt.Sprintf("t-%04d", i), Principal: "User:big", Host: "*", Operation: security.Read, Permission: security.Allow}
		cp.source = append(cp.source, a)
		if a.Principal = "User:p"; i < copyShown {
			held[a] = true
		}
	}
	v := cp.view(held, copyShown)
	if len(v.Entries) != copyShown || v.EntriesMore != 200 || v.Counts != (aclCopyCounts{Create: 200, Held: copyShown}) {
		t.Fatalf("%d entries, %d more, %+v", len(v.Entries), v.EntriesMore, v.Counts)
	}
	for i, e := range v.Entries {
		if want := copyHeld; (i < 200) != (e.State == copyCreate) || i >= 200 && e.State != want {
			t.Fatalf("entry %d is %s %s", i, e.State, e.ACL.Name)
		}
	}
	if len(cp.source) != copyShown+200 || cp.source[0].Name != "t-0000" {
		t.Errorf("the source moved: %d, %s", len(cp.source), cp.source[0].Name)
	}

	// Most of them taken out, the last one cannot be written: it is the first drawn, before all that is written, and what was taken
	// out comes after.
	cp.source[copyShown+199].Operation = "Operation15"
	cp.req.Without = slices.Clone(cp.source[:copyShown-200])
	v = cp.view(nil, 0)
	if v.Counts != (aclCopyCounts{Create: 400, Removed: copyShown - 200}) || v.EntriesMore != 200 {
		t.Fatalf("%+v, %d more", v.Counts, v.EntriesMore)
	}
	for i, e := range v.Entries {
		if (i == 0) != !e.ACL.Copyable() || (i < 400) != (e.State == copyCreate) {
			t.Fatalf("entry %d is %s %s", i, e.State, e.ACL.Name)
		}
	}
}

// An ACL that no command could carry without harm, or that Koncierge has no name for, blocks the copy before anything is written, and
// goes through once it is left out.
func TestACopyStopsOnWhatItCannotWrite(t *testing.T) {
	lit, topic := kmsg.ACLResourcePatternTypeLiteral, kmsg.ACLResourceTypeTopic
	const later = kmsg.ACLOperation(15)
	r := copyRig(t, kfake.User("SCRAM-SHA-256", "odd", "o",
		kfakeACL(topic, "orders", lit, kmsg.ACLOperationRead, true, ""),
		kfakeACL(kmsg.ACLResourceTypeGroup, "x\x03\nreboot", lit, kmsg.ACLOperationRead, true, ""),
		kfakeACL(topic, "orders", lit, later, true, "")))
	body := actionBody{Kind: actACLCreate, Copy: &aclCopy{From: "User:odd", To: "User:p"}}
	p := r.plan(body)
	if !p.blockedBy("copy_unwritable") || len(p.Blockers) != 1 {
		t.Fatalf("%+v", p.Blockers)
	}
	if want := `Read group:"x\x03\nreboot", Operation15 topic:"orders"`; p.Blockers[0].Detail != want {
		t.Errorf("named %q, not %q", p.Blockers[0].Detail, want)
	}
	if status, _ := r.execute(body, p.Fingerprint, ""); status != 409 {
		t.Errorf("executed %d", status)
	}
	for _, e := range aclCopyViewOf(t, p).Entries {
		if !e.ACL.Copyable() {
			body.Copy.Without = append(body.Copy.Without, e.ACL)
		}
	}
	if p = r.plan(body); len(body.Copy.Without) != 2 || len(p.Blockers) != 0 {
		t.Errorf("%d left out: %+v", len(body.Copy.Without), p.Blockers)
	}
}

// Brokers that hide super.users say nothing of an account that no ACL names: it may be one of them.
func TestCopyOfNothingFromBrokersThatHideTheirSuperUsers(t *testing.T) {
	p := copyRig(t).plan(actionBody{Kind: actACLCreate, Copy: &aclCopy{From: "User:nobody", To: "User:p"}})
	if len(p.Blockers) != 1 || p.Blockers[0].Code != "copy_nothing" || p.Blockers[0].Detail != "super_unknown" {
		t.Errorf("%+v", p.Blockers)
	}
}

// A denial copied to the account of Koncierge, which holds what the denial takes, is refused like
// any denial aimed at it.
func TestCopyToKonciergeIsRefusedWhenItLoses(t *testing.T) {
	r := copyRig(t)
	body := copyBody("User:kon")
	p := r.plan(body)
	if !p.blockedBy("koncierge_loses_right") {
		t.Fatalf("plan: %+v", p)
	}
	if status, out := r.execute(body, p.Fingerprint, ""); status != 409 || !strings.Contains(string(out), "plan_blocked") {
		t.Errorf("executed %d %s", status, out)
	}
	// Without the denial, the copy goes through.
	if ok := r.plan(copyBody("User:kon", copyDeny)); len(ok.Blockers) != 0 {
		t.Errorf("without the denial: %+v", ok.Blockers)
	}
}

// The audit says whom the rights went to, from whom, and how many ACLs were left out.
func TestCopyIsAudited(t *testing.T) {
	r := copyRig(t)
	body := copyBody("User:prestataire-2", copyDeny)
	r.execDone(body)
	a := r.lastAudit()
	if a.Action != "action.acl.create" || a.Target != "demo/User:prestataire-2" {
		t.Errorf("audit: %+v", a)
	}
	for _, want := range []string{`"copied_from":"User:contractor"`, `"left_out":1`} {
		if !strings.Contains(string(a.Details), want) {
			t.Errorf("details lack %s: %s", want, a.Details)
		}
	}
	got, _ := r.c.src.ACLs(r.ctx)
	if slices.Contains(got, inNameOf(copyDeny, "User:prestataire-2")) || !slices.Contains(got, inNameOf(copyRead, "User:prestataire-2")) {
		t.Errorf("written: %+v", got)
	}
}

// An ACL left out that the destination holds anyway is not counted as left out: the drawing shows it held.
func TestCopyCountsWhatIsReallyLeftOut(t *testing.T) {
	r := copyRig(t)
	r.execDone(copyBody("User:p", copyDeny, copyWrite))
	if a := r.lastAudit(); !strings.Contains(string(a.Details), `"left_out":1`) {
		t.Errorf("details: %s", a.Details)
	}
}

// refusingDenials is a source whose broker refuses a request that writes a denial (refuse) or one that writes none
// (refuseRights), and keeps the requests it got.
type refusingDenials struct {
	source.Source
	refuse, refuseRights bool
	calls                [][]security.ACL
}

func (f *refusingDenials) ACLsCreate(ctx context.Context, acls []security.ACL) error {
	f.calls = append(f.calls, slices.Clone(acls))
	denial := slices.ContainsFunc(acls, func(a security.ACL) bool { return a.Permission == security.Deny })
	if f.refuse && denial {
		return errors.New("create ACL: CLUSTER_AUTHORIZATION_FAILED")
	}
	if f.refuseRights && !denial {
		return fmt.Errorf("create ACL: %w", kerr.PolicyViolation)
	}
	return f.Source.ACLsCreate(ctx, acls)
}

// The denials of a copy are written first, and nothing else is written when one is refused: the
// rights that the denial takes must never be there without it. Running the copy again finishes it.
func TestCopyStopsWhenADenialIsRefused(t *testing.T) {
	r := copyRig(t)
	f := &refusingDenials{Source: r.c.src, refuse: true}
	r.c.src = f
	body := copyBody("User:prestataire-2")
	p := r.plan(body)
	if status, out := r.execute(body, p.Fingerprint, p.Confirm); status == 200 {
		t.Fatalf("executed: %s", out)
	}
	if len(f.calls) != 1 || len(f.calls[0]) != 1 || f.calls[0][0] != inNameOf(copyDeny, "User:prestataire-2") {
		t.Fatalf("the requests: %+v", f.calls)
	}
	got, _ := r.c.src.ACLs(r.ctx)
	if slices.ContainsFunc(got, func(a security.ACL) bool { return a.Principal == "User:prestataire-2" }) {
		t.Errorf("written: %+v", got)
	}
	// The denial goes through: it is written alone in a first request, then the others in a second.
	f.refuse, f.calls = false, nil
	r.apply(body)
	if len(f.calls) != 2 || len(f.calls[0]) != 1 || f.calls[0][0].Permission != security.Deny || len(f.calls[1]) != 3 {
		t.Fatalf("the requests: %+v", f.calls)
	}
	for _, a := range f.calls[1] {
		if a.Permission != security.Allow {
			t.Errorf("a denial in the second request: %+v", a)
		}
	}
}

// The denials are written and the rights refused: the answer and the audit must not say that nothing was written.
func TestACopyRefusedHalfwaySaysThatItWrote(t *testing.T) {
	r := copyRig(t)
	r.c.src = &refusingDenials{Source: r.c.src, refuseRights: true}
	body := copyBody("User:prestataire-2")
	p := r.plan(body)
	status, out := r.execute(body, p.Fingerprint, p.Confirm)
	if status == 200 || !strings.Contains(string(out), "action_result_unknown") || !strings.Contains(string(out), "1 of 4 done") {
		t.Errorf("%d %s", status, out)
	}
	if a := r.lastAudit(); !strings.Contains(string(a.Details), `"state":"unknown"`) {
		t.Errorf("audit: %s %s", a.Action, a.Details)
	}
	got, _ := r.c.src.ACLs(r.ctx)
	if n := len(slices.DeleteFunc(got, func(a security.ACL) bool { return a.Principal != "User:prestataire-2" })); n != 1 {
		t.Errorf("%d ACLs written, want the denial", n)
	}
}

// A copy that waits for its approval is not run when its source has changed since: the approver
// would have a right copied that its author never asked for.
func TestACopyWaitingIsBlockedWhenItsSourceChanges(t *testing.T) {
	r := newApprovalRig(t)
	body := actionBody{Kind: actACLCreate, Copy: &aclCopy{From: "User:contractor", To: "User:prestataire-2"}}
	req := r.accepted(r.alice, "b", body, "")
	if !strings.Contains(string(r.state("b", req.ID).Request), `"seen":"`) {
		t.Fatalf("the request does not keep what it saw: %s", r.state("b", req.ID).Request)
	}
	if d := r.detail(r.carol, "b", req.ID); d.PreviewNow == nil || len(d.PreviewNow.Blockers) != 0 {
		t.Fatalf("before the change: %+v", d.PreviewNow)
	}
	more := security.ACL{ResourceType: security.Topic, Pattern: security.Literal, Name: "other", Principal: "User:contractor", Host: "*", Operation: security.Read, Permission: security.Allow}
	if err := r.mustCluster("b").src.ACLsCreate(t.Context(), []security.ACL{more}); err != nil {
		t.Fatal(err)
	}
	d := r.detail(r.carol, "b", req.ID)
	if d.PreviewNow == nil || !slices.ContainsFunc(d.PreviewNow.Blockers, func(n note) bool { return n.Code == "copy_source_changed" }) {
		t.Fatalf("after the change: %+v", d.PreviewNow)
	}
	if status, out := r.approve(r.carol, "b", req.ID, ""); status != 409 || !strings.Contains(out, "plan_blocked") {
		t.Errorf("approved: %d %s", status, out)
	}
	if r.state("b", req.ID).State != store.ApprovalPending {
		t.Errorf("the request is %s", r.state("b", req.ID).State)
	}
}

// What a denial left out gives back says from which machine, and that some accounts were not compared when they were not.
func TestWhatADenialLeftOutGivesBackIsWorded(t *testing.T) {
	rows := []security.Row{{Principal: "User:p", ResourceType: security.Topic, Name: "audit.v1", Count: 1,
		Gains: []security.Grant{{Operation: security.Read}, {Operation: security.Write, Host: "10.1.2.3"}}}}
	const one = "User:p: Read, Write from 10.1.2.3 on topic:audit.v1"
	if got := moreText(rows, false); got != one {
		t.Errorf("one row: %q", got)
	}
	for _, c := range []struct {
		rows []security.Row
		want string
	}{{nil, "accounts that other ACLs name, too many to compare"}, {rows, one + "; accounts that other ACLs name, too many to compare"}} {
		if got := moreText(c.rows, true); got != c.want {
			t.Errorf("not all compared: %q, want %q", got, c.want)
		}
	}
}

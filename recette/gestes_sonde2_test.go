//go:build bench

package recette

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"
	"github.com/twmb/franz-go/pkg/sasl/plain"
)

// The probe of the lot B2b of the v30 (step 0 of its plan): what Kafka really does for the gestures that remove a member
// and delete a group, before any code writes them. Every finding is a "fact: ..." line. Nothing here fails on a finding,
// only on a bench that does not answer.
//
//   - LeaveGroup with the member id and the instance of a static member: it leaves; with a member id that is no longer
//     the one of the instance (the member came back), FENCED_INSTANCE_ID; with an unknown member, UNKNOWN_MEMBER_ID;
//   - the rights: READ on the group for LeaveGroup, DELETE on the group for DeleteGroups (the account "limited");
//   - DeleteGroups: a group with a member, an empty group (its positions go), a group that does not exist;
//   - a group made by an administration commit, then joined with group.protocol=consumer (its type);
//   - a static member of a group of the consumer protocol: LeaveGroup, and what its epoch becomes;
//   - the CSV of kafka-consumer-groups (--export, --from-file) and of kafka-streams-application-reset (--from-file);
//   - offsets.retention.minutes as the broker says it.

// sondeStatic is a member of a classic group with a static identity.
func (b *offsBench) sondeStatic(group, topic, instance string) *kgo.Client {
	b.t.Helper()
	cl, err := kgo.NewClient(kgo.SeedBrokers(offsPlain...), kgo.ClientID("sonde-"+instance), kgo.ConsumerGroup(group), kgo.ConsumeTopics(topic),
		kgo.InstanceID(instance), kgo.Balancers(kgo.RangeBalancer()), kgo.DisableAutoCommit(), kgo.SessionTimeout(45*time.Second), kgo.HeartbeatInterval(time.Second))
	if err != nil {
		b.t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		for ctx.Err() == nil {
			if cl.PollFetches(ctx).IsClientClosed() {
				return
			}
		}
	}()
	b.t.Cleanup(func() { cancel(); cl.Close() })
	return cl
}

// sondeMembers is what DescribeGroups says of the members of a classic group: member id by instance (or by client id).
func (b *offsBench) sondeMembers(group string) (map[string]string, string) {
	b.t.Helper()
	var ds kadm.DescribedGroups
	var err error
	for i := 0; i < 30; i++ { // the coordinator of a group made a moment ago is not always there yet
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		ds, err = b.adm.DescribeGroups(ctx, group)
		cancel()
		if err == nil {
			break
		}
		time.Sleep(time.Second)
	}
	if err != nil {
		b.t.Fatalf("DescribeGroups %s: %v", group, err)
	}
	d := ds[group]
	out := map[string]string{}
	for _, m := range d.Members {
		key := m.ClientID
		if m.InstanceID != nil {
			key = *m.InstanceID
		}
		out[key] = m.MemberID
	}
	return out, d.State
}

func (b *offsBench) sondeWaitMember(group, key string) string {
	b.t.Helper()
	var id string
	waitFor(b.t, "the member "+key+" of "+group, 60*time.Second, func() bool {
		ms, _ := b.sondeMembers(group)
		id = ms[key]
		return id != ""
	})
	return id
}

// sondeLeave sends LeaveGroup for one member and gives the error of the response and the error of the member.
func sondeLeave(cl *kgo.Client, group, member string, instance *string) (string, string) {
	req := kmsg.NewPtrLeaveGroupRequest()
	req.Group = group
	m := kmsg.NewLeaveGroupRequestMember()
	m.MemberID = member
	m.InstanceID = instance
	reason := "recette B2b"
	m.Reason = &reason
	req.Members = append(req.Members, m)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	resp, err := req.RequestWith(ctx, cl)
	if err != nil {
		return "request: " + err.Error(), ""
	}
	top := kerr.ErrorForCode(resp.ErrorCode)
	per := ""
	for _, rm := range resp.Members {
		per = fmt.Sprint(kerr.ErrorForCode(rm.ErrorCode))
	}
	return fmt.Sprint(top), per
}

func sondeStr(s string) *string { return &s }

func (b *offsBench) sondeLimited() *kgo.Client {
	b.t.Helper()
	cl, err := kgo.NewClient(kgo.SeedBrokers(offsSASL...), kgo.ClientID("sonde-limited"), kgo.SASL(plain.Auth{User: "limited", Pass: "limited-banc"}.AsMechanism()))
	if err != nil {
		b.t.Fatal(err)
	}
	b.t.Cleanup(cl.Close)
	return cl
}

// sondeShell runs a shell line in the first container.
func (b *offsBench) sondeShell(line string) string {
	b.t.Helper()
	out, err := exec.Command("docker", "exec", "kc-offsets-n1", "sh", "-c", line).CombinedOutput()
	if err != nil {
		return fmt.Sprintf("(exit: %v) %s", err, out)
	}
	return string(out)
}

func TestGesteSonde2(t *testing.T) {
	b := offsUp(t)
	ver := metaVersion(b.image)
	fact := func(format string, args ...any) { t.Logf("fact: %s B2b: %s", ver, fmt.Sprintf(format, args...)) }
	oneLine := func(s string) string { return strings.Join(strings.Fields(s), " ") }
	const topic = "sonde2"
	b.topic(topic, 3)
	b.produce(topic, 60, 3)

	// --- the retention of the positions, as the broker says it -------------------------------------
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	cfgs, err := b.adm.DescribeBrokerConfigs(ctx, 1)
	cancel()
	if err != nil {
		t.Fatalf("DescribeBrokerConfigs: %v", err)
	}
	for _, rc := range cfgs {
		for _, c := range rc.Configs {
			if c.Key == "offsets.retention.minutes" {
				v := "<nil>"
				if c.Value != nil {
					v = *c.Value
				}
				fact("offsets.retention.minutes read by DescribeConfigs: %s (source %v)", v, c.Source)
			}
		}
	}

	// --- LeaveGroup on a static member of a classic group ---------------------------------------
	const gs = "sonde2-static"
	inst := sondeStr("sonde2-inst-a")
	a := b.sondeStatic(gs, topic, *inst)
	_ = a
	idA := b.sondeWaitMember(gs, *inst)
	// A wrong member id with the right instance: fenced.
	top, per := sondeLeave(b.prod, gs, "not-the-member-id", inst)
	fact("LeaveGroup, right instance, wrong member id: response %s, member %s", top, per)
	// An unknown member without instance.
	top, per = sondeLeave(b.prod, gs, "unknown-member-id", nil)
	fact("LeaveGroup, unknown member id and no instance: response %s, member %s", top, per)
	// The member is still there.
	ms, st := b.sondeMembers(gs)
	fact("after the two refusals the group is %s with members %v", st, ms)
	// The right pair: it leaves.
	top, per = sondeLeave(b.prod, gs, idA, inst)
	fact("LeaveGroup, member id and instance as read: response %s, member %s", top, per)
	time.Sleep(2 * time.Second)
	ms, st = b.sondeMembers(gs)
	fact("after it the group is %s with members %v (the client of the test, still running, may have joined again)", st, ms)

	// A member that came back under another id: stop the client without leaving (a static member does not leave on Close
	// unless the client says so), join again with the same instance, then send the old id.
	const gs2 = "sonde2-static-back"
	inst2 := sondeStr("sonde2-inst-b")
	c1 := b.sondeStatic(gs2, topic, *inst2)
	old := b.sondeWaitMember(gs2, *inst2)
	c1.Close()
	c2 := b.sondeStatic(gs2, topic, *inst2)
	_ = c2
	var fresh string
	waitFor(t, "the instance to come back under another id", 60*time.Second, func() bool {
		ms, _ := b.sondeMembers(gs2)
		fresh = ms[*inst2]
		return fresh != "" && fresh != old
	})
	top, per = sondeLeave(b.prod, gs2, old, inst2)
	fact("LeaveGroup with the old member id of an instance that came back (old %s, now %s): response %s, member %s", old, fresh, top, per)
	ms, _ = b.sondeMembers(gs2)
	fact("the member that came back is still there after the refused leave: %v", ms)

	// --- the rights -------------------------------------------------------------------------------
	b.limitedACLs()
	lim := b.sondeLimited()
	const gr = "sonde2-rights"
	instR := sondeStr("sonde2-inst-r")
	b.sondeStatic(gr, topic, *instR)
	idR := b.sondeWaitMember(gr, *instR)
	top, per = sondeLeave(lim, gr, idR, instR)
	fact("LeaveGroup without any right on the group: response %s, member %s", top, per)
	b.tool("kafka-acls.sh", "--add", "--allow-principal", "User:limited", "--operation", "Read", "--group", gr)
	time.Sleep(time.Second)
	top, per = sondeLeave(lim, gr, idR, instR)
	fact("LeaveGroup with READ on the group: response %s, member %s", top, per)

	// --- DeleteGroups --------------------------------------------------------------------------------
	del := func(cl *kgo.Client, group string) string {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		rs, err := kadm.NewClient(cl).DeleteGroups(ctx, group)
		if err != nil {
			return "request: " + err.Error()
		}
		return fmt.Sprint(rs[group].Err)
	}
	fact("DeleteGroups on a group that has a member (%s): %s", gs2, del(b.prod, gs2))
	fact("DeleteGroups on a group that does not exist: %s", del(b.prod, "sonde2-nobody"))
	const ge = "sonde2-empty"
	if err := b.commitAdmin(ge, topic, 3, 5); err != nil {
		t.Fatalf("commit: %v", err)
	}
	fact("positions of %s before the delete: %v", ge, b.committed(ge))
	fact("DeleteGroups on an empty group, without any right: %s", del(lim, ge))
	b.tool("kafka-acls.sh", "--add", "--allow-principal", "User:limited", "--operation", "Delete", "--group", ge)
	time.Sleep(time.Second)
	fact("DeleteGroups on an empty group, with DELETE on it: %s", del(lim, ge))
	fact("positions of %s after the delete: %v", ge, b.committed(ge))
	// Recreated by a commit of an administrator: type and state.
	if err := b.commitAdmin(ge, topic, 3, 7); err != nil {
		t.Fatalf("commit again: %v", err)
	}
	fact("positions of %s recreated by a commit: %v", ge, b.committed(ge))

	// --- the CSV of the tools -------------------------------------------------------------------------
	const gc = "sonde2-csv"
	if err := b.commitAdmin(gc, topic, 3, 9); err != nil {
		t.Fatalf("commit: %v", err)
	}
	exp := b.tool("kafka-consumer-groups.sh", "--reset-offsets", "--group", gc, "--topic", topic, "--to-offset", "4", "--export", "--dry-run")
	fact("kafka-consumer-groups --reset-offsets --export prints: %q", exp)
	b.sondeShell("printf 'topic,partition,offset\\n" + topic + ",0,3\\n" + topic + ",1,4\\n" + topic + ",2,5\\n' > /tmp/with-header.csv; printf '" + topic + ",0,3\\n" + topic + ",1,4\\n" + topic + ",2,5\\n' > /tmp/no-header.csv; printf '" + topic + ",1,2\\n' > /tmp/one-line.csv")
	for _, f := range []string{"no-header", "with-header", "one-line"} {
		out := b.sondeShell("/opt/kafka/bin/kafka-consumer-groups.sh --bootstrap-server kc-offsets-n1:9092 --reset-offsets --group " + gc + " --from-file /tmp/" + f + ".csv --dry-run 2>&1 | tail -n 8")
		fact("kafka-consumer-groups --from-file %s.csv --dry-run: %q", f, oneLine(out))
	}
	for _, f := range []string{"no-header", "one-line"} {
		out := b.sondeShell("/opt/kafka/bin/kafka-streams-application-reset.sh --bootstrap-server kc-offsets-n1:9092 --application-id " + gc + " --input-topics " + topic + " --from-file /tmp/" + f + ".csv --dry-run 2>&1 | tail -n 12")
		fact("kafka-streams-application-reset --from-file %s.csv --dry-run: %q", f, oneLine(out))
	}

	// --- the new protocol (Kafka 4) ---------------------------------------------------------------------
	if !strings.Contains(b.image, ":4.") {
		fact("the consumer protocol is not played on this image")
		return
	}
	const gk = "sonde2-kip848"
	if err := b.commitAdmin(gk, topic, 3, 2); err != nil {
		t.Fatalf("commit: %v", err)
	}
	listType := func(group string) string {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		resp, err := kmsg.NewPtrListGroupsRequest().RequestWith(ctx, b.prod)
		if err != nil {
			return "ListGroups: " + err.Error()
		}
		for _, g := range resp.Groups {
			if g.Group == group {
				return fmt.Sprintf("type=%q protocol_type=%q state=%q", g.GroupType, g.ProtocolType, g.GroupState)
			}
		}
		return "not listed"
	}
	fact("%s made by an administration commit, before any member: %s", gk, listType(gk))
	// A static member of the consumer protocol.
	run := func(name, group, instance string) {
		args := []string{"run", "-d", "--pull", "never", "--name", "kc-offsets-c-" + name, "--network", "kc-offsets_default", "-m", "400m", "-e", "KAFKA_HEAP_OPTS=-Xmx128m",
			b.image, "/opt/kafka/bin/kafka-console-consumer.sh", "--bootstrap-server", "kc-offsets-n1:9092", "--topic", topic, "--group", group,
			"--consumer-property", "group.protocol=consumer", "--consumer-property", "client.id=" + name, "--consumer-property", "group.instance.id=" + instance}
		if out, err := exec.Command("docker", args...).CombinedOutput(); err != nil {
			t.Fatalf("console consumer %s: %v\n%s", name, err, out)
		}
		t.Cleanup(func() { exec.Command("docker", "rm", "-f", "kc-offsets-c-"+name).Run() })
	}
	run("sonde2-k", gk, "sonde2-inst-k")
	waitFor(t, "the member of the consumer protocol", 90*time.Second, func() bool {
		return strings.Contains(b.tool("kafka-consumer-groups.sh", "--describe", "--group", gk, "--members", "--verbose"), "sonde2-k")
	})
	fact("%s joined by a console consumer of the consumer protocol: %s", gk, listType(gk))
	members := b.tool("kafka-consumer-groups.sh", "--describe", "--group", gk, "--members", "--verbose")
	fact("members of %s, as the tool says them: %q", gk, oneLine(members))
	// The member id of the consumer protocol is a uuid the tool prints: the first column of the member lines.
	var memberID string
	for _, ln := range strings.Split(members, "\n") {
		if f := strings.Fields(ln); len(f) > 3 && strings.Contains(ln, "sonde2-k") {
			for _, w := range f {
				if len(w) >= 20 && strings.Count(w, "-") >= 2 && strings.Contains(w, "sonde2") {
					memberID = w
				}
			}
			if memberID == "" {
				memberID = f[1]
			}
		}
	}
	if gotCons := b.sondeShell("/opt/kafka/bin/kafka-consumer-groups.sh --bootstrap-server kc-offsets-n1:9092 --describe --group " + gk + " --members 2>&1 | head -n 6"); gotCons != "" {
		fact("members, short form: %q", oneLine(gotCons))
	}
	// Which member id does Koncierge's reader see? ConsumerGroupDescribe, asked directly.
	cgd := kmsg.NewPtrConsumerGroupDescribeRequest()
	cgd.Groups = []string{gk}
	ctx2, cancel2 := context.WithTimeout(context.Background(), 15*time.Second)
	cgr, err := cgd.RequestWith(ctx2, b.prod)
	cancel2()
	if err != nil {
		fact("ConsumerGroupDescribe: %v", err)
	} else {
		var inst *string
		for _, g := range cgr.Groups {
			for _, m := range g.Members {
				memberID, inst = m.MemberID, m.InstanceID
				fact("ConsumerGroupDescribe: group %s state %s epoch %d, member %s instance %v epoch %d host %s", g.Group, g.State, g.Epoch, m.MemberID, deref(m.InstanceID), m.MemberEpoch, m.ClientHost)
			}
		}
		if memberID != "" && inst != nil {
			top, per := sondeLeave(b.prod, gk, memberID, inst)
			fact("LeaveGroup (member id and instance) on a static member of the consumer protocol: response %s, member %s", top, per)
			time.Sleep(3 * time.Second)
			cgr2, err := func() (*kmsg.ConsumerGroupDescribeResponse, error) {
				ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
				defer cancel()
				return cgd.RequestWith(ctx, b.prod)
			}()
			if err != nil {
				fact("ConsumerGroupDescribe after the leave: %v", err)
			} else {
				for _, g := range cgr2.Groups {
					fact("after the leave: group %s state %s, %d members", g.Group, g.State, len(g.Members))
					for _, m := range g.Members {
						fact("after the leave: member %s instance %v epoch %d", m.MemberID, deref(m.InstanceID), m.MemberEpoch)
					}
				}
			}
			fact("after the leave, the tool says: %q", oneLine(b.tool("kafka-consumer-groups.sh", "--describe", "--group", gk, "--members", "--verbose")))
			top, per = sondeLeave(b.prod, gk, "not-the-member-id", inst)
			fact("LeaveGroup with a wrong member id and the instance, on the consumer protocol: response %s, member %s", top, per)
		}
	}
	// The consumer protocol on a group that exists already, made classic by a commit: it was joined above (type shown).
	fact("%s at the end: %s", gk, listType(gk))
}

func deref(s *string) string {
	if s == nil {
		return "<nil>"
	}
	return *s
}

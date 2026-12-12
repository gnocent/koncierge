//go:build bench

package recette

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os/exec"
	"slices"
	"strings"
	"time"

	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"
)

// Criterion 3b of the v21 (T10.5): the rights that Koncierge computes are what Kafka does on the
// other resources than the topics (groups, the cluster, transactional ids) and for ACLs limited to
// one host. The oracle is a real client of the principal that tries the operation: a consumer
// with a group.id, a request that only the right on the cluster allows, the start of a
// transaction. The host of the ACLs is the address at which the broker sees the client of the
// test (found out, not guessed); a second address, which the client cannot have, is for the
// answers of Koncierge only, compared with what the ACLs say.

const otherHost = "192.0.2.7"

// resCase is one principal on one resource: the operations to try, and, for the ACLs of a host,
// what Koncierge must say from another address (op -> allow or deny).
type resCase struct {
	principal string
	typ       string // as the API says it: group, cluster, transactional_id
	name      string
	ops       []string
	other     map[string]string
}

// resBench is what criterion3b needs, made before Koncierge starts reading the ACLs.
type resBench struct {
	me    string // the address at which the brokers see the client of the test
	cont  string // the one at which they see a client launched in the container of the broker (C2b)
	cases []resCase
}

const (
	grpOps = "Describe Read Delete"
	cluOps = "Create DescribeConfigs AlterConfigs IdempotentWrite Alter Describe"
	txnOps = "Describe Write"
	topOps = "Describe Read Write"
)

// clientAddress finds the address at which the brokers see the client of the test: the gateway of
// the network of the bench (the proxy of Docker), else the loopback. It is found by trying: an
// ACL that allows Describe from the candidate only is the one that lets the client in.
func (b *secureBench) clientAddress() string {
	b.t.Helper()
	out, _ := exec.Command("docker", "inspect", "kafka-secure", "--format", "{{range .NetworkSettings.Networks}}{{.Gateway}} {{end}}").Output()
	candidates := append(strings.Fields(string(out)), "127.0.0.1")
	b.scramAccount("u-me", "pw-u-me")
	cl := b.scram("u-me", "pw-u-me")
	for _, c := range candidates {
		b.addACLs(fromHost(c, acls(yes, "User:u-me", tpc, lit, "elsewhere", kmsg.ACLOperationDescribe))...)
		for end := time.Now().Add(8 * time.Second); time.Now().Before(end); time.Sleep(300 * time.Millisecond) {
			if b.kafkaDoes(cl, "u-me", "pw-u-me", "elsewhere", "Describe") == allowed {
				b.removeACLsOf("User:u-me")
				b.t.Logf("fact: the brokers see the client of the test at %s (candidates %v)", c, candidates)
				return c
			}
		}
		b.removeACLsOf("User:u-me")
	}
	b.t.Fatalf("no address among %v lets the client in: the host of an ACL cannot be tried", candidates)
	return ""
}

// resourcesBench makes the accounts, the topics and the ACLs of criterion 3b. Everything is in
// place before Koncierge reads the ACLs (it keeps them for 30 s).
func (b *secureBench) resourcesBench() *resBench {
	b.t.Helper()
	me := b.clientAddress()
	rb := &resBench{me: me, cont: b.containerAddress(me)}
	b.containerBench(me, rb.cont)
	for _, u := range []string{"u-grp-a", "u-grp-b", "u-clu-a", "u-clu-b", "u-clu-c", "u-txn-a", "u-txn-b", "u-host-t", "u-host-c"} {
		b.scramAccount(u, "pw-"+u)
	}
	for _, name := range []string{"h-only-me", "h-only-other", "h-wild-denyme", "h-wild-denyother"} {
		b.topic(name, 1, nil)
		b.produce(name, 0, 1, nil)
	}
	const (
		rd, wr, ds, dl, al, cr = kmsg.ACLOperationRead, kmsg.ACLOperationWrite, kmsg.ACLOperationDescribe, kmsg.ACLOperationDelete, kmsg.ACLOperationAlter, kmsg.ACLOperationCreate
		dc, ac, iw, all        = kmsg.ACLOperationDescribeConfigs, kmsg.ACLOperationAlterConfigs, kmsg.ACLOperationIdempotentWrite, kmsg.ACLOperationAll
		cn                     = "kafka-cluster"
	)
	b.addACLs(slices.Concat(
		// A consumer needs the topic to read; only the group varies.
		acls(yes, "User:u-grp-a", tpc, lit, "elsewhere", rd),
		acls(yes, "User:u-grp-b", tpc, lit, "elsewhere", rd),
		acls(yes, "User:u-host-t", tpc, lit, "elsewhere", rd),
		// groups
		acls(yes, "User:u-grp-a", grp, lit, "g-lit", rd),
		acls(yes, "User:u-grp-a", grp, pfx, "g-pfx-", all),
		acls(no, "User:u-grp-a", grp, lit, "g-pfx-deny", dl),
		acls(yes, "User:u-grp-a", grp, lit, "*", ds),
		acls(yes, "User:u-grp-b", grp, lit, "*", rd),
		acls(no, "User:u-grp-b", grp, pfx, "g-pfx-", rd),
		acls(yes, "User:u-grp-b", grp, lit, "g-lit", dl),
		acls(yes, "User:*", grp, lit, "g-everyone", ds),
		// the cluster
		acls(yes, "User:u-clu-a", clus, lit, cn, cr, ac, iw, ds),
		acls(yes, "User:u-clu-b", clus, lit, cn, all),
		acls(no, "User:u-clu-b", clus, lit, cn, ac, cr),
		acls(yes, "User:u-clu-c", clus, lit, cn, al, dc),
		acls(no, "User:u-clu-c", clus, lit, cn, iw),
		// transactional ids
		acls(yes, "User:u-txn-a", kmsg.ACLResourceTypeTransactionalId, lit, "tx-lit", wr),
		acls(yes, "User:u-txn-a", kmsg.ACLResourceTypeTransactionalId, pfx, "tx-pfx-", ds),
		acls(no, "User:u-txn-a", kmsg.ACLResourceTypeTransactionalId, pfx, "tx-pfx-deny", wr),
		acls(yes, "User:u-txn-b", kmsg.ACLResourceTypeTransactionalId, lit, "*", all),
		acls(no, "User:u-txn-b", kmsg.ACLResourceTypeTransactionalId, lit, "tx-deny", wr),
	)...)
	// The ACLs of one host: the one of the client (me) and one it cannot have (otherHost).
	txn := kmsg.ACLResourceTypeTransactionalId
	b.addACLs(slices.Concat(
		fromHost(me, acls(yes, "User:u-host-t", tpc, lit, "h-only-me", rd, wr)),
		fromHost(otherHost, acls(yes, "User:u-host-t", tpc, lit, "h-only-other", rd, wr)),
		acls(yes, "User:u-host-t", tpc, lit, "h-wild-denyme", rd, wr),
		fromHost(me, acls(no, "User:u-host-t", tpc, lit, "h-wild-denyme", rd, wr)),
		acls(yes, "User:u-host-t", tpc, lit, "h-wild-denyother", rd, wr),
		fromHost(otherHost, acls(no, "User:u-host-t", tpc, lit, "h-wild-denyother", rd, wr)),
		fromHost(me, acls(yes, "User:u-host-t", grp, lit, "g-h-me", rd)),
		acls(yes, "User:u-host-t", grp, lit, "g-h-denyme", rd),
		fromHost(me, acls(no, "User:u-host-t", grp, lit, "g-h-denyme", rd)),
		fromHost(me, acls(yes, "User:u-host-t", txn, lit, "tx-h-me", wr)),
		acls(yes, "User:u-host-t", txn, lit, "tx-h-denyme", wr),
		fromHost(me, acls(no, "User:u-host-t", txn, lit, "tx-h-denyme", wr)),
		// the cluster, on its own principal (a Write on a topic could stand for IdempotentWrite)
		fromHost(me, acls(yes, "User:u-host-c", clus, lit, cn, ac)),
		fromHost(otherHost, acls(yes, "User:u-host-c", clus, lit, cn, cr)),
		acls(yes, "User:u-host-c", clus, lit, cn, ds, iw),
		fromHost(me, acls(no, "User:u-host-c", clus, lit, cn, ds)),
		fromHost(otherHost, acls(no, "User:u-host-c", clus, lit, cn, iw)),
	)...)

	for _, p := range []string{"u-grp-a", "u-grp-b"} {
		for _, g := range []string{"g-lit", "g-pfx-a", "g-pfx-deny", "g-other", "g-everyone"} {
			rb.cases = append(rb.cases, resCase{principal: p, typ: "group", name: g, ops: strings.Fields(grpOps)})
		}
	}
	for _, p := range []string{"u-clu-a", "u-clu-b", "u-clu-c"} {
		rb.cases = append(rb.cases, resCase{principal: p, typ: "cluster", name: cn, ops: strings.Fields(cluOps)})
	}
	for _, p := range []string{"u-txn-a", "u-txn-b"} {
		for _, id := range []string{"tx-lit", "tx-pfx-a", "tx-pfx-deny", "tx-other", "tx-deny"} {
			rb.cases = append(rb.cases, resCase{principal: p, typ: "transactional_id", name: id, ops: strings.Fields(txnOps)})
		}
	}
	// The hosts. Describe follows Read or Write; a denial of Read or Write does not take it away.
	ok, ko := "allow", "deny"
	rb.cases = append(rb.cases,
		resCase{"u-host-t", "topic", "h-only-me", strings.Fields(topOps), map[string]string{"Describe": ko, "Read": ko, "Write": ko}},
		resCase{"u-host-t", "topic", "h-only-other", strings.Fields(topOps), map[string]string{"Describe": ok, "Read": ok, "Write": ok}},
		resCase{"u-host-t", "topic", "h-wild-denyme", strings.Fields(topOps), map[string]string{"Describe": ok, "Read": ok, "Write": ok}},
		resCase{"u-host-t", "topic", "h-wild-denyother", strings.Fields(topOps), map[string]string{"Describe": ok, "Read": ko, "Write": ko}},
		resCase{"u-host-t", "group", "g-h-me", strings.Fields(grpOps), map[string]string{"Describe": ko, "Read": ko, "Delete": ko}},
		resCase{"u-host-t", "group", "g-h-denyme", strings.Fields(grpOps), map[string]string{"Describe": ok, "Read": ok, "Delete": ko}},
		resCase{"u-host-t", "transactional_id", "tx-h-me", strings.Fields(txnOps), map[string]string{"Describe": ko, "Write": ko}},
		resCase{"u-host-t", "transactional_id", "tx-h-denyme", strings.Fields(txnOps), map[string]string{"Describe": ok, "Write": ok}},
		resCase{"u-host-c", "cluster", cn, strings.Fields(cluOps), map[string]string{"Create": ok, "DescribeConfigs": ko, "AlterConfigs": ko, "IdempotentWrite": ko, "Alter": ko, "Describe": ok}},
	)
	return rb
}

// authVerdict turns the error of a request into allow or deny: a refusal of authorization is a
// deny, a request that went through the authorization (even one that finds nothing, a group that
// does not exist) is an allow, anything else is told as it is.
func authVerdict(err error) string {
	switch {
	case err == nil, errors.Is(err, kerr.GroupIDNotFound), errors.Is(err, kerr.TransactionalIDNotFound), errors.Is(err, kerr.NonEmptyGroup):
		return allowed
	case errors.Is(err, kerr.GroupAuthorizationFailed), errors.Is(err, kerr.TopicAuthorizationFailed), errors.Is(err, kerr.ClusterAuthorizationFailed), errors.Is(err, kerr.TransactionalIDAuthorizationFailed):
		return denied
	}
	return "error: " + err.Error()
}

// retried plays a request again for a few seconds while the brokers answer that a coordinator is
// not ready.
func retried(call func() error) error {
	var err error
	for end := time.Now().Add(15 * time.Second); time.Now().Before(end); time.Sleep(300 * time.Millisecond) {
		if err = call(); err == nil || !kerr.IsRetriable(err) {
			return err
		}
	}
	return err
}

// kafkaDoesOn asks Kafka: does this principal do this operation on this resource? For the topics
// it is kafkaDoes; for the others, a request that only that right allows.
func (b *secureBench) kafkaDoesOn(cl *kgo.Client, user, typ, name, op string) string {
	b.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	password := "pw-" + user
	code := func(c int16) error { return kerr.ErrorForCode(c) }
	switch typ + " " + op {
	case "topic Read", "topic Write", "topic Describe":
		return b.kafkaDoes(cl, user, password, name, op)
	case "group Describe":
		return authVerdict(retried(func() error {
			req := kmsg.NewPtrDescribeGroupsRequest()
			req.Groups = []string{name}
			resp, err := req.RequestWith(ctx, cl)
			if err != nil {
				return err
			}
			return code(resp.Groups[0].ErrorCode)
		}))
	case "group Delete":
		return authVerdict(retried(func() error {
			req := kmsg.NewPtrDeleteGroupsRequest()
			req.Groups = []string{name}
			resp, err := req.RequestWith(ctx, cl)
			if err != nil {
				return err
			}
			return code(resp.Groups[0].ErrorCode)
		}))
	case "group Read":
		assigned := make(chan struct{}, 1)
		reader := b.scram(user, password, kgo.ConsumerGroup(name), kgo.ConsumeTopics("elsewhere"), kgo.ConsumeResetOffset(kgo.NewOffset().AtStart()),
			kgo.FetchMaxWait(time.Second), kgo.DisableAutoCommit(),
			kgo.OnPartitionsAssigned(func(context.Context, *kgo.Client, map[string][]int32) {
				select {
				case assigned <- struct{}{}:
				default:
				}
			}))
		defer reader.Close()
		for ctx.Err() == nil {
			fetches := reader.PollFetches(ctx)
			if fetches.NumRecords() > 0 {
				return allowed
			}
			for _, fe := range fetches.Errors() {
				if errors.Is(fe.Err, kerr.GroupAuthorizationFailed) {
					return denied
				}
			}
			select {
			case <-assigned:
				return allowed
			default:
			}
		}
		return "error: neither a record nor a refusal in 30 s"
	case "cluster Create":
		return authVerdict(retried(func() error {
			req := kmsg.NewPtrCreateTopicsRequest()
			req.ValidateOnly = true
			t := kmsg.NewCreateTopicsRequestTopic()
			t.Topic, t.NumPartitions, t.ReplicationFactor = "c3-validate-only", 1, 1
			req.Topics = append(req.Topics, t)
			resp, err := req.RequestWith(ctx, cl)
			if err != nil {
				return err
			}
			return code(resp.Topics[0].ErrorCode)
		}))
	case "cluster DescribeConfigs":
		return authVerdict(retried(func() error {
			req := kmsg.NewPtrDescribeConfigsRequest()
			rr := kmsg.NewDescribeConfigsRequestResource()
			rr.ResourceType, rr.ResourceName = kmsg.ConfigResourceTypeBroker, "1"
			req.Resources = append(req.Resources, rr)
			resp, err := req.RequestWith(ctx, cl)
			if err != nil {
				return err
			}
			return code(resp.Resources[0].ErrorCode)
		}))
	case "cluster AlterConfigs":
		return authVerdict(retried(func() error {
			req := kmsg.NewPtrIncrementalAlterConfigsRequest()
			req.ValidateOnly = true
			rr := kmsg.NewIncrementalAlterConfigsRequestResource()
			rr.ResourceType, rr.ResourceName = kmsg.ConfigResourceTypeBroker, "1"
			cfg := kmsg.NewIncrementalAlterConfigsRequestResourceConfig()
			value := "604800000"
			cfg.Name, cfg.Op, cfg.Value = "log.retention.ms", kmsg.IncrementalAlterConfigOpSet, &value
			rr.Configs = append(rr.Configs, cfg)
			req.Resources = append(req.Resources, rr)
			resp, err := req.RequestWith(ctx, cl)
			if err != nil {
				return err
			}
			return code(resp.Resources[0].ErrorCode)
		}))
	case "cluster IdempotentWrite":
		return authVerdict(retried(func() error {
			req := kmsg.NewPtrInitProducerIDRequest()
			req.TransactionTimeoutMillis = 10000
			resp, err := req.RequestWith(ctx, cl)
			if err != nil {
				return err
			}
			return code(resp.ErrorCode)
		}))
	case "cluster Alter":
		// A filter that matches nothing: only the right to alter the ACLs is tried.
		return authVerdict(retried(func() error {
			req := kmsg.NewPtrDeleteACLsRequest()
			f := kmsg.NewDeleteACLsRequestFilter()
			nobody := "User:nobody-3b"
			f.ResourceType, f.ResourcePatternType, f.Operation, f.PermissionType, f.Principal = kmsg.ACLResourceTypeAny, kmsg.ACLResourcePatternTypeAny, kmsg.ACLOperationAny, kmsg.ACLPermissionTypeAny, &nobody
			req.Filters = append(req.Filters, f)
			resp, err := req.RequestWith(ctx, cl)
			if err != nil {
				return err
			}
			return code(resp.Results[0].ErrorCode)
		}))
	case "cluster Describe":
		return authVerdict(retried(func() error {
			req := kmsg.NewPtrDescribeACLsRequest()
			req.ResourceType, req.ResourcePatternType, req.Operation, req.PermissionType = kmsg.ACLResourceTypeAny, kmsg.ACLResourcePatternTypeAny, kmsg.ACLOperationAny, kmsg.ACLPermissionTypeAny
			resp, err := req.RequestWith(ctx, cl)
			if err != nil {
				return err
			}
			return code(resp.ErrorCode)
		}))
	case "transactional_id Write":
		return authVerdict(retried(func() error {
			req := kmsg.NewPtrInitProducerIDRequest()
			req.TransactionalID = &name
			req.TransactionTimeoutMillis = 10000
			resp, err := req.RequestWith(ctx, cl)
			if err != nil {
				return err
			}
			return code(resp.ErrorCode)
		}))
	case "transactional_id Describe":
		return authVerdict(retried(func() error {
			req := kmsg.NewPtrDescribeTransactionsRequest()
			req.TransactionalIDs = []string{name}
			resp, err := req.RequestWith(ctx, cl)
			if err != nil {
				return err
			}
			if len(resp.TransactionStates) != 1 {
				return fmt.Errorf("%d states for one transactional id", len(resp.TransactionStates))
			}
			return code(resp.TransactionStates[0].ErrorCode)
		}))
	}
	b.t.Fatalf("%s on a %s is not asked of Kafka", op, typ)
	return ""
}

// rightAt is the effect that the rights of Koncierge give an operation from a host: the effect
// of the hosts that the ACLs do not name, unless the host is named.
func rightAt(rights []accessRight, op, host string) string {
	for _, r := range rights {
		if r.Operation != op {
			continue
		}
		for _, h := range r.Hosts {
			if h.Host == host {
				return h.Effect
			}
		}
		return r.Effect
	}
	return "none"
}

// resourceVerdictAt reads one verdict from the answer about a resource: the rights of the
// principal, else those of everyone (User:*), from a host.
func resourceVerdictAt(a accessAnswer, principal, op, host string) string {
	if a.Resource == nil {
		return "no resource in the answer"
	}
	for _, name := range []string{principal, "User:*"} {
		for _, p := range a.Resource.Principals {
			if p.Principal == name {
				if rightAt(p.Rights, op, host) == "allow" {
					return allowed
				}
				return denied
			}
		}
	}
	return denied
}

// principalVerdictAt reads one verdict from the answer about a principal: the patterns of that
// type that reach the resource, a denial winning over an allowance.
func principalVerdictAt(a accessAnswer, typ, name, op, host string) string {
	if a.Principal == nil {
		return "no principal in the answer"
	}
	allow, deny := false, false
	for _, p := range a.Principal.Patterns {
		if p.ResourceType != typ {
			continue
		}
		reaches := (p.Pattern == "literal" && (p.Name == "*" || p.Name == name)) || (p.Pattern == "prefixed" && strings.HasPrefix(name, p.Name))
		if !reaches {
			continue
		}
		switch rightAt(p.Rights, op, host) {
		case "allow":
			allow = true
		case "deny":
			deny = true
		}
	}
	if allow && !deny {
		return allowed
	}
	return denied
}

// criterion3b: what Kafka does on groups, the cluster and transactional ids, and for the ACLs of
// one host, against the rights that Koncierge shows, by resource and by principal.
func (r *secureRun) criterion3b(rb *resBench) {
	t, b := r.t, r.b
	t.Logf("--- criterion 3b: the rights on groups, the cluster, transactional ids and hosts, against what Kafka does")
	clients := map[string]*kgo.Client{}
	byPrincipal := map[string]accessAnswer{}
	counts := map[string]int{}
	perType := map[string]int{}
	for _, c := range rb.cases {
		if clients[c.principal] == nil {
			clients[c.principal] = b.scram(c.principal, "pw-"+c.principal)
			byPrincipal[c.principal] = r.accessOfPrincipal("User:" + c.principal)
			if a := byPrincipal[c.principal]; a.State != "ok" || a.Principal == nil {
				t.Fatalf("access of %s: %+v", c.principal, a)
			}
		}
		var byRes accessAnswer
		r.getJSON(r.path("secure", "/security/access?resource="+url.QueryEscape(c.typ+":"+c.name)), &byRes)
		if byRes.State != "ok" || byRes.Resource == nil {
			t.Fatalf("access of %s:%s: %+v", c.typ, c.name, byRes)
		}
		for _, op := range c.ops {
			kafka := b.kafkaDoesOn(clients[c.principal], c.principal, c.typ, c.name, op)
			counts[kafka]++
			perType[c.typ]++
			res := resourceVerdictAt(byRes, "User:"+c.principal, op, rb.me)
			pri := principalVerdictAt(byPrincipal[c.principal], c.typ, c.name, op, rb.me)
			if kafka != res || kafka != pri {
				t.Errorf("User:%s %s on %s:%s from %s: Kafka %s, Koncierge by resource %s, by principal %s", c.principal, op, c.typ, c.name, rb.me, kafka, res, pri)
			}
			if c.other == nil {
				continue
			}
			want := c.other[op]
			res = resourceVerdictAt(byRes, "User:"+c.principal, op, otherHost)
			pri = principalVerdictAt(byPrincipal[c.principal], c.typ, c.name, op, otherHost)
			if res != want || pri != want {
				t.Errorf("User:%s %s on %s:%s from %s (not tried: the ACLs say %s): Koncierge by resource %s, by principal %s", c.principal, op, c.typ, c.name, otherHost, want, res, pri)
			}
		}
	}
	t.Logf("fact: criterion 3b, %d cases of principal, resource and operation (%v), Kafka says %v", counts[allowed]+counts[denied], perType, counts)
	if counts[allowed] < 30 || counts[denied] < 30 || len(counts) != 2 {
		t.Errorf("the table is degenerate: %v", counts)
	}
	r.criterionContainer(rb)
	t.Logf("fact: ClusterAction on the cluster is not tried: no request of a client takes it (only a broker's)")
}

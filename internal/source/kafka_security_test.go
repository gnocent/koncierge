package source

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"
	"github.com/twmb/franz-go/pkg/kversion"
	"github.com/twmb/franz-go/pkg/sasl/scram"

	"koncierge/internal/config"
	"koncierge/internal/kafkaclient"
	"koncierge/internal/security"
)

// aclOf is an ACL written short, from the host of the tests unless said.
func aclOf(t security.ResourceType, p security.Pattern, name, principal string, op security.Operation, perm security.Permission, host ...string) security.ACL {
	h := "*"
	if len(host) > 0 {
		h = host[0]
	}
	return security.ACL{ResourceType: t, Pattern: p, Name: name, Principal: principal, Host: h, Operation: op, Permission: perm}
}

// secureFake starts a kfake cluster that checks ACLs, whose superuser root signs
// in with SCRAM-SHA-256, and a source that signs in as root.
func secureFake(t *testing.T, opts ...kfake.Opt) (*kfake.Cluster, *Kafka, *kgo.Client) {
	t.Helper()
	fc, err := kfake.NewCluster(append([]kfake.Opt{
		kfake.NumBrokers(1), kfake.EnableSASL(), kfake.EnableACLs(), kfake.Superuser("SCRAM-SHA-256", "root", "root"),
	}, opts...)...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fc.Close)
	return fc, kafkaAs(t, fc, "root", "root"), signedIn(t, fc, "root", "root", kversion.Stable())
}

// kafkaAs is a source that signs in as a user of the fake cluster.
func kafkaAs(t *testing.T, fc *kfake.Cluster, user, pass string) *Kafka {
	t.Helper()
	cl, err := kafkaclient.New(config.Cluster{
		ID: "fake", ClientID: "koncierge", Bootstrap: fc.ListenAddrs(),
		SASL: config.SASL{Mechanism: "SCRAM-SHA-256", Username: user, Password: pass},
	})
	if err != nil {
		t.Fatal(err)
	}
	k := NewKafka(cl, KafkaOptions{})
	t.Cleanup(k.Close)
	return k
}

// signedIn is a client of the fake cluster that signs in as a user, and speaks
// the requests of an older Kafka, so that the topics are named in them.
func signedIn(t *testing.T, fc *kfake.Cluster, user, pass string, versions *kversion.Versions) *kgo.Client {
	t.Helper()
	cl, err := kgo.NewClient(kgo.SeedBrokers(fc.ListenAddrs()...), kgo.MaxVersions(versions),
		kgo.SASL(scram.Auth{User: user, Pass: pass}.AsSha256Mechanism()), kgo.DisableIdempotentWrite())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cl.Close)
	return cl
}

// createACLs has the cluster take ACLs, as the client of root.
func createACLs(t *testing.T, root *kgo.Client, acls []security.ACL) {
	t.Helper()
	req := kmsg.NewPtrCreateACLsRequest()
	for _, a := range acls {
		c := kmsg.NewCreateACLsRequestCreation()
		var err error
		if c.ResourceType, err = kmsg.ParseACLResourceType(string(a.ResourceType)); err != nil {
			t.Fatal(err)
		}
		if c.ResourcePatternType, err = kmsg.ParseACLResourcePatternType(string(a.Pattern)); err != nil {
			t.Fatal(err)
		}
		if c.Operation, err = kmsg.ParseACLOperation(string(a.Operation)); err != nil {
			t.Fatal(err)
		}
		if c.PermissionType, err = kmsg.ParseACLPermissionType(string(a.Permission)); err != nil {
			t.Fatal(err)
		}
		c.ResourceName, c.Principal, c.Host = a.Name, a.Principal, a.Host
		req.Creations = append(req.Creations, c)
	}
	resp, err := req.RequestWith(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range resp.Results {
		if r.ErrorCode != 0 {
			t.Fatalf("create ACLs: %v", kerr.ErrorForCode(r.ErrorCode))
		}
	}
}

func TestReadsTheACLsTheSCRAMAccountsAndTheQuotas(t *testing.T) {
	_, k, root := secureFake(t, kfake.SeedTopics(1, "orders"),
		kfake.User("SCRAM-SHA-256", "alice", "pw"), kfake.User("SCRAM-SHA-512", "alice", "pw"), kfake.User("SCRAM-SHA-512", "bob", "pw"))
	want := []security.ACL{
		aclOf(security.Topic, security.Prefixed, "sales.", "User:alice", security.Write, security.Allow),
		aclOf(security.Topic, security.Literal, "orders", "User:bob", security.Read, security.Deny, "10.0.0.1"),
		aclOf(security.Group, security.Literal, "*", "User:*", security.Describe, security.Allow),
		aclOf(security.Cluster, security.Literal, security.ClusterName, "User:ops", security.DescribeConfigs, security.Allow),
		aclOf(security.TransactionalID, security.Prefixed, "tx-", "User:alice", security.Write, security.Allow),
		aclOf(security.Topic, security.Literal, "orders", "User:alice", security.All, security.Allow),
	}
	createACLs(t, root, want)
	ctx := context.Background()

	got, err := k.ACLs(ctx)
	if err != nil {
		t.Fatal(err)
	}
	less := func(a, b security.ACL) int { return strings.Compare(fmt.Sprint(a), fmt.Sprint(b)) }
	slices.SortFunc(got, less)
	slices.SortFunc(want, less)
	if !slices.Equal(got, want) {
		t.Errorf("ACLs:\n%+v\nwant:\n%+v", got, want)
	}

	users, err := k.SCRAMUsers(ctx)
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string][]string{}
	for _, u := range users {
		for _, m := range u.Mechanisms {
			if m.Iterations < 4096 {
				t.Errorf("%s: %d iterations", u.Name, m.Iterations)
			}
			byName[u.Name] = append(byName[u.Name], m.Mechanism)
		}
	}
	for _, mechanisms := range byName {
		slices.Sort(mechanisms)
	}
	wantUsers := map[string][]string{"root": {"SCRAM-SHA-256"}, "alice": {"SCRAM-SHA-256", "SCRAM-SHA-512"}, "bob": {"SCRAM-SHA-512"}}
	if fmt.Sprint(byName) != fmt.Sprint(wantUsers) {
		t.Errorf("accounts: %v, want %v", byName, wantUsers)
	}

	// Quotas: a user, a default, a client, a user and a client, an address.
	adm := kadm.NewClient(root)
	str := func(s string) *string { return &s }
	set := func(key string, value float64, entity ...kadm.ClientQuotaEntityComponent) {
		res, err := adm.AlterClientQuotas(ctx, []kadm.AlterClientQuotaEntry{{Entity: entity, Ops: []kadm.AlterClientQuotaOp{{Key: key, Value: value}}}})
		if err != nil || res[0].Err != nil {
			t.Fatalf("set %s: %v %v", key, err, res)
		}
	}
	set("producer_byte_rate", 1048576, kadm.ClientQuotaEntityComponent{Type: "user", Name: str("alice")})
	set("consumer_byte_rate", 2048, kadm.ClientQuotaEntityComponent{Type: "user"})
	set("request_percentage", 25, kadm.ClientQuotaEntityComponent{Type: "client-id", Name: str("etl")})
	set("producer_byte_rate", 512, kadm.ClientQuotaEntityComponent{Type: "user", Name: str("bob")}, kadm.ClientQuotaEntityComponent{Type: "client-id", Name: str("etl")})
	set("connection_creation_rate", 5, kadm.ClientQuotaEntityComponent{Type: "ip", Name: str("10.9.9.9")})
	quotas, err := k.Quotas(ctx)
	if err != nil {
		t.Fatal(err)
	}
	slices.SortFunc(quotas, security.CompareQuotas) // Kafka lists them in no order: the cluster layer sorts them
	var lines []string
	for _, q := range quotas {
		var parts []string
		for _, e := range q.Entity {
			parts = append(parts, e.Type+"="+e.Name)
		}
		var values []string
		for key, v := range q.Values {
			values = append(values, fmt.Sprintf("%s:%g", key, v))
		}
		lines = append(lines, strings.Join(parts, "+")+" "+strings.Join(values, ","))
	}
	// Users first, then clients, then addresses; the default of a type before its names.
	wantQuotas := []string{
		"user= consumer_byte_rate:2048",
		"user=alice producer_byte_rate:1.048576e+06",
		"user=bob+client-id=etl producer_byte_rate:512",
		"client-id=etl request_percentage:25",
		"ip=10.9.9.9 connection_creation_rate:5",
	}
	if !slices.Equal(lines, wantQuotas) {
		t.Errorf("quotas:\n%s\nwant:\n%s", strings.Join(lines, "\n"), strings.Join(wantQuotas, "\n"))
	}
}

// A cluster whose ACLs are empty gives an empty list, not an error.
func TestAnEmptyListIsNotAState(t *testing.T) {
	_, k, _ := secureFake(t)
	acls, err := k.ACLs(context.Background())
	if err != nil || len(acls) != 0 {
		t.Errorf("%v, %v", acls, err)
	}
	users, err := k.SCRAMUsers(context.Background())
	if err != nil || len(users) != 1 || users[0].Name != "root" {
		t.Errorf("%v, %v", users, err)
	}
	quotas, err := k.Quotas(context.Background())
	if err != nil || len(quotas) != 0 {
		t.Errorf("%v, %v", quotas, err)
	}
}

// Without an authorizer, Kafka answers SECURITY_DISABLED to the request that
// lists ACLs. kfake does not: without EnableACLs it lists none, as it does
// with them and none created. The answer is played here, as Kafka gives it.
func TestNoAuthorizer(t *testing.T) {
	fc, err := kfake.NewCluster(kfake.NumBrokers(1))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fc.Close)
	cl, err := kafkaclient.New(config.Cluster{ID: "fake", ClientID: "koncierge", Bootstrap: fc.ListenAddrs()})
	if err != nil {
		t.Fatal(err)
	}
	src := NewKafka(cl, KafkaOptions{})
	t.Cleanup(src.Close)
	// kfake, as it is: an empty list.
	if acls, err := src.ACLs(context.Background()); err != nil || len(acls) != 0 {
		t.Fatalf("kfake without ACLs: %v, %v", acls, err)
	}
	fc.ControlKey(int16(kmsg.DescribeACLs), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		resp := req.ResponseKind().(*kmsg.DescribeACLsResponse)
		resp.ErrorCode = kerr.SecurityDisabled.Code
		resp.ErrorMessage = kmsg.StringPtr("No Authorizer is configured on the broker")
		return resp, nil, true
	})
	_, err = src.ACLs(context.Background())
	if !errors.Is(err, security.ErrNoAuthorizer) || security.StateOf(err) != security.StateNoAuthorizer || !strings.Contains(err.Error(), "No Authorizer is configured") {
		t.Errorf("%v", err)
	}
	// The accounts and the quotas do not need an authorizer.
	if _, err := src.SCRAMUsers(context.Background()); err != nil {
		t.Errorf("accounts: %v", err)
	}
	if _, err := src.Quotas(context.Background()); err != nil {
		t.Errorf("quotas: %v", err)
	}
}

// An account that may not describe the cluster is told so, whatever it reads.
func TestReadRefused(t *testing.T) {
	fc, _, root := secureFake(t, kfake.SeedTopics(1, "orders"), kfake.User("SCRAM-SHA-256", "watch", "pw"))
	createACLs(t, root, []security.ACL{aclOf(security.Topic, security.Literal, "orders", "User:watch", security.Describe, security.Allow)})
	k := kafkaAs(t, fc, "watch", "pw")
	ctx := context.Background()
	for what, read := range map[string]func() error{
		"ACLs":     func() error { _, err := k.ACLs(ctx); return err },
		"accounts": func() error { _, err := k.SCRAMUsers(ctx); return err },
		"quotas":   func() error { _, err := k.Quotas(ctx); return err },
	} {
		err := read()
		if !errors.Is(err, security.ErrDenied) || security.StateOf(err) != security.StateDenied {
			t.Errorf("%s: %v", what, err)
		}
	}
	// With the right on the cluster, it reads.
	createACLs(t, root, []security.ACL{
		aclOf(security.Cluster, security.Literal, security.ClusterName, "User:watch", security.Describe, security.Allow),
		aclOf(security.Cluster, security.Literal, security.ClusterName, "User:watch", security.DescribeConfigs, security.Allow),
	})
	for what, read := range map[string]func() error{
		"ACLs":     func() error { _, err := k.ACLs(ctx); return err },
		"accounts": func() error { _, err := k.SCRAMUsers(ctx); return err },
		"quotas":   func() error { _, err := k.Quotas(ctx); return err },
	} {
		if err := read(); err != nil {
			t.Errorf("%s: %v", what, err)
		}
	}
}

// A cluster that does not know the requests is told so too.
func TestUnsupportedRequests(t *testing.T) {
	fc, err := kfake.NewCluster(kfake.NumBrokers(1), kfake.MaxVersions(kversion.V2_3_0()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fc.Close)
	cl, err := kafkaclient.New(config.Cluster{ID: "fake", ClientID: "koncierge", Bootstrap: fc.ListenAddrs()})
	if err != nil {
		t.Fatal(err)
	}
	k := NewKafka(cl, KafkaOptions{})
	t.Cleanup(k.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if _, err := k.SCRAMUsers(ctx); security.StateOf(err) != security.StateUnsupported {
		t.Errorf("accounts: %v", err)
	}
	if _, err := k.Quotas(ctx); security.StateOf(err) != security.StateUnsupported {
		t.Errorf("quotas: %v", err)
	}
}

// ---- the effective rights, against the authorizer of kfake --------------------------

// The brokers hide super.users and allow.everyone.if.no.acl.found; kfake does
// not know the second and refuses what no ACL allows, as Kafka does by default.
var kfakeSettings = security.Settings{SuperUsersKnown: true, SuperUsers: []string{"User:root"}, AllowEveryone: new(bool)}

// A request that a user sends to the broker, and whether the answer refuses it.
type oracle struct {
	t      *testing.T
	broker *kgo.Broker
}

func (o oracle) ask(req kmsg.Request) kmsg.Response {
	o.t.Helper()
	resp, err := o.broker.RetriableRequest(context.Background(), req)
	if err != nil {
		o.t.Fatal(err)
	}
	return resp
}

// refused sends the request that needs an operation on a resource: it is refused
// when the answer says that the right is missing, and not when it fails for any
// other reason (the record is corrupt, the group needs a member ID).
func (o oracle) refused(t security.ResourceType, name string, op security.Operation) bool {
	o.t.Helper()
	topicAuth, groupAuth, clusterAuth := kerr.TopicAuthorizationFailed.Code, kerr.GroupAuthorizationFailed.Code, kerr.ClusterAuthorizationFailed.Code
	switch {
	case t == security.Topic && op == security.Write:
		req := kmsg.NewPtrProduceRequest()
		req.Acks = 1
		rt := kmsg.NewProduceRequestTopic()
		rt.Topic = name
		rp := kmsg.NewProduceRequestTopicPartition()
		rt.Partitions = append(rt.Partitions, rp)
		req.Topics = append(req.Topics, rt)
		return o.ask(req).(*kmsg.ProduceResponse).Topics[0].Partitions[0].ErrorCode == topicAuth
	case t == security.Topic && op == security.Read:
		req := kmsg.NewPtrFetchRequest()
		req.MaxWaitMillis = 0
		rt := kmsg.NewFetchRequestTopic()
		rt.Topic = name
		rp := kmsg.NewFetchRequestTopicPartition()
		rp.PartitionMaxBytes = 1 << 10
		rt.Partitions = append(rt.Partitions, rp)
		req.Topics = append(req.Topics, rt)
		return o.ask(req).(*kmsg.FetchResponse).Topics[0].Partitions[0].ErrorCode == topicAuth
	case t == security.Topic && op == security.Describe:
		req := kmsg.NewPtrMetadataRequest()
		rt := kmsg.NewMetadataRequestTopic()
		rt.Topic = kmsg.StringPtr(name)
		req.Topics = append(req.Topics, rt)
		return o.ask(req).(*kmsg.MetadataResponse).Topics[0].ErrorCode == topicAuth
	case t == security.Group && op == security.Read:
		req := kmsg.NewPtrJoinGroupRequest()
		req.Group, req.ProtocolType = name, "consumer"
		req.SessionTimeoutMillis, req.RebalanceTimeoutMillis = 10_000, 10_000
		p := kmsg.NewJoinGroupRequestProtocol()
		p.Name = "range"
		req.Protocols = append(req.Protocols, p)
		return o.ask(req).(*kmsg.JoinGroupResponse).ErrorCode == groupAuth
	case t == security.Group && op == security.Describe:
		req := kmsg.NewPtrDescribeGroupsRequest()
		req.Groups = []string{name}
		return o.ask(req).(*kmsg.DescribeGroupsResponse).Groups[0].ErrorCode == groupAuth
	case t == security.Cluster && op == security.Describe:
		return o.ask(kmsg.NewPtrDescribeUserSCRAMCredentialsRequest()).(*kmsg.DescribeUserSCRAMCredentialsResponse).ErrorCode == clusterAuth
	case t == security.Cluster && op == security.DescribeConfigs:
		return o.ask(kmsg.NewPtrDescribeClientQuotasRequest()).(*kmsg.DescribeClientQuotasResponse).ErrorCode == clusterAuth
	}
	o.t.Fatalf("no request for %s %s", t, op)
	return false
}

// The evaluator says what kfake does, for a set of ACLs that has literal names,
// prefixes, the wildcards of resource and of principal, hosts, denials, All and
// the operations that imply Describe: each account is made to produce, to fetch,
// to join a group and to ask metadata, and the answer is the verdict.
func TestEffectiveRightsAreThoseOfKfake(t *testing.T) {
	const here = "127.0.0.1" // the address kfake sees the clients from
	topics := []string{
		"orders", "sales.eu", "sales.us", "sale", "pub.news", "from-here", "from-there", "team.public", "team.secret", "locked",
		"imp-read", "imp-write", "imp-delete", "imp-alter", "imp-altercfg", "imp-describe", "deny-read", "deny-describe",
		"everything", "nothing", "covered-by-nobody", "wild",
	}
	groups := []string{"g-orders", "g-bill-eu", "g-bill", "g-del", "g-other", "g-covered-by-nobody"}
	users := []string{"alice", "bob", "carol", "dave", "erin", "frank", "gina", "hank", "ivy", "ops", "stranger", "root"}
	var opts []kfake.Opt
	opts = append(opts, kfake.SeedTopics(1, topics...))
	for _, u := range users[:len(users)-1] { // root exists
		opts = append(opts, kfake.User("SCRAM-SHA-256", u, "pw-"+u))
	}
	fc, k, root := secureFake(t, opts...)

	const (
		tp, gp = security.Topic, security.Group
		lit    = security.Literal
		pre    = security.Prefixed
		al, dn = security.Allow, security.Deny
	)
	acls := []security.ACL{
		aclOf(tp, lit, "orders", "User:alice", security.Read, al),
		aclOf(tp, pre, "sales.", "User:bob", security.Write, al),
		aclOf(tp, pre, "pub.", "User:*", security.Read, al),
		aclOf(tp, lit, "from-here", "User:carol", security.Read, al, here),
		aclOf(tp, lit, "from-there", "User:carol", security.Read, al, "10.9.9.9"),
		aclOf(tp, pre, "team.", "User:dave", security.Read, al),
		aclOf(tp, lit, "team.secret", "User:dave", security.Read, dn),
		aclOf(tp, lit, "locked", "User:erin", security.Read, al),
		aclOf(tp, lit, "locked", "User:*", security.Read, dn),
		aclOf(tp, lit, "imp-read", "User:frank", security.Read, al),
		aclOf(tp, lit, "imp-write", "User:frank", security.Write, al),
		aclOf(tp, lit, "imp-delete", "User:frank", security.Delete, al),
		aclOf(tp, lit, "imp-alter", "User:frank", security.Alter, al),
		aclOf(tp, lit, "imp-altercfg", "User:frank", security.AlterConfigs, al),
		aclOf(tp, lit, "imp-describe", "User:frank", security.Describe, al),
		aclOf(tp, lit, "deny-read", "User:gina", security.Read, dn),
		aclOf(tp, lit, "deny-read", "User:gina", security.Describe, al),
		aclOf(tp, lit, "deny-describe", "User:gina", security.Describe, dn),
		aclOf(tp, lit, "deny-describe", "User:gina", security.Read, al),
		aclOf(tp, lit, "everything", "User:hank", security.All, al),
		aclOf(tp, lit, "nothing", "User:hank", security.All, dn),
		aclOf(tp, lit, "nothing", "User:hank", security.Read, al),
		aclOf(tp, lit, "wild", "User:*", security.Write, al, "10.9.9.9"),
		aclOf(tp, lit, "wild", "User:ivy", security.Describe, dn, here),
		aclOf(gp, lit, "g-orders", "User:ivy", security.Read, al),
		aclOf(gp, pre, "g-bill-", "User:ivy", security.Read, al),
		aclOf(gp, lit, "*", "User:erin", security.Describe, al),
		aclOf(gp, lit, "g-del", "User:frank", security.Delete, al),
		aclOf(gp, lit, "g-other", "User:ivy", security.Read, dn),
		aclOf(gp, lit, "g-other", "User:*", security.Read, al),
		aclOf(security.Cluster, lit, security.ClusterName, "User:ops", security.Describe, al),
		aclOf(security.Cluster, lit, security.ClusterName, "User:ops", security.DescribeConfigs, al),
		aclOf(security.Cluster, lit, security.ClusterName, "User:frank", security.AlterConfigs, al),
		aclOf(security.Cluster, lit, security.ClusterName, "User:ivy", security.Alter, al),
		aclOf(security.Cluster, lit, security.ClusterName, "User:hank", security.All, al),
		aclOf(security.Cluster, lit, security.ClusterName, "User:dave", security.Describe, dn),
		aclOf(security.Cluster, lit, security.ClusterName, "User:*", security.Describe, al),
	}
	createACLs(t, root, acls)

	// What Koncierge reads of the cluster is what the evaluator works on.
	read, err := k.ACLs(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(read) != len(acls) {
		t.Fatalf("%d ACLs read, %d created", len(read), len(acls))
	}
	x := security.NewIndex(read)

	type question struct {
		t    security.ResourceType
		name string
		ops  []security.Operation
	}
	var questions []question
	for _, name := range topics {
		questions = append(questions, question{tp, name, []security.Operation{security.Write, security.Read, security.Describe}})
	}
	for _, name := range groups {
		questions = append(questions, question{gp, name, []security.Operation{security.Read, security.Describe}})
	}
	questions = append(questions, question{security.Cluster, security.ClusterName, []security.Operation{security.Describe, security.DescribeConfigs}})

	ctx := context.Background()
	asked, allowed := 0, 0
	for _, user := range users {
		pass := "pw-" + user
		if user == "root" {
			pass = "root"
		}
		cl := signedIn(t, fc, user, pass, kversion.V2_8_0())
		if _, err := cl.Request(ctx, kmsg.NewPtrMetadataRequest()); err != nil { // finds the brokers
			t.Fatalf("%s: %v", user, err)
		}
		o := oracle{t: t, broker: cl.DiscoveredBrokers()[0]}
		for _, q := range questions {
			for _, op := range q.ops {
				verdict := x.Authorize("User:"+user, here, q.t, q.name, op, kfakeSettings)
				refused := o.refused(q.t, q.name, op)
				asked++
				if verdict.Result == security.Allowed {
					allowed++
				}
				if (verdict.Result == security.Allowed) == refused {
					t.Errorf("%s may %s %s %s? the evaluator says %s (%s), kfake refuses: %v", user, op, q.t, q.name, verdict.Result, verdict.Reason, refused)
				}
			}
		}
	}
	// A comparison that finds only one answer proves nothing.
	if asked < 800 || allowed < 60 || asked-allowed < 400 {
		t.Errorf("%d requests, %d allowed", asked, allowed)
	}
	if !t.Failed() {
		t.Logf("%d requests, %d allowed, %d refused: the evaluator and kfake agree on every one", asked, allowed, asked-allowed)
	}
}

package clustercheck

import (
	"context"
	"math"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"

	"koncierge/internal/config"
	"koncierge/internal/security"
)

func tileByCode(t *testing.T, tiles []RightTile) map[string]RightTile {
	t.Helper()
	want := []string{TileTopics, TileGroups, TileBrokerConfigs, TileTopicConfigs, TileACLs, TileLogDirs, TileMessages}
	if len(tiles) != len(want) {
		t.Fatalf("%d tiles: %+v", len(tiles), tiles)
	}
	m := map[string]RightTile{}
	for i, w := range want {
		if tiles[i].Code != w {
			t.Fatalf("tile %d is %q, want %q", i, tiles[i].Code, w)
		}
		m[w] = tiles[i]
	}
	return m
}

func TestRightsAllGranted(t *testing.T) {
	fc := fake(t, kfake.NumBrokers(1), kfake.SeedTopics(1, "orders"))
	m := tileByCode(t, Rights(context.Background(), config.Cluster{ID: "f", Bootstrap: fc.ListenAddrs()}))
	for _, code := range []string{TileTopics, TileBrokerConfigs, TileTopicConfigs, TileLogDirs} {
		if m[code].State != RightOK || m[code].Command != "" {
			t.Errorf("%s: %+v", code, m[code])
		}
	}
	for code, tile := range m {
		if tile.State == RightMissing {
			t.Errorf("%s missing on a cluster without ACL: %+v", code, tile)
		}
	}
}

// DescribeConfigs on the topics is refused: the tile is missing, with the command that grants it.
func TestRightsMissingTopicConfigs(t *testing.T) {
	fc := fake(t, kfake.NumBrokers(1), kfake.SeedTopics(1, "orders"))
	fc.ControlKey(int16(kmsg.DescribeConfigs), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		r := req.(*kmsg.DescribeConfigsRequest)
		resp := req.ResponseKind().(*kmsg.DescribeConfigsResponse)
		for _, rr := range r.Resources {
			res := kmsg.NewDescribeConfigsResponseResource()
			res.ResourceType, res.ResourceName = rr.ResourceType, rr.ResourceName
			if rr.ResourceType == kmsg.ConfigResourceTypeTopic {
				res.ErrorCode = 29 // TOPIC_AUTHORIZATION_FAILED
			}
			resp.Resources = append(resp.Resources, res)
		}
		return resp, nil, true
	})
	m := tileByCode(t, Rights(context.Background(), config.Cluster{ID: "f", Bootstrap: fc.ListenAddrs(),
		Principal: "koncierge"}))
	tc := m[TileTopicConfigs]
	if tc.State != RightMissing {
		t.Fatalf("%+v", tc)
	}
	for _, w := range []string{"kafka-acls.sh", "--bootstrap-server " + fc.ListenAddrs()[0], "--allow-principal User:koncierge", "--command-config admin.properties", "--operation DescribeConfigs", "--topic '*'"} {
		if !strings.Contains(tc.Command, w) {
			t.Errorf("command lacks %q: %s", w, tc.Command)
		}
	}
	if m[TileBrokerConfigs].State == RightMissing {
		t.Errorf("broker configs: %+v", m[TileBrokerConfigs])
	}
}

func TestRightsUnreachable(t *testing.T) {
	for _, tile := range Rights(context.Background(), config.Cluster{ID: "f", Bootstrap: []string{closedAddr(t)}}) {
		if tile.State != RightUnknown || tile.Cause == "" || tile.Command != "" {
			t.Errorf("%+v", tile)
		}
	}
}

func TestPrincipalOf(t *testing.T) {
	for _, c := range []struct {
		cfg  config.Cluster
		want string
	}{
		{config.Cluster{Principal: "CN=k"}, "User:CN=k"},
		{config.Cluster{Principal: "User:CN=k"}, "User:CN=k"},
		{config.Cluster{SASL: config.SASL{Mechanism: "PLAIN", Username: "u"}, Principal: "x"}, "User:u"},
		{config.Cluster{}, "User:<principal>"},
	} {
		if got := principalOf(c.cfg); got != c.want {
			t.Errorf("%+v: %q, want %q", c.cfg, got, c.want)
		}
	}
}

// authorize has the fake brokers answer the operations authorized of the topics, as an authorizer would (kfake computes none), and
// counts the Fetch requests received.
func authorize(fc *kfake.Cluster, topics map[string]int32) *atomic.Int32 {
	var fetches atomic.Int32
	fc.ControlKey(int16(kmsg.Fetch), func(kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		fetches.Add(1)
		return nil, nil, false
	})
	fc.ControlKey(int16(kmsg.Metadata), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		if !req.(*kmsg.MetadataRequest).IncludeTopicAuthorizedOperations {
			return nil, nil, false
		}
		resp := req.ResponseKind().(*kmsg.MetadataResponse)
		for name, ops := range topics {
			tp := kmsg.NewMetadataResponseTopic()
			tp.Topic = &name
			tp.AuthorizedOperations = ops
			resp.Topics = append(resp.Topics, tp)
		}
		return resp, nil, true
	})
	return &fetches
}

func ops(o ...kadm.ACLOperation) int32 {
	var b int32
	for _, op := range o {
		b |= 1 << int32(op)
	}
	return b
}

// The tile of the messages is the seventh, tried by asking the brokers: no message is read.
func TestRightsMessages(t *testing.T) {
	read, see := ops(kadm.OpRead, kadm.OpDescribe), ops(kadm.OpDescribe)
	for _, c := range []struct {
		name         string
		topics       map[string]int32
		state        string
		have, of     int
		command, why bool
	}{
		{"all readable", map[string]int32{"a": read, "b": read, "c": read}, RightOK, 3, 3, false, false},
		{"one in three", map[string]int32{"a": read, "b": see, "c": see}, RightPartial, 1, 3, true, false},
		{"none", map[string]int32{"a": see, "b": see}, RightMissing, 0, 2, true, false},
		{"no topic", map[string]int32{}, RightNone, 0, 0, false, true},
		{"internal topics only", map[string]int32{"__consumer_offsets": read}, RightNone, 0, 0, false, true},
		{"internal topics are not counted", map[string]int32{"__consumer_offsets": see, "a": read}, RightOK, 1, 1, false, false},
		{"reports nothing", map[string]int32{"a": math.MinInt32}, RightUnknown, 0, 0, false, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			opts := []kfake.Opt{kfake.NumBrokers(1)}
			if len(c.topics) > 0 {
				opts = append(opts, kfake.SeedTopics(1, "orders"))
			}
			fc := fake(t, opts...)
			fetches := authorize(fc, c.topics)
			m := tileByCode(t, Rights(context.Background(), config.Cluster{ID: "f", Bootstrap: fc.ListenAddrs(), Principal: "koncierge"}))
			got := m[TileMessages]
			if got.State != c.state || got.Have != c.have || got.Of != c.of || (got.Command != "") != c.command || (got.Cause != "") != c.why {
				t.Errorf("%+v", got)
			}
			if c.command && !strings.Contains(security.OneLine(got.Command), "--operation Read --topic '*'") {
				t.Errorf("command: %s", got.Command)
			}
			if n := fetches.Load(); n != 0 {
				t.Errorf("%d Fetch requests: a message was read", n)
			}
		})
	}
}

// On a cluster without authorizer everything is allowed: the tile is ok. A message is waiting in orders, and none is read.
func TestRightsMessagesWithoutAuthorizer(t *testing.T) {
	fc := fake(t, kfake.NumBrokers(1), kfake.SeedTopics(1, "orders"))
	pc, err := kgo.NewClient(kgo.SeedBrokers(fc.ListenAddrs()...))
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	if err := pc.ProduceSync(context.Background(), &kgo.Record{Topic: "orders", Value: []byte("hello")}).FirstErr(); err != nil {
		t.Fatal(err)
	}
	var fetches atomic.Int32
	fc.ControlKey(int16(kmsg.Fetch), func(kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		fetches.Add(1)
		return nil, nil, false
	})
	m := tileByCode(t, Rights(context.Background(), config.Cluster{ID: "f", Bootstrap: fc.ListenAddrs()}))
	if m[TileMessages].State != RightOK || fetches.Load() != 0 {
		t.Errorf("%+v, %d fetches", m[TileMessages], fetches.Load())
	}
}

// aclsAnswer has the fake brokers answer DescribeACLs with an error, or with one ACL that lets named Describe the resource (none when
// named is empty).
func aclsAnswer(fc *kfake.Cluster, code int16, resource kmsg.ACLResourceType, named string) {
	fc.ControlKey(int16(kmsg.DescribeACLs), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		resp := req.ResponseKind().(*kmsg.DescribeACLsResponse)
		resp.ErrorCode = code
		if named != "" {
			a := kmsg.NewDescribeACLsResponseResourceACL()
			a.Principal, a.Host, a.Operation, a.PermissionType = named, "*", kmsg.ACLOperationDescribe, kmsg.ACLPermissionTypeAllow
			r := kmsg.NewDescribeACLsResponseResource()
			r.ResourceType, r.ResourceName, r.ResourcePatternType = resource, "kafka-cluster", kmsg.ACLResourcePatternTypeLiteral
			r.ACLs = append(r.ACLs, a)
			resp.Resources = append(resp.Resources, r)
		}
		return resp, nil, true
	})
}

// A new account sees no topic and no group: Kafka answers empty lists, not refusals. The tiles stay unknown, and give the command
// that proves them to an account that lacks rights: one that is refused the ACLs, or that an ACL lets read them. An account that reads
// them while no ACL names it is a super user, or is let in by allow.everyone.if.no.acl.found: the first ACL on every group would close
// them to all the others. Without SASL the name that the brokers give is not sure: any ACL of the cluster counts. Without an
// authorizer, or when the reading failed, nothing is known.
func TestRightsUnprovedCommands(t *testing.T) {
	const cluster, topic = kmsg.ACLResourceTypeCluster, kmsg.ACLResourceTypeTopic
	for _, c := range []struct {
		name     string
		code     int16
		resource kmsg.ACLResourceType
		named    string
		sasl     bool
		want     bool
	}{
		{"acls refused", 31, cluster, "", true, true},
		{"acls read, one names the account", 0, cluster, "User:koncierge", true, true},
		{"acls read, one names everyone", 0, cluster, "User:*", true, true},
		{"acls read, none at all: open to everyone, or a super user", 0, cluster, "", true, false},
		{"acls read, one names another account", 0, cluster, "User:other", true, false},
		{"acls read, one names the account elsewhere", 0, topic, "User:koncierge", true, false},
		{"name not sure, acls refused", 31, cluster, "", false, true},
		{"name not sure, acls read, one on the cluster", 0, cluster, "User:transformed", false, true},
		{"name not sure, acls read, none on the cluster", 0, topic, "User:transformed", false, false},
		{"no authorizer", 54, cluster, "", true, false},
		{"acls failed", -1, cluster, "", true, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			opts, cfg := []kfake.Opt{kfake.NumBrokers(1)}, config.Cluster{ID: "f", Principal: "koncierge"}
			if c.sasl {
				opts = append(opts, kfake.EnableSASL(), kfake.Superuser("PLAIN", "koncierge", "x"))
				cfg = config.Cluster{ID: "f", SASL: config.SASL{Mechanism: "PLAIN", Username: "koncierge", Password: "x"}}
			}
			fc := fake(t, opts...)
			cfg.Bootstrap = fc.ListenAddrs()
			fetches := authorize(fc, map[string]int32{})
			aclsAnswer(fc, c.code, c.resource, c.named)
			m := tileByCode(t, Rights(context.Background(), cfg))
			for code, wantCmd := range map[string]string{TileTopics: "--operation Describe --topic '*'", TileGroups: "--operation Describe --group '*'",
				TileTopicConfigs: "--operation DescribeConfigs --topic '*'", TileMessages: "--operation Read --topic '*'"} {
				got := m[code]
				if got.State == RightMissing || got.State == RightOK {
					t.Errorf("%s: %+v", code, got)
				}
				if has := got.Command != ""; has != c.want {
					t.Errorf("%s: command %q, wanted one: %v", code, got.Command, c.want)
				} else if has && !strings.Contains(security.OneLine(got.Command), wantCmd) {
					t.Errorf("%s: %s", code, got.Command)
				}
			}
			for _, code := range []string{TileBrokerConfigs, TileLogDirs} {
				if m[code].State == RightUnknown && m[code].Command != "" {
					t.Errorf("%s: a command for a right that is not proved: %+v", code, m[code])
				}
			}
			if fetches.Load() != 0 {
				t.Errorf("%d Fetch requests", fetches.Load())
			}
		})
	}
}

// A reading that failed says nothing of the right: no command, even to an account that lacks others.
func TestRightsFailedHasNoCommand(t *testing.T) {
	fc := fake(t, kfake.NumBrokers(1))
	authorize(fc, map[string]int32{})
	aclsAnswer(fc, 31, kmsg.ACLResourceTypeCluster, "")
	fc.ControlKey(int16(kmsg.ListGroups), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		resp := req.ResponseKind().(*kmsg.ListGroupsResponse)
		resp.ErrorCode = -1
		return resp, nil, true
	})
	m := tileByCode(t, Rights(context.Background(), config.Cluster{ID: "f", Bootstrap: fc.ListenAddrs(), Principal: "koncierge"}))
	if got := m[TileGroups]; got.State != RightUnknown || got.Command != "" {
		t.Errorf("groups: %+v", got)
	}
	if got := m[TileTopics]; got.State != RightUnknown || got.Command == "" {
		t.Errorf("topics: %+v", got)
	}
}

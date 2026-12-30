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
	for _, w := range []string{"kafka-acls.sh", "--bootstrap-server " + fc.ListenAddrs()[0], `"User:koncierge"`, "--operation DescribeConfigs", "--topic '*'"} {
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
			if c.command && !strings.Contains(got.Command, "--operation Read --topic '*'") {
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

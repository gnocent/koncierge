package clustercheck

import (
	"context"
	"strings"
	"testing"

	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kmsg"

	"koncierge/internal/config"
)

func tileByCode(t *testing.T, tiles []RightTile) map[string]RightTile {
	t.Helper()
	want := []string{TileTopics, TileGroups, TileBrokerConfigs, TileTopicConfigs, TileACLs, TileLogDirs}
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

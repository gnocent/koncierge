package api

import (
	"encoding/json"
	"strings"
	"testing"

	"koncierge/internal/auth"
)

// The arguments of a tool may carry clusters inside a list (compare: series): the hidden one is read at no depth, and the
// series of a hidden cluster goes whole.
func TestAuditHidesClustersDeepInArguments(t *testing.T) {
	dana := auth.User{Name: "dana", Role: auth.RoleOperator, Clusters: map[string]auth.Role{"c": auth.RoleNone}}
	got := string(visibleClusters(dana, json.RawMessage(`{"tool":"compare","args":{"series":[{"cluster":"a","object":"mine"},{"cluster":"c","object":"secret"}],"from":"-24h"}}`)))
	if strings.Contains(got, `"c"`) || strings.Contains(got, "secret") || !strings.Contains(got, "mine") || !strings.Contains(got, "-24h") {
		t.Errorf("series: %s", got)
	}
	got = string(visibleClusters(dana, json.RawMessage(`{"args":{"filter":{"clusters":["a","c"]},"of":[[{"cluster":"c"}]]}}`)))
	if strings.Contains(got, `"c"`) || !strings.Contains(got, `"a"`) {
		t.Errorf("nested: %s", got)
	}
}

// An object that names only hidden clusters goes whole at any depth: the rest of it tells of what they hold.
func TestAuditDropsObjectsOfHiddenClusters(t *testing.T) {
	dana := auth.User{Name: "dana", Role: auth.RoleOperator, Clusters: map[string]auth.Role{"c": auth.RoleNone}}
	for _, details := range []string{
		`{"tool":"dashboard_set_block","args":{"block":{"clusters":["c"],"selection":{"names":["secret"]}},"id":"keep"}}`,
		`{"args":{"block":{"cluster":"c","selection":{"names":["secret"]}},"id":"keep"}}`,
		`{"args":{"id":"keep","of":[{"clusters":"c","names":["secret"]}]}}`,
		`{"args":{"id":"keep","a":{"b":{"cluster":"c","name":"secret"}}}}`,
	} {
		if got := string(visibleClusters(dana, json.RawMessage(details))); strings.Contains(got, "secret") || !strings.Contains(got, "keep") {
			t.Errorf("%s: %s", details, got)
		}
	}
	if got := string(visibleClusters(dana, json.RawMessage(`{"args":{"cluster":"c","name":"secret"}}`))); strings.Contains(got, "secret") {
		t.Errorf("arguments: %s", got)
	}
}

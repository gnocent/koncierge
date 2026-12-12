package assistant

import (
	"testing"
	"time"
)

// followFacts says each value only when the route gives it, in plain units: dates as dates, spans in seconds.
func TestFollowFactsSaysWhatTheRouteGives(t *testing.T) {
	x := &exec{env: Env{Loc: time.UTC}}
	none := map[string]any{}
	x.followFacts(none, 0, 0, 0, 0, 0)
	if len(none) != 0 {
		t.Fatalf("nothing given, something said: %v", none)
	}
	all := map[string]any{}
	x.followFacts(all, 33, 1_700_000_000_000, 1_700_000_100_000, 7*86_400_000, 9*86_400_000)
	if all["new_in_24h"] != 33 || all["last_read"] != x.date(1_700_000_000_000) || all["koncierge_started"] != x.date(1_700_000_100_000) || all["gone_seen_for_min_s"] != int64(7*86_400) || all["gone_seen_for_max_s"] != int64(9*86_400) {
		t.Errorf("all given: %v", all)
	}
	for _, k := range []string{"new_24h", "read_ms", "started_ms", "gone_min_ms", "gone_max_ms"} {
		if _, ok := all[k]; ok {
			t.Errorf("raw name %s in the answer", k)
		}
	}
}

// consumer_topology and group_detail both take them.
func TestFollowFactsReachTheTwoTools(t *testing.T) {
	x := &exec{env: Env{Loc: time.UTC}}
	ans := map[string]any{}
	x.followOut(ans, hostsFollowIn{SinceMs: 1, Churning: true, New24h: 70, StartedMs: 5, GoneFromMs: 9})
	if ans["new_in_24h"] != 70 || ans["koncierge_started"] == nil {
		t.Errorf("topology: %v", ans)
	}
	plain := map[string]any{}
	x.followOut(plain, hostsFollowIn{SinceMs: 1})
	if plain["new_in_24h"] != nil || plain["last_read"] != nil || plain["koncierge_started"] != nil || plain["gone_seen_for_max_s"] != nil {
		t.Errorf("absent values said: %v", plain)
	}
}

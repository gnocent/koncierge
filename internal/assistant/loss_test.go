package assistant

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func lossOf(t *testing.T, text string) lossAnswer {
	t.Helper()
	var e lossAnswer
	if err := json.Unmarshal([]byte(text), &e); err != nil {
		t.Fatal(err)
	}
	return e
}

func TestLossVerdictQuorumPlaceUnknown(t *testing.T) {
	got := lossOf(t, `{"quorum":{"voters":3,"kept":0,"need":2,"unknown":3}}`).answer()["verdict"].(string)
	if !strings.Contains(got, "not known") {
		t.Error(got)
	}
	got = lossOf(t, `{"quorum":{"voters":3,"kept":0,"need":2,"unknown":1}}`).answer()["verdict"].(string)
	if !strings.Contains(got, "lose its majority") {
		t.Error(got)
	}
}

func TestLossVerdictOfflineAlready(t *testing.T) {
	got := lossOf(t, `{"offline_before":1,"under_replicated":1}`).answer()
	if !strings.Contains(got["verdict"].(string), "already") || got["partitions_offline_already"] != 1 {
		t.Error(got)
	}
}

// All the domains of a cluster of 36 brokers fit the bound of an answer, the most serious first.
func TestAllLossesFit(t *testing.T) {
	takers := make([]string, 30)
	for i := range takers {
		takers[i] = fmt.Sprintf(`{"broker":%d,"leaders":40}`, i)
	}
	domains := func(n int) []lossAnswer {
		out := make([]lossAnswer, n)
		for i := range out {
			out[i] = lossOf(t, fmt.Sprintf(`{"name":"kafka-production-host-%02d","brokers":[%d],"under_replicated":900,"leaders_moved":300,"takers":[%s],"quorum":{"voters":3,"kept":3,"need":2}}`, i, i, strings.Join(takers, ",")))
		}
		out[n-1].OfflineAdded = 7
		return out
	}
	got := allLosses(domains(3), domains(9), domains(36), func(scope, name string) string { return "/c/production/" + scope + "/" + name })
	b, err := json.Marshal(got)
	if err != nil || len(b) > MaxResult-256 {
		t.Fatalf("%d bytes, %v", len(b), err)
	}
	brokers := got["brokers"].([]map[string]any)
	left := got["left_out"].(map[string]int)
	if len(brokers) == 0 || brokers[0]["name"] != "kafka-production-host-35" || len(brokers)+left["brokers"] != 36 || left["brokers"] == 0 {
		t.Errorf("%d brokers, left out %v", len(brokers), left)
	}
	if racks := got["racks"].([]map[string]any); len(racks) != 3 {
		t.Errorf("racks: %d", len(racks))
	}
	if n := strings.Count(string(b), `"broker":3,`); n != 0 {
		t.Errorf("more than three takers: %d", n)
	}
}

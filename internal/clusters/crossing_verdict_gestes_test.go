package clusters

import (
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"koncierge/internal/config"
)

// On the preset gestes the crossing designates the partition that billing-sink no longer commits, with the date from which
// it stands still, and says what it set aside on the topic where every partition moves; a group stopped and a past
// view give no verdict.
func TestTheCrossingDesignatesTheBlockedPartitionOfThePresetGestes(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: gestes\n    actions: {enabled: true}\n    collect: {consumer_offsets: true}\n")
	r.run(50)
	type crossing struct {
		Positions []positionOut    `json:"positions"`
		Verdict   *crossingVerdict `json:"verdict"`
	}
	var c crossing
	if status := r.get("/api/v1/clusters/demo/groups/billing-sink/topics/orders", &c); status != 200 {
		t.Fatalf("crossing: %d", status)
	}
	if c.Verdict == nil || c.Verdict.Kind != verdictBlocked || c.Verdict.Partition == nil || *c.Verdict.Partition != 19 || c.Verdict.Since == 0 {
		t.Fatalf("verdict: %+v", c.Verdict)
	}
	if c.Verdict.Others == nil || c.Verdict.Others.Partitions != 23 {
		t.Errorf("others: %+v", c.Verdict.Others)
	}
	marked := 0
	for _, p := range c.Positions {
		if p.StalledSince != nil {
			marked++
			if p.Partition != 19 {
				t.Errorf("marked partition %d", p.Partition)
			}
		}
	}
	if marked != 1 {
		t.Errorf("%d partitions marked", marked)
	}
	// The other topic of the group: nothing stands still, and it says what it checked.
	var retry crossing
	if status := r.get("/api/v1/clusters/demo/groups/billing-sink/topics/orders.retry", &retry); status != 200 {
		t.Fatalf("crossing: %d", status)
	}
	if retry.Verdict == nil || retry.Verdict.Kind == verdictBlocked {
		t.Fatalf("retry: %+v", retry.Verdict)
	}
	if len(retry.Verdict.RuledOut) == 0 || retry.Verdict.RuledOut[0].Code != "stalled" {
		t.Errorf("ruled out: %+v", retry.Verdict.RuledOut)
	}
}

// A group that is stopped gets no verdict, with its reason, whatever the lag of its partitions: never "no partition in cause".
func TestTheCrossingOfAStoppedGroupSaysItHasNoVerdict(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: gestes\n    actions: {enabled: true}\n    collect: {consumer_offsets: true}\n")
	r.run(50)
	var c struct {
		Verdict *crossingVerdict `json:"verdict"`
	}
	if status := r.get("/api/v1/clusters/demo/groups/orders-archive/topics/orders", &c); status != 200 {
		t.Fatalf("crossing: %d", status)
	}
	if c.Verdict == nil || c.Verdict.Kind != verdictUnknown || c.Verdict.Reason != reasonStopped || len(c.Verdict.RuledOut) != 0 {
		t.Fatalf("verdict: %+v", c.Verdict)
	}
}

// The page of the group gives the blocked crossings itself (the same verdict as the crossing, no call by topic): billing-sink is blocked on
// partition 19 of orders only, and a group that is stopped has none.
func TestTheGroupGivesItsBlockedCrossings(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: gestes\n    actions: {enabled: true}\n    collect: {consumer_offsets: true}\n")
	r.run(50)
	var g struct {
		Summary struct {
			Blocked []blockedCrossing `json:"blocked"`
		} `json:"summary"`
	}
	if status := r.get("/api/v1/clusters/demo/groups/billing-sink", &g); status != 200 {
		t.Fatalf("group: %d", status)
	}
	if b := g.Summary.Blocked; len(b) != 1 || b[0].Topic != "orders" || b[0].Partition != 19 || b[0].Since == 0 || b[0].Lag == nil {
		t.Fatalf("blocked: %+v", g.Summary.Blocked)
	}
	g.Summary.Blocked = nil
	if status := r.get("/api/v1/clusters/demo/groups/orders-archive", &g); status != 200 || len(g.Summary.Blocked) != 0 {
		t.Fatalf("stopped group: %d %+v", status, g.Summary.Blocked)
	}
}

// B2b: history-sink has two partitions that stand still, the 41st and the 133rd of 200: one is designated, the other is named in
// `others`, so that a jump of several partitions can take them both. billing-sink, with one, has no others.
func TestTheBlockedCrossingNamesTheOtherStalledPartitions(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: gestes\n    actions: {enabled: true}\n    collect: {consumer_offsets: true}\n")
	r.run(50)
	var g struct {
		Summary struct {
			Blocked []blockedCrossing `json:"blocked"`
		} `json:"summary"`
	}
	if status := r.get("/api/v1/clusters/demo/groups/history-sink", &g); status != 200 {
		t.Fatalf("group: %d", status)
	}
	b := g.Summary.Blocked
	if len(b) != 1 || b[0].Topic != "orders.history" || len(b[0].Others) != 1 {
		t.Fatalf("blocked: %+v", b)
	}
	got := []int32{b[0].Partition, b[0].Others[0]}
	if !(got[0] == 41 && got[1] == 133) && !(got[0] == 133 && got[1] == 41) {
		t.Errorf("the designated partition and the other must be 41 and 133: %v", got)
	}
	g.Summary.Blocked = nil
	if status := r.get("/api/v1/clusters/demo/groups/billing-sink", &g); status != 200 || len(g.Summary.Blocked) != 1 || len(g.Summary.Blocked[0].Others) != 0 {
		t.Errorf("billing-sink: %d %+v", status, g.Summary.Blocked)
	}
}

// The crossing carries the trail's server side: the team that owns the group and the channel it is told on, never the address of a
// webhook; the subjects of the registry tied to the topic, none without a registry.
func TestTheCrossingGivesTheTeamAndTheSubjectsOfTheTrail(t *testing.T) {
	yaml := "clusters:\n  - id: demo\n    name: Demo\n    sim: gestes\n    actions: {enabled: true}\n    collect: {consumer_offsets: true}\nteams:\n  - name: billing\n    groups: ['^billing-']\n    webhook: {url: 'https://hooks.example.local/T0/secret-token'}\n    mail: {to: ['billing@example.local']}\nalerts:\n  mail: {addr: 'smtp.example.local:25', from: 'k@example.local', to: ['x@example.local']}\n"
	r := rigWith(t, yaml)
	cfg, err := config.Parse([]byte(yaml))
	if err != nil {
		t.Fatal(err)
	}
	r.reg.SetTeams(cfg.Teams)
	r.run(50)
	type trail struct {
		Team *struct {
			Name    string   `json:"name"`
			Channel string   `json:"channel"`
			Mail    []string `json:"mail"`
		} `json:"team"`
		Subjects []string `json:"subjects"`
	}
	resp, err := http.Get(r.http.URL + "/api/v1/clusters/demo/groups/billing-sink/topics/orders")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	var out trail
	if resp.StatusCode != 200 || json.Unmarshal(body, &out) != nil {
		t.Fatalf("%d %s", resp.StatusCode, body)
	}
	if out.Team == nil || out.Team.Name != "billing" || out.Team.Channel != "webhook" || len(out.Team.Mail) != 1 {
		t.Errorf("team: %+v", out.Team)
	}
	if strings.Contains(string(body), "secret-token") || strings.Contains(string(body), "hooks.example.local") {
		t.Errorf("the address of a webhook is served: %s", body)
	}
	if out.Subjects == nil || len(out.Subjects) != 0 {
		t.Errorf("without a registry the subjects are empty, not absent: %v", out.Subjects)
	}
	// With a registry: the subjects that the names tie to the topic.
	reg := schemasRig(t)
	var groups struct {
		Items []struct{ Name string } `json:"items"`
	}
	reg.get("/api/v1/clusters/demo/groups", &groups)
	var found bool
	for _, g := range groups.Items {
		var c trail
		if reg.get("/api/v1/clusters/demo/groups/"+g.Name+"/topics/orders", &c) == 200 {
			found = true
			if !slices.Equal(c.Subjects, []string{"orders-key", "orders-value"}) {
				t.Errorf("subjects of orders: %v", c.Subjects)
			}
			break
		}
	}
	if !found {
		t.Error("no group reads orders on the preset of the registry")
	}
}

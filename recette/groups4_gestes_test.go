//go:build bench

package recette

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kgo"
)

// The debt of the bench of the lot B2a (v29), paid in the lot B2b of the v30, on a real Kafka 4.4 (the bench bench/groups4):
//   - the gestures on a group refuse a share group and a group of the streams type, from the preview on (409 share_group, 409 streams_group),
//     the gestures that already existed keeping the streams group (a warning, not a refusal) and the new ones refusing it;
//   - a group of the consumer protocol whose only member is a static one that has gone: what Koncierge says of it is what Kafka says (it
//     blocks a reset while Kafka does not call the group empty), and removing that member ends in an empty group with its positions kept.
// The facts found out are logged as "fact:" lines.

const (
	g4sTopic = "g4s-in"
	g4sGroup = "g4s-grp"
	g4sInst  = "g4s-inst"
)

// g4Refusals asks the previews of the gestures on the share group and on the streams group of TestShareAndStreamsGroupsOn4: every gesture
// on the share group is refused, the new ones on the streams group too; nothing is written by a preview.
func g4Refusals(t *testing.T, c *client) {
	t.Helper()
	ask := func(a action) (int, string) {
		status, raw := c.do("POST", "/api/v1/clusters/g4/actions/plan", a)
		var e struct {
			Code string `json:"code"`
		}
		_ = json.Unmarshal(raw, &e)
		return status, e.Code
	}
	pos := []map[string]any{{"topic": g4ShareTopic, "partition": 0, "offset": 1}}
	for name, a := range map[string]action{
		"reset":         {"kind": "offsets.reset", "group": g4Share, "to": "earliest"},
		"skip":          {"kind": "offsets.skip", "group": g4Share, "parts": []map[string]any{{"topic": g4ShareTopic, "partitions": []int{0}}}, "to": "shift:+1"},
		"delete":        {"kind": "group.delete", "group": g4Share},
		"remove member": {"kind": "group.remove_member", "group": g4Share, "member": "x", "instance": "y"},
		"new group":     {"kind": "offsets.reset", "group": g4Share, "fresh": true, "topics": []string{g4ShareTopic}, "to": "positions", "positions": pos},
	} {
		if status, code := ask(a); status != 409 || code != "share_group" {
			t.Errorf("share group, %s: %d %q, want 409 share_group", name, status, code)
		}
	}
	posIn := []map[string]any{{"topic": g4Input, "partition": 0, "offset": 1}}
	for name, a := range map[string]action{
		"delete":        {"kind": "group.delete", "group": g4App},
		"remove member": {"kind": "group.remove_member", "group": g4App, "member": "x", "instance": "y"},
		"new group":     {"kind": "offsets.reset", "group": g4App, "fresh": true, "topics": []string{g4Input}, "to": "positions", "positions": posIn},
	} {
		if status, code := ask(a); status != 409 || code != "streams_group" {
			t.Errorf("streams group, %s: %d %q, want 409 streams_group", name, status, code)
		}
	}
	// The gesture that existed keeps the streams group: not refused for its type (its own warning stands).
	if status, code := ask(action{"kind": "offsets.reset", "group": g4App, "to": "earliest"}); status == 409 && (code == "streams_group" || code == "share_group") {
		t.Errorf("streams group, reset: refused for its type (%d %s), the gestures of before keep it", status, code)
	}
	t.Logf("fact: the five gestures on the share group are refused 409 share_group, the three new ones on the streams group 409 streams_group, and the reset of the streams group is not refused for its type")
}

// g4Shell runs a command in the container of the broker.
func g4Shell(script string) string {
	out, _ := exec.Command("docker", "exec", g4Name, "sh", "-c", script).CombinedOutput()
	return string(out)
}

func g4State(t *testing.T) string {
	t.Helper()
	out := g4Tool(t, "kafka-consumer-groups.sh", "--describe", "--group", g4sGroup, "--state")
	for _, l := range strings.Split(out, "\n") {
		if f := strings.Fields(l); len(f) >= 4 && f[0] == g4sGroup {
			for _, w := range f {
				if w == "Empty" || w == "Stable" || w == "Dead" || w == "Reconciling" || w == "Assigning" {
					return w
				}
			}
		}
	}
	return "?"
}

func TestGesteStaticLeftOn4(t *testing.T) {
	g4Down()
	t.Cleanup(g4Down)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	if out, err := exec.CommandContext(ctx, "docker", "compose", "-f", g4Compose, "up", "-d", "--wait", "--pull", "never").CombinedOutput(); err != nil {
		cancel()
		t.Fatalf("docker compose up: %v\n%s", err, out)
	}
	cancel()
	cl, err := kgo.NewClient(kgo.SeedBrokers(g4Broker), kgo.ClientID("recette-g4s"), kgo.RecordPartitioner(kgo.RoundRobinPartitioner()), kgo.DisableIdempotentWrite())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cl.Close)
	adm := kadm.NewClient(cl)
	if r, err := adm.CreateTopic(context.Background(), 3, 1, nil, g4sTopic); err != nil || r.Err != nil {
		t.Fatalf("create topic: %v %v", err, r.Err)
	}
	for i := 0; i < 60; i++ {
		cl.Produce(context.Background(), &kgo.Record{Topic: g4sTopic, Value: []byte(fmt.Sprintf("m%d", i))}, nil)
	}
	if err := cl.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}

	// A static member of the consumer protocol, alone in its group; it commits (auto-commit every 5 s).
	// The shell that notes its pid is the one that becomes the consumer: `echo $$; exec consumer &` notes the pid of the
	// parent, already gone, and the consumer would never be stopped.
	g4Shell(fmt.Sprintf("sh -c 'echo $$ > /tmp/g4s.pid; exec /opt/kafka/bin/kafka-console-consumer.sh --bootstrap-server %s:9092 --topic %s --group %s --from-beginning --consumer-property group.protocol=consumer --consumer-property group.instance.id=%s --consumer-property client.id=g4s-k' > /dev/null 2>&1 &", g4Name, g4sTopic, g4sGroup, g4sInst))
	waitFor(t, "the static member and its commits", 2*time.Minute, func() bool {
		out := g4Tool(t, "kafka-consumer-groups.sh", "--describe", "--group", g4sGroup, "--members")
		pos := g4Tool(t, "kafka-consumer-groups.sh", "--describe", "--group", g4sGroup)
		return strings.Contains(out, "g4s-k") && strings.Contains(pos, g4sTopic) && !strings.Contains(pos, "  -  ")
	})

	cluster := fmt.Sprintf("  - id: g4\n    name: g4\n    bootstrap: [%s]\n    collect: {topology_interval: 2s, offsets_interval: 2s, config_interval: 2s}\n    actions: {enabled: true}\n", g4Broker)
	s := start(t, "auth:\n  mode: none\n", cluster)
	c := s.client()
	type detail struct {
		Summary struct {
			Type    string `json:"type"`
			State   string `json:"state"`
			Members int    `json:"members"`
		} `json:"summary"`
		Group struct {
			Members []struct {
				ID         string `json:"id"`
				InstanceID string `json:"instance_id"`
			} `json:"members"`
		} `json:"group"`
	}
	read := func() (d detail, ok bool) { return d, c.get("/api/v1/clusters/g4/groups/"+g4sGroup, &d) == 200 }
	var d detail
	waitFor(t, "Koncierge to see the static member of the consumer group", 90*time.Second, func() bool {
		var ok bool
		d, ok = read()
		return ok && d.Summary.Type == "consumer" && len(d.Group.Members) == 1 && d.Group.Members[0].InstanceID == g4sInst
	})
	member := d.Group.Members[0]
	t.Logf("fact: a group of the consumer protocol, one static member (instance %s), seen by Koncierge as type %q, state %q", member.InstanceID, d.Summary.Type, d.Summary.State)
	before := g4Tool(t, "kafka-consumer-groups.sh", "--describe", "--group", g4sGroup)

	// The member goes (the consumer stops): what Kafka says of the group, and what Koncierge says, must agree whenever they are asked.
	if out := g4Shell("kill -TERM $(cat /tmp/g4s.pid) && echo stopped"); !strings.Contains(out, "stopped") {
		t.Fatalf("the consumer was not stopped: %s", out)
	}
	reset := action{"kind": "offsets.reset", "group": g4sGroup, "to": "earliest"}
	var mismatch int
	var states []string
	deadline := time.Now().Add(75 * time.Second)
	for time.Now().Before(deadline) {
		kafka := g4State(t)
		status, raw := c.do("POST", "/api/v1/clusters/g4/actions/plan", reset)
		if status != 200 {
			t.Fatalf("plan: %d %s", status, raw)
		}
		var p actionPlan
		_ = json.Unmarshal(raw, &p)
		blocked := false
		for _, b := range p.Blockers {
			blocked = blocked || b.Code == "group_active"
		}
		if len(states) == 0 || states[len(states)-1] != fmt.Sprintf("%s/blocked=%v", kafka, blocked) {
			states = append(states, fmt.Sprintf("%s/blocked=%v", kafka, blocked))
		}
		if (kafka == "Empty") == blocked {
			mismatch++
			if mismatch >= 3 {
				t.Errorf("Kafka says %s and Koncierge blocked=%v, three readings in a row", kafka, blocked)
				break
			}
		} else {
			mismatch = 0
		}
		if kafka == "Empty" {
			break
		}
		time.Sleep(3 * time.Second)
	}
	t.Logf("fact: after the stop of the consumer, the states in turn (Kafka / does Koncierge block a reset): %v", states)

	// Removing the departed static member: while Kafka still holds it, the removal ends in an empty group; its positions are kept.
	if g4State(t) != "Empty" {
		rm := action{"kind": "group.remove_member", "group": g4sGroup, "member": member.ID, "instance": member.InstanceID}
		status, raw := c.do("POST", "/api/v1/clusters/g4/actions/plan", rm)
		var p actionPlan
		_ = json.Unmarshal(raw, &p)
		if status != 200 || len(p.Blockers) != 0 {
			t.Logf("fact: the removal of the departed static member is not offered (%d %s): its identifier moved or it expired", status, raw)
		} else if st, body := c.do("POST", "/api/v1/clusters/g4/actions/execute", action{"kind": rm["kind"], "group": g4sGroup, "member": member.ID, "instance": member.InstanceID, "fingerprint": p.Fingerprint}); st != 200 {
			t.Errorf("the removal: %d %s", st, body)
		} else {
			waitFor(t, "Kafka to call the group empty", 60*time.Second, func() bool { return g4State(t) == "Empty" })
			t.Logf("fact: the removal of the static member ended in an empty group")
		}
	}
	after := g4Tool(t, "kafka-consumer-groups.sh", "--describe", "--group", g4sGroup)
	if posOf(before) != posOf(after) {
		t.Errorf("the positions moved:\nbefore %s\nafter %s", before, after)
	}
}

// posOf keeps the CURRENT-OFFSET of each partition of a --describe of a group, as one string.
func posOf(out string) string {
	var cols []string
	for _, l := range strings.Split(out, "\n") {
		if f := strings.Fields(l); len(f) >= 4 && f[1] == g4sTopic {
			cols = append(cols, f[2]+"="+f[3])
		}
	}
	return strings.Join(cols, ",")
}

package assistant

import (
	"context"
	"encoding/json"
	"koncierge/internal/auth"
	"koncierge/internal/store"
	"strconv"
	"strings"
	"testing"
)

// addReplayJob keeps a job of the bench with two partitions and a filter on the key and on the value.
func (b *bench) addReplayJob() int64 {
	b.t.Helper()
	id, err := b.st.CreateReplayJob(context.Background(), store.ReplayJob{Cluster: "atelier", Actor: "carol", Source: "orders", Target: "orders-again",
		Spec: store.ReplaySpec{Key: "secret-key-filter", Value: "secret-value-filter", Keep: true}},
		[]store.ReplayItem{{Partition: 0, From: 0, Until: 10, Messages: 10, Bytes: 100}, {Partition: 1, From: 5, Until: 20, Messages: 15, Bytes: 150}})
	if err != nil {
		b.t.Fatal(err)
	}
	return id
}

// The list is the one of the screen, and one job comes with its partitions; nothing of the content is given.
func TestReplaysToolListsTheJobsAndGivesOneWithItsPartitions(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: atelier\n    sim: small\n")
	id := b.addReplayJob()

	list := b.run("replays", `{"cluster":"atelier"}`)
	items, _ := list["items"].([]any)
	if len(items) != 1 || int64(items[0].(map[string]any)["id"].(float64)) != id || items[0].(map[string]any)["partitions"] != float64(2) {
		t.Fatalf("list: %v", list)
	}
	if list["link"] != "/c/atelier/replays" {
		t.Fatalf("link %v", list["link"])
	}

	one := b.run("replays", `{"cluster":"atelier","job":`+strconv.FormatInt(id, 10)+`}`)
	if parts, _ := one["items"].([]any); len(parts) != 2 || parts[1].(map[string]any)["until"] != float64(20) {
		t.Fatalf("partitions: %v", one["items"])
	}
	if job, _ := one["job"].(map[string]any); job["source"] != "orders" || job["target"] != "orders-again" {
		t.Fatalf("job: %v", one["job"])
	}
	if one["link"] != "/c/atelier/replays?job="+strconv.FormatInt(id, 10) {
		t.Fatalf("link %v", one["link"])
	}

	// No content, at any depth: not even what the job looks for.
	for _, out := range []map[string]any{list, one} {
		raw, _ := json.Marshal(out)
		for _, bad := range []string{"secret-key-filter", "secret-value-filter", `"key"`, `"value"`, `"headers"`, `"sha256"`} {
			if strings.Contains(string(raw), bad) {
				t.Errorf("the answer carries %s: %s", bad, raw)
			}
		}
	}
}

// An unknown job and a bad number are said.
func TestReplaysToolSaysAnUnknownJob(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: atelier\n    sim: small\n")
	for args, want := range map[string]string{
		`{"cluster":"atelier","job":999}`: "unknown replay",
		`{"cluster":"atelier","job":0}`:   "job must be",
		`{"cluster":"atelier","job":"x"}`: "job must be",
	} {
		if _, err := b.cat.Run(context.Background(), b.env(operator), "replays", json.RawMessage(args)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", args, err, want)
		}
	}
}

// Whoever has no right on the cluster reads nothing by the tool: the refusal of the route.
func TestReplaysToolRefusesWhoHasNoRightOnTheCluster(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: atelier\n    sim: small\n")
	id := b.addReplayJob()
	nobody := auth.User{Name: "nobody", Clusters: map[string]auth.Role{"atelier": auth.RoleNone}}
	for _, args := range []string{`{"cluster":"atelier"}`, `{"cluster":"atelier","job":` + strconv.FormatInt(id, 10) + `}`} {
		if out, err := b.cat.Run(context.Background(), b.env(nobody), "replays", json.RawMessage(args)); err == nil {
			t.Errorf("%s read: %s", args, out)
		}
	}
}

// The tool reads and decides nothing: only the cluster and a number, no kind, no body.
func TestReplaysToolTakesNoActionBody(t *testing.T) {
	for _, tool := range New(nil).Tools() {
		if tool.Name != "replays" {
			continue
		}
		props, _ := tool.Params["properties"].(map[string]any)
		if len(props) != 2 {
			t.Fatalf("parameters: %v", props)
		}
		for _, k := range []string{"cluster", "job"} {
			if _, ok := props[k]; !ok {
				t.Errorf("missing %s", k)
			}
		}
		raw, _ := json.Marshal(tool.Params)
		for _, bad := range []string{`"kind"`, `"body"`, `"plan"`, `"action"`, `"pause"`, `"cancel"`} {
			if strings.Contains(string(raw), bad) {
				t.Errorf("schema has %s: %s", bad, raw)
			}
		}
		return
	}
	t.Fatal("no tool replays")
}

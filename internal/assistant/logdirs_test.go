package assistant

import (
	"strings"
	"testing"
	"time"

	"koncierge/internal/diag"
)

// brokerThreeLogDir is the problem of a failed directory of broker 3: the broker runs.
func brokerThreeLogDir() diag.Issue {
	return diag.Issue{ID: "log_dir_offline:3", Kind: diag.KindLogDirOffline, Severity: diag.Severe, Subject: "3",
		Focus: diag.Focus{Brokers: []int32{3}}, Counts: diag.Counts{Brokers: 1},
		Items: []diag.Item{{Name: "/var/lib/kafka/data2"}}, Total: 1, Since: t0.Add(-5 * time.Minute).UnixMilli()}
}

// A failed log directory is told as such in both languages (the broker runs, the directory is the object), and its
// diagnosis links the broker, not the path.
func TestLogDirOfflineDiagnosis(t *testing.T) {
	en := diagnoseCanned(t, "", map[string]any{}, brokerThreeLogDir())
	if !strings.Contains(en.Summary, "Broker 3 reports a log directory offline") {
		t.Errorf("en summary: %q", en.Summary)
	}
	fr := diagnoseCanned(t, "fr", map[string]any{}, brokerThreeLogDir())
	if !strings.Contains(fr.Summary, "Le broker 3 signale un répertoire de logs hors ligne") {
		t.Errorf("fr summary: %q", fr.Summary)
	}
	found := false
	for _, l := range en.Links {
		found = found || strings.HasSuffix(l.Path, "/b/3")
	}
	if !found {
		t.Errorf("no link to the broker: %+v", en.Links)
	}
}

// The tools say the directory: broker_detail lists the directories with offline, and the objects of the problem carry
// the link of the broker that holds them.
func TestLogDirOfflineOnTheTools(t *testing.T) {
	bodies := map[string]any{
		"/clusters/prod/brokers/3": map[string]any{"id": 3, "at": t0.UnixMilli(), "log_dirs": []any{
			map[string]any{"broker": 3, "dir": "/var/lib/kafka/data1", "total": 1000, "usable": 600},
			map[string]any{"broker": 3, "dir": "/var/lib/kafka/data2", "total": 1000, "usable": 1000, "offline": true},
		}, "items": []any{}},
		"/clusters/prod/issues": map[string]any{"items": []any{map[string]any{"id": "log_dir_offline:3", "kind": "log_dir_offline", "severity": "severe",
			"subject": "3", "total": 1, "focus": map[string]any{"brokers": []int{3}}, "counts": map[string]any{"brokers": 1},
			"items": []any{map[string]any{"name": "/var/lib/kafka/data2"}}}}},
	}
	out := runFake(t, bodies, "broker_detail", `{"cluster":"prod","broker":3}`)
	dirs, _ := out["log_dirs"].([]any)
	if len(dirs) != 2 || dirs[0].(map[string]any)["offline"] != false || dirs[1].(map[string]any)["offline"] != true {
		t.Fatalf("log_dirs: %+v", out["log_dirs"])
	}
	problems, _ := out["problems"].([]any)
	if len(problems) != 1 || problems[0].(map[string]any)["kind"] != "log_dir_offline" {
		t.Fatalf("problems: %+v", out["problems"])
	}
	// cluster_status gives the meaning and the objects, each with the screen of its broker.
	bodies["/clusters/prod/summary"] = map[string]any{"at": t0.UnixMilli(), "live": true, "counts": map[string]any{}, "collection": map[string]any{}}
	st := runFake(t, bodies, "cluster_status", `{"cluster":"prod"}`)
	ps, _ := st["problems"].([]any)
	if len(ps) != 1 {
		t.Fatalf("status problems: %+v", st["problems"])
	}
	p := ps[0].(map[string]any)
	if p["meaning"] == nil || p["meaning"] == "" {
		t.Errorf("no meaning: %+v", p)
	}
	objs, _ := p["objects"].([]any)
	if len(objs) != 1 || !strings.Contains(objs[0].(map[string]any)["link"].(string), "/b/3") {
		t.Errorf("objects: %+v", p["objects"])
	}
}

// A group says what Koncierge has seen of it: the last commit and the last member, and since when it watches; a signal
// with no date is told as not seen since then, never as "never".
func TestGroupActivityOnTheTools(t *testing.T) {
	last := t0.Add(-3 * 24 * time.Hour).UnixMilli()
	since := t0.Add(-30 * 24 * time.Hour).UnixMilli()
	row := func(name string, activity map[string]any) map[string]any {
		return map[string]any{"name": name, "state": "Empty", "members": 0, "topics": []string{"orders"}, "lag": 0, "activity": activity}
	}
	bodies := map[string]any{
		"/clusters/prod/groups": map[string]any{"total": 2, "items": []any{
			row("billing", map[string]any{"last_commit": last, "observed_since": since}),
			row("audit", map[string]any{"observed_since": since}),
		}},
		"/clusters/prod/groups/billing": map[string]any{"at": t0.UnixMilli(), "summary": map[string]any{"state": "Empty",
			"activity": map[string]any{"last_commit": last, "last_member": last, "observed_since": since}}},
	}
	list := runFake(t, bodies, "list_groups", `{"cluster":"prod"}`)
	gs, _ := list["groups"].([]any)
	if len(gs) != 2 {
		t.Fatalf("groups: %+v", list)
	}
	for _, g := range gs {
		m := g.(map[string]any)
		act, _ := m["activity"].(map[string]any)
		switch m["name"] {
		case "billing":
			if act["last_commit"] == nil || act["observed_since"] == nil || act["no_last_commit_seen_since_observed_since"] != nil || act["no_last_member_seen_since_observed_since"] != true {
				t.Errorf("billing: %+v", act)
			}
		case "audit":
			if act["last_commit"] != nil || act["no_last_commit_seen_since_observed_since"] != true {
				t.Errorf("audit: %+v", act)
			}
		}
	}
	d := runFake(t, bodies, "group_detail", `{"cluster":"prod","group":"billing"}`)
	if act, _ := d["activity"].(map[string]any); act["last_commit"] == nil || act["last_member"] == nil {
		t.Errorf("group_detail: %+v", d["activity"])
	}
}

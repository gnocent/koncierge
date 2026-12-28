package assistant

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"koncierge/internal/auth"
)

// screenAPI answers the alerts with what the screen reads: n warnings then one severe alert, the latest to open first.
type screenAPI struct{ n int }

const screenNow = int64(1_790_000_000_000)

func (s screenAPI) Call(_ context.Context, _ auth.User, _, target string, _ any) (int, []byte, error) {
	ep := func(id int, severity string) map[string]any {
		return map[string]any{"id": id, "ref": fmt.Sprintf("a-%d", id), "cluster": "prod", "kind": "disk_full", "severity": severity, "opened": screenNow - 7_200_000,
			"status": "not_seen", "object": map[string]any{"kind": "topic", "name": strings.Repeat("long-name-", 8), "n": 1},
			"follows": map[string]any{"episode": 30, "how": "time"}, "measures": []any{map[string]any{"name": "t", "what": "used", "value": 0.96, "unit": "ratio"}}}
	}
	var list []any
	for i := range s.n {
		list = append(list, ep(100+i, "warn"))
	}
	list = append(list, ep(1, "severe"))
	var v any
	switch {
	case strings.HasPrefix(target, "/api/v1/alerts/history"):
		later := ep(2, "warn")
		later["closed"], later["taken"] = screenNow, map[string]any{"by": "ann", "at": screenNow}
		later["silences"] = []any{map[string]any{"from": screenNow - 7_000_000, "until": screenNow, "by": "ann"}}
		v = map[string]any{"episodes": []any{later}, "truncated": true, "next": screenNow - 86_000_123,
			"summary": map[string]any{"total": 1, "open": 1, "cause": map[string]any{"episode": 30, "at": screenNow - 7_200_000, "followers": 1}}}
	default:
		var items []any
		for _, e := range list {
			m := e.(map[string]any)
			items = append(items, map[string]any{"cluster": "prod", "kind": "disk_full", "total": 1, "episode": m, "object": m["object"], "follows": m["follows"],
				"measures": m["measures"], "silence": map[string]any{"until": screenNow + 3_600_000, "by": "ann", "ids": []int{4}}})
		}
		causes := []any{}
		for i := range 40 {
			causes = append(causes, map[string]any{"episode": 30 + i, "at": screenNow, "followers": 1})
		}
		v = map[string]any{"items": items, "summary": map[string]any{"open": len(list), "causes": causes}}
	}
	b, _ := json.Marshal(v)
	return 200, b, nil
}

func TestAlertsToolSaysWhatTheScreenSays(t *testing.T) {
	env := Env{User: operator, Base: "https://k.local", Now: time.UnixMilli(screenNow), Loc: time.UTC}
	run := func(n int, args string) (string, map[string]any) {
		out, err := New(screenAPI{n}).Run(context.Background(), env, "alerts", json.RawMessage(args))
		if err != nil {
			t.Fatal(err)
		}
		var ans map[string]any
		if err := json.Unmarshal(out, &ans); err != nil {
			t.Fatal(err)
		}
		return string(out), ans
	}
	raw, ans := run(60, `{"cluster":"prod","limit":50}`)
	items := ans["items"].([]any)
	first := items[0].(map[string]any)
	if len(raw) > MaxResult || first["id"] != "a-1" || ans["matched"] != float64(61) || ans["cut"] == nil && len(items) < 50 {
		t.Errorf("%d bytes, first %v, matched %v, cut %v of %d", len(raw), first["id"], ans["matched"], ans["cut"], len(items))
	}
	for _, want := range []string{`"follows":{"how":"time","root":"a-30"}`, `"what":"used"`, `"silence":{"by":"ann","ids":[4],"until":"2026-`, `"causes_total":40`, `"object":{"kind":"topic"`} {
		if !strings.Contains(raw, want) {
			t.Errorf("no %s in %s", want, raw)
		}
	}

	// At a past date: what happened later is not said, and next reads the rest to the millisecond.
	raw, ans = run(0, fmt.Sprintf(`{"cluster":"prod","state":"all","until":"%d"}`, screenNow-3_600_000))
	e := ans["items"].([]any)[0].(map[string]any)
	if e["closed"] != nil || e["taken"] != nil || e["silences"] == nil || ans["truncated"] == nil || !strings.HasSuffix(ans["next"].(string), ".877Z") {
		t.Errorf("past: %s", raw)
	}
	if c := ans["summary"].(map[string]any)["cause"].(map[string]any); c["episode"] != "a-30" {
		t.Errorf("summary: %v", c)
	}
	if _, ans := run(0, fmt.Sprintf(`{"cluster":"prod","state":"closed","until":"%d"}`, screenNow-3_600_000)); len(ans["items"].([]any)) != 0 {
		t.Error("an alert closed after until is said closed")
	}
}

// closedFailureAPI answers a channel whose only failures are of alerts that are over.
type closedFailureAPI struct{}

func (closedFailureAPI) Call(context.Context, auth.User, string, string, any) (int, []byte, error) {
	return 200, []byte(`{"channel_settings":[{"channel":"webhook","failing_closed":{"n":2,"since":1790000000000,"reason":"refused"}}]}`), nil
}

func TestAlertChannelsToolSaysTheFailuresOfClosedAlerts(t *testing.T) {
	out, err := New(closedFailureAPI{}).Run(context.Background(), Env{User: operator, Loc: time.UTC}, "alert_channels", json.RawMessage(`{}`))
	if err != nil || !strings.Contains(string(out), `"failing_closed":{"alerts":2,"since":"2026-`) {
		t.Errorf("%v %s", err, out)
	}
}

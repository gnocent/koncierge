package assistant

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestBrokerInsideFlow(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	b.collect(80)
	got := b.run("broker_inside", `{"broker":1,"measure":"flow"}`)
	if rows, _ := got["rows"].([]any); len(rows) == 0 || got["groups"] == nil || got["produced"] == nil || got["left_out"] != nil || !strings.HasSuffix(got["link"].(string), "/c/demo/b/1") {
		t.Errorf("flow: %v", got)
	}
	for _, bad := range []string{`"cmp":"day"`, `"then":"-1h"`, `"topic":"orders"`, `"dir":"/d"`, `"rack":"r"`} {
		if _, err := b.cat.Run(context.Background(), b.env(operator), "broker_inside", json.RawMessage(`{"broker":1,"measure":"flow",`+bad+`}`)); err == nil {
			t.Errorf("flow with %s: accepted", bad)
		}
	}
}

// The largest answer of the route fits: the partitions of the rows go first, then where the groups read from.
func TestBrokerInsideFlowIsCutToFit(t *testing.T) {
	name := func(kind string, i int) string { return fmt.Sprintf("%s.payments.settlement.events.%02d", kind, i) }
	answer := func(parts int) map[string]any {
		var rows, groups []any
		for i := range 10 {
			var p []any
			for j := range parts {
				p = append(p, map[string]any{"id": j, "leads": true, "messages": 1234.5678901})
			}
			rows = append(rows, map[string]any{"name": name("topic", i), "leads": parts, "copies": parts, "bytes": 123456.789012, "parts": p})
		}
		for i := range 24 {
			var from []any
			for j := range 10 {
				from = append(from, map[string]any{"row": name("topic", j), "bytes": 123456.789012})
			}
			groups = append(groups, map[string]any{"name": name("group", i), "bytes": 1234567.89012, "from": from})
		}
		return map[string]any{"rows": rows, "groups": groups}
	}
	for _, c := range []struct {
		parts  int
		groups int
		cut    bool // the parts of the rows are gone
		from   bool // and where the groups read from
	}{{1, 0, false, false}, {60, 0, true, false}, {60, 24, true, true}} {
		ans := answer(c.parts)
		ans["groups"] = ans["groups"].([]any)[:c.groups]
		fitFlow(ans)
		out, err := json.Marshal(ans)
		if err != nil || len(out) > MaxResult-256 {
			t.Fatalf("%+v: %d bytes, %v", c, len(out), err)
		}
		_, parts := ans["rows"].([]any)[0].(map[string]any)["parts"]
		left, _ := ans["left_out"].(string)
		if parts == c.cut || strings.Contains(left, "parts") != c.cut || strings.Contains(left, "from") != c.from {
			t.Errorf("%+v: parts %v, left out %q", c, parts, left)
		}
		if c.groups > 0 && len(ans["groups"].([]any)) != c.groups {
			t.Errorf("groups: %d", len(ans["groups"].([]any)))
		}
	}
}

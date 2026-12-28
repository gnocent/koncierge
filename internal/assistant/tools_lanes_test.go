package assistant

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"koncierge/internal/auth"
	"koncierge/internal/config"
)

// The lanes, the rows of the gestures, one gesture and the lines of the events, through the tools.
func TestLanesGesturesAndEventLines(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: atelier\n    sim: small\n    actions: {enabled: true}\n")
	Register(b.srv, b.cat, config.Assistant{MCP: true})
	b.collect(8)
	ctx := context.Background()
	if err := b.srv.Store().Audit(ctx, "s.martin", "action.topic.config", "atelier/orders", map[string]any{"secret": "x"}); err != nil {
		t.Fatal(err)
	}
	b.collect(1) // the period of the rows ends before now
	reader := auth.User{Name: "rita", Role: auth.RoleReader}
	run := func(u auth.User, tool, args string) (string, error) {
		out, err := b.cat.Run(ctx, b.env(u), tool, json.RawMessage(args))
		if len(out) > MaxResult {
			t.Errorf("%s %s: %d bytes", tool, args, len(out))
		}
		return string(out), err
	}
	out, err := run(reader, "chronicle", `{"cluster":"atelier","object":"cluster","lanes":true}`)
	if err != nil || !strings.Contains(out, `"severities"`) || !strings.Contains(out, `"alerts_total"`) ||
		strings.Contains(out, "cells") || strings.Contains(out, "s.martin") {
		t.Errorf("lanes: %s %v", out, err)
	}
	if _, err := run(reader, "chronicle", `{"cluster":"atelier","object":"topic","name":"orders","lanes":true}`); err == nil {
		t.Error("lanes of a topic are refused")
	}
	out, err = run(operator, "audit", `{"cluster":["atelier"],"by":"object"}`)
	if err != nil || !strings.Contains(out, `"rows"`) || !strings.Contains(out, "s.martin") || strings.Contains(out, "cells") {
		t.Fatalf("by object: %s %v", out, err)
	}
	var rows struct {
		Rows []struct {
			Items []struct {
				ID int64 `json:"id"`
			} `json:"items"`
		} `json:"rows"`
	}
	if err := json.Unmarshal([]byte(out), &rows); err != nil || len(rows.Rows) == 0 || len(rows.Rows[0].Items) == 0 {
		t.Fatalf("rows: %s %v", out, err)
	}
	entry := `{"cluster":["atelier"],"entry":` + strconv.FormatInt(rows.Rows[0].Items[0].ID, 10) + `}`
	if out, err = run(operator, "audit", entry); err != nil || !strings.Contains(out, `"result"`) {
		t.Errorf("entry: %s %v", out, err)
	}
	for _, args := range []string{entry, `{"cluster":["atelier"],"by":"actor"}`} {
		if out, err := run(reader, "audit", args); err == nil {
			t.Errorf("reader %s: %s", args, out)
		}
	}
	out, err = run(reader, "events", `{"cluster":"atelier"}`)
	if err != nil || !strings.Contains(out, `"lines"`) || !strings.Contains(out, `"newest"`) {
		t.Errorf("events: %s %v", out, err)
	}
	out, err = run(reader, "events", `{"cluster":"atelier","sev":["severe"]}`)
	if err != nil || !strings.Contains(out, `"lines"`) || strings.Contains(out, `"newest"`) || strings.Contains(out, `"level":"info"`) {
		t.Errorf("sev: %s %v", out, err)
	}
}

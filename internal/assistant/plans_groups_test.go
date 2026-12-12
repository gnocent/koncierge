package assistant

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"koncierge/internal/config"
)

// kept reads the body of a plan prepared by a tool, as the form takes it.
func (b *bench) keptBody(out map[string]any) map[string]any {
	b.t.Helper()
	var p prepared
	code, raw, _ := b.srv.Call(context.Background(), operator, "GET", "/api/v1/assistant/plans/"+planID(b.t, out["link"].(string)), nil)
	if code != 200 || json.Unmarshal(raw, &p) != nil {
		b.t.Fatalf("kept: %d %s", code, raw)
	}
	return p.Body
}

// The relative moves and the jump are prepared through the preview of the API, with the fields it reads; the
// assistant never sends the agreement of Streams, and nothing runs.
func TestPlansOfTheGroupGestures(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: atelier\n    sim: small\n    actions: {enabled: true}\n")
	Register(b.srv, b.cat, config.Assistant{MCP: true})
	b.collect(8)

	back := b.run("plan_offsets_reset", `{"cluster":"atelier","group":"analytics","shift_messages":-5,"parts":[{"topic":"orders","partitions":[2,1]}]}`)
	body := b.keptBody(back)
	enc, _ := json.Marshal(body["parts"])
	if body["to"] != "shift:-5" || body["force"] != true || string(enc) != `[{"partitions":[1,2],"topic":"orders"}]` || body["topics"] != nil || body["streams"] != nil {
		t.Errorf("shift back kept: %v", body)
	}
	if n, _ := back["positions_changed"].(float64); n != 2 {
		t.Errorf("two partitions: %v", back)
	}
	fwd := b.keptBody(b.run("plan_offsets_reset", `{"cluster":"atelier","group":"analytics","shift_messages":3}`))
	if fwd["to"] != "shift:+3" || fwd["force"] != nil {
		t.Errorf("shift forward kept: %v", fwd)
	}
	date := b.keptBody(b.run("plan_offsets_reset", `{"cluster":"atelier","group":"analytics","back_minutes":90,"topics":["orders"]}`))
	if to, _ := date["to"].(string); !strings.HasPrefix(to, "date:") || date["force"] != true {
		t.Errorf("minutes kept: %v", date)
	}
	pos := b.keptBody(b.run("plan_offsets_reset", `{"cluster":"atelier","group":"analytics","positions":[{"topic":"orders","partition":0,"offset":7}]}`))
	if pos["to"] != "positions" || pos["positions"] == nil {
		t.Errorf("positions kept: %v", pos)
	}
	for name, args := range map[string]string{
		"two targets":  `{"cluster":"atelier","group":"analytics","to":"latest","shift_messages":1}`,
		"no target":    `{"cluster":"atelier","group":"analytics"}`,
		"shift of 0":   `{"cluster":"atelier","group":"analytics","shift_messages":0}`,
		"bad minutes":  `{"cluster":"atelier","group":"analytics","back_minutes":-3}`,
		"bad position": `{"cluster":"atelier","group":"analytics","positions":[{"topic":"orders","partition":0}]}`,
		"parts+topics": `{"cluster":"atelier","group":"analytics","to":"latest","topics":["orders"],"parts":[{"topic":"orders","partitions":[0]}]}`,
	} {
		if _, err := b.cat.Run(context.Background(), b.env(operator), "plan_offsets_reset", json.RawMessage(args)); err == nil {
			t.Errorf("%s: no refusal", name)
		}
	}

	skip := b.run("plan_group_skip", `{"cluster":"atelier","group":"analytics","topic":"orders","partitions":[3,3],"count":4}`)
	body = b.keptBody(skip)
	enc, _ = json.Marshal(body["parts"])
	if body["kind"] != "offsets.skip" || body["to"] != "shift:+4" || string(enc) != `[{"partitions":[3],"topic":"orders"}]` || body["streams"] != nil {
		t.Errorf("skip kept: %v", body)
	}
	if !strings.HasPrefix(skip["link"].(string), "/c/atelier/g/analytics?plan=") {
		t.Errorf("link: %v", skip["link"])
	}
	upTo := b.keptBody(b.run("plan_group_skip", `{"cluster":"atelier","group":"analytics","topic":"orders","partitions":[1],"up_to_offset":200}`))
	if upTo["to"] != "positions" || upTo["positions"] == nil {
		t.Errorf("skip up to: %v", upTo)
	}
	// A count on several partitions of a topic is one gesture (the panel of the jump of several partitions opens on it).
	many := b.keptBody(b.run("plan_group_skip", `{"cluster":"atelier","group":"analytics","topic":"orders","partitions":[1,2],"count":2}`))
	enc, _ = json.Marshal(many["parts"])
	if many["kind"] != "offsets.skip" || many["to"] != "shift:+2" || string(enc) != `[{"partitions":[1,2],"topic":"orders"}]` {
		t.Errorf("skip on many kept: %v", many)
	}
	for name, args := range map[string]string{
		"neither":       `{"cluster":"atelier","group":"analytics","topic":"orders","partitions":[1]}`,
		"both":          `{"cluster":"atelier","group":"analytics","topic":"orders","partitions":[1],"count":1,"up_to_offset":9}`,
		"up to many":    `{"cluster":"atelier","group":"analytics","topic":"orders","partitions":[1,2],"up_to_offset":9}`,
		"count 0":       `{"cluster":"atelier","group":"analytics","topic":"orders","partitions":[1],"count":0}`,
		"no partitions": `{"cluster":"atelier","group":"analytics","topic":"orders","count":1}`,
	} {
		if _, err := b.cat.Run(context.Background(), b.env(operator), "plan_group_skip", json.RawMessage(args)); err == nil {
			t.Errorf("%s: no refusal", name)
		}
	}
	entries, _ := b.st.Audits(context.Background(), 100, 0)
	for _, e := range entries {
		if strings.HasPrefix(e.Action, "action.") {
			t.Errorf("an action ran: %+v", e)
		}
	}
}

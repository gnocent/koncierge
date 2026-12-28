package assistant

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"koncierge/internal/auth"
)

// judgedAPI answers the pill and the advice of a topic, a broker, a machine and a rack.
type judgedAPI struct{}

func (judgedAPI) Call(_ context.Context, _ auth.User, _, path string, _ any) (int, []byte, error) {
	p, _, _ := strings.Cut(strings.TrimPrefix(path, "/api/v1/clusters"), "?")
	switch p {
	case "":
		return 200, []byte(`{"items":[{"id":"demo","name":"Demo"}]}`), nil
	case "/demo/topics/orders":
		return 200, []byte(`{"at":1790000000000,"summary":{"state":"late"},"state":{"level":"bad","code":"late"},"advice":[{"code":"add_members","group":"g","members":3,"need":4}]}`), nil
	case "/demo/topics/orders/groups":
		return 200, []byte(`{"items":[{"group":"g","retention_left":{"lost":true,"lost_from":1789990000000}},{"group":"h"}]}`), nil
	case "/demo/brokers/1":
		return 200, []byte(`{"id":1,"at":1790000000000,"state":{"level":"warn","code":"watch","times":9},"advice":[]}`), nil
	case "/demo/map":
		return 200, []byte(`{"at":1790000000000,"racks":[{"name":"a","state":{"level":"ok","code":"ok","calm":"can_stop"},"advice":[],` +
			`"machines":[{"name":"m1","state":{"level":"mute","code":"unmeasured"},"brokers":[{"id":1}]}]}]}`), nil
	}
	return 200, []byte(`{"items":[]}`), nil
}

// The pill and the advice of the route reach the model as served: an empty advice is nothing to do, an absent one is not judged.
func TestDetailToolsGiveTheStateAndTheAdvice(t *testing.T) {
	for _, c := range []struct {
		tool, args string
		wants      []string
		not        string
	}{
		{"topic_detail", `{"cluster":"demo","topic":"orders"}`, []string{`"state":"late"`, `"page_state":{"level":"bad","code":"late"}`,
			`"advice":[{"code":"add_members","group":"g","members":3,"need":4}]`, `"lost_from":"2026-`}, ""},
		{"broker_detail", `{"cluster":"demo","broker":1}`, []string{`"state":{"level":"warn","code":"watch","times":9}`, `"advice":[]`}, ""},
		{"list_brokers", `{"cluster":"demo"}`, []string{`"state":{"level":"ok","code":"ok","calm":"can_stop"},"advice":[]`,
			`"machines":[{"name":"m1","state":{"level":"mute","code":"unmeasured"}}]`}, ""},
	} {
		out, err := New(judgedAPI{}).Run(context.Background(), Env{User: operator, Base: "https://k.local"}, c.tool, json.RawMessage(c.args))
		if err != nil {
			t.Fatalf("%s: %v", c.tool, err)
		}
		for _, want := range c.wants {
			if !strings.Contains(string(out), want) {
				t.Errorf("%s: no %s in %s", c.tool, want, out)
			}
		}
		if n := strings.Count(string(out), `"lost_from"`); c.tool == "topic_detail" && n != 1 {
			t.Errorf("lost_from said %d times", n)
		}
	}
}

// The series keeps the highest measure of each slot of 5 minutes: last_s is that of the last slot measured.
func TestFlowToolSaysWhatLastSIs(t *testing.T) {
	for _, tool := range flowTools() {
		if tool.Name == "flow" && !strings.Contains(tool.Description, "last_s is the highest of the last slot measured") {
			t.Errorf("flow: %s", tool.Description)
		}
	}
}

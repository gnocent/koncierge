package assistant

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"
	"testing"

	"koncierge/internal/auth"
	"koncierge/internal/clock"
)

// list_clusters gives the strip of the levels, the rates and the topology of a cluster, as the API does. The rates are
// refreshed in the background: the first call starts the refresh, the next one carries them.
func TestListClustersGivesLevelsRatesAndTopology(t *testing.T) {
	b := fleetBench(t)
	b.run("list_clusters", `{"q":"prod"}`)
	for _, cl := range b.reg.List() {
		cl.SettleRates()
	}
	c := b.run("list_clusters", `{"q":"prod"}`)["clusters"].([]any)[0].(map[string]any)
	strip, _ := c["levels_strip"].(map[string]any)
	if strip == nil || strip["span"] != "24h" {
		t.Fatalf("levels_strip: %v", c["levels_strip"])
	}
	if slots, _ := strip["slots"].([]any); len(slots) != 48 {
		t.Errorf("24h slots: %d", len(slots))
	}
	if c["rates"] == nil || c["topology"] == nil {
		t.Errorf("rates %v topology %v", c["rates"], c["topology"])
	}
}

func TestListClustersSpan7dGives56Slots(t *testing.T) {
	b := fleetBench(t)
	c := b.run("list_clusters", `{"q":"prod","span":"7d"}`)["clusters"].([]any)[0].(map[string]any)
	strip, _ := c["levels_strip"].(map[string]any)
	if slots, _ := strip["slots"].([]any); strip["span"] != "7d" || len(slots) != 56 {
		t.Errorf("7d strip: %v", strip)
	}
}

func TestListClustersRefusesAnInvalidSpan(t *testing.T) {
	b := fleetBench(t)
	_, err := b.cat.Run(context.Background(), b.env(operator), "list_clusters", json.RawMessage(`{"span":"30d"}`))
	if err == nil || !strings.Contains(err.Error(), "24h or 7d") {
		t.Errorf("span 30d: %v", err)
	}
}

// fleetStub serves a fleet of two clusters as /fleet and /fleet/blocks do; span is that of the last /fleet/blocks asked.
type fleetStub struct{ span *string }

func (s fleetStub) Call(_ context.Context, _ auth.User, _, target string, _ any) (int, []byte, error) {
	u, err := url.Parse(target)
	if err != nil {
		return 0, nil, err
	}
	var v any
	switch u.Path {
	case "/api/v1/clusters":
		v = map[string]any{"items": []map[string]any{{"id": "ok", "name": "ok"}, {"id": "lost", "name": "lost"}}}
	case "/api/v1/fleet":
		v = map[string]any{"items": []map[string]any{
			{"id": "ok", "state": "ok", "level": map[string]any{"state": "warn", "cause": "exposed_one_rack"}, "logical": map[string]any{"topics": 3, "partitions": 30}},
			{"id": "lost", "state": "unreachable", "level": map[string]any{"state": "bad", "cause": "unreachable"}, "summary_at": t0.UnixMilli(),
				"totals": map[string]any{"brokers": 3}, "summary": map[string]any{"produce": 12.5, "racks": 3}, "logical": map[string]any{"topics": 5, "partitions": 50}},
		}}
	case "/api/v1/fleet/blocks":
		*s.span = u.Query().Get("span")
		points := 48
		if *s.span == "7d" {
			points = 56
		}
		v = map[string]any{"blocks": []map[string]any{{"id": "ok", "lines": []any{}, "rates": map[string]any{"produced": make([]any, points)}}, {"id": "lost", "topology": map[string]any{"racks": []any{}}}}}
	default:
		return 404, []byte(`{}`), nil
	}
	b, err := json.Marshal(v)
	return 200, b, err
}

func stubFleet(t *testing.T, args string) (ok, lost map[string]any, span string) {
	t.Helper()
	b := &bench{t: t, cat: New(fleetStub{&span}), clk: clock.NewManual(t0)}
	list := b.run("list_clusters", args)["clusters"].([]any)
	return list[0].(map[string]any), list[1].(map[string]any), span
}

// list_clusters gives the level of the points of each cluster, and the last figures of one that is unreachable, dated.
func TestListClustersSaysTheLevelOfThePoints(t *testing.T) {
	ok, lost, _ := stubFleet(t, `{}`)
	if ok["level"] != "warn" || ok["cause"] != "exposed_one_rack" || ok["logical"] == nil || ok["summary_at"] != nil {
		t.Errorf("ok: %v", ok)
	}
	figures, _ := lost["last_figures"].(map[string]any)
	if lost["level"] != "bad" || lost["summary_at"] == nil || figures["produce"] != 12.5 ||
		lost["counts"] == nil || lost["logical"] == nil || lost["topology"] == nil || lost["levels"] != nil {
		t.Errorf("lost: %v", lost)
	}
}

// list_clusters asks the blocks for the span it was given, so that the rates are those of the strip.
func TestListClustersGivesTheRatesOfTheSpan(t *testing.T) {
	for args, want := range map[string]struct {
		span   string
		points int
	}{`{}`: {"", 48}, `{"span":"7d"}`: {"7d", 56}} {
		ok, _, span := stubFleet(t, args)
		rates, _ := ok["rates"].(map[string]any)
		produced, _ := rates["produced"].([]any)
		if span != want.span || len(produced) != want.points {
			t.Errorf("%s: span %q, %d points", args, span, len(produced))
		}
	}
}

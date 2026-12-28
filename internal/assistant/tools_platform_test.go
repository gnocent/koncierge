package assistant

import (
	"context"
	"encoding/json"
	"io"
	"koncierge/internal/buildinfo"
	"log/slog"
	"strings"
	"testing"
	"time"

	"koncierge/internal/api"
	"koncierge/internal/auth"
	"koncierge/internal/clock"
	"koncierge/internal/clusters"
	"koncierge/internal/config"
	"koncierge/internal/selfwatch"
	"koncierge/internal/store"
)

// koncierge_health answers from the memory of the health, gives the verdict and the sources outside their limits, and says
// that it knows nothing of the state of the clusters.
func TestKonciergeHealthTool(t *testing.T) {
	ctx := context.Background()
	clk := clock.NewManual(t0)
	cfg, err := config.Parse([]byte("clusters:\n  - id: demo\n    name: Demo\n    sim: small\n  - id: other\n    name: Other\n    sim: small\n"))
	if err != nil {
		t.Fatal(err)
	}
	reg := clusters.New(cfg.Clusters)
	if err := reg.Open(ctx, t.TempDir(), clk, slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(reg.Close)
	st, err := store.Open(ctx, t.TempDir(), clk)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	srv := api.New(api.Options{Clock: clk, Store: st})
	clusters.Register(srv, reg)
	watch := selfwatch.New(clk, reg.SelfInputs)
	selfwatch.Register(srv, watch)
	cat := New(srv)
	run := func(u auth.User, args string) (map[string]any, error) {
		out, err := cat.Run(ctx, Env{User: u, Now: clk.Now(), Loc: time.UTC}, "koncierge_health", json.RawMessage(args))
		if err != nil {
			return nil, err
		}
		var m map[string]any
		if err := json.Unmarshal(out, &m); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		return m, nil
	}
	for _, c := range reg.List() {
		c.Collector().CollectTopology(ctx)
		c.Collector().CollectOffsets(ctx)
	}
	watch.Sample()
	got, err := run(operator, `{}`)
	if err != nil {
		t.Fatal(err)
	}
	if got["verdict"] != "ok" || got["clusters_read"].(float64) != 2 || !strings.Contains(got["note"].(string), "never whether a cluster is well") {
		t.Errorf("healthy: %v", got)
	}
	if got["version"] != buildinfo.Version {
		t.Errorf("version: %v, want %s", got["version"], buildinfo.Version)
	}
	// Long after the last reading nothing came: the main sources are lost, said with their age.
	clk.Advance(20 * time.Minute)
	watch.Sample()
	got, err = run(operator, `{"cluster":"demo"}`)
	if err != nil {
		t.Fatal(err)
	}
	limits, _ := got["limits"].([]any)
	if got["verdict"] != "bad" || got["clusters_read"].(float64) != 1 || len(limits) == 0 {
		t.Fatalf("late: %v", got)
	}
	first := limits[0].(map[string]any)
	if first["cluster"] != "demo" || first["source"] != "metadata" || first["state"] != "late" || first["age_s"].(float64) < 1200 {
		t.Errorf("limit: %v", first)
	}
	if _, err := run(operator, `{"cluster":"nope"}`); err == nil {
		t.Error("an unknown cluster is an error")
	}
	// A person who has a role on one cluster reads that one.
	reader := auth.User{Name: "r", Clusters: map[string]auth.Role{"other": auth.RoleReader}}
	if got, err = run(reader, `{}`); err != nil || got["clusters_read"].(float64) != 1 || strings.Contains(mustJSON(got), `"demo"`) {
		t.Errorf("reader: %v %v", got, err)
	}
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// koncierge_health gives the age of every source, healthy ones too, and with a source the curve of the hour, as the screen does.
func TestKonciergeHealthToolGivesTheAgeOfHealthySourcesAndTheCurveOfTheHour(t *testing.T) {
	ctx := context.Background()
	clk := clock.NewManual(t0)
	cfg, err := config.Parse([]byte("clusters:\n  - id: demo\n    name: Demo\n    sim: small\n"))
	if err != nil {
		t.Fatal(err)
	}
	reg := clusters.New(cfg.Clusters)
	if err := reg.Open(ctx, t.TempDir(), clk, slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(reg.Close)
	st, err := store.Open(ctx, t.TempDir(), clk)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	srv := api.New(api.Options{Clock: clk, Store: st})
	clusters.Register(srv, reg)
	watch := selfwatch.New(clk, reg.SelfInputs)
	selfwatch.Register(srv, watch)
	cat := New(srv)
	c, _ := reg.Get("demo")
	for i := 0; i < 6; i++ {
		c.Collector().CollectTopology(ctx)
		c.Collector().CollectOffsets(ctx)
		watch.Sample()
		clk.Advance(5 * time.Second)
	}
	out, err := cat.Run(ctx, Env{User: operator, Now: clk.Now(), Loc: time.UTC}, "koncierge_health", json.RawMessage(`{"cluster":"demo","source":"metadata"}`))
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Verdict string `json:"verdict"`
		Sources []struct {
			Source string `json:"source"`
			State  string `json:"state"`
			AgeSec *int64 `json:"age_s"`
		} `json:"sources"`
		Curve struct {
			Warn   int64      `json:"orange_after_s"`
			Points [][2]int64 `json:"points_at_s_age_s"`
		} `json:"curve_last_hour"`
	}
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatal(err)
	}
	if got.Verdict != "ok" {
		t.Fatalf("%s", out)
	}
	var md bool
	for _, s := range got.Sources {
		if s.Source == "metadata" && s.State == "ok" && s.AgeSec != nil {
			md = true
		}
	}
	if !md {
		t.Errorf("the age of a healthy source is not given: %s", out)
	}
	if got.Curve.Warn != 90 || len(got.Curve.Points) != 6 {
		t.Errorf("the curve of the hour: %+v", got.Curve)
	}
	if _, err := cat.Run(ctx, Env{User: operator, Now: clk.Now(), Loc: time.UTC}, "koncierge_health", json.RawMessage(`{"source":"metadata"}`)); err == nil {
		t.Error("a source without a cluster is an error")
	}
}

// koncierge_rights tells, from what the brokers say and from the refusals the collection met, which function is closed or degraded and
// which right is only unknown; a person who has a role on one cluster reads that one; the tool is open to any account (the API takes the
// super administrator flag off a tool), and it says no more than the page.
func TestKonciergeRightsTool(t *testing.T) {
	ctx := context.Background()
	clk := clock.NewManual(t0)
	cfg, err := config.Parse([]byte("clusters:\n  - id: limited\n    name: Limited\n    sim: refuse\n  - id: plain\n    name: Plain\n    sim: small\n"))
	if err != nil {
		t.Fatal(err)
	}
	reg := clusters.New(cfg.Clusters)
	if err := reg.Open(ctx, t.TempDir(), clk, slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(reg.Close)
	st, err := store.Open(ctx, t.TempDir(), clk)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	srv := api.New(api.Options{Clock: clk, Store: st})
	clusters.Register(srv, reg)
	watch := selfwatch.New(clk, reg.SelfInputs)
	watch.SetRights(reg.RightsTargets)
	selfwatch.Register(srv, watch)
	cat := New(srv)
	for _, c := range reg.List() {
		c.Collector().CollectTopology(ctx)
		c.Collector().CollectOffsets(ctx)
	}
	watch.Sample()
	if err := watch.RefreshRights(ctx, "limited"); err != nil {
		t.Fatal(err)
	}
	run := func(u auth.User, args string) (map[string]any, error) {
		out, err := cat.Run(ctx, Env{User: u, Now: clk.Now(), Loc: time.UTC}, "koncierge_rights", json.RawMessage(args))
		if err != nil {
			return nil, err
		}
		var m map[string]any
		if err := json.Unmarshal(out, &m); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		return m, nil
	}
	got, err := run(operator, `{}`)
	if err != nil {
		t.Fatal(err)
	}
	cls, _ := got["clusters"].([]any)
	if len(cls) != 2 {
		t.Fatalf("%v", got)
	}
	by := map[string]map[string]any{}
	for _, c := range cls {
		m := c.(map[string]any)
		by[m["cluster"].(string)] = m
	}
	var groups map[string]any
	for _, f := range by["limited"]["functions_not_complete"].([]any) {
		if f.(map[string]any)["function"] == "groups" {
			groups = f.(map[string]any)
		}
	}
	if groups == nil || groups["state"] != "closed" || !strings.Contains(mustJSON(groups["missing"]), "Describe on Group") {
		t.Errorf("the groups are closed by a refusal the collection met: %v", by["limited"])
	}
	if !strings.Contains(mustJSON(by["limited"]["kafka_acls_to_copy"]), "--operation Describe --group '*'") {
		t.Errorf("the line to copy: %v", by["limited"]["kafka_acls_to_copy"])
	}
	// A simulator that does not answer has everything unknown, nothing missing.
	if by["plain"]["brokers_can_be_asked"] != false || strings.Contains(mustJSON(by["plain"]), `"missing"`) || by["plain"]["kafka_acls_to_copy"] != nil {
		t.Errorf("unknown is not missing: %v", by["plain"])
	}
	reader := auth.User{Name: "r", Clusters: map[string]auth.Role{"plain": auth.RoleReader}}
	if got, err = run(reader, `{}`); err != nil || strings.Contains(mustJSON(got), `"limited"`) || !strings.Contains(mustJSON(got), `"plain"`) {
		t.Errorf("a reader of one cluster: %v %v", got, err)
	}
	if _, err := run(reader, `{"cluster":"limited"}`); err == nil {
		t.Error("a cluster without a role is an error")
	}
}

// The account of Koncierge and its super user flag are for the session of a super administrator: no tool gives them, whoever asks.
func TestKonciergeRightsToolNeverGivesTheAccount(t *testing.T) {
	ctx := context.Background()
	clk := clock.NewManual(t0)
	cfg, err := config.Parse([]byte("clusters:\n  - id: limited\n    name: Limited\n    sim: refuse\n    principal: svc-marker\n"))
	if err != nil {
		t.Fatal(err)
	}
	reg := clusters.New(cfg.Clusters)
	if err := reg.Open(ctx, t.TempDir(), clk, slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(reg.Close)
	if got := reg.RightsTargets()[0].Account; got != "User:svc-marker" {
		t.Fatalf("the account of the test: %q", got)
	}
	w := selfwatch.New(clk, func() []selfwatch.ClusterInput {
		return []selfwatch.ClusterInput{{ID: "limited", Name: "Limited", Started: true}}
	})
	w.SetRights(reg.RightsTargets)
	w.Sample()
	srv := api.New(api.Options{Clock: clk})
	selfwatch.Register(srv, w)
	out, err := New(srv).Run(ctx, Env{User: auth.User{Name: "s", Role: auth.RoleOperator, Super: true}, Now: clk.Now(), Loc: time.UTC}, "koncierge_rights", json.RawMessage(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"svc-marker", `"account"`, `"super_user"`} {
		if strings.Contains(string(out), k) {
			t.Errorf("a tool gives %s: %s", k, out)
		}
	}
}

// koncierge_health says what is written, what is kept and when the volume would be full, as the screen does.
func TestKonciergeHealthToolTellsTheVolume(t *testing.T) {
	ctx := context.Background()
	clk := clock.NewManual(t0)
	st, err := store.Open(ctx, t.TempDir(), clk)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	srv := api.New(api.Options{Clock: clk, Store: st})
	watch := selfwatch.New(clk, func() []selfwatch.ClusterInput { return nil })
	selfwatch.Register(srv, watch)
	cat := New(srv)
	const day = int64(86_400_000)
	stored := selfwatch.ClusterStorage{ID: "demo", FirstMs: t0.UnixMilli() - day}
	watch.SetStorage(selfwatch.StorageSource{DataDir: t.TempDir(), Storage: func() []selfwatch.ClusterStorage { return []selfwatch.ClusterStorage{stored} }})
	read := func(bytes, keepMs int64) map[string]any {
		t.Helper()
		stored.KeepMs, stored.Weeks = keepMs, []selfwatch.WeekSize{{FromMs: stored.FirstMs, Bytes: bytes}}
		clk.Advance(time.Minute)
		watch.Sample()
		out, err := cat.Run(ctx, Env{User: operator, Now: clk.Now(), Loc: time.UTC}, "koncierge_health", json.RawMessage(`{}`))
		if err != nil {
			t.Fatal(err)
		}
		var m struct {
			Resources map[string]any `json:"resources"`
		}
		if err := json.Unmarshal(out, &m); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		return m.Resources
	}
	// Nothing bounds a history without retention, and this one writes more in a day than any disk holds.
	got := read(1<<60, 0)
	if got["projection"] != "days" || got["volume_full_at"] == nil || got["volume_level"] != "bad" || got["scope"] != "all" || got["settles_bytes"] == nil {
		t.Errorf("full: %v", got)
	}
	got = read(1000, day)
	if got["projection"] != "never" || got["volume_full_at"] != nil || got["own_bytes"].(float64) < 1000 {
		t.Errorf("never: %v", got)
	}
	if list := mustJSON(got["clusters"]); !strings.Contains(list, `"cluster":"demo"`) || !strings.Contains(list, `"written_per_day_bytes":`) || !strings.Contains(list, `"kept_bytes":1000`) {
		t.Errorf("clusters: %s", list)
	}
}

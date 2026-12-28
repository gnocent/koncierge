package assistant

import (
	"context"
	"encoding/json"
	"runtime"
	"strings"
	"testing"
	"time"

	"koncierge/internal/auth"
)

const streams33YAML = "clusters:\n  - id: demo\n    name: Demo\n    sim: streams33\n"

// streamsPass lets the background calculation of the streams make its first pass (what the server does after its start) and
// stops the loops at once, so that the answers compared next are those of one state. It waits for a state (the route no
// longer says it is computing), never for a duration.
func (b *bench) streamsPass(app string) {
	b.t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { b.reg.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	for i := 0; i < 600; i++ {
		b.clk.Advance(time.Minute)
		for j := 0; j < 50; j++ {
			runtime.Gosched()
			time.Sleep(time.Millisecond)
		}
		var p struct {
			Computing bool `json:"computing"`
		}
		code, body, err := b.srv.Call(context.Background(), operator, "GET", "/api/v1/clusters/demo/streams/"+app, nil)
		if err == nil && code == 200 && json.Unmarshal(body, &p) == nil && !p.Computing {
			return
		}
	}
	b.t.Fatal("the first pass of the streams did not come")
}

// streams33Bench collects the preset over its eight days (the dates of the pass are those of the manual clock).
func streams33Bench(t *testing.T) *bench {
	t.Helper()
	b := newBench(t, streams33YAML)
	ctx := context.Background()
	c := b.reg.List()[0]
	for i := 0; i < 8*24*12; i++ {
		if i%2 == 0 {
			c.Collector().CollectTopology(ctx)
		}
		c.Collector().CollectOffsets(ctx)
		b.clk.Advance(5 * time.Minute)
	}
	c.Collector().CollectTopology(ctx)
	c.Collector().CollectOffsets(ctx)
	return b
}

type streamsRouteList struct {
	Computing bool `json:"computing"`
	Items     []struct {
		Name      string `json:"name"`
		Members   int    `json:"members"`
		Lag       int64  `json:"lag"`
		LagKnown  bool   `json:"lag_known"`
		KeptTotal *int64 `json:"kept_total"`
		Instances *struct {
			Known  bool                  `json:"known"`
			Items  []struct{ ID string } `json:"items"`
			Before struct {
				State string `json:"state"`
				Count int    `json:"count"`
			} `json:"before"`
		} `json:"instances"`
		Back *struct {
			Lo int64 `json:"lo_ms"`
			Hi int64 `json:"hi_ms"`
		} `json:"back"`
		Checks   []struct{ Check, Topic string } `json:"checks"`
		Findings []struct{ Code, Level string }  `json:"findings"`
		Steps    []struct{ Index int }           `json:"steps"`
		BehindMs *int64                          `json:"behind_ms"`
	} `json:"items"`
	Orphans *struct {
		Judged bool                     `json:"judged"`
		Items  []struct{ Topic string } `json:"items"`
	} `json:"orphans"`
}

// streams_apps gives the numbers of the route (the screen): the machines, the count of before, the state kept, the lag, the return, the
// checks and the orphans; a missing application is an error that says what to do.
func TestStreamsAppsGivesTheNumbersOfTheRoute(t *testing.T) {
	b := streams33Bench(t)
	b.streamsPass("orders-enricher")
	var route streamsRouteList
	b.apiGet("/clusters/demo/streams", &route)
	if route.Computing || len(route.Items) < 2 || route.Orphans == nil || !route.Orphans.Judged {
		t.Fatalf("the route: %+v", route)
	}
	got := b.run("streams_apps", `{"cluster":"demo"}`)
	if int(got["applications_total"].(float64)) != len(route.Items) || got["computing"] != false {
		t.Errorf("total: %v / %d", got["applications_total"], len(route.Items))
	}
	byName := map[string]map[string]any{}
	for _, it := range got["applications"].([]any) {
		m := it.(map[string]any)
		byName[m["name"].(string)] = m
	}
	for _, r := range route.Items {
		m := byName[r.Name]
		if m == nil {
			t.Errorf("%s is missing", r.Name)
			continue
		}
		if int(m["members"].(float64)) != r.Members {
			t.Errorf("%s members %v / %d", r.Name, m["members"], r.Members)
		}
		if r.LagKnown != (m["lag"] != nil) || (r.LagKnown && int64(m["lag"].(float64)) != r.Lag) {
			t.Errorf("%s lag %v / %d (%v)", r.Name, m["lag"], r.Lag, r.LagKnown)
		}
		if (r.KeptTotal != nil) != (m["state_kept_bytes"] != nil) || (r.KeptTotal != nil && int64(m["state_kept_bytes"].(float64)) != *r.KeptTotal) {
			t.Errorf("%s state kept %v / %v", r.Name, m["state_kept_bytes"], r.KeptTotal)
		}
		if r.Instances != nil && r.Instances.Known {
			if int(m["instances"].(float64)) != len(r.Instances.Items) {
				t.Errorf("%s instances %v / %d", r.Name, m["instances"], len(r.Instances.Items))
			}
			bf := m["before"].(map[string]any)
			if bf["state"] != r.Instances.Before.State {
				t.Errorf("%s before %v / %v", r.Name, bf, r.Instances.Before)
			}
			if r.Instances.Before.Count > 0 && r.Instances.Before.State != "unknown" && int(bf["count_before"].(float64)) != r.Instances.Before.Count {
				t.Errorf("%s count before %v / %d", r.Name, bf["count_before"], r.Instances.Before.Count)
			}
		}
		if (r.Back != nil) != (m["time_to_come_back_about_s"] != nil) {
			t.Errorf("%s return %v / %v", r.Name, m["time_to_come_back_about_s"], r.Back)
		}
		if len(r.Checks) != len(asList(m["checks"])) {
			t.Errorf("%s checks %v / %v", r.Name, m["checks"], r.Checks)
		}
		if len(asList(m["findings"])) != len(r.Findings) || len(asList(m["steps"])) != len(r.Steps) || m["store_bytes"] != nil {
			t.Errorf("%s findings %v / %v, steps %v", r.Name, m["findings"], r.Findings, m["steps"])
		}
		for i, f := range asList(m["findings"]) {
			if got := f.(map[string]any); got["code"] != r.Findings[i].Code || got["level"] != r.Findings[i].Level {
				t.Errorf("%s finding %v / %v", r.Name, got, r.Findings[i])
			}
		}
		if r.BehindMs != nil && m["oldest_unread_age_s"].(float64) != round(float64(*r.BehindMs)/1000) {
			t.Errorf("%s age %v / %d", r.Name, m["oldest_unread_age_s"], *r.BehindMs)
		}
		if !strings.HasPrefix(asString(m["last_24_hours"]), "largest unread: ") {
			t.Errorf("%s 24 h: %v", r.Name, m["last_24_hours"])
		}
	}
	or := got["orphans"].(map[string]any)
	if or["judged"] != true || int(or["orphans_total"].(float64)) != len(route.Orphans.Items) {
		t.Errorf("orphans: %v / %d", or, len(route.Orphans.Items))
	}
	// A bound: the total stays when the list is cut.
	if cut := b.run("streams_apps", `{"limit":1}`); len(cut["applications"].([]any)) != 1 || int(cut["applications_total"].(float64)) != len(route.Items) {
		t.Errorf("limit 1: %v", cut["applications_total"])
	}
	if _, err := b.cat.Run(context.Background(), b.env(operator), "streams_app", json.RawMessage(`{"app":"nobody"}`)); err == nil || !strings.Contains(err.Error(), "not a Kafka Streams application") {
		t.Errorf("missing app: %v", err)
	}
}

// Before the first pass, and at a date, nothing the pass judges is given as a number: it is unknown, with the reason.
func TestStreamsToolsSayUnknownWithTheirReason(t *testing.T) {
	b := newBench(t, streams33YAML)
	b.collect(8)
	for _, args := range []string{`{}`, `{"at":"-1m"}`} {
		got := b.run("streams_apps", args)
		reason := "the first calculation of the background is not over"
		if args != `{}` {
			reason = "nothing is judged at a date of the past"
		}
		if (args == `{}`) != (got["computing"] == true) {
			t.Errorf("%s computing: %v", args, got["computing"])
		}
		or := got["orphans"].(map[string]any)
		if or["judged"] != false || or["reason"] != reason {
			t.Errorf("%s orphans: %v", args, or)
		}
		for _, it := range got["applications"].([]any) {
			m := it.(map[string]any)
			if m["instances"] != nil || m["instances_unknown"] != reason || m["time_to_come_back_about_s"] != nil || !strings.HasPrefix(m["time_to_come_back_unknown"].(string), "unknown") {
				t.Errorf("%s %v: %v", args, m["name"], m)
			}
			if m["last_24_hours"] != "unknown: "+reason {
				t.Errorf("%s %v 24 h: %v", args, m["name"], m["last_24_hours"])
			}
			for _, s := range asList(m["steps"]) {
				for _, st := range asList(s.(map[string]any)["stores"]) {
					if p := st.(map[string]any); p["bytes"] != "unknown: "+reason || p["copies"] != "unknown: "+reason {
						t.Errorf("%s %v store: %v", args, m["name"], p)
					}
				}
			}
		}
		appArgs := `{"app":"orders-enricher"}`
		if args != `{}` {
			appArgs = `{"app":"orders-enricher","at":"-1m"}`
		}
		app := b.run("streams_app", appArgs)
		keys := []string{"instances", "state_kept", "restorations", "time_to_come_back", "topology_changes"}
		if args != `{}` {
			// At a date the machines of that date are drawn and the state is the total only; nothing else is judged.
			keys = []string{"restorations", "time_to_come_back", "topology_changes"}
			if kept := app["state_kept"].(map[string]any); kept["share_by_instance"] != "not told at a date: the total only" {
				t.Errorf("%s state: %v", args, kept)
			}
		}
		for _, k := range keys {
			m, _ := app[k].(map[string]any)
			if m["known"] != false || m["reason"] == nil {
				t.Errorf("%s %s: %v", args, k, app[k])
			}
		}
		if _, has := app["steps"]; !has || app["lag"] == nil {
			t.Errorf("%s the deduction of the date stays: %v", args, app)
		}
	}
}

// streams_app gives the page of the application, number for number with the route; the stores say how sure their step is; a duration
// exists only where a restoration is retained, and then only with its floor and its ceiling.
func TestStreamsAppGivesThePageOfTheRoute(t *testing.T) {
	b := streams33Bench(t)
	b.streamsPass("orders-enricher")
	var p streamsAppIn
	b.apiGet("/clusters/demo/streams/orders-enricher", &p)
	if p.Computing || p.Instances == nil || p.KeptState == nil || p.Restores == nil || p.Estimates == nil || p.Changes == nil {
		t.Fatalf("the route: %+v", p)
	}
	got := b.run("streams_app", `{"cluster":"demo","app":"orders-enricher"}`)
	if int(got["members"].(float64)) != p.Members || got["confidence"] != p.Confidence {
		t.Errorf("head: %v", got)
	}
	if int(got["steps_total"].(float64)) != len(p.Subtopologies) || int(got["repartitions_total"].(float64)) != len(p.Repartitions) || int(got["sources_total"].(float64)) != len(p.Sources) {
		t.Errorf("steps %v/%d repartitions %v/%d sources %v/%d", got["steps_total"], len(p.Subtopologies), got["repartitions_total"], len(p.Repartitions), got["sources_total"], len(p.Sources))
	}
	for _, s := range asList(got["steps"]) {
		m := s.(map[string]any)
		for _, l := range p.Lags {
			if l.Index == int(m["step"].(float64)) && l.Known && int64(m["lag"].(float64)) != l.Now {
				t.Errorf("lag of step %v: %v / %d", m["step"], m["lag"], l.Now)
			}
		}
	}
	if pr, ok := got["presence"].(map[string]any); p.Presence != nil && (!ok || int(pr["instances_total"].(float64)) != len(p.Presence.Instances)) {
		t.Errorf("presence: %v / %+v", got["presence"], p.Presence)
	} else if p.Presence == nil && !strings.HasPrefix(asString(got["presence"]), "unknown: ") {
		t.Errorf("presence unknown without its reason: %v", got["presence"])
	}
	ins := got["instances"].(map[string]any)
	if ins["known"] != true || int(ins["now"].(float64)) != len(p.Instances.Items) || ins["before"].(map[string]any)["state"] != p.Instances.Before.State {
		t.Errorf("instances: %v / %d", ins, len(p.Instances.Items))
	}
	kept := got["state_kept"].(map[string]any)
	if p.KeptState.Total != nil && int64(kept["total_bytes"].(float64)) != *p.KeptState.Total {
		t.Errorf("state kept: %v / %d", kept["total_bytes"], *p.KeptState.Total)
	}
	var approx, sure int
	for _, s := range kept["stores"].([]any) {
		switch s.(map[string]any)["attached"] {
		case "supposed":
			approx++
		case "sure":
			sure++
		}
	}
	want := 0
	for _, s := range p.KeptState.Stores {
		if s.Approx {
			want++
		}
	}
	if approx != want || approx+sure != len(p.KeptState.Stores) {
		t.Errorf("stores: %d supposed of %d, wanted %d of %d", approx, approx+sure, want, len(p.KeptState.Stores))
	}
	rest := got["restorations"].(map[string]any)
	if int(rest["total"].(float64)) != len(p.Restores) {
		t.Errorf("restorations: %v / %d", rest["total"], len(p.Restores))
	}
	kept2 := 0
	for _, r := range asList(rest["items"]) {
		m := r.(map[string]any)
		if (m["verdict"] == "kept") != (m["retained"] == true) || m["why"] == "" {
			t.Errorf("restoration: %v", m)
		}
		if m["retained"] == true {
			kept2++
		}
	}
	for _, r := range p.Restores {
		if r.Verdict == "kept" {
			kept2--
		}
	}
	if kept2 != 0 {
		t.Errorf("retained restorations differ from the route by %d", kept2)
	}
	// A duration only where the route gives one, and a range with a floor under the ceiling.
	est := got["time_to_come_back"].(map[string]any)["items"].([]any)
	if len(est) != len(p.Estimates) {
		t.Fatalf("estimates: %d / %d", len(est), len(p.Estimates))
	}
	for i, e := range est {
		m, r := e.(map[string]any), p.Estimates[i]
		_, hasLo := m["floor_s"]
		if m["known"] != r.Known || hasLo != r.Known {
			t.Errorf("estimate %d: %v / %+v", i, m, r)
		}
		if r.Known && m["floor_s"].(float64) > m["ceiling_s"].(float64) {
			t.Errorf("estimate %d: floor over ceiling: %v", i, m)
		}
		if !r.Known && (m["why_unknown"] == nil || m["ceiling_s"] != nil) {
			t.Errorf("estimate %d unknown without reason: %v", i, m)
		}
	}
	if ch := got["topology_changes"].(map[string]any); int(ch["total"].(float64)) != len(p.Changes) {
		t.Errorf("changes: %v / %d", ch["total"], len(p.Changes))
	}
	if lb := got["internal_topics_left_behind"].(map[string]any); lb["total"] == nil {
		t.Errorf("left behind: %v", lb)
	}
	if len(asList(got["findings"])) != len(p.Findings) {
		t.Errorf("findings: %v / %v", got["findings"], p.Findings)
	}
	for i, s := range kept["stores"].([]any) {
		if c := p.KeptState.Stores[i].Copies; c != nil && s.(map[string]any)["copies"] != float64(*c) {
			t.Errorf("copies: %v / %d", s, *c)
		}
	}
	if p.Instances.Carried != nil {
		gone := asList(ins["gone"])
		if len(gone) != len(p.Instances.Carried) {
			t.Fatalf("gone: %v / %v", ins["gone"], p.Instances.Carried)
		}
		for i, g := range gone {
			if m := g.(map[string]any); m["client_id"] != p.Instances.Carried[i].ID || m["address"] == "" {
				t.Errorf("gone: %v / %+v", m, p.Instances.Carried[i])
			}
		}
	}
	t.Logf("gone: %d, findings: %d", len(p.Instances.Carried), len(p.Findings))
	if got["checks"].(map[string]any)["judged"] != true || int(got["checks"].(map[string]any)["total"].(float64)) != len(p.Checks) {
		t.Errorf("checks: %v / %d", got["checks"], len(p.Checks))
	}
	// No message content, whatever the key.
	if raw, _ := json.Marshal(got); strings.Contains(string(raw), `"value":`) && strings.Contains(string(raw), `"key":`) {
		t.Errorf("a message field in the answer")
	}
}

// Without a retained restoration there is no duration, nowhere: the preset without any restoration (streams) says "unknown".
func TestStreamsAppWithoutRestorationGivesNoDuration(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: streams\n")
	b.collect(40)
	b.streamsPass("orders-enricher")
	for _, app := range []string{"orders-enricher", "fraud-scoring-stream"} {
		got := b.run("streams_app", `{"app":"`+app+`"}`)
		est := got["time_to_come_back"].(map[string]any)
		if len(asList(est["items"])) == 0 {
			t.Errorf("%s: no estimate to read", app)
		}
		for _, e := range asList(est["items"]) {
			m := e.(map[string]any)
			if m["known"] != false || m["floor_s"] != nil || m["ceiling_s"] != nil || m["rate_bytes_per_s"] != nil || m["why_unknown"] == nil {
				t.Errorf("%s: a duration without restoration: %v", app, m)
			}
		}
	}
	all := b.run("streams_apps", `{}`)
	for _, it := range all["applications"].([]any) {
		if m := it.(map[string]any); m["time_to_come_back_about_s"] != nil {
			t.Errorf("%v: a duration in the list: %v", m["name"], m["time_to_come_back_about_s"])
		}
	}
}

// A person with no role on the cluster gets "unknown cluster", as for every tool; a reader of the cluster reads.
func TestStreamsToolsKeepTheRolesOfThePerson(t *testing.T) {
	b := newBench(t, "clusters:\n  - {id: demo, sim: streams33}\n  - {id: other, sim: small}\n")
	b.collect(4)
	alice := auth.User{Name: "alice", Clusters: map[string]auth.Role{"demo": auth.RoleNone, "other": auth.RoleReader}}
	ctx := context.Background()
	for tool, args := range map[string]string{"streams_apps": `{"cluster":"demo"}`, "streams_app": `{"cluster":"demo","app":"orders-enricher"}`} {
		if out, err := b.cat.Run(ctx, b.env(alice), tool, json.RawMessage(args)); err == nil || !strings.Contains(err.Error(), "unknown cluster") {
			t.Errorf("%s on demo: %s %v", tool, out, err)
		}
	}
	if out, err := b.cat.Run(ctx, b.env(alice), "streams_apps", json.RawMessage(`{"cluster":"other"}`)); err != nil || !strings.Contains(string(out), `"applications_total":0`) {
		t.Errorf("a reader reads a cluster without application: %s %v", out, err)
	}
}

func asString(v any) string { s, _ := v.(string); return s }

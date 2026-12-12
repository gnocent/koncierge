package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// hotServer is a real server (serve, with its flags) on a simulated cluster, and a super administrator
// logged in to it.
type hotServer struct {
	t      *testing.T
	cfg    string
	addr   string
	client *http.Client
	csrf   string
	cancel context.CancelFunc
	done   chan int
}

const hotPassword = "a-long-enough-pw"

func startHotServer(t *testing.T, cfg, addr string) *hotServer {
	t.Helper()
	jar, _ := cookiejar.New(nil)
	h := &hotServer{t: t, cfg: cfg, addr: addr, client: &http.Client{Jar: jar}, done: make(chan int, 1)}
	ctx, cancel := context.WithCancel(context.Background())
	h.cancel = cancel
	env := map[string]string{"KONCIERGE_BOOTSTRAP_PASSWORD": hotPassword}
	var logs bytes.Buffer
	go func() {
		h.done <- run(ctx, []string{"serve", "-config", cfg}, func(k string) string { return env[k] }, nil, &logs, &logs)
	}()
	t.Cleanup(func() { h.stop() })
	deadline := time.Now().Add(60 * time.Second)
	for {
		req, _ := http.NewRequest("POST", "http://"+addr+"/api/v1/login", strings.NewReader(`{"name":"admin","password":"`+hotPassword+`"}`))
		req.Header.Set("Content-Type", "application/json")
		resp, err := h.client.Do(req)
		if err == nil {
			var info struct {
				CSRF string `json:"csrf"`
			}
			json.NewDecoder(resp.Body).Decode(&info)
			resp.Body.Close()
			if resp.StatusCode == 200 {
				h.csrf = info.CSRF
				return h
			}
		}
		select {
		case code := <-h.done:
			t.Fatalf("serve ended with code %d: %s", code, logs.String())
		case <-time.After(50 * time.Millisecond):
		}
		if time.Now().After(deadline) {
			t.Fatalf("the server does not answer: %s", logs.String())
		}
	}
}

func (h *hotServer) stop() {
	if h.cancel == nil {
		return
	}
	h.cancel()
	h.cancel = nil
	select {
	case <-h.done:
	case <-time.After(30 * time.Second):
		h.t.Error("serve did not stop")
	}
}

// call sends a request and gives the status and the body.
func (h *hotServer) call(method, path, body string) (int, string) {
	h.t.Helper()
	req, _ := http.NewRequest(method, "http://"+h.addr+path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-CSRF-Token", h.csrf)
	resp, err := h.client.Do(req)
	if err != nil {
		h.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

// settings is GET /settings, by section.
func (h *hotServer) settings() (saved, applied int64, restart bool, by map[string]map[string]any) {
	h.t.Helper()
	status, body := h.call("GET", "/api/v1/settings", "")
	if status != 200 {
		h.t.Fatalf("GET /settings: %d %s", status, body)
	}
	var a struct {
		Saved, Applied  int64
		RestartRequired bool `json:"restart_required"`
		Sections        []map[string]any
	}
	if err := json.Unmarshal([]byte(body), &a); err != nil {
		h.t.Fatal(err)
	}
	by = map[string]map[string]any{}
	for _, s := range a.Sections {
		by[s["key"].(string)] = s
	}
	return a.Saved, a.Applied, a.RestartRequired, by
}

// save saves the text of a section from the version that is current, and gives the answer.
func (h *hotServer) save(key, text string) map[string]any {
	h.t.Helper()
	saved, _, _, _ := h.settings()
	b, _ := json.Marshal(text)
	status, body := h.call("PUT", "/api/v1/settings/sections/"+key, fmt.Sprintf(`{"base_version":%d,"text":%s}`, saved, b))
	if status == 409 && strings.Contains(body, `"confirm_weaker"`) {
		status, body = h.confirm(key, saved, string(b), body)
	}
	if status != 200 {
		h.t.Fatalf("save %s: %d %s", key, status, body)
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		h.t.Fatal(err)
	}
	return out
}

// confirm sends a save again with what the 409 confirm_weaker said it found, as the screen does (the boolean alone
// confirms nothing).
func (h *hotServer) confirm(key string, saved int64, text, refused string) (int, string) {
	h.t.Helper()
	var p struct {
		Weaker json.RawMessage `json:"weaker"`
	}
	if err := json.Unmarshal([]byte(refused), &p); err != nil || len(p.Weaker) == 0 {
		h.t.Fatalf("no list in %s", refused)
	}
	return h.call("PUT", "/api/v1/settings/sections/"+key, fmt.Sprintf(`{"base_version":%d,"text":%s,"confirm_weaker":true,"confirmed":%s}`, saved, text, p.Weaker))
}

// firstKey reads the key of the first message of a topic, as the logged in account reads it, once the
// cluster has been read.
func (h *hotServer) firstKey() string {
	h.t.Helper()
	deadline := time.Now().Add(60 * time.Second)
	for {
		status, body := h.call("GET", "/api/v1/clusters/demo/topics/clickstream/messages?partition=0&limit=1", "")
		if status == 200 {
			var page struct {
				Items []struct {
					Key struct{ Text string }
				}
			}
			if err := json.Unmarshal([]byte(body), &page); err != nil || len(page.Items) == 0 {
				h.t.Fatalf("a page: %v %s", err, body)
			}
			return page.Items[0].Key.Text
		}
		if time.Now().After(deadline) {
			h.t.Fatalf("the messages are not readable: %d %s", status, body)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func (h *hotServer) teams() []string {
	h.t.Helper()
	status, body := h.call("GET", "/api/v1/clusters", "")
	if status != 200 {
		h.t.Fatalf("clusters: %d %s", status, body)
	}
	var list struct {
		Items []struct {
			ID    string
			Teams []string
		}
	}
	if err := json.Unmarshal([]byte(body), &list); err != nil || len(list.Items) != 1 {
		h.t.Fatalf("%v %s", err, body)
	}
	return list.Items[0].Teams
}

// openTail opens the live tail of a topic and gives the events it sends, until it is over.
func (h *hotServer) openTail(topic string) chan [2]string {
	h.t.Helper()
	resp, err := h.client.Get("http://" + h.addr + "/api/v1/clusters/demo/topics/" + topic + "/tail")
	if err != nil {
		h.t.Fatal(err)
	}
	if resp.StatusCode != 200 {
		h.t.Fatalf("tail: %d", resp.StatusCode)
	}
	events := make(chan [2]string, 10000)
	go func() {
		defer resp.Body.Close()
		defer close(events)
		sc := bufio.NewScanner(resp.Body)
		var cur [2]string
		for sc.Scan() {
			switch line := sc.Text(); {
			case strings.HasPrefix(line, "event: "):
				cur[0] = strings.TrimPrefix(line, "event: ")
			case strings.HasPrefix(line, "data: "):
				cur[1] = strings.TrimPrefix(line, "data: ")
			case line == "":
				events <- cur
				cur = [2]string{}
			}
		}
	}()
	return events
}

func hotConfig(t *testing.T, addr string) string {
	dir := t.TempDir()
	return writeConfig(t, "server:\n  listen: "+addr+"\n  data_dir: "+filepath.ToSlash(filepath.Join(dir, "data"))+"\n"+
		"auth:\n  mode: local\n  super_admins: [admin]\n"+
		"alerts:\n  saturation_days: 0\n"+
		"clusters:\n  - id: demo\n    sim: small\n    messages: {readers: true}\n")
}

// The settings that a save puts in force without a restart, through the real server: a team appears, a
// rule of masking hides a field at the next reading and ends the tail that was open, a threshold changes a
// state; what waits for a restart says so; and a restart keeps all of it.
func TestTheHotSectionsAreInForceWithoutARestart(t *testing.T) {
	addr := freeAddr(t)
	cfg := hotConfig(t, addr)
	h := startHotServer(t, cfg, addr)

	// The first start imported the sections of the file as the version 1, and confirmed it.
	saved, applied, restart, by := h.settings()
	if saved != 1 || applied != 1 || restart || by["clusters"]["state"] != "applied" || by["teams"]["apply"] != "hot" || by["alerts"]["apply"] != "partial" || by["export"]["apply"] != "restart" {
		t.Fatalf("at the start: %d %d %v %+v", saved, applied, restart, by)
	}
	clear := h.firstKey()
	if clear == "" || strings.Contains(clear, "•") {
		t.Fatalf("a key: %q", clear)
	}
	if got := h.teams(); len(got) != 0 {
		t.Fatalf("teams: %v", got)
	}
	if status, body := h.call("GET", "/api/v1/clusters/demo/saturation", ""); status != 404 || !strings.Contains(body, "no_projection") {
		t.Fatalf("saturation: %d %s", status, body)
	}
	tail := h.openTail("clickstream")

	// A team appears.
	a := h.save("teams", "teams:\n  - {name: payments, topics: ['^payments\\.']}\n")
	if a["applies"] != "hot" || a["confirmed"] != true || a["restart_required"] != false {
		t.Fatalf("teams: %+v", a)
	}
	if got := h.teams(); len(got) != 1 || got[0] != "payments" {
		t.Errorf("teams after the save: %v", got)
	}

	// A threshold changes a state: the projection of the disks was off, it is on.
	a = h.save("alerts", "alerts:\n  saturation_days: 7\n")
	if a["applies"] != "hot" || a["confirmed"] != true {
		t.Fatalf("alerts: %+v", a)
	}
	if status, body := h.call("GET", "/api/v1/clusters/demo/saturation", ""); status != 200 || !strings.Contains(body, `"days":7`) {
		t.Errorf("saturation after the save: %d %s", status, body)
	}
	// The other keys of alerts wait for the restart, and the answer says so.
	a = h.save("alerts", "alerts:\n  saturation_days: 5\n  exclude: [no_reader]\n")
	sections := a["sections_state"].([]any)
	in := sections[0].(map[string]any)
	if a["applies"] != "restart" || a["restart_required"] != true || a["confirmed"] != false || in["state"] != "partial" || fmt.Sprint(in["waiting"]) != "[exclude]" {
		t.Fatalf("alerts and exclude: %+v", a)
	}
	if status, body := h.call("GET", "/api/v1/clusters/demo/saturation", ""); status != 200 || !strings.Contains(body, `"days":5`) {
		t.Errorf("saturation after the threshold: %d %s", status, body)
	}
	_, applied, restart, by = h.settings()
	if !restart || applied != 3 || by["alerts"]["state"] != "partial" || by["teams"]["state"] != "applied" {
		t.Errorf("GET /settings: applied %d restart %v %+v", applied, restart, by)
	}

	// The tail is still open: no change of the masking yet.
	select {
	case e, ok := <-tail:
		if ok && e[0] == "end" {
			t.Fatalf("the tail ended before the masking changed: %v", e)
		}
	default:
	}

	// A rule of masking hides the key at the next reading, and ends the tail that was open.
	a = h.save("masking", "masking:\n  rules:\n    - {name: keys, topics: [clickstream], fields: [key], method: all}\n")
	// The masking is in force; the version still carries the exclude of alerts, which waits: it is not whole.
	if a["applies"] != "hot" || a["confirmed"] != false || a["restart_required"] != true {
		t.Fatalf("masking: %+v", a)
	}
	if key := h.firstKey(); key != "••••••" {
		t.Errorf("the key after the rule: %q", key)
	}
	ended := false
	timeout := time.After(15 * time.Second)
	for !ended {
		select {
		case e, ok := <-tail:
			if !ok {
				t.Fatal("the tail closed with no end")
			}
			if e[0] == "end" {
				ended = true
				if !strings.Contains(e[1], "masking_changed") || !strings.Contains(e[1], "start again") {
					t.Errorf("the end: %v", e)
				}
			}
		case <-timeout:
			t.Fatal("the tail is still open")
		}
	}
	// The rule taken off: the next reading is in the clear (an audited weakening, said so).
	status, body := h.call("PUT", "/api/v1/settings/sections/masking", `{"base_version":5,"text":""}`)
	if status != 409 || !strings.Contains(body, "confirm_weaker") {
		t.Fatalf("a rule taken off: %d %s", status, body)
	}
	if s2, b2 := h.call("PUT", "/api/v1/settings/sections/masking", `{"base_version":5,"text":"","confirm_weaker":true}`); s2 != 409 {
		t.Fatalf("the boolean alone: %d %s", s2, b2)
	}
	status, body = h.confirm("masking", 5, `""`, body)
	if status != 200 {
		t.Fatalf("a rule taken off, confirmed: %d %s", status, body)
	}
	if key := h.firstKey(); key == "" || strings.Contains(key, "•") {
		t.Errorf("the key after the rule is gone: %q", key)
	}

	// A restart: the version that was saved is the one in force, the masking and the teams with it.
	h.stop()
	h = startHotServer(t, cfg, addr)
	saved, applied, _, _ = h.settings()
	if saved != 6 || applied != 6 {
		t.Errorf("after the restart: saved %d applied %d", saved, applied)
	}
	if got := h.teams(); len(got) != 1 || got[0] != "payments" {
		t.Errorf("teams after the restart: %v", got)
	}
	if status, body := h.call("GET", "/api/v1/clusters/demo/saturation", ""); status != 200 || !strings.Contains(body, `"days":5`) {
		t.Errorf("saturation after the restart: %d %s", status, body)
	}
}

// A rule written in the settings is followed at once, without a restart: the route of the rules of the
// cluster has it, then no longer once it is taken out; the version is whole (nothing waits).
func TestARuleOfTheAlertsIsInForceWithoutARestart(t *testing.T) {
	addr := freeAddr(t)
	h := startHotServer(t, hotConfig(t, addr), addr)
	names := func() []string {
		status, body := h.call("GET", "/api/v1/clusters/demo/rules", "")
		if status != 200 {
			h.t.Fatalf("rules: %d %s", status, body)
		}
		var out struct {
			Items []struct {
				Name string
				Kind string
			}
		}
		if err := json.Unmarshal([]byte(body), &out); err != nil {
			h.t.Fatal(err)
		}
		var got []string
		for _, it := range out.Items {
			got = append(got, it.Name)
		}
		return got
	}
	before := len(names())
	a := h.save("alerts", "alerts:\n  saturation_days: 0\n  rules:\n    - {name: late-click, metric: group.lag_seconds, op: \">\", value: 60, for: 5m}\n")
	if a["applies"] != "hot" || a["confirmed"] != true || a["restart_required"] != false {
		t.Fatalf("a rule: %+v", a)
	}
	if got := names(); len(got) != before+1 || !strings.Contains(strings.Join(got, " "), "late-click") {
		t.Errorf("after the save: %v", got)
	}
	h.save("alerts", "alerts:\n  saturation_days: 0\n")
	if got := names(); len(got) != before {
		t.Errorf("after taking it out: %v", got)
	}
}

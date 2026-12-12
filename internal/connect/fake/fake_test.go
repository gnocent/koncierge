package fake

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

// call sends a request to the fake and gives the status and the body.
func call(t *testing.T, c *Connect, method, path string) (int, string) {
	t.Helper()
	srv := httptest.NewServer(c)
	defer srv.Close()
	req, err := http.NewRequest(method, srv.URL+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func stateOf(t *testing.T, c *Connect, name string) (string, []string) {
	t.Helper()
	state, tasks, ok := c.State(name)
	if !ok {
		t.Fatalf("no connector %q", name)
	}
	return state, tasks
}

func TestTheAPIOfTheDemo(t *testing.T) {
	c := Demo()
	status, body := call(t, c, "GET", "/")
	if status != 200 || !strings.Contains(body, `"version":"3.9.0"`) || !strings.Contains(body, "kafka_cluster_id") {
		t.Errorf("root: %d %s", status, body)
	}
	var names []string
	status, body = call(t, c, "GET", "/connectors")
	if json.Unmarshal([]byte(body), &names) != nil || status != 200 || !slices.Equal(names, []string{"audit-sink", "clickstream-archive", "orders-source", "warehouse-sink"}) {
		t.Errorf("names: %d %s", status, body)
	}
	var expanded map[string]struct {
		Status struct {
			Connector struct{ State string }
			Tasks     []struct {
				ID    int
				State string
				Trace string
			}
			Type string
		}
		Info struct {
			Config map[string]string
			Type   string
		}
	}
	status, body = call(t, c, "GET", "/connectors?expand=status&expand=info")
	if json.Unmarshal([]byte(body), &expanded) != nil || status != 200 || len(expanded) != 4 {
		t.Fatalf("expanded: %d %s", status, body)
	}
	if e := expanded["audit-sink"]; e.Status.Connector.State != "RUNNING" || e.Status.Tasks[1].State != "FAILED" || !strings.Contains(e.Status.Tasks[1].Trace, "Caused by") || e.Info.Type != "sink" || e.Info.Config["name"] != "audit-sink" {
		t.Errorf("audit-sink: %+v", e)
	}
	// Only the status, only the info.
	_, body = call(t, c, "GET", "/connectors?expand=status")
	if strings.Contains(body, `"info"`) || !strings.Contains(body, `"status"`) {
		t.Errorf("status only: %s", body)
	}
	status, body = call(t, c, "GET", "/connectors/orders-source/topics")
	if status != 200 || body != "{\"orders-source\":{\"topics\":[\"orders\"]}}\n" {
		t.Errorf("topics: %d %q", status, body)
	}
	for _, path := range []string{"/connectors/nobody", "/connectors/nobody/status", "/connectors/nobody/config", "/connectors/nobody/topics"} {
		if status, body := call(t, c, "GET", path); status != 404 || !strings.Contains(body, `"error_code":404`) || !strings.Contains(body, "Connector nobody not found") {
			t.Errorf("%s: %d %s", path, status, body)
		}
	}
	// The password is in the clear in the fake, as in a real Connect: the client masks it.
	if _, body := call(t, c, "GET", "/connectors/orders-source/config"); !strings.Contains(body, Secret) {
		t.Errorf("config: %s", body)
	}
}

func TestPauseAndResume(t *testing.T) {
	c := Demo()
	if status, _ := call(t, c, "PUT", "/connectors/orders-source/pause"); status != 202 {
		t.Fatalf("pause: %d", status)
	}
	if state, tasks := stateOf(t, c, "orders-source"); state != Paused || !slices.Equal(tasks, []string{Paused, Paused}) {
		t.Errorf("paused: %s %v", state, tasks)
	}
	if status, _ := call(t, c, "PUT", "/connectors/orders-source/resume"); status != 202 {
		t.Fatalf("resume: %d", status)
	}
	if state, tasks := stateOf(t, c, "orders-source"); state != Running || !slices.Equal(tasks, []string{Running, Running}) {
		t.Errorf("resumed: %s %v", state, tasks)
	}
	// A failed task stays failed through a pause.
	call(t, c, "PUT", "/connectors/audit-sink/pause")
	if state, tasks := stateOf(t, c, "audit-sink"); state != Paused || !slices.Equal(tasks, []string{Paused, Failed}) {
		t.Errorf("audit-sink paused: %s %v", state, tasks)
	}
	if status, _ := call(t, c, "PUT", "/connectors/nobody/pause"); status != 404 {
		t.Errorf("unknown: %d", status)
	}
}

func TestRestarts(t *testing.T) {
	c := Demo()
	c.FailConnector("audit-sink", "boom")
	// A plain restart: the instance of the connector only, 204.
	if status, _ := call(t, c, "POST", "/connectors/audit-sink/restart"); status != 204 {
		t.Errorf("restart: %d", status)
	}
	if state, tasks := stateOf(t, c, "audit-sink"); state != Running || !slices.Equal(tasks, []string{Running, Failed}) {
		t.Errorf("after a plain restart: %s %v", state, tasks)
	}
	// Only the tasks that failed, with the tasks: 202 and the status.
	status, body := call(t, c, "POST", "/connectors/audit-sink/restart?includeTasks=true&onlyFailed=true")
	if status != 202 || !strings.Contains(body, `"state":"RUNNING"`) || strings.Contains(body, "FAILED") {
		t.Errorf("only failed: %d %s", status, body)
	}
	if _, tasks := stateOf(t, c, "audit-sink"); !slices.Equal(tasks, []string{Running, Running}) {
		t.Errorf("tasks after: %v", tasks)
	}
	// A task by itself.
	c.FailTask("audit-sink", 0, "again")
	if status, _ := call(t, c, "POST", "/connectors/audit-sink/tasks/0/restart"); status != 204 {
		t.Errorf("restart task: %d", status)
	}
	if _, tasks := stateOf(t, c, "audit-sink"); !slices.Equal(tasks, []string{Running, Running}) {
		t.Errorf("tasks after a task restart: %v", tasks)
	}
	for path, want := range map[string]int{
		"/connectors/audit-sink/tasks/9/restart":            404,
		"/connectors/audit-sink/tasks/x/restart":            404,
		"/connectors/nobody/tasks/0/restart":                404,
		"/connectors/nobody/restart":                        404,
		"/connectors/audit-sink/restart?includeTasks=maybe": 400,
	} {
		if status, _ := call(t, c, "POST", path); status != want {
			t.Errorf("%s: %d, want %d", path, status, want)
		}
	}
	// A restart does not resume a connector that is paused.
	c.Pause("orders-source")
	call(t, c, "POST", "/connectors/orders-source/restart?includeTasks=true")
	if state, tasks := stateOf(t, c, "orders-source"); state != Paused || !slices.Equal(tasks, []string{Paused, Paused}) {
		t.Errorf("restart of a paused connector: %s %v", state, tasks)
	}
}

func TestHealAndRemove(t *testing.T) {
	c := Demo()
	c.Heal("audit-sink")
	if state, tasks := stateOf(t, c, "audit-sink"); state != Running || !slices.Equal(tasks, []string{Running, Running}) {
		t.Errorf("healed: %s %v", state, tasks)
	}
	c.Remove("audit-sink")
	if _, _, ok := c.State("audit-sink"); ok {
		t.Error("still there")
	}
	for _, f := range []func(){func() { c.FailTask("audit-sink", 0, "x") }, func() { c.FailTask("orders-source", 5, "x") }, func() { c.FailConnector("nobody", "x") }} {
		func() {
			defer func() {
				if recover() == nil {
					t.Error("a test that breaks what is not there must panic")
				}
			}()
			f()
		}()
	}
}

func TestTheTransportServesWithoutANetwork(t *testing.T) {
	c := Demo()
	client := &http.Client{Transport: c.Transport()}
	resp, err := client.Get(SimURL + "/connectors")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var names []string
	if json.NewDecoder(resp.Body).Decode(&names); resp.StatusCode != 200 || len(names) != 4 {
		t.Errorf("%d %v", resp.StatusCode, names)
	}
}

// As in Connect, what answers 204 is a restart of the connector alone, whether the
// parameters are written as false or left out; any restart that takes the tasks is 202.
func TestTheCodesOfARestart(t *testing.T) {
	c := Demo()
	for path, want := range map[string]int{
		"/connectors/orders-source/restart":                                     204,
		"/connectors/orders-source/restart?includeTasks=false":                  204,
		"/connectors/orders-source/restart?includeTasks=false&onlyFailed=false": 204,
		"/connectors/orders-source/restart?includeTasks=true":                   202,
		"/connectors/orders-source/restart?onlyFailed=true":                     202,
		"/connectors/orders-source/restart?includeTasks=true&onlyFailed=true":   202,
		"/connectors/orders-source/tasks/1/restart":                             204,
	} {
		if status, _ := call(t, c, "POST", path); status != want {
			t.Errorf("%s: %d, want %d", path, status, want)
		}
	}
	// onlyFailed alone restarts the connector if it failed, and none of the tasks.
	c.FailConnector("orders-source", "boom")
	c.FailTask("orders-source", 0, "boom")
	call(t, c, "POST", "/connectors/orders-source/restart?onlyFailed=true")
	if state, tasks := stateOf(t, c, "orders-source"); state != Running || !slices.Equal(tasks, []string{Failed, Running}) {
		t.Errorf("onlyFailed alone: %s %v", state, tasks)
	}
	// With the tasks, only what failed: a connector that runs is left, a task that failed restarts.
	call(t, c, "POST", "/connectors/orders-source/restart?includeTasks=true&onlyFailed=true")
	if state, tasks := stateOf(t, c, "orders-source"); state != Running || !slices.Equal(tasks, []string{Running, Running}) {
		t.Errorf("onlyFailed with the tasks: %s %v", state, tasks)
	}
}

func TestAWriteDuringARebalanceIs409AndReadsGoOn(t *testing.T) {
	c := Demo()
	c.Rebalance(true)
	for _, w := range []struct{ method, path string }{
		{"PUT", "/connectors/orders-source/pause"},
		{"PUT", "/connectors/orders-source/resume"},
		{"POST", "/connectors/orders-source/restart"},
		{"POST", "/connectors/orders-source/tasks/0/restart"},
	} {
		if status, body := call(t, c, w.method, w.path); status != 409 || !strings.Contains(body, "worker rebalance") {
			t.Errorf("%s %s: %d %s", w.method, w.path, status, body)
		}
	}
	if state, _ := stateOf(t, c, "orders-source"); state != Running {
		t.Errorf("a refused pause paused: %s", state)
	}
	if status, _ := call(t, c, "GET", "/connectors/orders-source/status"); status != 200 {
		t.Errorf("a read during a rebalance: %d", status)
	}
	c.Rebalance(false)
	if status, _ := call(t, c, "PUT", "/connectors/orders-source/pause"); status != 202 {
		t.Errorf("after the rebalance: %d", status)
	}
}

// A task whose cause stays fails again a while after it was restarted; Heal mends it.
func TestAPoisonedTaskFailsAgainAfterItsDelay(t *testing.T) {
	c := Demo()
	now := time.Date(2026, 11, 7, 12, 0, 0, 0, time.UTC)
	c.SetClock(func() time.Time { return now })
	if _, tasks := stateOf(t, c, "audit-sink"); tasks[1] != Failed {
		t.Fatalf("the demo's task: %v", tasks)
	}
	if status, _ := call(t, c, "POST", "/connectors/audit-sink/tasks/1/restart"); status != 204 {
		t.Fatalf("restart: %d", status)
	}
	if _, tasks := stateOf(t, c, "audit-sink"); tasks[1] != Running {
		t.Errorf("right after the restart: %v", tasks)
	}
	now = now.Add(PoisonDelay - time.Second)
	if _, tasks := stateOf(t, c, "audit-sink"); tasks[1] != Running {
		t.Errorf("before the delay: %v", tasks)
	}
	now = now.Add(time.Second)
	_, body := call(t, c, "GET", "/connectors/audit-sink/status")
	if _, tasks := stateOf(t, c, "audit-sink"); tasks[1] != Failed || !strings.Contains(body, "Schema 7 not found") {
		t.Errorf("after the delay: %v %s", tasks, body)
	}
	// Heal mends the cause for good.
	c.Heal("audit-sink")
	call(t, c, "POST", "/connectors/audit-sink/tasks/1/restart")
	now = now.Add(time.Hour)
	if _, tasks := stateOf(t, c, "audit-sink"); tasks[1] != Running {
		t.Errorf("after Heal: %v", tasks)
	}
}

func TestStopAndOffsets(t *testing.T) {
	c := Demo()
	do := func(method, path, body string) (int, string) {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		rec := httptest.NewRecorder()
		c.ServeHTTP(rec, req)
		return rec.Code, rec.Body.String()
	}
	if code, body := do("PATCH", "/connectors/orders-source/offsets", `{"offsets":[{"partition":{"table":"orders"},"offset":{"incrementing":1}}]}`); code != 400 || !strings.Contains(body, "STOPPED") {
		t.Fatalf("a running connector refuses: %d %s", code, body)
	}
	if code, _ := do("PUT", "/connectors/orders-source/stop", ""); code != 204 {
		t.Fatalf("stop: %d", code)
	}
	if st, tasks, _ := c.State("orders-source"); st != Stopped || len(tasks) != 0 {
		t.Fatalf("stopped: %s %v", st, tasks)
	}
	if code, _ := do("PUT", "/connectors/orders-source/stop", ""); code != 204 {
		t.Fatalf("stop twice: %d", code)
	}
	if code, body := do("DELETE", "/connectors/orders-source/offsets", ""); code != 200 || !strings.Contains(body, "reset") || len(c.Offsets("orders-source")) != 0 {
		t.Fatalf("reset: %d %s", code, body)
	}
	if code, _ := do("PUT", "/connectors/orders-source/resume", ""); code != 202 {
		t.Fatalf("resume: %d", code)
	}
	if st, tasks, _ := c.State("orders-source"); st != Running || len(tasks) != 2 {
		t.Fatalf("resumed: %s %v", st, tasks)
	}
	if code, _ := do("PUT", "/connectors/clickstream-archive/stop", ""); code != 204 {
		t.Fatal("stop a paused one")
	}
	if code, _ := do("PUT", "/connectors/clickstream-archive/pause", ""); code != 202 {
		t.Fatal("pause a stopped one")
	}
	if st, tasks, _ := c.State("clickstream-archive"); st != Paused || len(tasks) != 0 {
		t.Fatalf("a stopped connector paused: %s %v", st, tasks)
	}
	if code, _ := do("GET", "/connectors/nope/offsets", ""); code != 404 {
		t.Fatal("unknown")
	}
}

func TestFakeHealth(t *testing.T) {
	c := New()
	if st, body := call(t, c, "GET", "/health"); st != 200 || !strings.Contains(body, `"healthy"`) {
		t.Errorf("healthy: %d %s", st, body)
	}
	c.SetHealth(500, `{"status":"unhealthy","message":"flushing"}`)
	if st, body := call(t, c, "GET", "/health"); st != 500 || !strings.Contains(body, "unhealthy") {
		t.Errorf("unhealthy: %d %s", st, body)
	}
	c.SetHealth(0, "")
	if st, _ := call(t, c, "GET", "/health"); st != 200 {
		t.Errorf("healthy again: %d", st)
	}
}

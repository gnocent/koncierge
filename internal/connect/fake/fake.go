// Package fake is a Kafka Connect cluster in memory that speaks the REST API of
// Connect, for the tests and for the simulated clusters: it answers what the real
// one answers on the connectors, their status, their configuration, their tasks
// and their topics, and it takes the pause, the resume and the restarts, with the
// codes of the real API: 202 for a pause and a resume, 204 for a restart of the
// connector alone and for a task, 202 with the status for a restart that takes the
// tasks, 404 for what is not there, 409 while the workers rebalance. The tests
// break and heal connectors with Fail* and Heal.
package fake

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// The states, as Connect names them.
const (
	Running = "RUNNING"
	Paused  = "PAUSED"
	Failed  = "FAILED"
	Stopped = "STOPPED"
)

// Spec describes a connector to add.
type Spec struct {
	Name string
	// Type is "source" or "sink".
	Type string
	// Config is the configuration as it is stored, secrets in clear: it holds
	// connector.class.
	Config map[string]string
	// Tasks is how many tasks it has (one by default).
	Tasks int
	// Topics are those that GET /topics answers.
	Topics []string
	// Offsets are those that GET /offsets answers (a source).
	Offsets []Offset
}

type task struct {
	state, worker, trace string
	// poison is the trace that the task fails again with, after the delay, each time
	// it is restarted: what made it fail is still there. failAt is when it will.
	poison string
	delay  time.Duration
	failAt time.Time
}

// start runs the task again, in the state it is asked to take; a task that is
// poisoned fails again after its delay.
func (t *task) start(state string, now time.Time) {
	t.state, t.trace, t.failAt = state, "", time.Time{}
	if t.poison != "" && state == Running {
		t.failAt = now.Add(t.delay)
	}
}

type connector struct {
	name, typ string
	config    map[string]string
	topics    []string
	paused    bool // the state asked for: a restart keeps it
	state     string
	worker    string
	trace     string
	tasks     []*task
	// stopped is a connector stopped by the API (PUT /stop): no task, and the tasks it had come
	// back when it is resumed (parked says how many).
	stopped bool
	parked  int
	offsets []Offset
}

// Connect is a Kafka Connect cluster in memory. It is an http.Handler.
type Connect struct {
	mu      sync.Mutex
	mux     *http.ServeMux
	version string
	id      string
	conns   map[string]*connector
	workers []string
	plugins []Plugin
	// busy is a cluster whose workers rebalance: it refuses what changes a connector.
	busy bool
	// health is what /health answers: status 0 is a healthy worker; otherwise the status and the body are the given ones.
	healthStatus int
	healthBody   string
	// file is the levels of the loggers of the configuration file, which a worker starts with; levels are those of each worker, by the
	// host that was called (see loggers.go).
	file   map[string]string
	levels map[string]map[string]string
	now    func() time.Time
}

// New is an empty Connect cluster of two workers.
func New() *Connect {
	c := &Connect{conns: map[string]*connector{}, version: "3.9.0", id: "fake-connect-cluster", workers: []string{"connect-1:8083", "connect-2:8083"}, mux: http.NewServeMux(), now: time.Now, file: map[string]string{"root": "INFO", "org.reflections": "ERROR"}, levels: map[string]map[string]string{}}
	c.mux.HandleFunc("GET /{$}", c.root)
	c.mux.HandleFunc("GET /health", c.health)
	c.mux.HandleFunc("GET /admin/loggers", c.listLoggers)
	c.mux.HandleFunc("GET /admin/loggers/{name}", c.getLogger)
	c.mux.HandleFunc("PUT /admin/loggers/{name}", c.putLogger)
	c.mux.HandleFunc("GET /connectors", c.list)
	c.mux.HandleFunc("GET /connectors/{name}", c.describe)
	c.mux.HandleFunc("GET /connectors/{name}/status", c.status)
	c.mux.HandleFunc("GET /connectors/{name}/config", c.config)
	c.mux.HandleFunc("GET /connectors/{name}/topics", c.topicsOf)
	c.mux.HandleFunc("PUT /connectors/{name}/stop", c.stop)
	c.mux.HandleFunc("GET /connectors/{name}/offsets", c.getOffsets)
	c.mux.HandleFunc("PATCH /connectors/{name}/offsets", c.alterOffsets)
	c.mux.HandleFunc("DELETE /connectors/{name}/offsets", c.resetOffsets)
	c.mux.HandleFunc("PUT /connectors/{name}/pause", c.pause)
	c.mux.HandleFunc("PUT /connectors/{name}/resume", c.resume)
	c.mux.HandleFunc("POST /connectors/{name}/restart", c.restart)
	c.mux.HandleFunc("POST /connectors/{name}/tasks/{task}/restart", c.restartTask)
	c.mux.HandleFunc("GET /connector-plugins", c.listPlugins)
	c.mux.HandleFunc("PUT /connector-plugins/{class}/config/validate", c.validate)
	c.mux.HandleFunc("POST /connectors", c.create)
	c.mux.HandleFunc("PUT /connectors/{name}/config", c.putConfig)
	c.mux.HandleFunc("DELETE /connectors/{name}", c.deleteConnector)
	c.addDefaultPlugins()
	return c
}

func (c *Connect) ServeHTTP(w http.ResponseWriter, req *http.Request) { c.mux.ServeHTTP(w, req) }

// lock takes the cluster, once the tasks that fail again have done so, and gives
// the way to let go of it.
func (c *Connect) lock() (unlock func()) {
	c.mu.Lock()
	for _, cn := range c.conns {
		for _, t := range cn.tasks {
			if !t.failAt.IsZero() && t.state == Running && !c.now().Before(t.failAt) {
				t.state, t.trace, t.failAt = Failed, t.poison, time.Time{}
			}
		}
	}
	return c.mu.Unlock
}

// SetClock replaces the clock that the tasks which fail again follow, for a test.
func (c *Connect) SetClock(now func() time.Time) {
	c.mu.Lock()
	c.now = now
	c.mu.Unlock()
}

// Rebalance puts the workers in a rebalance, or ends it: a connector cannot be
// paused, resumed or restarted meanwhile, and Connect answers 409.
func (c *Connect) Rebalance(on bool) {
	c.mu.Lock()
	c.busy = on
	c.mu.Unlock()
}

// Poison makes a task that failed fail again, with the trace it has, a delay after
// each time it is restarted: its cause is still there. Heal ends it.
func (c *Connect) Poison(name string, id int, delay time.Duration) {
	defer c.lock()()
	cn := c.conns[name]
	if cn == nil || id < 0 || id >= len(cn.tasks) || cn.tasks[id].state != Failed {
		panic(fmt.Sprintf("fake connect: no task %d that failed on %q", id, name))
	}
	cn.tasks[id].poison, cn.tasks[id].delay = cn.tasks[id].trace, delay
}

// Add puts a running connector, with its tasks. A connector of the same name is replaced.
func (c *Connect) Add(s Spec) {
	defer c.lock()()
	n := max(s.Tasks, 1)
	cn := &connector{name: s.Name, typ: s.Type, config: cloneMap(s.Config), topics: slices.Clone(s.Topics), state: Running, offsets: cloneOffsets(s.Offsets)}
	cn.worker = c.workers[len(c.conns)%len(c.workers)]
	for i := 0; i < n; i++ {
		cn.tasks = append(cn.tasks, &task{state: Running, worker: c.workers[(len(c.conns)+i)%len(c.workers)]})
	}
	c.conns[s.Name] = cn
}

// Remove takes a connector away.
func (c *Connect) Remove(name string) {
	c.mu.Lock()
	delete(c.conns, name)
	c.mu.Unlock()
}

// FailTask puts a task in the state FAILED with a trace.
func (c *Connect) FailTask(name string, id int, trace string) {
	defer c.lock()()
	cn := c.conns[name]
	if cn == nil || id < 0 || id >= len(cn.tasks) {
		panic(fmt.Sprintf("fake connect: no task %d on %q", id, name))
	}
	cn.tasks[id].state, cn.tasks[id].trace = Failed, trace
}

// FailConnector puts the connector itself in the state FAILED with a trace.
func (c *Connect) FailConnector(name, trace string) {
	defer c.lock()()
	cn := c.conns[name]
	if cn == nil {
		panic(fmt.Sprintf("fake connect: no connector %q", name))
	}
	cn.state, cn.trace = Failed, trace
}

// Heal puts the connector and its tasks back to where they run (or are paused,
// when it was paused), without a trace.
func (c *Connect) Heal(name string) {
	defer c.lock()()
	if cn := c.conns[name]; cn != nil {
		cn.heal(true, true)
	}
}

// State gives the state of a connector and of its tasks, in the order of the
// tasks; false when there is no such connector.
func (c *Connect) State(name string) (string, []string, bool) {
	defer c.lock()()
	cn := c.conns[name]
	if cn == nil {
		return "", nil, false
	}
	states := make([]string, len(cn.tasks))
	for i, t := range cn.tasks {
		states[i] = t.state
	}
	return cn.state, states, true
}

// running is the state that what is restarted comes back to: the connector's own,
// a restart not resuming what is paused.
func (cn *connector) running() string {
	if cn.stopped {
		return Stopped
	}
	if cn.paused {
		return Paused
	}
	return Running
}

// heal restarts the connector instance and/or all its tasks: they run again, or are
// paused when the connector is. The tasks are mended: what made them fail is gone.
func (cn *connector) heal(self, tasks bool) {
	run := cn.running()
	if self {
		cn.state, cn.trace = run, ""
	}
	if tasks {
		for _, t := range cn.tasks {
			t.state, t.trace, t.poison, t.failAt = run, "", "", time.Time{}
		}
	}
}

func cloneMap(m map[string]string) map[string]string {
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// --- the API ---------------------------------------------------------------------

func reply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if v != nil {
		_ = json.NewEncoder(w).Encode(v)
	}
}

// fail writes an error as Connect does.
func fail(w http.ResponseWriter, status int, format string, args ...any) {
	reply(w, status, map[string]any{"error_code": status, "message": fmt.Sprintf(format, args...)})
}

// find gives the connector of the request, answering the error itself when there is none.
func (c *Connect) find(w http.ResponseWriter, req *http.Request) *connector {
	name := req.PathValue("name")
	cn := c.conns[name]
	if cn == nil {
		fail(w, http.StatusNotFound, "Connector %s not found", name)
	}
	return cn
}

func (c *Connect) root(w http.ResponseWriter, _ *http.Request) {
	defer c.lock()()
	reply(w, http.StatusOK, map[string]string{"version": c.version, "commit": "0123456789abcdef", "kafka_cluster_id": c.id})
}

type taskJSON struct {
	ID     int    `json:"id"`
	State  string `json:"state"`
	Worker string `json:"worker_id"`
	Trace  string `json:"trace,omitempty"`
}

type statusJSON struct {
	Name      string `json:"name"`
	Connector struct {
		State  string `json:"state"`
		Worker string `json:"worker_id"`
		Trace  string `json:"trace,omitempty"`
	} `json:"connector"`
	Tasks []taskJSON `json:"tasks"`
	Type  string     `json:"type"`
}

type infoJSON struct {
	Name   string            `json:"name"`
	Config map[string]string `json:"config"`
	Tasks  []map[string]any  `json:"tasks"`
	Type   string            `json:"type"`
}

func (cn *connector) statusJSON() statusJSON {
	var s statusJSON
	s.Name, s.Type = cn.name, cn.typ
	s.Connector.State, s.Connector.Worker, s.Connector.Trace = cn.state, cn.worker, cn.trace
	s.Tasks = make([]taskJSON, len(cn.tasks))
	for i, t := range cn.tasks {
		s.Tasks[i] = taskJSON{ID: i, State: t.state, Worker: t.worker, Trace: t.trace}
	}
	return s
}

func (cn *connector) infoJSON() infoJSON {
	i := infoJSON{Name: cn.name, Config: cloneMap(cn.config), Type: cn.typ, Tasks: make([]map[string]any, len(cn.tasks))}
	i.Config["name"] = cn.name
	for k := range cn.tasks {
		i.Tasks[k] = map[string]any{"connector": cn.name, "task": k}
	}
	return i
}

// list answers the names, or with expand=status and expand=info the connectors
// with what those say of them.
func (c *Connect) list(w http.ResponseWriter, req *http.Request) {
	defer c.lock()()
	names := make([]string, 0, len(c.conns))
	for name := range c.conns {
		names = append(names, name)
	}
	slices.Sort(names)
	expand := req.URL.Query()["expand"]
	if len(expand) == 0 {
		reply(w, http.StatusOK, names)
		return
	}
	out := map[string]map[string]any{}
	for _, name := range names {
		one := map[string]any{}
		if slices.Contains(expand, "status") {
			one["status"] = c.conns[name].statusJSON()
		}
		if slices.Contains(expand, "info") {
			one["info"] = c.conns[name].infoJSON()
		}
		out[name] = one
	}
	reply(w, http.StatusOK, out)
}

func (c *Connect) describe(w http.ResponseWriter, req *http.Request) {
	defer c.lock()()
	if cn := c.find(w, req); cn != nil {
		reply(w, http.StatusOK, cn.infoJSON())
	}
}

func (c *Connect) status(w http.ResponseWriter, req *http.Request) {
	defer c.lock()()
	if cn := c.find(w, req); cn != nil {
		reply(w, http.StatusOK, cn.statusJSON())
	}
}

func (c *Connect) config(w http.ResponseWriter, req *http.Request) {
	defer c.lock()()
	if cn := c.find(w, req); cn != nil {
		reply(w, http.StatusOK, cn.infoJSON().Config)
	}
}

func (c *Connect) topicsOf(w http.ResponseWriter, req *http.Request) {
	defer c.lock()()
	if cn := c.find(w, req); cn != nil {
		topics := cn.topics
		if topics == nil {
			topics = []string{}
		}
		reply(w, http.StatusOK, map[string]any{cn.name: map[string]any{"topics": topics}})
	}
}

// pause asks the connector to pause: it and its tasks that run are paused. A
// failed task stays failed until it is restarted.
func (c *Connect) pause(w http.ResponseWriter, req *http.Request) {
	defer c.lock()()
	if c.rebalancing(w) {
		return
	}
	cn := c.find(w, req)
	if cn == nil {
		return
	}
	cn.pause()
	w.WriteHeader(http.StatusAccepted)
}

func (c *Connect) resume(w http.ResponseWriter, req *http.Request) {
	defer c.lock()()
	if c.rebalancing(w) {
		return
	}
	cn := c.find(w, req)
	if cn == nil {
		return
	}
	if cn.stopped {
		c.unpark(cn)
	}
	cn.resume()
	w.WriteHeader(http.StatusAccepted)
}

// rebalancing answers 409 when the workers rebalance, as Connect does for what
// changes a connector, and says whether it did.
func (c *Connect) rebalancing(w http.ResponseWriter) bool {
	if c.busy {
		fail(w, http.StatusConflict, "Cannot complete request because of a conflicting operation (e.g. worker rebalance)")
	}
	return c.busy
}

// restart restarts the connector instance; with includeTasks its tasks too; with
// onlyFailed only what failed (the connector itself if it failed, the tasks that
// failed). As Connect does, it answers 204 when both are false, the connector
// alone being restarted, and 202 with the status otherwise.
func (c *Connect) restart(w http.ResponseWriter, req *http.Request) {
	defer c.lock()()
	if c.rebalancing(w) {
		return
	}
	cn := c.find(w, req)
	if cn == nil {
		return
	}
	q := req.URL.Query()
	includeTasks, ok1 := flag(q.Get("includeTasks"))
	onlyFailed, ok2 := flag(q.Get("onlyFailed"))
	if !ok1 || !ok2 {
		fail(w, http.StatusBadRequest, "includeTasks and onlyFailed are true or false")
		return
	}
	if !onlyFailed || cn.state == Failed {
		cn.heal(true, false)
	}
	if includeTasks {
		for _, t := range cn.tasks {
			if !onlyFailed || t.state == Failed {
				t.start(cn.running(), c.now())
			}
		}
	}
	if !includeTasks && !onlyFailed {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	reply(w, http.StatusAccepted, cn.statusJSON())
}

func (c *Connect) restartTask(w http.ResponseWriter, req *http.Request) {
	defer c.lock()()
	if c.rebalancing(w) {
		return
	}
	cn := c.find(w, req)
	if cn == nil {
		return
	}
	id, err := strconv.Atoi(req.PathValue("task"))
	if err != nil || id < 0 || id >= len(cn.tasks) {
		fail(w, http.StatusNotFound, "Task %s not found", strings.TrimSpace(req.PathValue("task")))
		return
	}
	cn.tasks[id].start(cn.running(), c.now())
	w.WriteHeader(http.StatusNoContent)
}

// flag reads a boolean parameter: absent or false, or true; false for the other
// answer when it is neither.
func flag(v string) (value, ok bool) {
	switch v {
	case "", "false":
		return false, true
	case "true":
		return true, true
	}
	return false, false
}

// pause pauses the connector and its tasks that run. A failed task stays failed
// until it is restarted.
func (cn *connector) pause() {
	cn.paused = true
	if cn.stopped {
		// Connect pauses a connector that is stopped: it is paused, with no task.
		cn.stopped, cn.state = false, Paused
	}
	if cn.state == Running {
		cn.state = Paused
	}
	for _, t := range cn.tasks {
		if t.state == Running {
			t.state = Paused
		}
	}
}

func (cn *connector) resume() {
	cn.paused = false
	if cn.state == Paused {
		cn.state = Running
	}
	for _, t := range cn.tasks {
		if t.state == Paused {
			t.state = Running
		}
	}
}

// Pause pauses a connector, as the API does.
func (c *Connect) Pause(name string) {
	defer c.lock()()
	if cn := c.conns[name]; cn != nil {
		cn.pause()
	}
}

// SetHealth makes /health answer a status and a body (as Connect does when it is in difficulty, or Jetty when it starts); status 0
// gives the healthy answer back.
func (c *Connect) SetHealth(status int, body string) {
	c.mu.Lock()
	c.healthStatus, c.healthBody = status, body
	c.mu.Unlock()
}

func (c *Connect) health(w http.ResponseWriter, _ *http.Request) {
	c.mu.Lock()
	status, body := c.healthStatus, c.healthBody
	c.mu.Unlock()
	if status == 0 {
		reply(w, http.StatusOK, map[string]string{"status": "healthy", "message": "Worker has completed startup and is ready to handle requests."})
		return
	}
	w.WriteHeader(status)
	_, _ = w.Write([]byte(body))
}

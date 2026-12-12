package fake

import (
	"fmt"
	"maps"
	"sort"
	"strings"
	"time"
)

// What happens to a connector without Koncierge: someone who goes through Connect itself changes its configuration, a
// worker leaves and its tasks start elsewhere, a connector is stopped or restarted. A test or a scenario that needs a
// change that was not asked of this cluster by a request puts it here.

// SetConfig replaces the configuration of a connector, as it is held (secrets in clear).
func (c *Connect) SetConfig(name string, cfg map[string]string) {
	defer c.lock()()
	cn := c.conns[name]
	if cn == nil {
		panic(fmt.Sprintf("fake connect: no connector %q", name))
	}
	cn.config = maps.Clone(cfg)
}

// SetState puts the connector itself in a state (RESTARTING, STOPPED, UNASSIGNED...), without touching its tasks.
func (c *Connect) SetState(name, state string) {
	defer c.lock()()
	cn := c.conns[name]
	if cn == nil {
		panic(fmt.Sprintf("fake connect: no connector %q", name))
	}
	cn.state = state
	if state == Paused || state == Running {
		cn.paused = state == Paused
	}
	if state != Failed {
		cn.trace = ""
	}
}

// SetTaskState puts a task in a state, without a trace.
func (c *Connect) SetTaskState(name string, id int, state string) {
	defer c.lock()()
	cn := c.conns[name]
	if cn == nil || id < 0 || id >= len(cn.tasks) {
		panic(fmt.Sprintf("fake connect: no task %d on %q", id, name))
	}
	cn.tasks[id].state, cn.tasks[id].trace, cn.tasks[id].failAt = state, "", time.Time{}
}

// SetWorker moves the connector (task -1) or one of its tasks to a worker, as a rebalance does.
func (c *Connect) SetWorker(name string, task int, worker string) {
	defer c.lock()()
	cn := c.conns[name]
	switch {
	case cn == nil:
		panic(fmt.Sprintf("fake connect: no connector %q", name))
	case task < 0:
		cn.worker = worker
	case task < len(cn.tasks):
		cn.tasks[task].worker = worker
	default:
		panic(fmt.Sprintf("fake connect: no task %d on %q", task, name))
	}
}

// Workers gives the workers of the cluster.
func (c *Connect) Workers() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.workers...)
}

// Dump says the whole state of the cluster in a text, for a test that compares two: the connectors by name, with their
// type, their configuration, their state, their worker, their tasks and what makes a task fail again.
func (c *Connect) Dump() string {
	defer c.lock()()
	names := make([]string, 0, len(c.conns))
	for n := range c.conns {
		names = append(names, n)
	}
	sort.Strings(names)
	var b strings.Builder
	for _, n := range names {
		cn := c.conns[n]
		keys := make([]string, 0, len(cn.config))
		for k := range cn.config {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		fmt.Fprintf(&b, "%s %s %s %s paused=%v topics=%v\n", n, cn.typ, cn.state, cn.worker, cn.paused, cn.topics)
		for _, k := range keys {
			fmt.Fprintf(&b, "  %s=%s\n", k, cn.config[k])
		}
		for i, t := range cn.tasks {
			fmt.Fprintf(&b, "  task %d %s %s trace=%q poison=%q %v\n", i, t.state, t.worker, t.trace, t.poison, t.delay)
		}
	}
	return b.String()
}

// SetVersion gives the cluster another version, as the root of the API says it.
func (c *Connect) SetVersion(v string) {
	c.mu.Lock()
	c.version = v
	c.mu.Unlock()
}

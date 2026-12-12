package fake

import (
	"encoding/json"
	"maps"
	"net/http"
	"slices"
	"strings"
)

// The loggers, as /admin/loggers answers them. Each worker has its own levels, and answers by the address that was called (the host
// of the request): a worker is known from its first call, or from RestartWorker. A PUT with scope=cluster reaches every worker that
// is known; without a scope (or with another) only the one that was called. A worker that restarts takes the levels of the file back.

var logLevels = []string{"OFF", "FATAL", "ERROR", "WARN", "INFO", "DEBUG", "TRACE"}

// SetFileLevel sets the level that the loggers have in the configuration file, which a worker starts (or restarts) with.
func (c *Connect) SetFileLevel(logger, level string) {
	c.mu.Lock()
	c.file[logger] = level
	c.mu.Unlock()
}

// RestartWorker makes the worker at this host (host:port, as the requests carry it) restart: it takes the levels of the file back.
func (c *Connect) RestartWorker(host string) {
	c.mu.Lock()
	c.levels[host] = maps.Clone(c.file)
	c.mu.Unlock()
}

// Level gives the level of a logger at a worker, and whether the worker has it.
func (c *Connect) Level(host, logger string) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	l, ok := c.levels[host][logger]
	return l, ok
}

// known gives the levels of a worker, created from the file at the first call. The lock is held.
func (c *Connect) known(host string) map[string]string {
	if c.levels[host] == nil {
		c.levels[host] = maps.Clone(c.file)
	}
	return c.levels[host]
}

func (c *Connect) listLoggers(w http.ResponseWriter, req *http.Request) {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := map[string]map[string]any{}
	for n, l := range c.known(req.Host) {
		out[n] = map[string]any{"level": l, "last_modified": nil}
	}
	reply(w, http.StatusOK, out)
}

func (c *Connect) getLogger(w http.ResponseWriter, req *http.Request) {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := req.PathValue("name")
	l, ok := c.known(req.Host)[n]
	if !ok {
		fail(w, http.StatusNotFound, "Logger %s not found.", n)
		return
	}
	reply(w, http.StatusOK, map[string]any{"level": l, "last_modified": nil})
}

func (c *Connect) putLogger(w http.ResponseWriter, req *http.Request) {
	var body struct {
		Level string `json:"level"`
	}
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		fail(w, http.StatusBadRequest, "bad body")
		return
	}
	level := strings.ToUpper(body.Level)
	valid := false
	for _, l := range logLevels {
		valid = valid || l == level
	}
	if !valid {
		fail(w, http.StatusNotFound, "invalid log level '%s'.", body.Level)
		return
	}
	name := req.PathValue("name")
	c.mu.Lock()
	defer c.mu.Unlock()
	c.known(req.Host)
	cluster := req.URL.Query().Get("scope") == "cluster"
	var changed []string
	for host, levels := range c.levels {
		if !cluster && host != req.Host {
			continue
		}
		// The logger is created if it never was, and takes its descendants with it: they lose their own level.
		levels[name] = level
		for n := range levels {
			if name == "root" || strings.HasPrefix(n, name+".") {
				levels[n] = level
			}
		}
		if host == req.Host {
			for n := range levels {
				if n == name || name == "root" || strings.HasPrefix(n, name+".") {
					changed = append(changed, n)
				}
			}
		}
	}
	slices.Sort(changed)
	if cluster {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	reply(w, http.StatusOK, changed)
}

package fake

import (
	"encoding/json"
	"maps"
	"net/http"
)

// Offset is one entry of the offsets of a connector, as Connect gives it: the partition and the
// position, shaped by the plugin.
type Offset struct {
	Partition map[string]any `json:"partition"`
	Offset    map[string]any `json:"offset"`
}

func cloneOffsets(in []Offset) []Offset {
	out := make([]Offset, len(in))
	for i, o := range in {
		out[i] = Offset{Partition: maps.Clone(o.Partition), Offset: maps.Clone(o.Offset)}
	}
	return out
}

// SetOffsets replaces the offsets of a connector, as a connector that works moves them.
func (c *Connect) SetOffsets(name string, offsets []Offset) {
	defer c.lock()()
	if cn := c.conns[name]; cn != nil {
		cn.offsets = cloneOffsets(offsets)
	}
}

// Offsets gives the offsets that a connector holds.
func (c *Connect) Offsets(name string) []Offset {
	defer c.lock()()
	if cn := c.conns[name]; cn != nil {
		return cloneOffsets(cn.offsets)
	}
	return nil
}

// stop stops the connector: its tasks are freed, its configuration and offsets kept. Connect answers 204,
// also for a connector that is stopped already.
func (c *Connect) stop(w http.ResponseWriter, req *http.Request) {
	defer c.lock()()
	if c.rebalancing(w) {
		return
	}
	cn := c.find(w, req)
	if cn == nil {
		return
	}
	if !cn.stopped {
		cn.parked = len(cn.tasks)
		cn.tasks = nil
		cn.stopped, cn.paused, cn.state, cn.trace = true, false, Stopped, ""
	}
	w.WriteHeader(http.StatusNoContent)
}

// unpark gives a stopped connector the tasks it had, running.
func (c *Connect) unpark(cn *connector) {
	cn.stopped, cn.state = false, Running
	for i := 0; i < cn.parked; i++ {
		cn.tasks = append(cn.tasks, &task{state: Running, worker: c.workers[i%len(c.workers)]})
	}
	cn.parked = 0
}

func (c *Connect) getOffsets(w http.ResponseWriter, req *http.Request) {
	defer c.lock()()
	cn := c.find(w, req)
	if cn == nil {
		return
	}
	reply(w, http.StatusOK, map[string]any{"offsets": cloneOffsets(cn.offsets)})
}

// stoppedOnly answers as Connect does for a change of offsets of a connector that is not stopped.
func stoppedOnly(w http.ResponseWriter, cn *connector) bool {
	if cn.state == Stopped {
		return true
	}
	fail(w, http.StatusBadRequest, "Connectors must be in the STOPPED state before their offsets can be modified. This can be done for the specified connector by issuing a 'PUT' request to the '/connectors/%s/stop' endpoint", cn.name)
	return false
}

func (c *Connect) alterOffsets(w http.ResponseWriter, req *http.Request) {
	defer c.lock()()
	if c.rebalancing(w) {
		return
	}
	cn := c.find(w, req)
	if cn == nil || !stoppedOnly(w, cn) {
		return
	}
	var body struct {
		Offsets []Offset `json:"offsets"`
	}
	if json.NewDecoder(req.Body).Decode(&body) != nil || len(body.Offsets) == 0 {
		fail(w, http.StatusBadRequest, "Partitions / offsets need to be provided for an alter offsets request")
		return
	}
	for _, o := range body.Offsets {
		if p, ok := o.Offset["position"]; ok && cn.typ == "source" {
			if _, num := p.(float64); !num {
				fail(w, http.StatusInternalServerError, "The value for the 'position' key in the offset is expected to be a Long value")
				return
			}
		}
	}
	for _, o := range body.Offsets {
		at := -1
		for i, have := range cn.offsets {
			if maps.EqualFunc(have.Partition, o.Partition, func(a, b any) bool { return a == b }) {
				at = i
			}
		}
		switch {
		case o.Offset == nil && at >= 0:
			cn.offsets = append(cn.offsets[:at:at], cn.offsets[at+1:]...)
		case o.Offset != nil && at >= 0:
			cn.offsets[at].Offset = o.Offset
		case o.Offset != nil:
			cn.offsets = append(cn.offsets, o)
		}
	}
	reply(w, http.StatusOK, map[string]string{"message": "The offsets for this connector have been altered successfully"})
}

func (c *Connect) resetOffsets(w http.ResponseWriter, req *http.Request) {
	defer c.lock()()
	if c.rebalancing(w) {
		return
	}
	cn := c.find(w, req)
	if cn == nil || !stoppedOnly(w, cn) {
		return
	}
	cn.offsets = nil
	reply(w, http.StatusOK, map[string]string{"message": "The offsets for this connector have been reset successfully"})
}

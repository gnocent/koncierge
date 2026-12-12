package clusters

import (
	"net/http"

	"koncierge/internal/api"
)

// registerCommits adds the route of the commits of a group, as the stream of __consumer_offsets
// tells them.
func registerCommits(s *api.Server, h *handlers) {
	s.Handle("GET /api/v1/clusters/{id}/groups/{name}/commits", api.Reader, h.groupCommits)
}

// A group commits to tens of thousands of partitions at times: the answer lists the least recently
// committed, up to a limit, and counts them all.
const (
	defaultCommitRows = 200
	maxCommitRows     = 5000
)

// groupCommits says where the commits of a group come from, and, when the stream of
// __consumer_offsets tells them, when it committed last on each partition and how many commits it
// makes by minute. Live only; a cluster that does not read the stream, or cannot, says why.
func (h *handlers) groupCommits(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	snap := c.coll.Latest()
	if snap.Topology == nil {
		h.s.Fail(w, r, api.Error(http.StatusServiceUnavailable, "no_reading", "no reading of this cluster yet"))
		return
	}
	name := r.PathValue("name")
	if snap.Topology.Group(name) == nil {
		h.s.Fail(w, r, api.NotFound("unknown group"))
		return
	}
	limit, err := api.IntParam(r, "limit", defaultCommitRows, 1, maxCommitRows)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, c.coll.GroupCommits(name, limit))
}

package clusters

import (
	"net/http"

	"koncierge/internal/api"
	"koncierge/internal/store"
)

// partitionsHistory is the chronology of the partitions of a topic that changed, or are not whole, in one call.
func (h *handlers) partitionsHistory(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	from, to, ok := h.window(w, r, 24*3600*1000)
	if !ok {
		return
	}
	items, truncated, err := c.hist.TopicPartitionHistory(r.Context(), r.PathValue("name"), from, to)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, struct {
		Items     []store.PartitionStates `json:"items"`
		Truncated bool                    `json:"truncated"`
	}{items, truncated})
}

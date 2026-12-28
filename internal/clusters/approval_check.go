package clusters

import (
	"cmp"
	"context"
	"net/http"
	"slices"
	"sync"
	"time"

	"koncierge/internal/api"
	"koncierge/internal/store"
)

// The list of requests draws from the previews kept with them. ?check=1 is a second request of the screen, which works the
// previews of now out again without holding the list up: it is bounded in time and in number, and remembered.
const (
	checkMemory   = time.Minute
	checkParallel = 4
	checkBudget   = 5 * time.Second
	// The most that the screen reads of the waiting requests.
	checkMost = 1000
)

const (
	checkOK      = "ok"
	checkMoved   = "moved"
	checkBlocked = "blocked"
)

// checkKey is one verdict: what a reader of the masked fields in the clear is told is not what another one is.
type checkKey struct {
	cluster  string
	id       int64
	unmasked bool
}

type checkVerdict struct {
	check string
	at    time.Time
}

type checkMemo struct {
	mu   sync.Mutex
	seen map[checkKey]checkVerdict
}

func (m *checkMemo) get(k checkKey) (string, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.seen[k]
	return v.check, ok && time.Since(v.at) < checkMemory
}

func (m *checkMemo) put(k checkKey, check string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for old, v := range m.seen {
		if time.Since(v.at) >= checkMemory {
			delete(m.seen, old)
		}
	}
	if m.seen == nil {
		m.seen = map[checkKey]checkVerdict{}
	}
	m.seen[k] = checkVerdict{check, time.Now()}
}

type approvalCheck struct {
	ID    int64  `json:"id"`
	Check string `json:"check"`
}

// pendingApprovals is what the screen lists of the waiting requests, page by page, the first to expire first: the time
// given to read them again goes to those.
func (h *handlers) pendingApprovals(ctx context.Context, cluster string) ([]store.Approval, error) {
	var list []store.Approval
	for before := int64(0); len(list) < checkMost; before = list[len(list)-1].ID {
		page, err := h.s.Store().Approvals(ctx, cluster, store.ApprovalPending, store.MaxApprovalPage, before)
		if err != nil {
			return nil, err
		}
		list = append(list, page...)
		if len(page) < store.MaxApprovalPage {
			break
		}
	}
	slices.SortStableFunc(list, func(a, b store.Approval) int {
		return cmp.Or(cmp.Compare(a.Expires, b.Expires), cmp.Compare(a.ID, b.ID))
	})
	return list, nil
}

// approvalChecks says, for the waiting requests that the caller may decide, how each stands now. A request that was not
// read again (too late, or the cluster did not answer) has no item: it is never said unchanged. A replay and a message to
// produce are left out, since their preview reads messages.
func (h *handlers) approvalChecks(w http.ResponseWriter, r *http.Request, memo *checkMemo) {
	c, ok := h.ready(w, r)
	if !ok {
		return
	}
	list, err := h.pendingApprovals(r.Context(), c.Cfg.ID)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), checkBudget)
	defer cancel()
	unmasked := h.s.User(r).Unmasked
	found := make([]string, len(list))
	slots := make(chan struct{}, checkParallel)
	var wg sync.WaitGroup
	for i, a := range list {
		if a.Kind == actTopicReplay || a.Kind == actProduce || !h.asOut(r, a).CanDecide {
			continue
		}
		clear := readsClear(a, unmasked)
		key := checkKey{c.Cfg.ID, a.ID, clear}
		if v, ok := memo.get(key); ok {
			found[i] = v
			continue
		}
		select {
		case slots <- struct{}{}:
		case <-ctx.Done():
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-slots }()
			if ctx.Err() != nil {
				return
			}
			pn := h.recompute(ctx, c, a, clear, false)
			if v := checkOf(a, pn); v != "" && ctx.Err() == nil {
				found[i] = v
				memo.put(key, v)
			}
		}()
	}
	wg.Wait()
	items := []approvalCheck{}
	for i, v := range found {
		if v != "" {
			items = append(items, approvalCheck{ID: list[i].ID, Check: v})
		}
	}
	api.WriteJSON(w, http.StatusOK, struct {
		Items []approvalCheck `json:"items"`
	}{items})
}

// checkOf is the verdict on a preview of now, empty when it gives none.
func checkOf(a store.Approval, pn *previewNow) string {
	if pn.Error != nil {
		// A refusal of the cluster as it is (what the request is about is gone, a state that forbids it) blocks the
		// approval; any other failure says nothing of the request.
		if pn.Error.status == http.StatusNotFound || pn.Error.status == http.StatusConflict {
			return checkBlocked
		}
		return ""
	}
	if len(pn.Blockers) > 0 {
		return checkBlocked
	}
	switch moved := planMoved(a.Kind, a.Preview, pn); {
	case moved == nil:
		return ""
	case *moved:
		return checkMoved
	}
	return checkOK
}

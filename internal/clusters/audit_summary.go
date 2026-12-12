package clusters

import (
	"context"
	"slices"
	"sync"
	"time"

	"koncierge/internal/api"
	"koncierge/internal/store"
)

// readAuditSummary is the counter of changes of the summary of the journal (api.Server.SetAuditSummary): the changes of the clusters
// that the caller operates, counted in their histories without reading them, and how long each cluster keeps them. A cluster that
// is down answers from the disk (its history is a file): it is told "not reachable", with the date of its last capture, and nothing
// waits for it.
func (h *handlers) readAuditSummary(ctx context.Context, req api.AuditSummaryRequest) (api.AuditChangeSummary, error) {
	out := api.AuditChangeSummary{Families: map[string]int{}}
	var sources []*Cluster
	for _, c := range h.reg.List() {
		if len(req.Clusters) > 0 && !slices.Contains(req.Clusters, c.Cfg.ID) {
			continue
		}
		if req.Operates == nil || req.Operates(c.Cfg.ID) {
			sources = append(sources, c)
		}
	}
	types := store.ChangeTypesOf(req.Families)
	to := req.To
	if to == 0 {
		to = 1<<62 - 1
	}
	type result struct {
		cols    map[int64]map[string]int
		missing bool
	}
	results := make([]result, len(sources))
	if req.Counts && len(types) > 0 {
		var wg sync.WaitGroup
		slots := make(chan struct{}, changeReaders)
		for i, c := range sources {
			hist := c.History()
			if hist == nil {
				results[i].missing = true
				continue
			}
			wg.Add(1)
			slots <- struct{}{}
			go func() {
				defer func() { <-slots; wg.Done() }()
				cols, err := hist.CountEventColumns(ctx, req.From, to, store.EventFilter{Types: types, Subject: req.Object}, req.Width, req.Offset)
				results[i] = result{cols: cols, missing: err != nil}
			}()
		}
		wg.Wait()
		if err := ctx.Err(); err != nil {
			return out, err
		}
	}
	byStart := map[int64]*api.AuditChangeColumn{}
	for i, c := range sources {
		ret := api.AuditChangeRetention{Cluster: c.Cfg.ID, Days: int(c.Cfg.Retention.EventsKept() / (24 * time.Hour)), Reachable: c.err == nil && c.failingSince.Load() == 0}
		if hist := c.History(); hist != nil {
			ret.Oldest = hist.JournalStart()
			ret.LastCapture = c.latestCaptureAt()
		}
		out.Retention = append(out.Retention, ret)
		r := results[i]
		if r.missing {
			out.Missing = append(out.Missing, c.Cfg.ID)
			continue
		}
		n := 0
		for start, byType := range r.cols {
			col := byStart[start]
			if col == nil {
				col = &api.AuditChangeColumn{Start: start, Families: map[string]int{}}
				byStart[start] = col
			}
			for typ, k := range byType {
				col.Total += k
				n += k
				if f := store.ChangeFamily(typ); f != "" {
					col.Families[f] += k
					out.Families[f] += k
				}
			}
		}
		out.Total += n
		if n > 0 {
			out.Clusters = append(out.Clusters, store.AuditCount{Name: c.Cfg.ID, Count: n})
		}
	}
	for _, col := range byStart {
		out.Columns = append(out.Columns, *col)
	}
	return out, nil
}

package clusters

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strconv"
	"strings"

	"koncierge/internal/diag"
	"koncierge/internal/store"
)

// How many drain jobs and changes of replicas are read; a job older than a cut read of the changes dates nothing.
const (
	drainJobsRead    = 200
	drainChangesRead = 5000
)

// drainedBrokers gives, by broker, the end of its latest done drain job (jobs newest first), unless a change since then
// gave it a replica again.
func drainedBrokers(jobs []store.MoveJob, changes []store.Event, at int64) map[int32]int64 {
	out := map[int32]int64{}
	for _, j := range jobs {
		target, ok := strings.CutPrefix(j.Target, "broker:")
		id, err := strconv.ParseInt(target, 10, 32)
		if !ok || err != nil || j.State != store.MoveDone || j.Ended <= 0 || j.Ended > at {
			continue
		}
		if _, seen := out[int32(id)]; !seen {
			out[int32(id)] = j.Ended
		}
	}
	for _, e := range changes {
		var d struct{ From, To []int32 }
		if json.Unmarshal(e.Details, &d) != nil {
			continue
		}
		for _, id := range d.To {
			if ended, ok := out[id]; ok && e.TsHi > ended && !slices.Contains(d.From, id) {
				delete(out, id)
			}
		}
	}
	return out
}

// dropUnread takes out the jobs that ended before the oldest change read, when older changes were left out (changes newest
// first): a refill may be among them, and the broker then not emptied on purpose.
func dropUnread(drained map[int32]int64, changes []store.Event, cut bool) {
	if !cut || len(changes) == 0 {
		return
	}
	oldest := changes[len(changes)-1].TsHi
	maps.DeleteFunc(drained, func(_ int32, ended int64) bool { return ended < oldest })
}

// dateDrained says of each empty broker when it was emptied on purpose.
func (c *Cluster) dateDrained(ctx context.Context, v *view, brokers []diag.LotBroker) error {
	if c.moves == nil || !slices.ContainsFunc(brokers, func(b diag.LotBroker) bool { return b.State == diag.LotEmpty }) {
		return nil
	}
	jobs, err := c.moves.Store().MoveJobsOfKind(ctx, c.Cfg.ID, actDrain, 0, drainJobsRead)
	if err != nil {
		return err
	}
	since := v.At
	for _, j := range jobs {
		if j.Ended > 0 {
			since = min(since, j.Ended)
		}
	}
	changes, older, err := c.hist.Events(ctx, since, v.At, []string{store.EvReplicasChanged}, drainChangesRead, nil)
	if err != nil {
		return err
	}
	drained := drainedBrokers(jobs, changes, v.At)
	dropUnread(drained, changes, older != nil)
	dropUnkept(drained, c.hist.Weeks())
	for i := range brokers {
		if brokers[i].State == diag.LotEmpty {
			brokers[i].DrainedAt = drained[brokers[i].ID]
		}
	}
	return nil
}

// dropUnkept takes out the jobs that ended before the oldest week still kept (weeks oldest first): the changes of replicas
// go with their week, so nothing says what followed.
func dropUnkept(drained map[int32]int64, weeks []store.WeekInfo) {
	maps.DeleteFunc(drained, func(_ int32, ended int64) bool { return len(weeks) == 0 || ended < weeks[0].FromMs })
}

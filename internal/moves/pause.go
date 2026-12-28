package moves

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"koncierge/internal/source"
	"koncierge/internal/store"
)

// PausePartitionsKept bounds the partitions that a pause keeps: the rest is counted, and the problem of the overview lists them all.
const PausePartitionsKept = 50

// HealthyAfter is how long the health must have been back, without a break, before it is said back.
const HealthyAfter = 10 * time.Minute

// PauseDetail is what caused a pause for the health of the cluster, kept with the job: the partitions newly under their minimum
// (PausePartitionsKept at most, Total all of them), or, for a lost broker, the partitions of the job that name it by state.
type PauseDetail struct {
	Partitions []PausePartition `json:"partitions,omitempty"`
	Total      int              `json:"total,omitempty"`
	// Named counts, by state of the partition in the job (pending, moving, done, failed, cancelled), those that name the lost broker.
	Named map[string]int `json:"named,omitempty"`
}

// PausePartition is a partition that a pause names.
type PausePartition struct {
	Topic     string `json:"topic"`
	Partition int32  `json:"partition"`
}

// ReasonKind gives the reason of a pause without its figure or its broker: under_min_isr:3 is under_min_isr.
func ReasonKind(reason string) string {
	kind, _, _ := strings.Cut(reason, ":")
	return kind
}

// WaitsForHealth says that a reason of pause is one that the health of the cluster lifts.
func WaitsForHealth(reason string) bool {
	switch ReasonKind(reason) {
	case ReasonUnderMinISR, ReasonHealthUnknown, ReasonBrokerLost:
		return true
	}
	return false
}

// detailOf keeps what caused a pause for the health: the partitions newly under their minimum, or the partitions of the job that
// name the broker lost. Nothing for the other reasons. A detail that cannot be read is left out: the reason says enough.
func (r *Runner) detailOf(ctx context.Context, job *store.MoveJob, why string, fresh []string) *PauseDetail {
	switch ReasonKind(why) {
	case ReasonUnderMinISR:
		d := &PauseDetail{Total: len(fresh)}
		for _, key := range fresh[:min(len(fresh), PausePartitionsKept)] {
			i := strings.LastIndex(key, "/")
			n, err := strconv.Atoi(key[i+1:])
			if i < 0 || err != nil {
				continue
			}
			d.Partitions = append(d.Partitions, PausePartition{Topic: key[:i], Partition: int32(n)})
		}
		return d
	case ReasonBrokerLost:
		_, id, _ := strings.Cut(why, ":")
		n, err := strconv.Atoi(id)
		if err != nil {
			return nil
		}
		all, err := r.st.MoveItems(ctx, job.ID, "", 1<<30, 0)
		if err != nil {
			return nil
		}
		d := &PauseDetail{Named: map[string]int{}}
		var first, rest []PausePartition
		for _, it := range all {
			if sliceHas(it.Before, int32(n)) || sliceHas(it.After, int32(n)) {
				d.Named[it.State]++
				d.Total++
				p := PausePartition{Topic: it.Topic, Partition: it.Partition}
				// Those on their way to the broker come first: they are the ones that cannot arrive.
				if it.State != store.ItemDone && slices.Contains(arriving(it), int32(n)) {
					first = append(first, p)
				} else {
					rest = append(rest, p)
				}
			}
		}
		named := append(first, rest...)
		d.Partitions = named[:min(len(named), PausePartitionsKept)]
		return d
	}
	return nil
}

func sliceHas(list []int32, id int32) bool {
	for _, x := range list {
		if x == id {
			return true
		}
	}
	return false
}

// healthWatch notes since when the health of the cluster has been back for a job in pause for it.
type healthWatch struct {
	mu    sync.Mutex
	job   int64
	since int64  // ms; 0: not back
	at    int64  // ms; the date of the last observation
	why   string // what holds the job at that observation (the kind of the reason of unwell); empty: nothing
}

func (h *healthWatch) reset() {
	h.mu.Lock()
	h.job, h.since, h.at, h.why = 0, 0, 0, ""
	h.mu.Unlock()
}

// watchHealth looks, at each step of a job in pause, whether what held it is gone: unwell says nothing. The date since which it has
// said nothing, without a break, is kept in memory; the least relapse puts it back to zero. A pause that the health does not lift
// (the operator's, a restart, a change of cluster) is not watched. Nothing here resumes the job.
func (r *Runner) watchHealth(ctx context.Context, job *store.MoveJob, moving []store.MoveItem) {
	if !WaitsForHealth(job.Reason) {
		r.health.reset()
		return
	}
	pending, err := r.st.MoveItems(ctx, job.ID, store.ItemPending, 1<<30, 0)
	if err != nil {
		return
	}
	why := r.unwell(job, pending, moving)
	r.health.mu.Lock()
	defer r.health.mu.Unlock()
	now := r.clk.Now().UnixMilli()
	// A gap between two observations (a step that left early, the cluster not answering) is a break: nothing was seen.
	gap := r.health.job == job.ID && now-r.health.at > observationStale.Milliseconds()
	r.health.at, r.health.why = now, ReasonKind(why)
	switch {
	case why != "":
		r.health.job, r.health.since = job.ID, 0
	case r.health.job != job.ID || r.health.since == 0 || gap:
		r.health.job, r.health.since = job.ID, now
	}
}

// observationStale is how old the last observation of the health may be to speak for the present: the steps leave early, before
// watchHealth, when the cluster no longer answers, and what was seen before then no longer holds.
const observationStale = 2 * Every

// fresh says that the last observation is one of the job and recent enough to speak for the present. Under health.mu.
func (r *Runner) fresh(job store.MoveJob) bool {
	return r.health.job == job.ID && r.health.at != 0 && r.clk.Now().UnixMilli()-r.health.at <= observationStale.Milliseconds()
}

// HealthNow says what holds a job in pause for its health at the last observation: the kind of the reason of unwell
// (under_min_isr, broker_lost, health_unknown), empty when nothing holds it. Not observed yet, it is the reason of the pause; an
// observation that is too old says health_unknown.
func (r *Runner) HealthNow(job store.MoveJob) string {
	r.health.mu.Lock()
	defer r.health.mu.Unlock()
	switch {
	case r.health.job != job.ID || r.health.at == 0:
		return ReasonKind(job.Reason)
	case !r.fresh(job):
		return ReasonHealthUnknown
	}
	return r.health.why
}

// HealthySince says since when the health of the cluster has been back, without a break, for a job in pause for it, once that has
// lasted HealthyAfter (ms; false before, for any other job or pause, and when the last observation is older than two steps: the
// cluster does not answer). The observation is made at each step of the job, in memory: after a restart of Koncierge a job in
// pause keeps its reason, and the observation, with its 10 minutes, starts again. It resumes nothing: only a click does.
func (r *Runner) HealthySince(job store.MoveJob) (int64, bool) {
	if job.State != store.MovePaused || !WaitsForHealth(job.Reason) {
		return 0, false
	}
	r.health.mu.Lock()
	defer r.health.mu.Unlock()
	if !r.fresh(job) || r.health.since == 0 || r.clk.Now().UnixMilli()-r.health.since < HealthyAfter.Milliseconds() {
		return 0, false
	}
	return r.health.since, true
}

// Capture gives the last capture the job is judged on, nil before the first.
func (r *Runner) Capture() *source.Topology { return r.latest() }

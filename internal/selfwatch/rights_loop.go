package selfwatch

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"koncierge/internal/api"
	"koncierge/internal/auth"
)

// RightsEvery is how often the authorized operations are asked of the brokers: once an hour, and on demand. Never at each cycle: for an
// account that may not describe the cluster, the first of the three requests is refused by the broker and logged there (the page says it).
const RightsEvery = time.Hour

const (
	// RightsRetry is how soon a reading that failed is tried again (the cluster was not joined yet, or went silent).
	RightsRetry = 5 * time.Minute
	// RefreshEvery is the least time between two "recheck now" of a cluster.
	RefreshEvery = time.Minute
	// rightsFirst is the wait before the first reading: the collection has started by then.
	rightsFirst = 3 * time.Second
	// rightsTick is how often the loop looks for the readings that are due.
	rightsTick = time.Minute
	// rightsTimeout bounds the reading of one cluster.
	rightsTimeout = 30 * time.Second
)

// RightsTarget is a cluster whose authorized operations can be read, as the registry of the clusters gives it.
type RightsTarget struct {
	ID string
	// Actions says that the gestures are open on the cluster (the configuration).
	Actions bool
	// Read asks the brokers what the account may do. nil: the cluster cannot be asked (a simulator that does not answer, a cluster that did
	// not start): its rights are unknown.
	Read func(ctx context.Context) (AuthorizedReading, error)
	// Recheck makes the collection ask again, at its next cycle, for the objects that were refused and that it stopped asking for. nil: none.
	Recheck func()
	// SchemaTopic is the topic of the registry that the cluster reads to date its schemas ("": none); SchemaDenied says that Kafka
	// refused the reading of it (the function schema-history of the rights).
	SchemaTopic  string
	SchemaDenied bool
	// Account is the Kafka account of Koncierge ("" when the configuration does not tell it); SuperUser says whether the brokers hold it
	// in super.users, as of the last collection (nil function or answer: not known).
	Account   string
	SuperUser func() *bool
	// Ready says that the collection has a topology (so that the groups to ask about are known). nil: always. The first reading waits for it,
	// and a reading made without it is made again when it comes.
	Ready func() bool
}

type rightsMemo struct {
	reading *AuthorizedReading
	// partial says that the reading kept lacks a part: it is kept for want of a complete one.
	partial     bool
	attemptAt   int64
	err         string
	errKind     string
	refreshedAt int64
	busy        bool
}

// rightsState is what the watcher holds of the rights: the targets and the last reading of each cluster. Memory only.
type rightsState struct {
	targets func() []RightsTarget
	mu      sync.Mutex
	memo    map[string]*rightsMemo
}

// SetRights tells where the clusters that can be asked are given.
func (w *Watcher) SetRights(targets func() []RightsTarget) {
	w.rights.mu.Lock()
	w.rights.targets = targets
	w.rights.mu.Unlock()
}

func (w *Watcher) rightsTargets() map[string]RightsTarget {
	w.rights.mu.Lock()
	fn := w.rights.targets
	w.rights.mu.Unlock()
	out := map[string]RightsTarget{}
	if fn != nil {
		for _, t := range fn() {
			out[t.ID] = t
		}
	}
	return out
}

func (w *Watcher) memoOf(id string) *rightsMemo {
	if w.rights.memo == nil {
		w.rights.memo = map[string]*rightsMemo{}
	}
	m := w.rights.memo[id]
	if m == nil {
		m = &rightsMemo{}
		w.rights.memo[id] = m
	}
	return m
}

// RunRights reads the authorized operations of every cluster that can be asked: once soon after the start, then every hour (a reading that
// failed is tried again in five minutes), until ctx ends.
func (w *Watcher) RunRights(ctx context.Context) {
	wait := rightsFirst
	for {
		select {
		case <-ctx.Done():
			return
		case <-w.clk.After(wait):
		}
		wait = rightsTick
		for id, t := range w.rightsTargets() {
			if ctx.Err() != nil {
				return
			}
			if w.rightsDue(id) {
				w.readRights(ctx, t)
			}
		}
	}
}

func (w *Watcher) rightsDue(id string) bool {
	now := w.clk.Now().UnixMilli()
	t := w.rightsTargets()[id]
	ready := t.Ready == nil || t.Ready()
	w.rights.mu.Lock()
	defer w.rights.mu.Unlock()
	m := w.memoOf(id)
	switch {
	case m.busy:
		return false
	case m.reading == nil && !ready:
		return false // the first reading waits for the first topology: without it no group is known to ask about
	case m.reading != nil && m.reading.NoTopology && ready:
		return true // made without a topology: made again now that there is one
	case m.reading != nil && m.err == "":
		return now-m.reading.At >= RightsEvery.Milliseconds()
	case m.attemptAt == 0:
		return true
	}
	return now-m.attemptAt >= RightsRetry.Milliseconds()
}

// readRights asks the brokers of one cluster and keeps the answer; a cluster that cannot be asked keeps nothing. It says whether the answer
// was recorded: a reading that the caller abandoned (the tab was closed, the server stops) leaves no trace, and no error.
func (w *Watcher) readRights(ctx context.Context, t RightsTarget) bool {
	if t.Read == nil {
		return false
	}
	w.rights.mu.Lock()
	m := w.memoOf(t.ID)
	if m.busy {
		w.rights.mu.Unlock()
		return false
	}
	m.busy = true
	w.rights.mu.Unlock()
	parent := ctx
	ctx, cancel := context.WithTimeout(ctx, rightsTimeout)
	defer cancel()
	rd, err := t.Read(ctx)
	now := w.clk.Now().UnixMilli()
	w.rights.mu.Lock()
	defer w.rights.mu.Unlock()
	m.busy = false
	if err != nil && parent.Err() != nil {
		return false
	}
	m.attemptAt = now
	if err != nil {
		// What was read before stays, dated: the page shows it with the failure.
		m.err, m.errKind = Scrub(err.Error()), ""
		if errors.Is(err, context.DeadlineExceeded) {
			m.errKind = "timeout"
		}
		return true
	}
	rd.At, m.err, m.errKind = now, "", ""
	if rd.Err != "" {
		// A reading that lacks a part (DescribeCluster timed out, say) does not replace a complete one for an hour without saying so: the old
		// one stays, the page shows the failure, and the next try comes in five minutes.
		m.err, m.errKind = Scrub(rd.Err), "partial"
		rd.Err = ""
		if m.reading != nil && !m.partial {
			return true
		}
		m.reading, m.partial = &rd, true
		return true
	}
	m.reading, m.partial = &rd, false
	return true
}

// Errors of the "recheck now".
var (
	ErrUnknownCluster = errors.New("unknown cluster")
	ErrCannotAsk      = errors.New("this cluster cannot be asked")
	ErrTooSoon        = errors.New("rechecked a moment ago")
	// ErrBusy is a reading of the brokers already running (the hourly one): the answer comes by itself in a moment.
	ErrBusy = errors.New("a reading is running")
)

// RefreshRights is "recheck now": the collection is told to ask again for the objects that it stopped asking for, and the brokers are asked
// at once what the account may do. At most once a minute for a cluster; ErrTooSoon says to wait.
func (w *Watcher) RefreshRights(ctx context.Context, id string) error {
	t, ok := w.rightsTargets()[id]
	if !ok {
		return ErrUnknownCluster
	}
	now := w.clk.Now().UnixMilli()
	w.rights.mu.Lock()
	m := w.memoOf(id)
	switch {
	case m.busy:
		w.rights.mu.Unlock()
		return ErrBusy
	case now-m.refreshedAt < RefreshEvery.Milliseconds():
		w.rights.mu.Unlock()
		return ErrTooSoon
	}
	before := m.refreshedAt
	m.refreshedAt = now
	w.rights.mu.Unlock()
	if t.Recheck != nil {
		t.Recheck()
	}
	if t.Read == nil {
		return ErrCannotAsk
	}
	if !w.readRights(ctx, t) && ctx.Err() != nil {
		// Abandoned by the caller: nothing was asked of anyone, so the minute does not count.
		w.rights.mu.Lock()
		m.refreshedAt = before
		w.rights.mu.Unlock()
	}
	return nil
}

// RightsFor gives the state of the rights of the clusters that visible keeps, in the order of the configuration.
func (w *Watcher) RightsFor(visible func(id string) bool) []ClusterRights {
	targets := w.rightsTargets()
	out := []ClusterRights{}
	for _, h := range w.Clusters(visible) {
		t := targets[h.ID]
		in := RightsInput{ID: h.ID, Name: h.Name, Sim: h.Sim, Started: !h.Lost, Actions: t.Actions, GesturesShut: !t.Actions, Cells: h.Cells, SchemaTopic: t.SchemaTopic, SchemaDenied: t.SchemaDenied, Account: t.Account}
		if t.SuperUser != nil {
			in.SuperUser = t.SuperUser()
		}
		for _, c := range h.Cells {
			in.Refused = append(in.Refused, c.Rights...)
		}
		w.rights.mu.Lock()
		m := w.rights.memo[h.ID]
		var rd *AuthorizedReading
		var errText, errKind string
		var refreshedAt, attemptAt int64
		if m != nil {
			rd, errText, errKind, refreshedAt, attemptAt = m.reading, m.err, m.errKind, m.refreshedAt, m.attemptAt
		}
		w.rights.mu.Unlock()
		in.Reading = rd
		cr := ComputeRights(in)
		cr.Readable = t.Read != nil
		if errText != "" {
			cr.Err, cr.ErrKind = errText, errKind
		}
		if cr.Readable {
			switch {
			case errText != "":
				// From the date of the attempt, not from now: the time shown does not slide at each refresh of the page.
				cr.NextAt = attemptAt + RightsRetry.Milliseconds()
			case rd != nil:
				cr.NextAt = rd.At + RightsEvery.Milliseconds()
			}
		}
		if refreshedAt != 0 {
			cr.RefreshAt = refreshedAt + RefreshEvery.Milliseconds()
		}
		out = append(out, cr)
	}
	return out
}

// RightsRoute is the route of the rights of Koncierge; RightsRefreshRoute the "recheck now".
const (
	RightsRoute        = "/api/v1/koncierge/rights"
	RightsRefreshRoute = "/api/v1/koncierge/rights/refresh"
)

// Rights is the answer of the route: what the account of Koncierge may do on each cluster, as the brokers say it, never a test of a gesture.
type Rights struct {
	At int64 `json:"at"`
	// EverySec is how often the brokers are asked (once an hour, and on demand).
	EverySec int64           `json:"every_s"`
	Clusters []ClusterRights `json:"clusters"`
}

// RegisterRights adds the routes of the rights. The reading is open to whoever has a role on a cluster (the tool MCP of the same name
// cannot be reserved: the API takes the super administrator flag off a tool), limited to those clusters; the page itself is for the
// super administrators. "Recheck now" is for them alone, and journaled.
func RegisterRights(s *api.Server, w *Watcher) {
	s.Handle("GET "+RightsRoute, api.Reader, func(rw http.ResponseWriter, r *http.Request) {
		u := s.User(r)
		api.WriteJSON(rw, http.StatusOK, w.rightsAnswer(rightsVisibleTo(u), u.Super))
	})
	s.Handle("POST "+RightsRefreshRoute, api.Super, w.refreshHandler(s))
}

// rightsAnswer is what the two routes of the rights give to a reader; super is true for the session of a super administrator only.
func (w *Watcher) rightsAnswer(visible func(id string) bool, super bool) Rights {
	return Rights{At: w.clk.Now().UnixMilli(), EverySec: int64(RightsEvery / time.Second), Clusters: w.RightsFor(visible)}.ForReader(super)
}

// ForReader adds, for the session of a super administrator, the account of Koncierge and whether it is a super user, and writes the
// account in the lines to copy. Anyone else, and every call of a tool (the Super flag is taken off), keeps the placeholder.
func (rs Rights) ForReader(super bool) Rights {
	if !super {
		return rs
	}
	rs.Clusters = slices.Clone(rs.Clusters)
	for i := range rs.Clusters {
		c := &rs.Clusters[i]
		c.Account, c.SuperUser = c.account, c.superUser
		if c.account == "" {
			continue
		}
		named := func(lines []string) []string {
			out := slices.Clone(lines)
			for j := range out {
				out[j] = strings.Replace(out[j], ACLPlaceholder, shellWord(c.account), 1)
			}
			return out
		}
		c.Copy = named(c.Copy)
		c.Rights = slices.Clone(c.Rights)
		for j := range c.Rights {
			c.Rights[j].Copy = named(c.Rights[j].Copy)
		}
		c.Functions = slices.Clone(c.Functions)
		for j := range c.Functions {
			c.Functions[j].Copy = named(c.Functions[j].Copy)
		}
	}
	return rs
}

// shellWord writes a principal as one word of a shell: the lines are pasted in a terminal, and the name of a certificate holds spaces,
// "=" and "," (and may hold anything else).
func shellWord(s string) string {
	plain := func(r rune) bool {
		return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("._:@/-", r)
	}
	if strings.IndexFunc(s, func(r rune) bool { return !plain(r) }) < 0 {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// rightsVisibleTo says which clusters the page and the route of the rights show: those where the caller has a role, and all of them to a super
// administrator (as the diagnostic bundle and "recheck now" do). The flag is never set on a call of the MCP tools (api.Server.Call takes it
// off): a tool stays limited to the clusters of the account.
func rightsVisibleTo(u auth.User) func(id string) bool {
	if u.Super {
		return nil
	}
	return visibleTo(u)
}

// refreshHandler is "recheck now".
func (w *Watcher) refreshHandler(s *api.Server) http.HandlerFunc {
	return func(rw http.ResponseWriter, r *http.Request) {
		var body struct {
			Cluster string `json:"cluster"`
		}
		if err := api.DecodeJSON(r, &body); err != nil {
			s.Fail(rw, r, err)
			return
		}
		err := w.RefreshRights(r.Context(), body.Cluster)
		switch {
		case errors.Is(err, ErrUnknownCluster):
			s.Fail(rw, r, api.NotFound("unknown cluster"))
			return
		case errors.Is(err, ErrBusy):
			api.WriteError(rw, http.StatusTooManyRequests, "busy", "the rights of this cluster are being read: the answer comes in a moment")
			return
		case errors.Is(err, ErrTooSoon):
			api.WriteError(rw, http.StatusTooManyRequests, "throttled", "the rights of this cluster were rechecked less than a minute ago")
			return
		case err != nil && !errors.Is(err, ErrCannotAsk):
			s.Fail(rw, r, err)
			return
		}
		s.Audit(r, "koncierge.rights.refresh", body.Cluster+"/", map[string]any{"asked": err == nil})
		api.WriteJSON(rw, http.StatusOK, w.rightsAnswer(func(id string) bool { return id == body.Cluster }, s.User(r).Super))
	}
}

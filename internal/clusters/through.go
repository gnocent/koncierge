package clusters

import (
	"cmp"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"koncierge/internal/api"
	"koncierge/internal/diag"
	"koncierge/internal/source"
)

// throughFlow is what goes through the brokers of a scope, in bytes per second and by column, added up; null is not
// collected. Partial says that a sum leaves a broker or messages of unknown size out: it is a minimum.
type throughFlow struct {
	Written []*float64 `json:"written"`
	// Read is absent, here and for every broker, when ReadUnknown says why it cannot be estimated.
	Read      []*float64 `json:"read,omitempty"`
	Copied    []*float64 `json:"copied"`
	Estimated bool       `json:"estimated"`
	// Partial is told of the last column measured of Written and Read, CopiedPartial of that of Copied.
	Partial       bool   `json:"partial,omitempty"`
	CopiedPartial bool   `json:"copied_partial,omitempty"`
	ReadUnknown   string `json:"read_unknown,omitempty"`
	// Usual is absent, with UsualMissing saying why, when a broker has none.
	Usual        *throughUsual `json:"usual,omitempty"`
	Ratio        *float64      `json:"ratio,omitempty"`
	UsualMissing string        `json:"usual_missing,omitempty"`
	AgeDays      *int          `json:"age_days,omitempty"`
}

// throughBroker is one broker of a machine or of a rack.
type throughBroker struct {
	ID        int32       `json:"id"`
	Machine   string      `json:"machine"`
	Leaders   int         `json:"leaders"`
	Written   []*float64  `json:"written"`
	Read      []*float64  `json:"read,omitempty"`
	Estimated bool        `json:"estimated"`
	MuteSince int64       `json:"mute_since,omitempty"`
	Usual     []*float64  `json:"usual,omitempty"`
	Top       *throughTop `json:"top,omitempty"`
	Partial   bool        `json:"partial,omitempty"`
}

type throughOut struct {
	At      int64           `json:"at"`
	Live    bool            `json:"live"`
	From    int64           `json:"from"`
	To      int64           `json:"to"`
	Cols    int             `json:"cols"`
	Flow    throughFlow     `json:"flow"`
	Brokers []throughBroker `json:"brokers,omitempty"`
	Topics  *throughTopics  `json:"topics"`
	Groups  *throughGroups  `json:"groups"`
	// Racks and Crossing are those of a rack only.
	Racks    *throughRacks    `json:"racks,omitempty"`
	Crossing *throughCrossing `json:"crossing,omitempty"`
}

// throughMember is a broker of the scope with what was read of it, by column.
type throughMember struct {
	diag.MapBroker
	machine               string
	written, read, copied []*float64
	estimated             bool
	// short are, for written, read and copied, the columns whose estimate leaves messages of unknown size out.
	shortWritten, shortRead, shortCopied []int
	agentIn, agentOut                    bool
}

// through answers the activity of a broker, a machine or a rack.
func (h *handlers) through(w http.ResponseWriter, r *http.Request) {
	h.keptLive(w, r, h.throughNow)
}

// throughNow answers what goes through a broker, a machine or a rack over a window. It reads what the collection kept, never
// the cluster.
func (h *handlers) throughNow(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	scope, name := q.Get("scope"), q.Get("name")
	if scope != diag.ScopeBroker && scope != diag.ScopeMachine && scope != diag.ScopeRack {
		h.s.Fail(w, r, api.BadRequest("scope must be broker, machine or rack"))
		return
	}
	if name == "" {
		h.s.Fail(w, r, api.BadRequest("name is required with scope "+scope))
		return
	}
	v, ok := h.resolve(w, r, c)
	if !ok {
		return
	}
	cols, err := api.IntParam(r, "cols", timeCols, 1, gridMaxCols)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	rows, err := api.IntParam(r, "rows", throughRows, 1, throughRowsMax)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	day := (24 * time.Hour).Milliseconds()
	fromMs, toMs, ok := h.window(w, r, day)
	if !ok {
		return
	}
	// The period of a past date ends at it.
	if !v.Live && q.Get("to") == "" {
		toMs = v.At
		if q.Get("from") == "" {
			fromMs = toMs - day
		}
	}
	from, to := fromMs/1000, toMs/1000
	if to <= from {
		h.s.Fail(w, r, api.BadRequest("the window must last a second at least"))
		return
	}

	known, err := c.hist.KnownBrokers(r.Context(), v.At)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	var members []*throughMember
	placed := diag.BuildMap(diag.Input{Topology: v.Topology, Hosts: c.Cfg.Hosts, Known: known, Stale: v.stale()})
	for _, rack := range placed.Racks {
		for _, machine := range rack.Machines {
			for _, b := range machine.Brokers {
				in := map[string]string{diag.ScopeBroker: strconv.Itoa(int(b.ID)), diag.ScopeMachine: machine.Name, diag.ScopeRack: rack.Name}
				if in[scope] == name {
					members = append(members, &throughMember{MapBroker: b, machine: machine.Name})
				}
			}
		}
	}
	if len(members) == 0 {
		h.s.Fail(w, r, api.NotFound("unknown "+scope))
		return
	}
	slices.SortFunc(members, func(x, y *throughMember) int { return cmp.Compare(x.ID, y.ID) })

	away, err := c.awayFrom(r.Context(), fromMs, toMs)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	var rateKeys []string
	for _, m := range members {
		id := strconv.Itoa(int(m.ID))
		rateKeys = append(rateKeys, id+"|bytes_in", id+"|bytes_out", id+"|bytes_replicated")
	}
	past := q.Get("at") != ""
	rates, err := h.brokerRates(r.Context(), c, away, rateKeys, from, to, cols, past, silentOf(v))
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	column := func(i int) (int64, int64) {
		return fromMs + (toMs-fromMs)*int64(i)/int64(cols), fromMs + (toMs-fromMs)*int64(i+1)/int64(cols)
	}

	out := throughOut{At: v.At, Live: v.Live, From: fromMs, To: toMs, Cols: cols}
	for _, m := range members {
		id := strconv.Itoa(int(m.ID))
		// The agent of the broker where it measured, the estimate otherwise, column by column (brokerRates); the copied
		// bytes have no agent.
		in, out2, copied := rates[id+"|bytes_in"], rates[id+"|bytes_out"], rates[id+"|bytes_replicated"]
		m.written, m.shortWritten = in.Cells, in.Partial
		m.copied, m.shortCopied = copied.Cells, copied.Partial
		m.read, m.shortRead = out2.Cells, out2.Partial
		m.agentIn, m.agentOut = in.Measured, out2.Measured
		m.estimated = len(in.Estimated) > 0 || len(out2.Estimated) > 0

		// No value of what it gives out, and a reason why none can be estimated, as whyNoBytesOut.
		if b := v.Topology.Broker(m.ID); b != nil && !slices.ContainsFunc(m.read, func(x *float64) bool { return x != nil }) {
			switch {
			case strings.TrimSpace(b.Config["replica.selector.class"]) == source.RackAwareSelector:
				out.Flow.ReadUnknown = whyRackAware
			case len(b.Config) == 0 && out.Flow.ReadUnknown == "":
				out.Flow.ReadUnknown = whyConfigUnread
			}
		}
		out.Flow.Estimated = out.Flow.Estimated || m.estimated
	}

	// sum adds the brokers up, column by column. A broker that was out of the cluster carried nothing then; one that is in
	// it without a value leaves the sum a minimum.
	// partial is that of the last column that has a sum.
	sum := func(of func(*throughMember) []*float64, short func(*throughMember) []int) (values []*float64, partial bool) {
		values = make([]*float64, cols)
		for i := range values {
			a, b := column(i)
			total, counted, missing := 0.0, false, false
			for _, m := range members {
				id := strconv.Itoa(int(m.ID))
				if x := of(m)[i]; x != nil {
					total, counted = total+*x, true
					missing = missing || slices.Contains(short(m), i)
				} else if !away.during(id, a, b) && !(m.Lost && len(away[id]) == 0) {
					missing = true
				}
			}
			if counted {
				shortRate(&total)
				values[i] = &total
				partial = missing
			}
		}
		return values, partial
	}
	var partialRead bool
	out.Flow.Written, out.Flow.Partial = sum(func(m *throughMember) []*float64 { return m.written }, func(m *throughMember) []int { return m.shortWritten })
	out.Flow.Copied, out.Flow.CopiedPartial = sum(func(m *throughMember) []*float64 { return m.copied }, func(m *throughMember) []int { return m.shortCopied })
	if out.Flow.ReadUnknown == "" {
		out.Flow.Read, partialRead = sum(func(m *throughMember) []*float64 { return m.read }, func(m *throughMember) []int { return m.shortRead })
		out.Flow.Partial = out.Flow.Partial || partialRead
	}
	usual, err := c.flowUsual(r.Context(), members, &out.Flow, fromMs, toMs, cols)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	in := map[int32]bool{}
	for _, m := range members {
		in[m.ID] = true
	}
	led, leadersRead, err := h.ledTopics(r.Context(), c, v, in, fromMs, toMs, cols, past)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	if p := c.usualFor(v); p != nil {
		liveOdd(p, led)
	}
	out.Topics = topicRows(led, q.Get("family"), q.Get("q"), rows, cols, fromMs, toMs)
	if err := c.topicUsual(r.Context(), out.Topics, !v.Live, fromMs, toMs, cols); err != nil {
		h.s.Fail(w, r, err)
		return
	}
	if !leadersRead {
		out.Topics.Leaders = "now"
	}
	if !h.throughGroups(w, r, c, v, members, led, &out, past) {
		return
	}
	if scope != diag.ScopeBroker {
		for _, m := range members {
			b := throughBroker{ID: m.ID, Machine: m.machine, Leaders: m.Leaders, Written: m.written, Estimated: m.estimated, MuteSince: m.StaleSince, Partial: partialLast(m.written, m.shortWritten) || partialLast(m.read, m.shortRead) && out.Flow.ReadUnknown == "", Top: topOf(led, m.ID)}
			if out.Flow.ReadUnknown == "" {
				b.Read = m.read
			}
			for _, values := range [][]*float64{b.Written, b.Read} {
				for _, x := range values {
					shortRate(x)
				}
			}
			if scope == diag.ScopeMachine {
				b.Usual = usual[m.ID]
			}
			out.Brokers = append(out.Brokers, b)
		}
	}
	if scope == diag.ScopeRack {
		if err := h.throughRacksOf(r.Context(), c, v, &out, placed, name, members, away, past); err != nil {
			h.s.Fail(w, r, err)
			return
		}
	}
	api.WriteJSON(w, http.StatusOK, out)
}

// partialLast says that the last column measured of a series is one of those short of messages.
func partialLast(values []*float64, short []int) bool {
	for i := len(values) - 1; i >= 0; i-- {
		if values[i] != nil {
			return slices.Contains(short, i)
		}
	}
	return false
}

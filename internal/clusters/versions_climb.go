package clusters

import (
	"cmp"
	"slices"
	"strings"

	"koncierge/internal/diag"
	"koncierge/internal/operations"
	"koncierge/internal/store"
)

// States of a climb.
const (
	ClimbGoing      = "going"
	ClimbToFinalize = "to_finalize"
)

// ClimbBroker is a broker of a climb and the version last read of it.
type ClimbBroker struct {
	Broker  int32  `json:"broker"`
	Version string `json:"version"`
}

// ClimbDeclared is the upgrade in progress that was declared.
type ClimbDeclared struct {
	ID      int64  `json:"id"`
	By      string `json:"by"`
	At      int64  `json:"at"`
	Unit    string `json:"unit"`
	Version string `json:"version,omitempty"`
}

// ClimbNext is the unit to stop next, with what "ready to restart?" says of it.
type ClimbNext struct {
	Unit    string                  `json:"unit"`
	Brokers []int32                 `json:"brokers"`
	Ready   operations.Ready        `json:"ready"`
	Others  []operations.ReadyOther `json:"others,omitempty"`
}

// Climb is where the move of the brokers from a version to another stands.
type Climb struct {
	State    string         `json:"state"`
	From     string         `json:"from,omitempty"`
	To       string         `json:"to"`
	Since    int64          `json:"since,omitempty"`
	Declared *ClimbDeclared `json:"declared,omitempty"`
	// Unit is what is restarted at once: that of the declaration, else the broker.
	Unit string        `json:"unit"`
	Done []ClimbBroker `json:"done,omitempty"`
	Left []ClimbBroker `json:"left,omitempty"`
	// Off are the brokers outside the plan: newer than To, or on a line below that of From.
	Off    []ClimbBroker `json:"off,omitempty"`
	Unread []int32       `json:"unread,omitempty"`
	// Down are the brokers stopped now: none is counted done, and finalising waits for them.
	Down []int32 `json:"down,omitempty"`
	// PatchUnread are the brokers counted done on their line alone.
	PatchUnread int        `json:"patch_unread,omitempty"`
	Order       []string   `json:"order,omitempty"`
	EveryMs     int64      `json:"every_ms,omitempty"`
	End         int64      `json:"end,omitempty"`
	Next        *ClimbNext `json:"next,omitempty"`
	Earliest    bool       `json:"earliest,omitempty"` // End is the soonest possible
}

// climbInput is what a climb is read from: the versions and the stops over the recall, never the cluster.
type climbInput struct {
	Brokers []BrokerVersions
	// Finalized is the line of the finalised metadata, "" when not read.
	Finalized  string
	Declared   *ClimbDeclared
	MixedSince int64
	// In is the capture that the units and the quorum come from.
	In diag.Input
	// Live: what is to come (order, rhythm, end, next) is said of the present alone.
	Live bool
	Now  int64
	// Units and Parallel are those of the declared operation, when it is followed.
	Units    []store.OperationUnit
	Parallel int
	ISRBack  int64
}

func lastVersion(b BrokerVersions) string {
	if len(b.Spans) == 0 {
		return ""
	}
	return spanVersion(b.Spans[len(b.Spans)-1])
}

// away says that the broker is stopped and not back.
func away(b BrokerVersions) bool { return len(b.Stops) > 0 && b.Stops[len(b.Stops)-1].To == 0 }

func spanVersion(s VersionSpan) string { return cmp.Or(s.Patch, s.Line) }

// distinctVersions are the versions read, newest first; a line alone is dropped when a fix of it is read.
func distinctVersions(read []string) []string {
	out := slices.DeleteFunc(slices.Clone(read), func(v string) bool {
		return slices.ContainsFunc(read, func(o string) bool { return strings.HasPrefix(o, v+".") })
	})
	slices.SortFunc(out, func(a, b string) int { return diag.CompareVersions(b, a) })
	return slices.Compact(out)
}

func carriers(read []string, v string) int {
	n := 0
	for _, o := range read {
		if diag.CompareVersions(o, v) == 0 {
			n++
		}
	}
	return n
}

// mostCarried is the version most brokers run, the newest of them when several; "" without one.
func mostCarried(read []string) string {
	best, n := "", 0
	for _, v := range distinctVersions(read) {
		if c := carriers(read, v); c > n {
			best, n = v, c
		}
	}
	return best
}

// climbTarget is the version the climb goes to: the declared one, else the newest that two brokers run, unless nothing is older
// than it (one broker has climbed): then the newest read.
func climbTarget(d *ClimbDeclared, read []string) string {
	if d != nil && d.Version != "" {
		return d.Version
	}
	versions := distinctVersions(read)
	if len(versions) == 0 {
		return ""
	}
	for _, v := range versions {
		if carriers(read, v) >= 2 {
			if slices.ContainsFunc(read, func(o string) bool { return diag.CompareVersions(o, v) < 0 }) {
				return v
			}
			break
		}
	}
	return versions[0]
}

// climbArrival is when a broker was first seen on `to` after an older version: the version left, the date, and the stop before it
// (zero when none is read).
func climbArrival(b BrokerVersions, to string) (left string, at int64, stop VersionStop) {
	for i := 1; i < len(b.Spans); i++ {
		before := spanVersion(b.Spans[i-1])
		if before == "" || diag.CompareVersions(spanVersion(b.Spans[i]), to) != 0 || diag.CompareVersions(before, to) >= 0 {
			continue
		}
		left, at = before, b.Spans[i].From
		for _, s := range b.Stops {
			if !s.Early && s.From <= at && s.From > stop.From {
				stop = s
			}
		}
		return left, at, stop
	}
	return "", 0, VersionStop{}
}

// climbOf is the climb, nil when there is none: no declared upgrade, one version alone and nothing finalised below it (pure).
func climbOf(in climbInput) *Climb {
	var read []string
	for _, b := range in.Brokers {
		if v := lastVersion(b); v != "" {
			read = append(read, v)
		}
	}
	to := climbTarget(in.Declared, read)
	if to == "" {
		return nil
	}
	c := &Climb{State: ClimbGoing, To: to, Declared: in.Declared, Unit: diag.ScopeBroker}
	var older, leftBehind []string
	below := false
	if in.Finalized != "" && len(read) > 0 {
		oldest := slices.MinFunc(read, diag.CompareVersions)
		below = diag.CompareVersions(in.Finalized, diag.LineOfVersion(oldest)) < 0
	}
	for _, v := range read {
		if diag.CompareVersions(v, to) < 0 {
			older = append(older, v)
		}
	}
	for _, b := range in.Brokers {
		if left, at, _ := climbArrival(b, to); at > 0 && diag.CompareVersions(lastVersion(b), to) == 0 {
			leftBehind = append(leftBehind, left)
		}
	}
	switch {
	case len(older) > 0:
		c.From = mostCarried(older)
	case len(leftBehind) > 0:
		c.From = mostCarried(leftBehind)
	case in.Finalized != "" && diag.CompareVersions(in.Finalized, to) < 0:
		c.From = in.Finalized
	}
	var done, left []int32
	for _, b := range in.Brokers {
		v := lastVersion(b)
		if away(b) {
			c.Down = append(c.Down, b.Broker)
		}
		if v == "" {
			c.Unread = append(c.Unread, b.Broker)
			continue
		}
		cb := ClimbBroker{Broker: b.Broker, Version: v}
		switch n := diag.CompareVersions(v, to); {
		case n == 0 && !away(b):
			c.Done, done = append(c.Done, cb), append(done, b.Broker)
			if v == diag.LineOfVersion(v) && to != diag.LineOfVersion(to) {
				c.PatchUnread++
			}
		case n < 0:
			c.Left, left = append(c.Left, cb), append(left, b.Broker)
		}
		if diag.CompareVersions(v, to) > 0 || (c.From != "" && diag.CompareVersions(diag.LineOfVersion(v), diag.LineOfVersion(c.From)) < 0) {
			c.Off = append(c.Off, cb)
		}
	}
	if in.Declared == nil && len(c.Left)+len(c.Off) == 0 && !below {
		return nil
	}
	if len(c.Left)+len(c.Unread)+len(c.Down) == 0 && in.Finalized != "" && diag.CompareVersions(in.Finalized, to) < 0 {
		c.State = ClimbToFinalize
	}
	switch {
	case in.Declared != nil:
		c.Since = in.Declared.At
		c.Unit = cmp.Or(in.Declared.Unit, c.Unit)
	case in.MixedSince > 0:
		c.Since = in.MixedSince
	case len(older) == 0:
		for _, b := range in.Brokers {
			if _, _, stop := climbArrival(b, to); stop.From > 0 && (c.Since == 0 || stop.From < c.Since) {
				c.Since = stop.From
			}
		}
	}
	if in.Live {
		climbAhead(c, in, done, left)
	}
	return c
}

// climbAhead says what is to come: the units left in their order, the rhythm of those done, the end and the next one.
func climbAhead(c *Climb, in climbInput, done, left []int32) {
	// The units done, in the order they came back.
	back := map[int32]int64{}
	for _, b := range in.Brokers {
		if _, at, stop := climbArrival(b, c.To); at > 0 && slices.Contains(done, b.Broker) {
			back[b.Broker] = cmp.Or(stop.To, at)
		}
	}
	returned := func(d operations.UnitDef) (at int64) {
		for _, id := range d.Brokers {
			at = max(at, back[id])
		}
		return at
	}
	doneUnits := operations.Units(in.In, c.Unit, done)
	slices.SortStableFunc(doneUnits, func(a, b operations.UnitDef) int { return cmp.Compare(returned(a), returned(b)) })
	var returns, gaps []int64
	for _, d := range doneUnits {
		if at := returned(d); at > 0 {
			returns = append(returns, at)
		}
	}
	for i := 1; i < len(returns); i++ {
		gaps = append(gaps, returns[i]-returns[i-1])
	}
	if len(gaps) > 0 {
		slices.Sort(gaps)
		c.EveryMs = (gaps[(len(gaps)-1)/2] + gaps[len(gaps)/2]) / 2
	}
	leftUnits := operations.Units(in.In, c.Unit, left)
	if len(leftUnits) == 0 {
		return
	}
	ordered := operations.Order(leftUnits, doneUnits, in.In.Topology.Quorum)
	f := operations.ForecastInput{Now: in.Now, Parallel: in.Parallel, ISRBack: in.ISRBack}
	running := map[string]bool{}
	for _, u := range in.Units {
		s := operations.Stop{Unit: u.Unit, Down: u.Down, Back: u.Back, Synced: u.Synced, Checked: operations.CheckedAt(u), Deduced: u.Deduced}
		switch u.State {
		case store.UnitDown, store.UnitCatchingUp:
			f.Running, running[u.Unit] = append(f.Running, s), true
		case store.UnitPending:
		default:
			f.Done = append(f.Done, s)
		}
	}
	for _, d := range ordered {
		c.Order = append(c.Order, d.ID)
		if running[d.ID] {
			continue
		}
		f.Left = append(f.Left, d.ID)
		if c.Next == nil {
			c.Next = &ClimbNext{Unit: d.ID, Brokers: d.Brokers}
		}
	}
	res := operations.Forecast(f)
	c.End, c.Earliest = res.EndMs, res.EndMs > 0 && res.Earliest
}

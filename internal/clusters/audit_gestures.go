package clusters

// The gestures of the audit of every cluster: the rows of the journal of one cluster, under the scope of the caller.

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"koncierge/internal/api"
	"koncierge/internal/auth"
	"koncierge/internal/store"
)

// How much of the journal a caller reads.
const (
	auditScopeAll      = "all"      // operator by default
	auditScopePart     = "part"     // operator by default, only a reader of some cluster
	auditScopeClusters = "clusters" // operator of some clusters: what bears on no cluster is not read
)

// auditGesturesDays bounds the period of the rows.
const auditGesturesDays = 30

type auditGesturesAnswer struct {
	*gestureRowsAnswer
	Scope string `json:"scope"`
	// OwnLogins are the connections of the caller: a total that holds nothing else is an empty screen.
	OwnLogins int `json:"own_logins"`
	// Logins and Rights are null for who does not read what bears on no cluster.
	Logins *auditLogins `json:"logins"`
	Rights *auditRights `json:"rights"`
	// KnownDays are the days of journal before the period that the usual hours are drawn from.
	KnownDays int `json:"known_days"`
	// Habits is "computing" while the usual hours are being prepared: off, usual and moment are then not told.
	Habits string `json:"habits,omitempty"`
	// Off counts what lies outside the usual hours; null when nobody can be judged.
	Off *auditOff `json:"off"`
	// Moment is the newest unusual one of the period; absent when nothing is, and from "my actions" and one platform access.
	Moment *AuditMoment `json:"moment,omitempty"`
}

type auditOff struct {
	Entries int `json:"entries"`
	People  int `json:"people"`
	// Judged are the accounts whose hours could be judged: the others are not told either way.
	Judged int `json:"judged"`
}

// judgeOff marks the entries outside the usual hours of their account, refusals aside.
func (a *auditGesturesAnswer) judgeOff(lines []gestureLineOf, habits *api.Habits) {
	off, judged, people := auditOff{}, map[string]bool{}, map[string]bool{}
	for i := range lines {
		l := &lines[i]
		if l.Off = habits.Off(l.entry); l.Off == nil {
			continue
		}
		judged[l.Actor] = true
		if *l.Off {
			off.Entries++
			people[l.Actor] = true
		}
	}
	if off.People, off.Judged = len(people), len(judged); off.Judged > 0 {
		a.Off = &off
	}
}

// drawUsual tells on each row what its account usually does: by actor its own, by object that of the only account of the
// period, none when there are several.
func (a *auditGesturesAnswer) drawUsual(q gestureRowsQuery, habits *api.Habits, accounts map[string]bool) {
	if q.byCluster || (q.byObject && len(accounts) != 1) {
		return
	}
	for i := range a.Rows {
		row := &a.Rows[i]
		actor := row.Key
		if q.byObject {
			for name := range accounts {
				actor = name
			}
		} else if row.Kind == rowNobody {
			continue
		}
		row.Usual, row.New, row.Days = habits.Usual(actor, q.from, q.to)
	}
}

// findMoment looks for the unusual moment among the lines, once they are folded and judged.
func (a *auditGesturesAnswer) findMoment(lines []gestureLineOf, habits *api.Habits) {
	entries, rescued := make([]store.AuditEntry, len(lines)), map[int64]bool{}
	for i, l := range lines {
		entries[i] = l.entry
		entries[i].Off = l.Off
		rescued[l.ID] = l.Rescue
	}
	if a.Moment = auditMoment(entries, habits.Never, a.Scope != auditScopeClusters); a.Moment != nil && a.Moment.Entered != nil {
		a.Moment.Entered.Rescue = rescued[a.Moment.Entered.Entry] // the line of the rescue account is folded away
	}
}

type auditLogins struct {
	Total  int `json:"total"`
	People int `json:"people"`
}

type auditRights struct {
	Total   int          `json:"total"`
	Entries []auditRight `json:"entries"` // the newest, gestureRowMost at most
}

type auditRight struct {
	ID int64  `json:"id"`
	To string `json:"to,omitempty"`
}

// foldRescue drops the line of the rescue account, written just before the connection that it is part of, and says so there.
func foldRescue(lines []gestureLineOf) []gestureLineOf {
	drop := map[int64]bool{}
	for _, l := range lines {
		if l.Action != "login.rescue" {
			continue
		}
		for i := range lines {
			if in := &lines[i]; in.Action == "login" && in.Actor == l.Actor && in.Ts >= l.Ts && in.Ts-l.Ts <= 60_000 && !in.Rescue {
				in.Rescue, drop[l.ID] = true, true
				break
			}
		}
	}
	return slices.DeleteFunc(lines, func(l gestureLineOf) bool { return drop[l.ID] })
}

// countLogins counts the connections and the rights given, newest first.
func (a *auditGesturesAnswer) countLogins(lines []gestureLineOf, me string, read bool) {
	logins, rights := auditLogins{}, auditRights{Entries: []auditRight{}}
	people := map[string]bool{}
	sorted := slices.Clone(lines)
	slices.SortFunc(sorted, func(x, y gestureLineOf) int { return cmp.Or(cmp.Compare(y.Ts, x.Ts), cmp.Compare(y.ID, x.ID)) })
	for _, l := range sorted {
		switch {
		case l.Action == "login":
			logins.Total++
			people[l.Actor] = true
			if l.Actor == me {
				a.OwnLogins++
			}
		case givesRight(l.entry):
			rights.Total++
			if len(rights.Entries) < gestureRowMost {
				rights.Entries = append(rights.Entries, auditRight{l.ID, l.entry.Target})
			}
		}
	}
	if logins.People = len(people); read {
		a.Logins, a.Rights = &logins, &rights
	}
}

func auditGesturesScope(me auth.User) string {
	if me.Role != auth.RoleOperator {
		return auditScopeClusters
	}
	for _, role := range me.Clusters {
		if role == auth.RoleReader {
			return auditScopePart
		}
	}
	return auditScopeAll
}

func (h *handlers) auditGestures(w http.ResponseWriter, r *http.Request) {
	h.serveAuditGestures(w, r, false)
}

func (h *handlers) auditGesturesMine(w http.ResponseWriter, r *http.Request) {
	h.serveAuditGestures(w, r, true)
}

// serveAuditGestures answers for the journal, or for "my actions" with mine. It takes the filters of GET /audit, `to`
// included.
func (h *handlers) serveAuditGestures(w http.ResponseWriter, r *http.Request, mine bool) {
	fail := func(err error) { h.s.Fail(w, r, err) }
	filters, show, unknown, err := api.ParseAuditFilters(r)
	if err != nil {
		fail(err)
		return
	}
	rd, ok := h.s.AuditReader(w, r, mine)
	if !ok {
		return
	}
	params := r.URL.Query()
	if mine {
		if filters.Via = params.Get("via"); filters.Via != "" && !slices.Contains([]string{store.ViaUI, store.ViaAssistant, store.ViaPlatform}, filters.Via) {
			fail(api.BadRequest("invalid via=" + filters.Via + " (expected ui, assistant or platform)"))
			return
		}
	}
	q := gestureRowsQuery{filters: filters, show: show, unknown: unknown}
	q.to = h.s.Now().UnixMilli() + 1 // an entry of this very millisecond is in
	if filters.To != 0 {
		q.to = filters.To + 1
	}
	q.from = filters.From
	if q.from == 0 {
		q.from = q.to - 24*3600*1000
	}
	q.from = max(q.from, q.to-auditGesturesDays*24*3600*1000)
	if q.from >= q.to {
		fail(api.BadRequest("from must be before to"))
		return
	}
	switch params.Get("by") {
	case "", "actor":
	case "object":
		q.byObject = true
	case "cluster":
		q.byCluster = true
	default:
		fail(api.BadRequest("by is actor, object or cluster"))
		return
	}
	rows, err := api.IntParam(r, "rows", 12, 1, 40)
	if err != nil {
		fail(err)
		return
	}
	cols, err := api.IntParam(r, "cols", 240, 60, 240)
	if err != nil {
		fail(err)
		return
	}
	q.rows, q.cols = rows, int64(cols)
	if q.focus, err = h.focusParam(r, q.from, q.to); err != nil {
		fail(err)
		return
	}
	users, err := h.s.Store().Users(r.Context())
	if err != nil {
		fail(err)
		return
	}
	q.accounts = map[string]string{}
	for _, u := range users {
		q.accounts[strings.ToLower(u.Name)] = u.Name
	}
	me := h.s.User(r)
	out := auditGesturesAnswer{Scope: auditGesturesScope(me)}
	tz, err := api.IntParam(r, "tz", 0, -14*60, 14*60)
	if err != nil {
		fail(err)
		return
	}
	habits, err := h.s.Habits(r.Context(), rd, q.from, int64(tz)*60_000)
	if err == nil {
		err = habits.In(params.Get("zone"))
	}
	if err != nil {
		fail(err)
		return
	}
	out.KnownDays = habits.Known()
	if habits.Computing() {
		out.Habits = "computing"
	}
	actors := map[string]bool{} // the accounts of the period
	// An account of a directory may have no line among the users: whoever logged in is one.
	q.judge = func(lines []gestureLineOf) []gestureLineOf {
		known := map[string]string{}
		for _, l := range lines {
			if l.Action == "login" {
				known[strings.ToLower(l.Actor)] = l.Actor
			}
		}
		for i := range lines {
			if l := &lines[i]; l.kind == rowNobody && known[strings.ToLower(l.Actor)] != "" {
				l.kind = rowPerson
				l.Actor = known[strings.ToLower(l.Actor)]
				l.entry.Actor = l.Actor
				switch {
				case q.byCluster:
					l.key = l.Cluster
				case q.byObject:
					l.key = gestureLine(l.entry)
				default:
					l.key = l.Actor
				}
			}
		}
		lines = foldRescue(lines)
		// A connection and a right have no cluster: once one is chosen they are not read, rather than counted as none.
		out.countLogins(lines, me.Name, params.Get("cluster") == "" && (mine || (out.Scope != auditScopeClusters && params.Get("platform") == "")))
		out.judgeOff(lines, habits)
		if !mine && params.Get("platform") == "" && !habits.Computing() {
			out.findMoment(lines, habits)
		}
		for _, l := range lines {
			if l.kind != rowNobody {
				actors[l.Actor] = true
			}
		}
		return lines
	}
	if out.gestureRowsAnswer, err = h.gestureRows(r.Context(), rd, q); err != nil {
		fail(err)
		return
	}
	delete(out.Natures, "change") // the changes are not read here
	out.drawUsual(q, habits, actors)
	api.WriteJSON(w, http.StatusOK, out)
}

// auditGesture serves one gesture opened from the audit of every cluster, or from "my actions" with mine=1. What the reader may
// not see is answered as what does not exist.
func (h *handlers) auditGesture(w http.ResponseWriter, r *http.Request) {
	rd, ok := h.s.AuditReader(w, r, api.BoolParam(r, "mine", false))
	if !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("entry"), 10, 64)
	if err != nil {
		h.s.Fail(w, r, api.BadRequest("entry is the number of an entry of the journal"))
		return
	}
	e, err := h.gestureEntry(r.Context(), rd, id)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	cluster, target, found := store.CutTarget(e.Action, e.Target)
	if c, ok := h.reg.Get(cluster); found && ok && c.err == nil && c.coll != nil {
		out, err := h.gestureDetail(r.Context(), rd, c, id)
		if err != nil {
			h.s.Fail(w, r, err)
			return
		}
		out.Entry.Cluster = cluster
		api.WriteJSON(w, http.StatusOK, out)
		return
	}
	// No cluster to ask: the entry alone says what it changed.
	out := openedGesture(e, target)
	out.Entry.Cluster = cluster
	if out.Result != resultDenied && out.Result != resultFailed {
		if slices.Contains(store.AuditRights, e.Action) {
			out.Change = rightsChange(e)
		} else {
			out.Change = entryChange(e)
		}
	}
	api.WriteJSON(w, http.StatusOK, out)
}

// rightsChange reads what a right given in Koncierge changed: the roles of an account, before and after when the entry kept
// them, or what was said of a new access or token.
func rightsChange(e store.AuditEntry) *gestureChange {
	var cols []gestureColumn
	if e.Action == "user.add" || e.Action == "user.role" {
		var c RoleChange
		if json.Unmarshal(e.Details, &c) != nil {
			return nil
		}
		var before RoleSet
		if c.Before != nil {
			before = *c.Before
		}
		role := func(v string) *string {
			if v == "" {
				return nil
			}
			return &v
		}
		add := func(name, was, now string) {
			col := column(name, role(was), role(now))
			if e.Action == "user.role" && c.Before == nil {
				col.Hit = false // what it was is not kept: nothing says that it changed
			}
			cols = append(cols, col)
		}
		if c.Role != "" || before.Role != "" {
			add("role", before.Role, c.Role)
		}
		clusters := slices.Collect(maps.Keys(c.Clusters))
		for id := range before.Clusters {
			if _, ok := c.Clusters[id]; !ok {
				clusters = append(clusters, id)
			}
		}
		slices.Sort(clusters)
		for _, id := range clusters {
			add(id, before.Clusters[id], c.Clusters[id])
		}
		return cutColumns(changeRights, cols)
	}
	var d map[string]any
	if json.Unmarshal(e.Details, &d) != nil {
		return nil
	}
	for _, key := range []string{"name", "groups", "allowed_ips"} {
		if v, ok := d[key]; ok {
			cols = append(cols, column(key, nil, text(fmt.Sprint(v))))
		}
	}
	return cutColumns(changeRights, cols)
}

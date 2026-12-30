package clusters

// The gestures of a period lined up by who did them or by what they were done to, for the journal drawn: the entries of the
// journal and the changes that no gesture explains. The audit of every cluster draws the same rows, also by cluster.

import (
	"cmp"
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"koncierge/internal/api"
	"koncierge/internal/auth"
	"koncierge/internal/store"
)

// Kinds of row, by actor.
const (
	rowPerson  = "person"
	rowProgram = "program"
	rowOutside = "outside" // what no gesture of Koncierge explains
	rowNobody  = "nobody"  // what no account made: anonymous refusals and typed names
)

const (
	// A row lists all it holds when that is no more than gestureRowAll outside the focus, else what the focus holds and
	// the refusals, gestureRowMost at most.
	gestureRowAll  = 14
	gestureRowMost = 40
	// gesturePages bounds the pages of a thousand read of the journal, and of the changes.
	gesturePages = 20
)

// gestureLines is the line of an action by what it was done to, by the start of its kind; what matches none is Koncierge's own.
var gestureLines = []struct{ prefix, line string }{
	{"topic.", "topics"}, {"message.", "topics"}, {"messages.", "topics"}, {"catalog.", "topics"}, {"critical.", "topics"}, {"replay.", "topics"},
	{"offsets.", "groups"}, {"group.", "groups"},
	{"placement.", "brokers"}, {"move.", "brokers"}, {"operation.", "brokers"},
	{"alert.", "alerts"},
	{"acl.", "access"}, {"scram.", "access"}, {"quota.", "access"},
	{"connector.", "connect"}, {"task.", "connect"},
	{"schema.", "schemas"},
}

// deniedLines is the line of a refusal, by what its route holds.
var deniedLines = []struct{ part, line string }{
	{"/topics", "topics"}, {"/groups", "groups"}, {"/brokers", "brokers"}, {"/alerts", "alerts"},
	{"/acls", "access"}, {"/quotas", "access"}, {"/scram", "access"}, {"/connect", "connect"}, {"/schemas", "schemas"},
}

// changeLines is the line of a change, by the line of its type in the lanes of the events.
var changeLines = map[string]string{"brokers": "brokers", "partitions": "brokers", "groups": "groups", "topics": "topics",
	"acl": "access", "connect": "connect", "schema": "schemas"}

const lineOwn = "koncierge"

func gestureLine(e store.AuditEntry) string {
	if e.Action == "auth.denied" {
		var d struct {
			Route string `json:"route"`
		}
		_ = json.Unmarshal(e.Details, &d)
		for _, l := range deniedLines {
			if strings.Contains(d.Route, l.part) {
				return l.line
			}
		}
		return lineOwn
	}
	kind := store.AuditActionKind(e.Action)
	for _, l := range gestureLines {
		if strings.HasPrefix(kind, l.prefix) {
			return l.line
		}
	}
	return lineOwn
}

func changeLine(typ string) string {
	for _, k := range lanesKinds {
		if slices.Contains(k.types, typ) {
			return changeLines[k.name]
		}
	}
	return lineOwn
}

type gestureCounts struct {
	Total  int `json:"total"`
	Denied int `json:"denied"`
	Failed int `json:"failed"`
	// Unsure counts apart the failed gestures that Kafka did not answer.
	Unsure int                `json:"unsure,omitempty"`
	Cells  []lanesGestureCell `json:"cells"` // outside the focus
	Inner  []lanesGestureCell `json:"inner,omitempty"`
}

type gestureRow struct {
	Key  string `json:"key"`
	Kind string `json:"kind,omitempty"` // by actor
	gestureCounts
	// Usual, New and Days are told by the audit of every cluster: what the account of the row usually does.
	Usual [][2]int64     `json:"usual,omitempty"`
	New   bool           `json:"new,omitempty"`
	Days  *int           `json:"days,omitempty"`
	Items []lanesGesture `json:"items"`
}

type gestureRest struct {
	Rows int `json:"rows"`
	gestureCounts
}

type gestureRowsAnswer struct {
	From    int64          `json:"from"`
	To      int64          `json:"to"`
	StepMs  int64          `json:"step_ms"`
	Focus   *lanesSpan     `json:"focus,omitempty"`
	Total   int            `json:"total"`
	Natures map[string]int `json:"natures"`
	People  int            `json:"people"` // the authors, what is outside Koncierge aside
	Rows    []gestureRow   `json:"rows"`
	Rest    *gestureRest   `json:"rest,omitempty"`
	Missing []string       `json:"missing,omitempty"` // clusters whose changes could not be read
	Partial bool           `json:"partial,omitempty"`
}

// chronicleGestures serves the rows of the gestures of a cluster to its operators, under the filters of the journal.
func (h *handlers) chronicleGestures(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	me := h.s.User(r)
	rd, see := h.s.ClusterAuditReader(me, c.Cfg.ID)
	if !see {
		api.WriteError(w, http.StatusForbidden, "forbidden", "operator role required")
		return
	}
	from, to, ok := h.window(w, r, 24*3600*1000)
	if !ok {
		return
	}
	fail := func(err error) { h.s.Fail(w, r, err) }
	q := gestureRowsQuery{clusters: []string{c.Cfg.ID}, from: from, to: to,
		operates: func(id string) bool { return me.RoleOn(id) == auth.RoleOperator }}
	switch r.URL.Query().Get("by") {
	case "", "actor":
	case "object":
		q.byObject = true
	default:
		fail(api.BadRequest("by is actor or object"))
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
	q.keep, _ = strconv.ParseInt(r.URL.Query().Get("keep"), 10, 64) // absent or unreadable: none
	if q.focus, err = h.focusParam(r, from, to); err != nil {
		fail(err)
		return
	}
	// The period is read above, as dates; the clusters are that of the path.
	filtered := r.Clone(r.Context())
	params := filtered.URL.Query()
	params.Del("from")
	params.Del("to")
	params.Del("cluster")
	filtered.URL.RawQuery = params.Encode()
	if q.filters, q.show, q.unknown, err = api.ParseAuditFilters(filtered); err != nil {
		fail(err)
		return
	}
	// As on the journal, via is not read with the other filters.
	if q.filters.Via = params.Get("via"); q.filters.Via != "" && !slices.Contains([]string{store.ViaUI, store.ViaAssistant, store.ViaPlatform}, q.filters.Via) {
		fail(api.BadRequest("invalid via=" + q.filters.Via + " (expected ui, assistant or platform)"))
		return
	}
	ans, err := h.gestureRows(r.Context(), rd, q)
	if err != nil {
		fail(err)
		return
	}
	api.WriteJSON(w, http.StatusOK, ans)
}

type gestureRowsQuery struct {
	clusters []string
	filters  store.AuditQuery
	show     string
	unknown  bool // actor=unknown: the changes that no gesture explains, alone
	byObject bool
	// byCluster lines up by cluster, "" for what bears on none.
	byCluster bool
	// accounts, by name without the case, gathers on one line what none of them made; nil: no such line.
	accounts map[string]string
	// judge completes the entries read, before they are counted and lined up.
	judge    func([]gestureLineOf) []gestureLineOf
	rows     int
	from, to int64
	cols     int64
	focus    *lanesSpan
	// keep is the entry chosen: listed in its line, which is not left to the rest.
	keep     int64
	operates func(string) bool
}

// gestureLineOf is one gesture or change as the rows count it.
type gestureLineOf struct {
	lanesGesture
	key, kind string
	nature    string // gesture, read, denied, failed or change
	entry     store.AuditEntry
}

// gestureRows reads the journal of the period under rd and the changes of the clusters of q (none: no change is read), and
// lines them up.
func (h *handlers) gestureRows(ctx context.Context, rd api.AuditReader, q gestureRowsQuery) (*gestureRowsAnswer, error) {
	width := (q.to - q.from + q.cols - 1) / q.cols
	out := &gestureRowsAnswer{From: q.from, To: q.to, StepMs: width, Focus: q.focus, Rows: []gestureRow{},
		Natures: map[string]int{"gesture": 0, "read": 0, "denied": 0, "failed": 0, "unsure": 0, "change": 0}}
	parts := cutParts(q.from, q.to, width, q.focus)
	lines, err := h.gestureEntries(ctx, rd, q, out)
	if err != nil {
		return nil, err
	}
	if q.judge != nil {
		lines = q.judge(lines)
	}
	changes, err := h.gestureChanges(ctx, q, out)
	if err != nil {
		return nil, err
	}
	lines = append(lines, changes...)
	slices.SortStableFunc(lines, func(a, b gestureLineOf) int { return cmp.Or(cmp.Compare(a.Ts, b.Ts), cmp.Compare(a.ID, b.ID)) })

	byKey := map[string][]gestureLineOf{}
	for _, l := range lines {
		byKey[l.key] = append(byKey[l.key], l)
		out.Total++
		if l.Unsure {
			out.Natures["unsure"]++
		} else {
			out.Natures[l.nature]++
		}
	}
	byActor := !q.byObject && !q.byCluster
	for key, list := range byKey {
		row := gestureRow{Key: key, gestureCounts: countGestures(list, parts), Items: []lanesGesture{}}
		if byActor {
			row.Kind = list[0].kind
			// A person for one gesture made in the interface is no program.
			if slices.ContainsFunc(list, func(l gestureLineOf) bool { return l.kind == rowPerson }) {
				row.Kind = rowPerson
			}
			if row.Kind != rowOutside && row.Kind != rowNobody {
				out.People++
			}
		}
		framed := func(l gestureLineOf) bool { return q.focus != nil && l.Ts >= q.focus.From && l.Ts < q.focus.To }
		outside := 0
		for _, l := range list {
			if !framed(l) {
				outside++
			}
		}
		for i := len(list) - 1; i >= 0; i-- { // newest first, to keep the newest
			l := list[i]
			listed := outside <= gestureRowAll || framed(l) || l.nature == store.NatureDenied
			if listed && len(row.Items) < gestureRowMost || q.keep != 0 && l.ID == q.keep {
				row.Items = append(row.Items, l.lanesGesture)
			}
		}
		slices.Reverse(row.Items)
		out.Rows = append(out.Rows, row)
	}
	if !byActor {
		out.People = len(actorsOfLines(lines))
	}
	slices.SortFunc(out.Rows, func(a, b gestureRow) int {
		return cmp.Or(cmp.Compare(b.Denied, a.Denied), cmp.Compare(b.Total, a.Total), cmp.Compare(a.Key, b.Key))
	})
	if len(out.Rows) > q.rows {
		if i := slices.IndexFunc(out.Rows, func(r gestureRow) bool {
			return slices.ContainsFunc(r.Items, func(l lanesGesture) bool { return q.keep != 0 && l.ID == q.keep })
		}); i >= q.rows {
			row := out.Rows[i]
			out.Rows = slices.Insert(slices.Delete(out.Rows, i, i+1), q.rows-1, row)
		}
		var others []gestureLineOf
		for _, r := range out.Rows[q.rows:] {
			others = append(others, byKey[r.Key]...)
		}
		out.Rest = &gestureRest{Rows: len(out.Rows) - q.rows, gestureCounts: countGestures(others, parts)}
		out.Rows = out.Rows[:q.rows]
	}
	return out, nil
}

func actorsOfLines(lines []gestureLineOf) map[string]bool {
	out := map[string]bool{}
	for _, l := range lines {
		if l.Actor != "" && l.kind != rowNobody {
			out[l.Actor] = true
		}
	}
	return out
}

func countGestures(list []gestureLineOf, parts []lanesPart) gestureCounts {
	out := gestureCounts{Total: len(list), Cells: []lanesGestureCell{}}
	cells := map[int64]*lanesGestureCell{}
	inner := map[int64]bool{}
	for _, l := range list {
		var failed, denied, unsure int64
		switch l.nature {
		case "failed":
			if l.Unsure {
				unsure = 1
				out.Unsure++
				break
			}
			failed = 1
			out.Failed++
		case store.NatureDenied:
			denied = 1
			out.Denied++
		}
		for _, p := range parts {
			if l.Ts < p.from || l.Ts >= p.to {
				continue
			}
			at := p.from + (l.Ts-p.from)/p.width*p.width
			if cells[at] == nil {
				cells[at] = &lanesGestureCell{at}
				inner[at] = p.inner
			}
			c := cells[at]
			c[1]++
			c[2] += failed
			c[3] += denied
			c[4] += unsure
		}
	}
	for at, c := range cells {
		if inner[at] {
			out.Inner = append(out.Inner, *c)
		} else {
			out.Cells = append(out.Cells, *c)
		}
	}
	byDate := func(a, b lanesGestureCell) int { return cmp.Compare(a[0], b[0]) }
	slices.SortFunc(out.Cells, byDate)
	slices.SortFunc(out.Inner, byDate)
	return out
}

// gestureEntries reads the entries of the journal, page by page.
func (h *handlers) gestureEntries(ctx context.Context, rd api.AuditReader, q gestureRowsQuery, out *gestureRowsAnswer) ([]gestureLineOf, error) {
	if q.unknown || q.show == api.ShowChanges {
		return nil, nil
	}
	query := rd.Query(q.filters)
	query.From, query.To, query.Limit, query.Before = q.from, q.to-1, store.MaxAuditPage, 0
	global := len(q.clusters) == 0
	var lines []gestureLineOf
	for range gesturePages {
		page, err := h.s.Store().AuditsFind(ctx, query)
		if err != nil {
			return nil, err
		}
		for _, e := range page.Entries {
			e = rd.Clean(e)
			// A name typed at the login in another case is that of the account.
			if e.Action == "login.failure" || e.Action == "login.ldap_unavailable" {
				e.Actor = cmp.Or(q.accounts[strings.ToLower(e.Actor)], e.Actor)
			}
			nature, _ := store.ClassifyAudit(e.Action, e.Details)
			if gestureFailed(e) {
				nature = "failed"
			}
			cluster, target, found := store.CutTarget(e.Action, e.Target)
			switch {
			case global && (!found || cluster == "note" && strings.HasPrefix(e.Action, "note.") && !strings.Contains(target, "/")):
				// A note about no cluster is written "note/<id>".
				cluster, target = "", e.Target
			case !global && !slices.Contains(q.clusters, cluster):
				target = e.Target // a refusal may name no cluster in its target
			}
			l := gestureLineOf{lanesGesture: lanesGesture{ID: e.ID, Ts: e.Ts, Actor: e.Actor, Action: e.Action, Leaders: leadersSaid(e), Target: target,
				Nature: nature, Failed: nature == "failed", Unsure: gestureUnsure(e)}, key: e.Actor, kind: rowPerson, nature: nature, entry: e}
			if global {
				l.Cluster = cluster
			}
			var d struct {
				Platform string `json:"platform"`
			}
			_ = json.Unmarshal(e.Details, &d)
			if d.Platform != "" || store.IsTechnicalActor(e.Actor) {
				l.kind = rowProgram
			}
			if q.accounts != nil && noAccount(e, q.accounts) {
				l.key, l.kind = "", rowNobody
			}
			switch {
			case q.byObject:
				l.key = gestureLine(e)
			case q.byCluster:
				l.key = cluster
			}
			lines = append(lines, l)
		}
		switch {
		case page.Stopped:
			query.Before = page.Cursor
		case len(page.Entries) == store.MaxAuditPage:
			query.Before = page.Entries[len(page.Entries)-1].ID
		default:
			return lines, nil
		}
	}
	out.Partial = true
	return lines, nil
}

// noAccount says that no account made an entry: nobody logged in, or a name typed at the login that is that of none.
func noAccount(e store.AuditEntry, accounts map[string]string) bool {
	switch {
	case e.Actor == "":
		return true
	case e.Action == "login.failure" || e.Action == "login.ldap_unavailable":
		return accounts[strings.ToLower(e.Actor)] == ""
	}
	nature, _ := store.ClassifyAudit(e.Action, e.Details)
	return nature == store.NatureDenied && e.Actor == auth.Anonymous().Name
}

// gestureChanges reads the changes that no gesture and no job explains: those that one does are told by it. A chosen author
// has none.
func (h *handlers) gestureChanges(ctx context.Context, q gestureRowsQuery, out *gestureRowsAnswer) ([]gestureLineOf, error) {
	// An empty list of clusters would read them all.
	if len(q.clusters) == 0 || (q.show != api.ShowAll && q.show != api.ShowChanges) || q.filters.Actor != "" || q.filters.Via != "" {
		return nil, nil
	}
	req := api.AuditChangeRequest{Clusters: q.clusters, Families: q.filters.Families, Object: q.filters.Object, Text: q.filters.Text,
		From: q.from, To: q.to - 1, Limit: store.MaxAuditPage, Operates: q.operates}
	var lines []gestureLineOf
	for range gesturePages {
		page, err := h.readAuditChanges(ctx, req)
		if err != nil {
			return nil, err
		}
		for _, m := range page.Missing {
			if !slices.Contains(out.Missing, m) {
				out.Missing = append(out.Missing, m)
			}
		}
		for _, c := range page.Changes {
			if c.Gesture != 0 || c.Job != 0 {
				continue
			}
			l := gestureLineOf{lanesGesture: lanesGesture{Change: c.ID, Ts: c.Event.TsHi, Action: c.Event.Type, Target: c.Event.Subject,
				Nature: store.NatureChange}, key: rowOutside, kind: rowOutside, nature: store.NatureChange}
			if q.byObject {
				l.key = changeLine(c.Event.Type)
			}
			lines = append(lines, l)
		}
		if page.Cursor == "" {
			return lines, nil
		}
		req.After = page.Cursor
	}
	out.Partial = true
	return lines, nil
}

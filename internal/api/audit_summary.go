package api

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"time"

	"koncierge/internal/auth"
	"koncierge/internal/store"
)

// SummaryDays is how far back the summary of the journal counts: a longer period shows its last 30 days, and says so. The
// counts of a longer one wait for the measure of the load (v37).
const SummaryDays = 30

// AuditSummaryRequest is what the summary asks of the changes: the same filters as a page, the width of a column and whether the
// counts are wanted (the retention is always given).
type AuditSummaryRequest struct {
	AuditChangeRequest
	Width  int64
	Offset int64
	Counts bool
}

// AuditChangeColumn is one column of the strip of time for the changes.
type AuditChangeColumn struct {
	Start    int64
	Total    int
	Families map[string]int
}

// AuditChangeRetention is how long the changes of a cluster are kept and what the collection holds of them. Reachable is read in
// the registry: false when the cluster did not start (its last capture is then the last one it made, if any).
type AuditChangeRetention struct {
	Cluster     string `json:"cluster"`
	Days        int    `json:"days"`
	Oldest      int64  `json:"oldest,omitempty"`
	LastCapture int64  `json:"last_capture,omitempty"`
	Reachable   bool   `json:"reachable"`
}

// AuditChangeSummary is what the clusters count of their changes. Families counts those that have one (a change of a broker has
// none), Total all of them.
type AuditChangeSummary struct {
	Total     int
	Families  map[string]int
	Clusters  []store.AuditCount
	Columns   []AuditChangeColumn
	Retention []AuditChangeRetention
	Missing   []string
}

// AuditSummaryReader counts the changes of some clusters without reading them; a cluster that cannot answer is in Missing and
// does not stop the others.
type AuditSummaryReader func(ctx context.Context, req AuditSummaryRequest) (AuditChangeSummary, error)

// SetAuditSummary sets the reader of the counts of the changes (nil: the summary counts none).
func (s *Server) SetAuditSummary(r AuditSummaryReader) { s.auditSummary = r }

type summaryCount struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

type summaryColumn struct {
	Start    int64          `json:"start"`
	Total    int            `json:"total"`
	Natures  map[string]int `json:"natures"`
	Families map[string]int `json:"families,omitempty"`
}

type auditSummaryOut struct {
	From int64 `json:"from"`
	To   int64 `json:"to"`
	// Days is the bound of the period; Clamped says the period asked was longer (or unbounded): From is then Days days before To.
	Days    int  `json:"days"`
	Clamped bool `json:"clamped"`
	// Counts is false when the counts are not given: NoCounts says why ("text": a text search counts nothing; "unknown": the
	// changes that no gesture explains are not counted).
	Counts   bool           `json:"counts"`
	NoCounts string         `json:"no_counts,omitempty"`
	Total    int            `json:"total"`
	Natures  map[string]int `json:"natures"`
	Families map[string]int `json:"families"`
	Actors   []summaryCount `json:"actors"`
	Clusters []summaryCount `json:"clusters"`
	Width    int64          `json:"width"`
	// Offset (ms east of UTC, from tz=, in minutes) is where the columns start: a column is a day or an hour of the viewer.
	Offset int64 `json:"offset"`
	// Zone is the name asked (zone=): the columns are then the days or hours of that zone date by date, empty ones included, and
	// Offset is 0; a column ends where the next one starts (a day is 23 or 25 hours the night the clock changes).
	Zone      string          `json:"zone,omitempty"`
	Columns   []summaryColumn `json:"columns"`
	Retention struct {
		Gestures struct {
			Days   int   `json:"days"`
			Oldest int64 `json:"oldest,omitempty"`
		} `json:"gestures"`
		Changes []AuditChangeRetention `json:"changes"`
	} `json:"retention"`
	// Missing lists the clusters whose changes could not be counted.
	Missing []string `json:"missing,omitempty"`
}

const (
	hourMs = int64(time.Hour / time.Millisecond)
	dayMs  = 24 * hourMs
)

// handleAuditSummary gives what the strip of time and the bars of the page need: the counts of the entries that the same filters
// list (by nature, type, author, cluster and column), and the retention. It reads the same entries as the list, with the same
// rights; mine=1 counts "Mes actions" instead (any account).
func (s *Server) handleAuditSummary(w http.ResponseWriter, r *http.Request) {
	filters, err := parseAuditFilters(r)
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	mine := BoolParam(r, "mine", false)
	via := ""
	if mine {
		via = r.URL.Query().Get("via")
		if via != "" && !slices.Contains([]string{store.ViaUI, store.ViaAssistant, store.ViaPlatform}, via) {
			s.Fail(w, r, BadRequest("invalid via="+via+" (expected ui, assistant or platform)"))
			return
		}
	}
	rd, ok := s.AuditReader(w, r, mine)
	if !ok {
		return
	}
	me, sc := rd.me, rd.scope
	query := rd.Query(filters.Query)
	query.Via = via

	// The period: 30 days at the most.
	now := s.Now().UnixMilli()
	to := query.To
	if to == 0 {
		to = now
	}
	out := auditSummaryOut{Days: SummaryDays, To: to, Natures: map[string]int{}, Families: map[string]int{}, Actors: []summaryCount{}, Clusters: []summaryCount{}, Columns: []summaryColumn{}}
	floor := to - SummaryDays*dayMs
	out.From = query.From
	if out.From < floor {
		out.From, out.Clamped = floor, true
	}
	query.From = out.From
	span := to - out.From
	tz, err := IntParam(r, "tz", 0, -14*60, 14*60)
	if err != nil {
		s.Fail(w, r, err)
		return
	}
	out.Offset = int64(tz) * 60_000
	out.Width = dayMs
	if span <= 2*dayMs {
		out.Width = hourMs
	}
	// With a zone, the counts are asked by quarter of an hour (the offsets of the world are multiples of it) and folded below.
	countWidth, countOffset := out.Width, out.Offset
	var loc *time.Location
	if zone := r.URL.Query().Get("zone"); zone != "" {
		loc, err = time.LoadLocation(zone)
		if err != nil || zone == "Local" {
			s.Fail(w, r, BadRequest("zone is not a name of the IANA base of zones"))
			return
		}
		out.Zone, out.Offset = zone, 0
		countWidth, countOffset = int64(15*time.Minute/time.Millisecond), 0
	}
	// startOf is the start of the column of an instant: the local midnight, or the local hour.
	startOf := func(ms int64) int64 {
		if loc == nil {
			return ms
		}
		if out.Width == dayMs {
			y, m, d := time.UnixMilli(ms).In(loc).Date()
			return store.DayStart(loc, y, m, d)
		}
		_, sec := time.UnixMilli(ms).In(loc).Zone()
		return ms - ((ms+int64(sec)*1000)%hourMs+hourMs)%hourMs
	}

	switch {
	case query.Text != "":
		out.NoCounts = "text"
	case filters.Unknown:
		out.NoCounts = "unknown"
	}
	out.Counts = out.NoCounts == ""
	out.Retention.Gestures.Days = int(auth.AuditKept / (24 * time.Hour))
	out.Retention.Changes = []AuditChangeRetention{}
	if oldest, ok, err := s.store.AuditOldest(r.Context(), query); err != nil {
		s.Fail(w, r, err)
		return
	} else if ok {
		out.Retention.Gestures.Oldest = oldest
	}

	byStart := map[int64]*summaryColumn{}
	column := func(start int64) *summaryColumn {
		start = startOf(start)
		c := byStart[start]
		if c == nil {
			c = &summaryColumn{Start: start, Natures: map[string]int{}, Families: map[string]int{}}
			byStart[start] = c
		}
		return c
	}
	byCluster := map[string]int{}
	// The gestures (the entries of the journal), unless the nature asked is the changes.
	if out.Counts && filters.Show != ShowChanges {
		counts, err := s.store.AuditCounts(r.Context(), query, store.AuditCountsOptions{Width: countWidth, Actors: 8, Offset: countOffset, Keep: rd.counted()})
		if err != nil {
			s.Fail(w, r, err)
			return
		}
		out.Total += counts.Total
		for k, v := range counts.Natures {
			out.Natures[k] += v
		}
		for k, v := range counts.Families {
			out.Families[k] += v
		}
		for _, a := range counts.Actors {
			out.Actors = append(out.Actors, summaryCount{a.Name, a.Count})
		}
		for _, c := range counts.Clusters {
			byCluster[c.Name] += c.Count
		}
		for _, col := range counts.Columns {
			c := column(col.Start)
			c.Total += col.Total
			for k, v := range col.Natures {
				c.Natures[k] += v
			}
			for k, v := range col.ByFamily {
				c.Families[k] += v
			}
		}
	}
	// The changes that the collection saw, as the list reads them (changes=1): not for one platform access, nor for "Mes actions",
	// nor for a nature that is not theirs, nor for a chosen author.
	if BoolParam(r, "changes", false) && !mine && sc.Platform == "" && s.auditSummary != nil &&
		(filters.Show == ShowAll || filters.Show == ShowChanges) && query.Actor == "" {
		req := AuditSummaryRequest{
			AuditChangeRequest: AuditChangeRequest{
				Clusters: filters.Clusters, Families: filters.Query.Families, Object: query.Object,
				From: query.From, To: query.To,
				Operates: func(id string) bool { return me.RoleOn(id) == auth.RoleOperator },
			},
			Width: countWidth, Offset: countOffset, Counts: out.Counts,
		}
		ch, err := s.auditSummary(r.Context(), req)
		if err != nil {
			s.Fail(w, r, err)
			return
		}
		out.Missing = ch.Missing
		out.Retention.Changes = append(out.Retention.Changes, ch.Retention...)
		if out.Counts {
			out.Total += ch.Total
			if ch.Total > 0 {
				out.Natures[store.NatureChange] += ch.Total
			}
			for k, v := range ch.Families {
				out.Families[k] += v
			}
			for _, c := range ch.Clusters {
				byCluster[c.Name] += c.Count
			}
			for _, col := range ch.Columns {
				c := column(col.Start)
				c.Total += col.Total
				c.Natures[store.NatureChange] += col.Total
				for k, v := range col.Families {
					c.Families[k] += v
				}
			}
		}
	}
	for name, n := range byCluster {
		out.Clusters = append(out.Clusters, summaryCount{name, n})
	}
	slices.SortFunc(out.Clusters, func(a, b summaryCount) int {
		if a.Count != b.Count {
			return b.Count - a.Count
		}
		return strings.Compare(a.Name, b.Name)
	})
	if loc != nil {
		// Every column of the period, the empty ones too: the next one starts where this one ends.
		if out.Width == dayMs {
			// The days are counted apart from the instants: in a zone whose midnight does not exist on the day of the change, the
			// instant of a day is not a date that can be read back.
			y, m, d := time.UnixMilli(out.From).In(loc).Date()
			for n := 0; n < 1000; n++ {
				start := store.DayStart(loc, y, m, d+n)
				if start >= to {
					break
				}
				column(start)
			}
		} else {
			for start := startOf(out.From); start < to && len(byStart) < 1000; start += hourMs {
				column(start)
			}
		}
	}
	for _, c := range byStart {
		out.Columns = append(out.Columns, *c)
	}
	slices.SortFunc(out.Columns, func(a, b summaryColumn) int {
		switch {
		case a.Start < b.Start:
			return -1
		case a.Start > b.Start:
			return 1
		}
		return 0
	})
	WriteJSON(w, http.StatusOK, out)
}

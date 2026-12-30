package api

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"koncierge/internal/auth"
)

// In a zone whose midnight does not exist on the day of the change, the days of the period are still one column each, the day
// of the change has its own (it starts at 1 o'clock), and the read ends.
func TestAuditSummaryDayWithoutMidnight(t *testing.T) {
	e := localEnv(t)
	e.addLocal("dave", auth.RoleOperator)
	at := func(s string) int64 {
		v, err := time.Parse(time.RFC3339, s)
		if err != nil {
			t.Fatal(err)
		}
		return v.UnixMilli()
	}
	cases := []struct{ zone, from, to, change, dayStart string }{
		{"America/Santiago", "2026-09-03T12:00:00Z", "2026-09-13T12:00:00Z", "2026-09-06T10:00:00Z", "2026-09-06T04:00:00Z"},
		{"America/Havana", "2026-03-05T12:00:00Z", "2026-03-15T12:00:00Z", "2026-03-08T10:00:00Z", "2026-03-08T05:00:00Z"},
		{"Europe/Paris", "2026-03-26T12:00:00Z", "2026-04-05T12:00:00Z", "2026-03-29T10:00:00Z", "2026-03-28T23:00:00Z"},
	}
	for _, c := range cases {
		e.srv.SetAuditSummary(func(ctx context.Context, req AuditSummaryRequest) (AuditChangeSummary, error) {
			out := AuditChangeSummary{Families: map[string]int{}}
			if n := at(c.change); n >= req.From && n < req.To {
				out.Total = 3
				out.Columns = append(out.Columns, AuditChangeColumn{Start: n, Total: 3, Families: map[string]int{}})
			}
			return out, nil
		})
		dave, _, _ := e.login("dave", testPassword)
		done := make(chan []struct {
			Start int64 `json:"start"`
			Total int   `json:"total"`
		}, 1)
		go func() {
			var out struct {
				Columns []struct {
					Start int64 `json:"start"`
					Total int   `json:"total"`
				} `json:"columns"`
			}
			rec := e.do(call{method: "GET", path: fmt.Sprintf("/api/v1/audit/summary?changes=1&from=%d&to=%d&zone=%s", at(c.from), at(c.to), c.zone), cookie: dave})
			json.Unmarshal(rec.Body.Bytes(), &out)
			done <- out.Columns
		}()
		select {
		case cols := <-done:
			if len(cols) != 10 && len(cols) != 11 {
				t.Fatalf("%s: %d columns %v", c.zone, len(cols), cols)
			}
			found := false
			for _, col := range cols {
				if col.Start == at(c.dayStart) {
					found = col.Total == 3
				}
			}
			if !found {
				t.Fatalf("%s: no column at %s with its 3 changes: %v", c.zone, c.dayStart, cols)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%s: the read does not end", c.zone)
		}
	}
}

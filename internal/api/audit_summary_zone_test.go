package api

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"koncierge/internal/auth"
)

// With a zone, the columns are the days and the hours of that zone date by date: the night the clock goes back, a day is 25 hours
// and the hour of 2 o'clock is two columns; every column of the period is given, the empty ones too.
func TestAuditSummaryByZone(t *testing.T) {
	e := localEnv(t)
	e.addLocal("dave", auth.RoleOperator)
	at := func(s string) int64 {
		v, err := time.Parse(time.RFC3339, s)
		if err != nil {
			t.Fatal(err)
		}
		return v.UnixMilli()
	}
	counted := map[int64]int{
		at("2026-10-24T21:30:00Z"): 1, at("2026-10-24T22:15:00Z"): 2, at("2026-10-25T22:45:00Z"): 4, at("2026-10-25T23:15:00Z"): 8,
		at("2026-10-25T00:10:00Z"): 16, at("2026-10-25T01:10:00Z"): 32,
	}
	e.srv.SetAuditSummary(func(ctx context.Context, req AuditSummaryRequest) (AuditChangeSummary, error) {
		out := AuditChangeSummary{Families: map[string]int{}}
		if req.Width != int64(15*time.Minute/time.Millisecond) || req.Offset != 0 {
			t.Errorf("a zone asks the counts by quarter of an hour: %d %d", req.Width, req.Offset)
		}
		for start, n := range counted {
			if start >= req.From && start < req.To {
				out.Total += n
				out.Columns = append(out.Columns, AuditChangeColumn{Start: start, Total: n, Families: map[string]int{}})
			}
		}
		return out, nil
	})
	dave, _, _ := e.login("dave", testPassword)
	type col struct {
		Start int64 `json:"start"`
		Total int   `json:"total"`
	}
	read := func(query string) (int, struct {
		Zone    string `json:"zone"`
		Offset  int64  `json:"offset"`
		Width   int64  `json:"width"`
		Columns []col  `json:"columns"`
	}) {
		var out struct {
			Zone    string `json:"zone"`
			Offset  int64  `json:"offset"`
			Width   int64  `json:"width"`
			Columns []col  `json:"columns"`
		}
		rec := e.do(call{method: "GET", path: "/api/v1/audit/summary?changes=1&" + query, cookie: dave})
		json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}
	period := fmt.Sprintf("from=%d&to=%d", at("2026-10-24T00:00:00Z"), at("2026-10-27T00:00:00Z"))
	code, out := read(period + "&zone=Europe/Paris")
	if code != 200 || out.Zone != "Europe/Paris" || out.Offset != 0 || out.Width != dayMs {
		t.Fatalf("days: %d %+v", code, out)
	}
	// 24, 25 (25 hours), 26 and 27 October, the last one empty; the changes of the two hours of 2 o'clock fall on the 25th.
	want := []col{{at("2026-10-23T22:00:00Z"), 1}, {at("2026-10-24T22:00:00Z"), 2 + 4 + 16 + 32}, {at("2026-10-25T23:00:00Z"), 8}, {at("2026-10-26T23:00:00Z"), 0}}
	if fmt.Sprint(out.Columns) != fmt.Sprint(want) {
		t.Fatalf("days: %v, want %v", out.Columns, want)
	}
	if next := out.Columns[2].Start - out.Columns[1].Start; next != 25*hourMs {
		t.Fatalf("the 25th is %d ms long", next)
	}
	// The same days in UTC.
	if _, out = read(period + "&zone=UTC"); out.Columns[1].Start != at("2026-10-25T00:00:00Z") || out.Columns[0].Total != 3 {
		t.Fatalf("UTC: %v", out.Columns)
	}
	// Hours: the two 2 o'clock of the night are two columns.
	code, out = read(fmt.Sprintf("from=%d&to=%d&zone=Europe/Paris", at("2026-10-24T22:00:00Z"), at("2026-10-25T02:00:00Z")))
	hours := []col{{at("2026-10-24T22:00:00Z"), 2}, {at("2026-10-24T23:00:00Z"), 0}, {at("2026-10-25T00:00:00Z"), 16}, {at("2026-10-25T01:00:00Z"), 32}}
	if code != 200 || out.Width != hourMs || fmt.Sprint(out.Columns) != fmt.Sprint(hours) {
		t.Fatalf("hours: %d %v, want %v", code, out.Columns, hours)
	}
	for _, bad := range []string{"x", "Local"} {
		if code, _ := read(period + "&zone=" + bad); code != 400 {
			t.Fatalf("zone=%s: %d", bad, code)
		}
	}
}

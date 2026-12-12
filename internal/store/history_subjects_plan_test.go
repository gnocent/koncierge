package store

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// Review 20: the plan of the real query of the chronicle (about 26 types, 200 subjects, the newest first, a limit) is read by the
// index of the subject in the weeks and in the archive, never by a scan nor by the index of the type alone.
func TestSubjectsRealQueryIsReadBySubjectInWeeksAndArchive(t *testing.T) {
	e := newHEnv(t)
	wk, due := e.oldWeek()
	if err := e.h.archiveWeek(e.ctx, wk); err != nil {
		t.Fatal(err)
	}
	if err := e.h.Retention(e.ctx, due); err != nil {
		t.Fatal(err)
	}
	from, to := hist0.UnixMilli()-1000, hist0.Add(40*24*time.Hour).UnixMilli()
	var types, subjects []string
	for i := 0; i < 26; i++ {
		types = append(types, fmt.Sprintf("type_%d", i))
	}
	for i := 0; i < 200; i++ {
		subjects = append(subjects, fmt.Sprintf("topic-%d", i))
	}
	cond, condArgs := EventFilter{Types: types, Subjects: subjects}.where()
	srcs, err := e.h.eventSources(e.ctx, from, to)
	if err != nil {
		t.Fatal(err)
	}
	for _, src := range srcs {
		q := `SELECT id, coalesce(ts_lo, 0), ts_hi, type, severity, subject, details_json FROM ` + src.table +
			` WHERE ts_hi >= ? AND ts_hi <= ?` + src.cond + cond + ` ORDER BY ts_hi DESC, id DESC LIMIT ?`
		args := append(append(append([]any{from, to}, src.args...), condArgs...), 201)
		plan := subjectPlan(t, e.ctx, src.db, q, args)
		if !strings.Contains(plan, "subject") || strings.Contains(plan, "SCAN "+src.table) || strings.Contains(plan, "_type ") || strings.Contains(plan, "_type(") {
			t.Errorf("%s is not read by its subject index:\n%s", src.table, plan)
		}
	}
}

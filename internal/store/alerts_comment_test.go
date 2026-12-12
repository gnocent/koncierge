package store

import (
	"context"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"koncierge/internal/clock"
)

// The diagnosis is written with the alert, the comment on its own: an update of
// the alert read before the comment came does not take it back, and a comment
// goes only to the alert it was asked for.
func TestAlertDiagnosisAndComment(t *testing.T) {
	ctx := context.Background()
	st, _ := open(t)
	a := Alert{Cluster: "c", ID: "machine_lost:kafka-b", Kind: "machine_lost", Severity: "severe", Subject: "kafka-b", Total: 1, Since: 100}
	if err := st.PutAlert(ctx, a); err != nil {
		t.Fatal(err)
	}
	if got, _ := st.Alerts(ctx, "c"); got[0].Diagnosis != nil || got[0].Comment != nil {
		t.Fatalf("a new alert: %+v", got[0])
	}

	a.Diagnosis = &Diagnosis{Summary: "Host kafka-b is lost", Facts: []Fact{{Label: "Brokers", Value: "3", Link: "/c/c/b/1"}}, Links: []Link{{Label: "Problem", Path: "/c/c?focus=x"}}}
	if err := st.PutAlert(ctx, a); err != nil {
		t.Fatal(err)
	}
	pending := &Comment{Model: "Model B", Pending: true}
	if ok, err := st.SetComment(ctx, "c", a.ID, 100, pending); err != nil || !ok {
		t.Fatalf("pending: %v %v", ok, err)
	}
	got, _ := st.Alerts(ctx, "c")
	if !reflect.DeepEqual(got[0].Diagnosis, a.Diagnosis) || !reflect.DeepEqual(got[0].Comment, pending) {
		t.Fatalf("read back: %+v %+v", got[0].Diagnosis, got[0].Comment)
	}

	// The engine saves the alert it read before the comment: the comment stays.
	a.Notified = 200
	if err := st.PutAlert(ctx, a); err != nil {
		t.Fatal(err)
	}
	done := &Comment{Text: "Look at [it](/c/c/t/orders).", Model: "Model B", At: 300, Links: []Link{{Label: "it", Path: "/c/c/t/orders"}}}
	if ok, err := st.SetComment(ctx, "c", a.ID, 100, done); err != nil || !ok {
		t.Fatalf("comment: %v %v", ok, err)
	}
	a.Notified = 201
	if err := st.PutAlert(ctx, a); err != nil {
		t.Fatal(err)
	}
	if got, _ = st.Alerts(ctx, "c"); !reflect.DeepEqual(got[0].Comment, done) || got[0].Notified != 201 {
		t.Errorf("comment after an update of the alert: %+v", got[0])
	}

	// An alert that ended, or ended and began again, takes no comment.
	if ok, err := st.SetComment(ctx, "c", a.ID, 99, &Comment{Text: "old"}); err != nil || ok {
		t.Errorf("another opening of the alert: %v %v", ok, err)
	}
	if ok, err := st.SetComment(ctx, "c", "gone", 100, &Comment{Text: "old"}); err != nil || ok {
		t.Errorf("an alert that is gone: %v %v", ok, err)
	}
	if got, _ = st.Alerts(ctx, "c"); !reflect.DeepEqual(got[0].Comment, done) {
		t.Errorf("comment: %+v", got[0].Comment)
	}

	// Taken away with nil.
	if ok, err := st.SetComment(ctx, "c", a.ID, 100, nil); err != nil || !ok {
		t.Fatalf("clear: %v %v", ok, err)
	}
	if got, _ = st.Alerts(ctx, "c"); got[0].Comment != nil {
		t.Errorf("comment: %+v", got[0].Comment)
	}
}

// A restart forgets the comments that were being written, and only those.
func TestClearPendingComments(t *testing.T) {
	ctx := context.Background()
	st, _ := open(t)
	for _, id := range []string{"a", "b", "c"} {
		if err := st.PutAlert(ctx, Alert{Cluster: "c", ID: id, Kind: "k", Severity: "warn", Since: 1}); err != nil {
			t.Fatal(err)
		}
	}
	st.SetComment(ctx, "c", "a", 1, &Comment{Model: "m", Pending: true})
	st.SetComment(ctx, "c", "b", 1, &Comment{Model: "m", Text: "done"})
	if err := st.ClearPendingComments(ctx); err != nil {
		t.Fatal(err)
	}
	got, _ := st.Alerts(ctx, "c")
	if got[0].Comment != nil || got[1].Comment == nil || got[1].Comment.Text != "done" || got[2].Comment != nil {
		t.Errorf("after the restart: %+v %+v %+v", got[0].Comment, got[1].Comment, got[2].Comment)
	}
}

// A database made before the diagnosis opens, keeps its alerts, and gives them none.
func TestAlertsOfAnOlderDatabaseHaveNoDiagnosis(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	db, err := OpenDB(filepath.Join(dir, "meta.db"), true)
	if err != nil {
		t.Fatal(err)
	}
	if err := Migrate(ctx, db, metaSchema[:8]); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO alert(cluster, id, kind, severity, items, total, since, notified) VALUES ('c', 'old', 'k', 'warn', '["a"]', 1, 1, 2)`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	st, err := Open(ctx, dir, clock.NewManual(time.UnixMilli(3)))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	got, err := st.Alerts(ctx, "c")
	if err != nil || len(got) != 1 || got[0].ID != "old" || got[0].Diagnosis != nil || got[0].Comment != nil || got[0].Notified != 2 {
		t.Errorf("alerts: %+v %v", got, err)
	}
}

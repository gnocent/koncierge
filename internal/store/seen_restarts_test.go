package store

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"koncierge/internal/clock"
)

func TestSeenRestartPutListDeletePurge(t *testing.T) {
	ctx := context.Background()
	clk := clock.NewManual(time.UnixMilli(1000))
	st, err := Open(ctx, t.TempDir(), clk)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.PutSeenRestart(ctx, SeenRestart{Cluster: "c", Broker: 1, Down: 2000, State: "down"}); err != nil {
		t.Fatal(err)
	}
	if err := st.PutSeenRestart(ctx, SeenRestart{Cluster: "c", Broker: 1, Down: 2000, Back: 3000, State: "checked", Checks: json.RawMessage(`{"a":1}`)}); err != nil {
		t.Fatal(err)
	}
	got, err := st.SeenRestarts(ctx, "c", 0, 0)
	if err != nil || len(got) != 1 || got[0].State != "checked" || got[0].Back != 3000 || string(got[0].Checks) != `{"a":1}` {
		t.Fatalf("%+v %v", got, err)
	}
	if got, _ := st.SeenRestarts(ctx, "c", 3001, 0); len(got) != 0 {
		t.Errorf("returned before the period: %+v", got)
	}
	if got, _ := st.SeenRestarts(ctx, "other", 0, 0); len(got) != 0 {
		t.Errorf("other cluster: %+v", got)
	}
	clk.Advance(400 * 24 * time.Hour)
	if err := st.PutSeenRestart(ctx, SeenRestart{Cluster: "c", Broker: 2, Down: clk.Now().UnixMilli(), State: "down"}); err != nil {
		t.Fatal(err)
	}
	if got, _ := st.SeenRestarts(ctx, "c", 0, 0); len(got) != 1 || got[0].Broker != 2 {
		t.Fatalf("not purged: %+v", got)
	}
	if err := st.DeleteSeenRestart(ctx, "c", 2, clk.Now().UnixMilli()); err != nil {
		t.Fatal(err)
	}
	if got, _ := st.SeenRestarts(ctx, "c", 0, 0); len(got) != 0 {
		t.Fatalf("not deleted: %+v", got)
	}
}

func TestOperationAroundIsKeptOnceAndNeverServed(t *testing.T) {
	ctx := context.Background()
	st := openOps(t)
	mk := func(start int64) int64 {
		id, err := st.AddOperation(ctx, Operation{Cluster: "c", Kind: OperationRollingRestart, Scope: []byte(`{}`), Unit: "broker", Parallel: 1, Start: start, End: start + 100, Author: "a"}, nil)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	done, cancelled, programmed := mk(1000), mk(2000), mk(3000)
	st.StartOperation(ctx, done, 1001, nil)
	st.EndOperation(ctx, done, 1050, OperationEndedByPerson, "a", nil)
	st.EndOperation(ctx, cancelled, 2001, OperationEndedByCancelled, "a", nil)
	_ = programmed
	list, err := st.OperationsWithoutAround(ctx, 0)
	if err != nil || len(list) != 1 || list[0].ID != done {
		t.Fatalf("%+v %v", list, err)
	}
	if got, _ := st.OperationsWithoutAround(ctx, 1051); len(got) != 0 {
		t.Errorf("ended before the limit: %+v", got)
	}
	if err := st.SetAround(ctx, done, json.RawMessage(`{"x":1}`)); err != nil {
		t.Fatal(err)
	}
	st.SetAround(ctx, done, json.RawMessage(`{"x":2}`))
	o, _ := st.Operation(ctx, "c", done)
	if string(o.Around) != `{"x":1}` {
		t.Errorf("around %s", o.Around)
	}
	if b, _ := json.Marshal(o); json.Valid(b) && string(b) != "" && strings.Contains(string(b), "around") {
		t.Errorf("around in the JSON: %s", b)
	}
	if got, _ := st.OperationsWithoutAround(ctx, 0); len(got) != 0 {
		t.Errorf("still listed: %+v", got)
	}
}

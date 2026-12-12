package store

import (
	"context"
	"testing"
)

// The names put back are kept alone: a later update of the line does not erase them, and the line reads them again.
func TestConnectLogRenderedIsKeptAndSurvivesAnUpdate(t *testing.T) {
	ctx := context.Background()
	st, _ := open(t)
	id, err := st.TakeConnectLog(ctx, logLine("io.debezium"))
	if err != nil {
		t.Fatal(err)
	}
	if err := st.ConnectLogRendered(ctx, id, `["a","b"]`); err != nil {
		t.Fatal(err)
	}
	l, err := st.ConnectLogByID(ctx, id)
	if err != nil || l.Rendered != `["a","b"]` {
		t.Fatalf("%+v %v", l, err)
	}
	l.State, l.Rendered = ConnectLogRunning, ""
	if err := st.UpdateConnectLog(ctx, l); err != nil {
		t.Fatal(err)
	}
	if l, err = st.ConnectLogByID(ctx, id); err != nil || l.Rendered != `["a","b"]` || l.State != ConnectLogRunning {
		t.Fatalf("%+v %v", l, err)
	}
	if err := st.ConnectLogRendered(ctx, id+99, `[]`); err == nil {
		t.Error("an unknown line is written")
	}
}

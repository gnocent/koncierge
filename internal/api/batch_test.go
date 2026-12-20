package api

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"koncierge/internal/auth"
)

// Writes know their batch and source: the context given to Call reaches the
// handler, and a request without one is a batch of the interface.
func TestCallBatch(t *testing.T) {
	e := localEnv(t)
	e.srv.Handle("GET /api/v1/batch", Reader, func(w http.ResponseWriter, r *http.Request) {
		b, s := BatchOf(r)
		WriteJSON(w, http.StatusOK, map[string]string{"batch": b, "source": s})
	})
	bob := auth.User{Name: "bob", Role: auth.RoleReader}
	ask := func(ctx context.Context) map[string]string {
		_, body, err := e.srv.Call(ctx, bob, "GET", "/api/v1/batch", nil)
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]string
		if err := json.Unmarshal(body, &m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	chat := WithBatch(context.Background(), NewBatchID(), "assistant")
	a, b := ask(chat), ask(chat)
	if a["batch"] == "" || a["batch"] != b["batch"] || a["source"] != "assistant" {
		t.Errorf("same chat context: %v %v", a, b)
	}
	m1 := ask(WithBatch(context.Background(), NewBatchID(), "mcp"))
	m2 := ask(WithBatch(context.Background(), NewBatchID(), "mcp"))
	if m1["batch"] == m2["batch"] || m1["source"] != "mcp" {
		t.Errorf("two mcp calls: %v %v", m1, m2)
	}
	if u := ask(context.Background()); u["source"] != "ui" || u["batch"] == "" {
		t.Errorf("no context: %v", u)
	}
}

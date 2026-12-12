package api

import (
	"encoding/json"
	"testing"

	"koncierge/internal/auth"
)

func TestMessageEntryHidden(t *testing.T) {
	d := json.RawMessage(`{"clusters":["a","b"],"recipients":["x@example"]}`)
	reader := auth.User{Name: "r", Role: auth.RoleOperator, Clusters: map[string]auth.Role{"b": auth.RoleReader}}
	if !messageEntryHidden(reader, "someone", "alert.message", d) {
		t.Error("an operator who only reads b reads the entry")
	}
	if messageEntryHidden(auth.User{Name: "o", Role: auth.RoleOperator}, "someone", "alert.message", d) {
		t.Error("an operator of both does not")
	}
	super := reader
	super.Super = true
	if messageEntryHidden(super, "someone", "alert.message", d) {
		t.Error("a super administrator reads all")
	}
	if messageEntryHidden(reader, "someone", "user.add", d) {
		t.Error("only the entries of messages are held")
	}
}

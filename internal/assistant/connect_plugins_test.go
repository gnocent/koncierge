package assistant

import (
	"context"
	"encoding/json"
	"testing"

	"koncierge/internal/auth"
)

// The tool of the plugins keeps the right of the route: an operator is answered, a reader gets nothing.
func TestTheConnectPluginsToolIsForTheOperatorsOnly(t *testing.T) {
	b := ecoBench(t)
	got, err := b.try("connect_plugins", `{}`)
	if err != nil {
		t.Fatal(err)
	}
	if cs, _ := got["connects"].([]any); len(cs) != 1 {
		t.Errorf("an operator: %v", got)
	}
	reader := auth.User{Name: "bob", Role: auth.RoleReader}
	out, err := b.cat.Run(context.Background(), b.env(reader), "connect_plugins", json.RawMessage(`{}`))
	if err == nil {
		t.Errorf("a reader got %s", out)
	}
}

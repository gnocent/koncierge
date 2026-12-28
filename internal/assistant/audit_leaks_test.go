package assistant

import (
	"context"
	"strconv"
	"strings"
	"testing"

	"koncierge/internal/auth"
)

// With normal: true the tool gives no address, even as the target of a connection, and refuses to say anything of the
// changes, which it does not read.
func TestAuditToolNormalAddressesAndChanges(t *testing.T) {
	b := newBenchAccounts(t, `auth: {mode: local, super_admins: [sup]}
clusters:
  - {id: aa, sim: small}
  - {id: bb, sim: small}
  - {id: cc, sim: small}
`)
	b.collect(4)
	ctx := context.Background()
	b.addLocal("dflt", auth.RoleOperator, nil)
	if err := b.st.Audit(ctx, "mallory", "login.failure", "10.9.9.9", nil); err != nil {
		t.Fatal(err)
	}
	srv := b.mcpServer(true)
	for i, c := range []struct {
		args  string
		fails bool
	}{{`{"normal":true}`, false}, {`{"normal":true,"nature":"changes"}`, true}, {`{"normal":true,"actor":"unknown"}`, true}} {
		token, _, err := b.svc.CreateToken(ctx, "dflt", "leak"+strconv.Itoa(i))
		if err != nil {
			t.Fatal(err)
		}
		_, answer := post(t, srv, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"audit","arguments":`+c.args+`}}`,
			map[string]string{"Authorization": "Bearer " + token, "MCP-Protocol-Version": "2025-06-18"})
		a := decode(t, answer)
		if len(a.Result.Content) == 0 || a.Result.IsError != c.fails {
			t.Fatalf("%s: %s", c.args, answer)
		}
		if text := a.Result.Content[0].Text; strings.Contains(text, "10.9.9.9") || (!c.fails && !strings.Contains(text, "login.failure")) {
			t.Errorf("%s: %s", c.args, text)
		}
	}
}

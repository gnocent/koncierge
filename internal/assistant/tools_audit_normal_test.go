package assistant

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"koncierge/internal/auth"
)

// The tool of the journal with normal: true says what the screen Audit says (the accounts, their usual hours, the unusual
// moment), without the address of a connection nor the columns of the drawing, and nothing that the rights of the account hide.
func TestAuditToolNormal(t *testing.T) {
	b := newBenchAccounts(t, `auth: {mode: local, super_admins: [sup]}
clusters:
  - {id: aa, sim: small}
  - {id: bb, sim: small}
  - {id: cc, sim: small}
`)
	b.collect(4)
	ctx := context.Background()
	b.addLocal("lena", auth.RoleReader, nil)
	b.addLocal("ops", auth.RoleNone, map[string]string{"bb": "operator"})
	b.addLocal("dflt", auth.RoleOperator, map[string]string{"aa": "reader", "cc": "none"})
	b.addLocal("sup", auth.RoleNone, nil)
	today := b.clk.Now().Truncate(24*time.Hour).AddDate(0, 0, 30)
	for d := today.AddDate(0, 0, -20); d.Before(today); d = d.AddDate(0, 0, 1) {
		b.clk.Set(d.Add(9 * time.Hour))
		b.st.Audit(ctx, "vera-bb", "action.topic.config", "bb/orders", nil)
	}
	write := func(at time.Duration, actor, action, target string, details map[string]any) {
		b.clk.Set(today.Add(at))
		if err := b.st.Audit(ctx, actor, action, target, details); err != nil {
			t.Fatal(err)
		}
	}
	write(time.Hour, "zed-aa", "action.topic.delete", "aa/secret-aa", map[string]any{"state": "done"})
	write(2*time.Hour, "vera-bb", "action.topic.delete", "bb/orders", map[string]any{"state": "done"})
	write(3*time.Hour, "yan-cc", "action.topic.delete", "cc/secret-cc", map[string]any{"state": "done"})
	for i := range 3 {
		write(4*time.Hour+time.Duration(i)*time.Minute, "mallory", "login.failure", "", map[string]any{"ip": "10.9.9.9"})
	}
	write(4*time.Hour+5*time.Minute, "mallory", "login", "", map[string]any{"ip": "10.9.9.9"})
	write(4*time.Hour+6*time.Minute, "mallory", "user.role", "bob", map[string]any{"role": "none", "clusters": map[string]any{"cc": "operator", "bb": "operator"},
		"before": map[string]any{"role": "none", "clusters": map[string]any{"cc": "reader"}}})
	b.clk.Set(today.Add(5 * time.Hour))
	srv := b.mcpServer(true)
	run := func(user, args string) (string, bool) {
		t.Helper()
		token, _, err := b.svc.CreateToken(ctx, user, "normal-"+user+args)
		if err != nil {
			t.Fatal(err)
		}
		_, body := post(t, srv, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"audit","arguments":`+args+`}}`,
			map[string]string{"Authorization": "Bearer " + token, "MCP-Protocol-Version": "2025-06-18"})
		a := decode(t, body)
		if len(a.Result.Content) == 0 {
			t.Fatalf("%s: %s", user, body)
		}
		text := a.Result.Content[0].Text
		if len(text) > MaxResult {
			t.Errorf("%s: %d bytes", user, len(text))
		}
		if strings.Contains(text, "10.9.9.9") || strings.Contains(text, `"cells"`) {
			t.Errorf("%s reads an address or the columns: %s", user, text)
		}
		return text, a.Result.IsError
	}
	for _, c := range []struct {
		user, args   string
		fails        bool
		want, hidden []string
	}{
		{user: "lena", args: `{"normal":true,"since":"-30h"}`, fails: true, hidden: []string{"secret-aa", "vera-bb", "yan-cc", "mallory"}},
		{user: "lena", args: `{"normal":true,"actor":"me","since":"-30h"}`, hidden: []string{"secret-aa", "vera-bb", "zed-aa", "yan-cc", "mallory"}},
		{user: "ops", args: `{"normal":true,"since":"-30h"}`, want: []string{"vera-bb", `"usual_hours"`, `"scope":"clusters"`},
			hidden: []string{"zed-aa", "secret-aa", "yan-cc", "secret-cc", "mallory", `"cc"`, `"aa"`}},
		{user: "dflt", args: `{"normal":true,"since":"-30h"}`, want: []string{"vera-bb", "mallory", `"moment"`, `"scope":"part"`},
			hidden: []string{"zed-aa", "secret-aa", "yan-cc", "secret-cc", `"cc"`}},
		{user: "dflt", args: `{"normal":true,"by":"cluster","since":"-30h"}`, want: []string{`"key":"bb"`}, hidden: []string{"zed-aa", "secret-aa", "yan-cc", "secret-cc", `"cc"`, `"aa"`}},
		// Over MCP, the account of a super administrator is only what its roles make it.
		{user: "sup", args: `{"normal":true,"since":"-30h"}`, fails: true, hidden: []string{"zed-aa", "vera-bb", "yan-cc", "mallory"}},
	} {
		text, failed := run(c.user, c.args)
		if failed != c.fails {
			t.Errorf("%s %s: error %v: %s", c.user, c.args, failed, text)
		}
		for _, w := range c.want {
			if !strings.Contains(text, w) {
				t.Errorf("%s %s: no %s in %s", c.user, c.args, w, text)
			}
		}
		for _, h := range c.hidden {
			if strings.Contains(text, h) {
				t.Errorf("%s %s reads %s: %s", c.user, c.args, h, text)
			}
		}
	}
	// A crowd of accounts stays within the bound and says what was left out.
	for i := range 60 {
		for j := range 5 {
			write(4*time.Hour+time.Duration(i*10+j)*time.Second, "account-with-a-rather-long-name-"+string(rune('a'+i%26))+string(rune('a'+i/26)), "action.topic.config", "bb/a-rather-long-topic-name-for-the-bound", nil)
		}
	}
	b.clk.Set(today.Add(5 * time.Hour))
	text, _ := run("dflt", `{"normal":true,"since":"-30h","limit":40}`)
	var ans struct {
		Rows []any  `json:"rows"`
		Cut  string `json:"cut"`
	}
	if err := json.Unmarshal([]byte(text), &ans); err != nil || len(ans.Rows) == 0 || ans.Cut == "" {
		t.Errorf("crowd: %d rows, cut %q, %v", len(ans.Rows), ans.Cut, err)
	}
}

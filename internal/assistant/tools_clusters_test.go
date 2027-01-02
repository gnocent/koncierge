package assistant

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"koncierge/internal/auth"
	"koncierge/internal/config"
	"koncierge/internal/store"
)

type clusterBench struct {
	*bench
	secrets  string
	restarts int
}

func newClusterBench(t *testing.T) *clusterBench {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	secrets := filepath.Join(t.TempDir(), "secrets")
	if err := os.Mkdir(secrets, 0o700); err != nil {
		t.Fatal(err)
	}
	cb := &clusterBench{bench: b, secrets: secrets}
	b.srv.SetSettingsBase("server:\n  listen: 127.0.0.1:0\n  secrets_dir: "+secrets+"\nauth:\n  mode: none\n", 0, false)
	cfg := &config.Config{}
	cfg.Server.SecretsDir = secrets
	b.srv.SetBootstrap(cfg, false)
	b.srv.SetRestart(func() { cb.restarts++ })
	if _, err := b.st.SaveSetting(context.Background(), store.SettingWrite{YAML: "clusters:\n  - id: demo\n    sim: small\n", Actor: "root", Source: store.SettingUI}); err != nil {
		t.Fatal(err)
	}
	return cb
}

var rootUser = auth.User{Name: "root", Role: auth.RoleOperator, Super: true}

func (b *clusterBench) as(u auth.User, tool, args string) (map[string]any, error) {
	out, err := b.cat.Run(context.Background(), b.env(u), tool, json.RawMessage(args))
	if err != nil {
		return nil, err
	}
	var m map[string]any
	json.Unmarshal(out, &m) // a list (the lines of the addresses) leaves m nil
	if m == nil {
		m = map[string]any{"raw": string(out)}
	}
	return m, nil
}

func (b *clusterBench) versions() int {
	l, err := b.st.SettingVersions(context.Background(), 100, 0)
	if err != nil {
		b.t.Fatal(err)
	}
	return len(l)
}

func TestCheckClusterTool(t *testing.T) {
	b := newClusterBench(t)
	out, err := b.as(rootUser, "check_cluster", `{"step":"addresses","cluster":{"name":"x","bootstrap":["127.0.0.1:1"]}}`)
	if err != nil {
		t.Fatal(err)
	}
	if raw, _ := out["raw"].(string); !strings.Contains(raw, `"address":"127.0.0.1:1"`) || !strings.Contains(raw, `"state":"refused"`) {
		t.Errorf("no line for the address: %v", out)
	}
	// A secret sent to a new address: the tool never takes the password.
	pw := filepath.Join(b.secrets, "new.pw")
	os.WriteFile(pw, []byte("s\n"), 0o600)
	out, err = b.as(rootUser, "check_cluster", `{"step":"security","cluster":{"name":"x","bootstrap":["127.0.0.1:1"],"sasl":{"mechanism":"PLAIN","username":"u","password_file":"`+pw+`"}}}`)
	if err != nil || out["error"] != "current_password_required" {
		t.Fatalf("%v %v", out, err)
	}
}

func TestAddClusterTool(t *testing.T) {
	b := newClusterBench(t)
	before := b.versions()
	// Without confirm: the summary and the announcement of the restart, nothing written.
	out, err := b.as(rootUser, "add_cluster", `{"cluster":{"name":"Second","sim":"small"}}`)
	if err != nil || out["added"] != false || out["id"] != "second" || out["restart_announced"] != true || b.versions() != before || b.restarts != 0 {
		t.Fatalf("without confirm: %v %v (%d versions, %d restarts)", out, err, b.versions(), b.restarts)
	}
	token, _ := out["confirm_token"].(string)
	if token == "" {
		t.Fatalf("no confirm_token: %v", out)
	}
	// Confirm without the token, or with the token of another cluster: refused, nothing written.
	for _, in := range []string{`{"cluster":{"name":"Second","sim":"small"},"confirm":true}`,
		`{"cluster":{"name":"Second","sim":"medium"},"confirm":true,"confirm_token":"` + token + `"}`} {
		if out, err := b.as(rootUser, "add_cluster", in); err == nil || !strings.Contains(err.Error(), "confirm_token") || out != nil {
			t.Fatalf("confirm without a valid token: %v %v", out, err)
		}
	}
	if b.versions() != before || b.restarts != 0 {
		t.Fatalf("written without a token: %d versions, %d restarts", b.versions(), b.restarts)
	}
	out, err = b.as(rootUser, "add_cluster", `{"cluster":{"name":"Second","sim":"small"},"confirm":true,"confirm_token":"`+token+`"}`)
	if err != nil || out["added"] != true || out["id"] != "second" {
		t.Fatalf("%v %v", out, err)
	}
	if b.versions() != before+1 || b.restarts != 1 {
		t.Errorf("%d versions (%d before), %d restarts", b.versions(), before, b.restarts)
	}

	// A new secret file: nothing is written, the link carries the cluster.
	pw := filepath.Join(b.secrets, "new.pw")
	os.WriteFile(pw, []byte("s\n"), 0o600)
	cluster := `{"name":"Third","bootstrap":["k:9092"],"sasl":{"mechanism":"PLAIN","username":"u","password_file":"` + pw + `"}}`
	before = b.versions()
	out, err = b.as(rootUser, "add_cluster", `{"cluster":`+cluster+`}`)
	if err != nil || out["added"] != false || out["needs_password"] != true || out["id"] != "third" {
		t.Fatalf("%v %v", out, err)
	}
	if b.versions() != before || b.restarts != 1 {
		t.Errorf("written: %d versions, %d restarts", b.versions(), b.restarts)
	}
	link, _ := out["link"].(string)
	_, enc, ok := strings.Cut(link, "/clusters/new#c=")
	raw, err := base64.RawURLEncoding.DecodeString(enc)
	if !ok || err != nil {
		t.Fatalf("link %q: %v", link, err)
	}
	var got, want any
	json.Unmarshal(raw, &got)
	json.Unmarshal([]byte(cluster), &want)
	if g, _ := json.Marshal(got); string(g) == "" || func() bool { w, _ := json.Marshal(want); return string(g) != string(w) }() {
		t.Errorf("decoded %s", raw)
	}
}

func TestClusterToolsRefuseOthers(t *testing.T) {
	b := newClusterBench(t)
	op := auth.User{Name: "op", Role: auth.RoleOperator}
	if _, err := b.as(op, "check_cluster", `{"step":"addresses","cluster":{"bootstrap":["k:1"]}}`); err == nil || !strings.Contains(err.Error(), "super administrator") {
		t.Errorf("check_cluster: %v", err)
	}
	// add_cluster: nothing is written, the answer is the link a super administrator opens.
	out, err := b.as(op, "add_cluster", `{"cluster":{"name":"z","sim":"small"}}`)
	link, _ := out["link"].(string)
	if err != nil || out["added"] != false || !strings.Contains(link, "/clusters/new#c=") || !strings.Contains(fmt.Sprint(out["note"]), "super administrator") {
		t.Errorf("add_cluster: %v %v", out, err)
	}
	if b.versions() != 1 {
		t.Errorf("%d versions", b.versions())
	}
}

// add_cluster writes: a platform access, which only reads, is not offered it, and the comments on the alerts do not have it.
func TestAddClusterToolWrites(t *testing.T) {
	b := newClusterBench(t)
	tool := b.cat.by["add_cluster"]
	if tool == nil || !tool.writes {
		t.Fatalf("add_cluster: %+v", tool)
	}
	if slices.Contains(b.cat.reading, tool) {
		t.Error("add_cluster is among the tools that only read")
	}
	if offered(tool, auth.User{Name: "p", Platform: "x"}) {
		t.Error("a platform access is offered add_cluster")
	}
}

// A secret written in the cluster is refused, for a super administrator as for the others, and never goes in a link.
func TestAddClusterToolRefusesInlineSecrets(t *testing.T) {
	b := newClusterBench(t)
	op := auth.User{Name: "op", Role: auth.RoleOperator}
	before := b.versions()
	for _, cluster := range []string{
		`{"name":"x","bootstrap":["k:9092"],"sasl":{"mechanism":"PLAIN","username":"u","password":"hunter2"}}`,
		`{"name":"x","bootstrap":["k:9092"],"schema_registry":{"urls":["http://r:8081"],"password":"hunter2"}}`,
		`{"name":"x","bootstrap":["k:9092"],"tls":{"enabled":true,"truststore_password":"hunter2"}}`,
	} {
		for _, u := range []auth.User{rootUser, op} {
			out, err := b.as(u, "add_cluster", `{"cluster":`+cluster+`,"confirm":true}`)
			if err == nil || !strings.Contains(err.Error(), "secret") || out != nil || strings.Contains(err.Error(), "hunter2") {
				t.Errorf("%s: %v %v", u.Name, out, err)
			}
		}
	}
	if b.versions() != before || b.restarts != 0 {
		t.Errorf("written: %d versions, %d restarts", b.versions(), b.restarts)
	}
}

// A shape that does not decode (bootstrap as a text) with a secret in it is refused: no link carries the password.
func TestAddClusterToolRefusesUndecodableShape(t *testing.T) {
	b := newClusterBench(t)
	op := auth.User{Name: "op", Role: auth.RoleOperator}
	for _, cluster := range []string{
		`{"name":"x","bootstrap":"k:9092","sasl":{"mechanism":"PLAIN","username":"u","password":"hunter2"}}`,
		`{"name":"x","bootstrap":"k:9092"}`,
	} {
		for _, u := range []auth.User{rootUser, op} {
			out, err := b.as(u, "add_cluster", `{"cluster":`+cluster+`}`)
			if err == nil || out != nil || strings.Contains(err.Error(), "hunter2") {
				t.Errorf("%s %s: %v %v", u.Name, cluster, out, err)
			}
		}
	}
}

// A refused call with a secret leaves no secret in the journal, at any depth.
func TestJournalArgsMasksSecrets(t *testing.T) {
	raw := json.RawMessage(`{"cluster":{"name":"x","sasl":{"mechanism":"PLAIN","password":"hunter2"},"tls":{"keystore_password":"hunter3"},"list":[{"token":"hunter4"}]},"confirm":true}`)
	_, details := auditEntry("mcp", "add_cluster", "", raw, errors.New("refused"))
	b, _ := json.Marshal(details)
	for _, s := range []string{"hunter2", "hunter3", "hunter4"} {
		if strings.Contains(string(b), s) {
			t.Errorf("the journal keeps %s: %s", s, b)
		}
	}
	if !strings.Contains(string(b), `"mechanism":"PLAIN"`) {
		t.Errorf("the rest is lost: %s", b)
	}
}

func TestCheckClusterCommands(t *testing.T) {
	b := newClusterBench(t)
	out, err := b.as(rootUser, "check_cluster", `{"step":"commands","cluster":{"name":"x","bootstrap":["k1:9092"],"sasl":{"mechanism":"SCRAM-SHA-256","username":"koncierge"}}}`)
	if err != nil {
		t.Fatal(err)
	}
	account, _ := out["account"].(map[string]any)
	conn, _ := out["connection"].(map[string]any)
	if c, _ := account["command"].(string); !strings.Contains(c, "kafka-configs.sh --bootstrap-server k1:9092") {
		t.Errorf("account: %v", out)
	}
	if c, _ := conn["command"].(string); !strings.Contains(c, "kafka-broker-api-versions.sh") {
		t.Errorf("connection: %v", out)
	}
}

// A key passed as the cluster is in neither the target of the entry of the journal nor the text of its error.
func TestJournalTargetAndErrorHideAKeyPassedAsTheCluster(t *testing.T) {
	key := "-----BEGIN PRIVATE KEY-----\nAAAA\n-----END PRIVATE KEY-----"
	raw := json.RawMessage(`{"cluster":"` + strings.ReplaceAll(key, "\n", `\n`) + `"}`)
	target, details := auditEntry("mcp", "accounts", key, raw, fmt.Errorf("unknown cluster %q, or the person has no role on it", key))
	b, _ := json.Marshal(details)
	if strings.Contains(target+string(b), "PRIVATE KEY") || target != keyHidden+"/accounts" {
		t.Errorf("target %q, details %s", target, b)
	}
	if target, _ := auditEntry("mcp", "accounts", "prod", raw[:0], nil); target != "prod/accounts" {
		t.Errorf("an ordinary cluster: %q", target)
	}
}

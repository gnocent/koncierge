package assistant

import (
	"bytes"
	"cmp"
	"context"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"math/big"
	"strings"
	"testing"
	"time"

	"koncierge/internal/auth"
)

// certificateAndKey makes, in memory, a client certificate and a private key, and gives a piece of the body of each that
// appears nowhere else.
func certificateAndKey(t *testing.T) (certPEM, certWitness, keyPEM, keyWitness string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tpl := &x509.Certificate{SerialNumber: big.NewInt(7), NotBefore: t0.Add(-time.Hour), NotAfter: t0.Add(time.Hour),
		Subject: pkix.Name{CommonName: "orders", OrganizationalUnit: []string{"Shop"}, Organization: []string{"Example"}}}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	certPEM = string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
	_, k, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	kd, err := x509.MarshalPKCS8PrivateKey(k)
	if err != nil {
		t.Fatal(err)
	}
	keyPEM = string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: kd}))
	piece := func(p string) string { return strings.Split(p, "\n")[1][:30] } // the first line of the body
	return certPEM, piece(certPEM), keyPEM, piece(keyPEM)
}

// Whatever the tool is given as a certificate, the journal, the traces and the text of an error keep nothing of it:
// a certificate, a key, and a call that fails before the route.
func TestTheJournalNeverKeepsACertificate(t *testing.T) {
	var logs bytes.Buffer
	b := newBenchLogged(t, `auth: {mode: local}
clusters:
  - {id: cert, sim: certificates}
  - {id: other, sim: small}
`, true, &logs)
	b.collect(4)
	ctx := context.Background()
	b.addLocal("ops", auth.RoleOperator, nil)
	token, _, err := b.svc.CreateToken(ctx, "ops", "claude")
	if err != nil {
		t.Fatal(err)
	}
	srv := b.mcpServer(true)
	bearer := map[string]string{"Authorization": "Bearer " + token, "MCP-Protocol-Version": "2025-06-18"}
	certPEM, certWitness, keyPEM, keyWitness := certificateAndKey(t)
	quote := func(s string) string { q, _ := json.Marshal(s); return string(q) }

	var texts []string
	for _, c := range []struct {
		name, args string
		fails      bool
		tool       string // accounts when empty
	}{
		{"a certificate", `{"cluster":"cert","certificate":` + quote(certPEM) + `}`, false, ""},
		{"a key", `{"cluster":"cert","certificate":` + quote(keyPEM) + `}`, true, ""},
		{"a key after a certificate", `{"cluster":"cert","certificate":` + quote(certPEM+keyPEM) + `}`, true, ""},
		{"no cluster named, two to choose from", `{"certificate":` + quote(certPEM) + `}`, true, ""},
		{"another case of the name of the argument", `{"cluster":"cert","Certificate":` + quote(keyPEM) + `}`, true, ""},
		{"a key in a list of certificates", `{"cluster":"cert","certificate":[` + quote(keyPEM) + `]}`, true, ""},
		{"the same argument of another tool", `{"cluster":"cert","certificate":` + quote(keyPEM) + `}`, true, "acls"},
		{"a key under another name", `{"cluster":"cert","account":` + quote(keyPEM) + `}`, true, ""},
		{"a key deeper", `{"cluster":"cert","filter":{"names":["x",` + quote(keyPEM) + `]}}`, true, ""},
		{"a body of a key, without its lines", `{"cluster":"cert","name":` + quote(strings.Join(strings.Split(strings.TrimSpace(keyPEM), "\n")[1:3], "")) + `}`, true, ""},
		// The errors of these arguments repeat the value that they refuse, and the link of the answer the text looked for.
		{"a key as a reason", `{"cluster":"cert","review":` + quote(keyPEM) + `}`, true, ""},
		{"a key as an origin", `{"cluster":"cert","origin":` + quote(keyPEM) + `}`, true, ""},
		{"a key as the cluster", `{"cluster":` + quote(keyPEM) + `}`, true, ""},
		{"a key in the text looked for, among words", `{"cluster":"cert","q":` + quote("the key is "+strings.Join(strings.Split(strings.TrimSpace(keyPEM), "\n")[1:3], "")) + `}`, true, ""},
		{"a key in the text looked for, between quotes", `{"cluster":"cert","q":` + quote(`{"key":"`+strings.Join(strings.Split(strings.TrimSpace(keyPEM), "\n")[1:3], "")+`"}`) + `}`, true, ""},
		{"a key as the name of an argument", `{"cluster":"cert",` + quote(keyPEM) + `:"x"}`, true, ""},
		{"a key as a name, deeper", `{"cluster":"cert","filter":{` + quote(keyPEM) + `:"x"}}`, true, ""},
		{"two words that are no key", `{"cluster":"cert","q":"private key"}`, false, ""},
	} {
		_, body := post(t, srv, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"`+cmp.Or(c.tool, "accounts")+`","arguments":`+c.args+`}}`, bearer)
		a := decode(t, body)
		if len(a.Result.Content) == 0 || a.Result.IsError != c.fails {
			t.Fatalf("%s: %s", c.name, body)
		}
		if c.fails && a.Result.Content[0].Text == "" {
			t.Errorf("%s: the refusal says nothing", c.name)
		}
		texts = append(texts, a.Result.Content[0].Text)
	}
	if !strings.Contains(texts[0], "CN=orders") {
		t.Errorf("the tool does not read the certificate: %s", texts[0])
	}

	entries, err := b.st.Audits(ctx, 50, 0)
	if err != nil {
		t.Fatal(err)
	}
	var journal []string
	sawArg := false
	for _, e := range entries {
		if e.Action != "assistant.tool" {
			continue
		}
		journal = append(journal, string(e.Details))
		sawArg = sawArg || strings.Contains(string(e.Details), "(certificate)")
	}
	if len(journal) != 18 || !sawArg {
		t.Errorf("journal: %d entries, the argument is not replaced: %v", len(journal), journal)
	}
	for where, text := range map[string]string{"the journal": strings.Join(journal, "\n"), "the traces": logs.String(), "the answers": strings.Join(texts[1:], "\n")} {
		for _, w := range []string{certWitness, keyWitness} {
			if strings.Contains(text, w) {
				t.Errorf("%s keeps a piece of what was pasted: %s", where, w)
			}
		}
	}
	if strings.Contains(strings.Join(texts[1:], "\n"), "PRIVATE KEY") {
		t.Errorf("an error repeats the text: %v", texts[1:])
	}
}

// The panel shows the arguments of a call, and the browser keeps them: a certificate, and the key that came with it, is not in them.
func TestThePanelNeverGetsACertificateBack(t *testing.T) {
	_, _, keyPEM, witness := certificateAndKey(t)
	quote := func(v any) string { q, _ := json.Marshal(v); return string(q) }
	for name, c := range map[string]struct{ args, want string }{
		"named certificate": {quote(map[string]string{"cluster": "cert", "Certificate": "kept out too", "certificate": keyPEM}),
			`{"Certificate":"(certificate)","certificate":"(certificate)","cluster":"cert"}`},
		"a key under another name": {quote(map[string]string{"cluster": "cert", "account": keyPEM}), `{"account":"(certificate)","cluster":"cert"}`},
		"a key deeper":             {quote(map[string]any{"cluster": "cert", "filter": map[string]any{"names": []any{"x", keyPEM}}}), `{"cluster":"cert","filter":{"names":["x","(certificate)"]}}`},
		"arguments encoded twice":  {quote(quote(map[string]string{"cluster": "cert", "certificate": keyPEM})), ""},
	} {
		b := newBench(t, "clusters:\n  - {id: cert, sim: certificates}\n")
		b.collect(4)
		fake := &fakeLLM{}
		fake.script = func(msgs []map[string]any) (int, string) {
			if msgs[len(msgs)-1]["role"] == "tool" {
				return 200, say("It was refused.")
			}
			return 200, callTool("c1", "accounts", c.args)
		}
		code, ans, raw := ask(t, b.chatServer(fake.serve(t)), `{"messages":[{"role":"user","content":"Is this certificate accepted?"}],"page":"/c/cert"}`)
		if code != 200 || len(ans.Steps) != 1 {
			t.Fatalf("%s: %d %s", name, code, raw)
		}
		if args := string(ans.Steps[0].Args); args != c.want {
			t.Errorf("%s: arguments shown: %s", name, args)
		}
		if strings.Contains(string(raw), witness) || strings.Contains(string(raw), "kept out too") {
			t.Errorf("%s: the answer repeats the key: %s", name, raw)
		}
	}
}

func TestTheMachinesOfAnAccessAreBounded(t *testing.T) {
	hosts := func(n int) []any {
		out := make([]any, n)
		for i := range out {
			out[i] = fmt.Sprintf("10.0.%d.%d", i/250, i%250)
		}
		return out
	}
	access := map[string]any{"read_hosts": hosts(270), "read_except": hosts(3), "write_hosts": hosts(maxHostsTold)}
	boundHosts(access)
	if n := len(access["read_hosts"].([]any)); n != maxHostsTold || access["read_hosts_more"] != 270-maxHostsTold {
		t.Errorf("%d machines told, %v more", n, access["read_hosts_more"])
	}
	if len(access["read_except"].([]any)) != 3 || access["read_except_more"] != nil || access["write_hosts_more"] != nil || access["write_except_more"] != nil {
		t.Errorf("%v", access)
	}
}

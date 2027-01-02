package api

import (
	"encoding/json"
	"net"
	"strings"
	"testing"

	"github.com/twmb/franz-go/pkg/kfake"

	"koncierge/internal/config"
)

func TestClusterCheck(t *testing.T) {
	e := newSettingsEnv(t)
	cfg := &config.Config{}
	cfg.Server.SecretsDir = e.secrets
	e.srv.SetBootstrap(cfg, false)
	const path = "/api/v1/clusters/check"

	t.Run("not a super administrator", func(t *testing.T) {
		op, csrf, _ := e.login("op", testPassword)
		// The guard of the super administrator answers 404, as for every route behind it.
		if rec := e.as(op, csrf, "POST", path, `{"step":"addresses","cluster":{"id":"x"}}`); rec.Code != 404 {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
	})
	t.Run("unknown step", func(t *testing.T) {
		if rec := e.root("POST", path, `{"step":"nope","cluster":{"id":"x"}}`); rec.Code != 400 {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
	})
	t.Run("addresses on a closed port", func(t *testing.T) {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		addr := l.Addr().String()
		l.Close()
		rec := e.root("POST", path, `{"step":"addresses","cluster":{"id":"x","bootstrap":["`+addr+`"]}}`)
		var lines []struct{ Address, State string }
		if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &lines) != nil || len(lines) != 1 || lines[0].State != "refused" {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
	})
	t.Run("security on kfake", func(t *testing.T) {
		fc, err := kfake.NewCluster(kfake.NumBrokers(2))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(fc.Close)
		addrs, _ := json.Marshal(fc.ListenAddrs())
		rec := e.root("POST", path, `{"step":"security","cluster":{"id":"x","bootstrap":`+string(addrs)+`}}`)
		var res struct {
			Connection struct{ State string }
			Brokers    []struct{ State string }
		}
		if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &res) != nil || res.Connection.State != "ok" || len(res.Brokers) != 2 {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
	})
	t.Run("security with a file out of the secrets folder", func(t *testing.T) {
		rec := e.root("POST", path, `{"step":"security","cluster":{"id":"x","bootstrap":["127.0.0.1:1"],"tls":{"enabled":true,"ca_file":"/etc/hostname"}}}`)
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"outside_secrets_dir"`) || !strings.Contains(rec.Body.String(), e.secrets) {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
	})
}

func TestClusterCheckAsksTheCurrentPasswordForASecret(t *testing.T) {
	e := newSettingsEnv(t)
	cfg := &config.Config{}
	cfg.Server.SecretsDir = e.secrets
	e.srv.SetBootstrap(cfg, false)
	const path = "/api/v1/clusters/check"
	sasl := `"cluster":{"id":"x","bootstrap":["127.0.0.1:1"],"sasl":{"mechanism":"PLAIN","username":"u","password_file":"` + e.secrets + `/b.pw"}}`
	code := func(rec interface{ String() string }) string {
		var p struct{ Code string }
		_ = json.Unmarshal([]byte(rec.String()), &p)
		return p.Code
	}
	t.Run("a file of a secret without the password", func(t *testing.T) {
		rec := e.root("POST", path, `{"step":"security",`+sasl+`}`)
		if rec.Code != 422 || code(rec.Body) != "current_password_required" {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
	})
	t.Run("a wrong password", func(t *testing.T) {
		rec := e.root("POST", path, `{"step":"security","current_password":"nope",`+sasl+`}`)
		if rec.Code != 403 || code(rec.Body) != "current_password_invalid" {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
	})
	t.Run("the right password", func(t *testing.T) {
		rec := e.root("POST", path, `{"step":"security","current_password":"`+testPassword+`",`+sasl+`}`)
		if rec.Code != 200 {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
	})
	t.Run("no secret, no password", func(t *testing.T) {
		rec := e.root("POST", path, `{"step":"security","cluster":{"id":"x","bootstrap":["127.0.0.1:1"]}}`)
		if rec.Code != 200 {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
	})
	t.Run("the addresses never ask", func(t *testing.T) {
		rec := e.root("POST", path, `{"step":"addresses",`+sasl+`}`)
		if rec.Code != 200 {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
	})
}

// TestClusterCheckCommandsOpenNoFileAndGiveNoSecret: the step commands needs no current password even where a secret would go
// to a new address, opens no file, and the password of the request is not in the answer.
func TestClusterCheckCommandsOpenNoFileAndGiveNoSecret(t *testing.T) {
	e := newSettingsEnv(t)
	cfg := &config.Config{}
	cfg.Server.SecretsDir = e.secrets
	e.srv.SetBootstrap(cfg, false)
	const path = "/api/v1/clusters/check"
	body := `{"step":"commands","cluster":{"id":"x","bootstrap":["127.0.0.1:1"],"sasl":{"mechanism":"SCRAM-SHA-512","username":"koncierge","password":"s3cr3t-inline","password_file":"/etc/hostname"},"tls":{"enabled":true,"ca_file":"/etc/hostname"}}}`
	rec := e.root("POST", path, body)
	var res struct {
		Account    struct{ File, Command string }
		Connection struct{ Prepare, File, Command string }
	}
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &res) != nil {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if res.Account.File != "SCRAM-SHA-512=iterations=8192,password=<password>" || !strings.Contains(res.Connection.File, "security.protocol=SASL_SSL") ||
		!strings.Contains(res.Connection.File, "ssl.truststore.location=/etc/hostname") || res.Connection.Command == "" {
		t.Errorf("%s", rec.Body)
	}
	if strings.Contains(rec.Body.String(), "s3cr3t") {
		t.Errorf("the password is in the answer: %s", rec.Body)
	}
	if rec := e.root("POST", path, `{"step":"commands","cluster":{"id":"x","sasl":{"mechanism":"OAUTHBEARER","username":"u"}}}`); rec.Code != 400 || !strings.Contains(rec.Body.String(), "sasl.mechanism") {
		t.Errorf("an unknown mechanism: %d %s", rec.Code, rec.Body)
	}
}

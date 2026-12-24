package connect

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"

	"koncierge/internal/config"
)

// The second barrier: a secret of the configuration is hidden in every text of its connector, in a sentence whose form
// says nothing of it, and as it may be written there.
func TestAKnownSecretIsHiddenWhateverItsForm(t *testing.T) {
	for name, c := range map[string]struct{ key, value, secret string }{
		"a sensitive name":        {"db.password", "Zq7wKVb8", "Zq7wKVb8"},
		"spaces and signs":        {"db.password", `Zq7w "Kx" /&+Vb8n`, `Zq7w "Kx" /&+Vb8n`},
		"encoded in its address":  {"es.url", "https://admin:Zq7w%40Kx%2FVb@es:9200", "Zq7w@Kx/Vb"},
		"the last of a list":      {"es.url", "https://es1,https://admin:Zq7wKVb8@es2:9200", "Zq7wKVb8"},
		"the first of a list":     {"es.url", "https://admin:Zq7wKVb8@es2:9200,https://u:Autre-9@es3", "Zq7wKVb8"},
		"a parameter":             {"db.url", "jdbc:postgresql://db/x?user=u&password=Zq7wKVb8&ssl=true", "Zq7wKVb8"},
		"inside a JAAS":           {"sasl.jaas.config", `x.PlainLoginModule required username="u" password="Zq7wKVb8";`, "Zq7wKVb8"},
		"inside a JSON":           {"gcp.credentials.json", `{"type":"x","private_key":"Zq7wKVb8\nMx3cLp9d"}`, "Zq7wKVb8\nMx3cLp9d"},
		"inside a JSON, no name":  {"settings", `{"type":"x","client_secret":"Zq7wKVb8"}`, "Zq7wKVb8"},
		"an account":              {"basic.auth.user.info", "u:Zq7wKVb8", "Zq7wKVb8"},
		"after a scheme":          {"http.headers.authorization", "Bearer Zq7wKVb8", "Zq7wKVb8"},
		"an account in Base64":    {"http.headers.authorization", "Basic " + base64.StdEncoding.EncodeToString([]byte("u:Zq7wKVb8")), "Zq7wKVb8"},
		"a header in a parameter": {"headers", "X-A:1|Authorization:Basic " + base64.StdEncoding.EncodeToString([]byte("u:Zq7wKVb8")), "Zq7wKVb8"},
	} {
		_, secrets := MaskConfig(map[string]string{c.key: c.value, "topics": "orders"})
		quoted, _ := json.Marshal(c.secret)
		for _, written := range []string{c.secret, url.QueryEscape(c.secret), url.PathEscape(c.secret), lowerEscapes(url.QueryEscape(c.secret)), encoded(c.secret), strings.Trim(string(quoted), `"`)} {
			text := "the server said that " + written + " is wrong"
			if got := hideIn(text, secrets); got != "the server said that "+Masked+" is wrong" {
				t.Errorf("%s: %q gives %q", name, text, got)
			}
		}
		for _, user := range []string{"", "a", "ab", "abc", "compte"} {
			for _, coding := range []*base64.Encoding{base64.StdEncoding, base64.RawURLEncoding} {
				text := "sent " + coding.EncodeToString([]byte(user+":"+c.secret)) + " to it"
				got := hideIn(text, secrets)
				word := strings.TrimSuffix(strings.TrimPrefix(got, "sent "), " to it")
				before, after, ok := strings.Cut(word, Masked)
				if !ok || len(before) > len(user)*4/3+4 || len(after) > 4 {
					t.Errorf("%s: %q gives %q", name, text, got)
				}
			}
		}
	}
}

func lowerEscapes(s string) string {
	return regexp.MustCompile(`%[0-9A-F]{2}`).ReplaceAllStringFunc(s, strings.ToLower)
}

// What Connect answers to any request about a connector is cleaned of the secrets of its configuration, which the
// client has read.
func TestNoAnswerAboutAConnectorHoldsItsSecrets(t *testing.T) {
	const secret = "Zq7wKVb8"
	broken := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		config := `{"connector.class":"x.Sink","db.password":"` + secret + `","name":"a"}`
		status := `{"name":"a","type":"sink","connector":{"state":"FAILED","worker_id":"w","trace":"wrong ` + secret + `"},"tasks":[{"id":0,"state":"FAILED","worker_id":"w","trace":"wrong ` + secret + `"}]}`
		switch {
		case broken:
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"error_code":500,"message":"cannot do it with ` + secret + ` for now"}`))
		case strings.HasSuffix(r.URL.Path, "/validate"):
			_, _ = w.Write([]byte(`{"configs":[{"definition":{"name":"db.password","type":"PASSWORD"},"value":{"value":"[hidden]","errors":["` + secret + ` is short"]}}]}`))
		case strings.HasSuffix(r.URL.Path, "/status"):
			_, _ = w.Write([]byte(status))
		case strings.HasSuffix(r.URL.Path, "/config"):
			_, _ = w.Write([]byte(config))
		case r.URL.Path == "/connectors":
			_, _ = w.Write([]byte(`{"a":{"status":` + status + `,"info":{"name":"a","type":"sink","config":` + config + `}}}`))
		default:
			_, _ = w.Write([]byte(`{"name":"a","type":"sink","config":` + config + `}`))
		}
	}))
	defer srv.Close()
	c, err := New(config.Connect{Name: "main", URLs: []string{srv.URL}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	one, err := c.Connector(ctx, "a")
	if err != nil {
		t.Fatal(err)
	}
	list, err := c.Connectors(ctx)
	if err != nil {
		t.Fatal(err)
	}
	val, err := c.Validate(ctx, "a", map[string]string{"connector.class": "x.Sink", "db.password": secret})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal([]any{one, list, val})
	if strings.Contains(string(raw), secret) || strings.Count(string(raw), "wrong "+Masked) != 4 || !strings.Contains(string(raw), Masked+" is short") {
		t.Errorf("read: %s", raw)
	}
	broken = true
	for what, do := range map[string]func() error{
		"read":         func() error { _, err := c.Connector(ctx, "a"); return err },
		"topics":       func() error { _, err := c.Topics(ctx, "a"); return err },
		"digest":       func() error { _, err := c.ConfigDigest(ctx, "a"); return err },
		"revise":       func() error { _, err := c.Revise(ctx, "a", nil); return err },
		"put":          func() error { return c.PutConfig(ctx, "a", nil) },
		"pause":        func() error { return c.Pause(ctx, "a") },
		"resume":       func() error { return c.Resume(ctx, "a") },
		"stop":         func() error { return c.Stop(ctx, "a") },
		"restart":      func() error { return c.Restart(ctx, "a", true, true) },
		"restart task": func() error { return c.RestartTask(ctx, "a", 0) },
		"offsets":      func() error { _, err := c.SourceOffsets(ctx, "a"); return err },
		"alter":        func() error { _, err := c.AlterOffsets(ctx, "a", nil); return err },
		"reset":        func() error { _, err := c.ResetOffsets(ctx, "a"); return err },
		"delete":       func() error { return c.Delete(ctx, "a") },
	} {
		if err := do(); err == nil || strings.Contains(err.Error(), secret) || !strings.Contains(err.Error(), "with "+Masked+" for now") {
			t.Errorf("%s: %v", what, err)
		}
	}
}

// A password that is a common word hides itself, not the trace: the names of the classes stay, and what tells the cause.
func TestAPasswordThatIsAWordLeavesTheTrace(t *testing.T) {
	_, secrets := MaskConfig(map[string]string{"db.password": "kafka", "x.token.enabled": "true", "value.converter.basic.auth.credentials.source": "USER_INFO",
		"sasl.oauthbearer.token.endpoint.url": "https://idp.shop/token", "a.password": "false", "b.password": "null", "es.url": "https://u:connect@es1"})
	for text, want := range map[string]string{
		"org.apache.kafka.connect.errors.ConnectException: true, false and null":             "",
		"\tat org.apache.kafka.connect.runtime.WorkerSinkTask.poll(WorkerSinkTask.java:635)": "",
		"USER_INFO is read, https://idp.shop/token is not":                                   "",
		"kafkaesque reconnection":                                      "",
		"login refused with kafka":                                     "login refused with " + Masked,
		"login refused with 'kafka'.":                                  "login refused with '" + Masked + "'.",
		"kafka: refused. connect, too":                                 Masked + ": refused. " + Masked + ", too",
		"sent " + base64.StdEncoding.EncodeToString([]byte("u:kafka")): "sent dTp" + Masked + "Q==",
	} {
		if want == "" {
			want = text
		}
		if got := hideIn(text, secrets); got != want {
			t.Errorf("%q gives %q, want %q", text, got, want)
		}
	}
}

// The secret that a new one replaced is still in the trace of a task that failed with it, and the one that was just
// sent may be in the next answer.
func TestAReplacedSecretIsStillHidden(t *testing.T) {
	const old, sent, third = "Zq7wKVb8", "Mx3cLp9d", "Rt5yGh2j"
	held, says := old, ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		config := `{"connector.class":"x.Sink","db.password":"` + held + `","name":"a","value.converter.basic.auth.credentials.source":"USER_INFO"}`
		switch {
		case says != "" && r.Method != http.MethodGet && !strings.HasSuffix(r.URL.Path, "/validate"):
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"error_code":500,"message":"` + says + `"}`))
		case strings.HasSuffix(r.URL.Path, "/validate"):
			_, _ = w.Write([]byte(`{"configs":[]}`))
		case strings.HasSuffix(r.URL.Path, "/status"):
			_, _ = w.Write([]byte(`{"name":"a","type":"sink","connector":{"state":"RUNNING"},"tasks":[{"id":0,"state":"FAILED","trace":"refused with ` + old + ` or ` + sent + ` by USER_INFO"}]}`))
		case strings.HasSuffix(r.URL.Path, "/config"):
			_, _ = w.Write([]byte(config))
		default:
			_, _ = w.Write([]byte(`{"name":"a","type":"sink","config":` + config + `}`))
		}
	}))
	defer srv.Close()
	c, err := New(config.Connect{Name: "main", URLs: []string{srv.URL}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	// The names of the write are more than those of a reading: every setting that is shown masked.
	const source = "value.converter.basic.auth.credentials.source"
	if err := c.Create(ctx, "a", map[string]string{"connector.class": "x.Sink", "db.password": old, source: "USER_INFO"}, "db.password", source); err != nil {
		t.Fatal(err)
	}
	says = "cannot stop with " + old
	if err := c.Stop(ctx, "a"); err == nil || strings.Contains(err.Error(), old) {
		t.Errorf("after the creation: %v", err)
	}
	says = ""
	if err := c.PutConfig(ctx, "a", map[string]string{"connector.class": "x.Sink", "name": "a", "db.password": sent, source: "USER_INFO"}, "db.password", source); err != nil {
		t.Fatal(err)
	}
	says = "cannot stop with " + old + " or " + sent
	if err := c.Stop(ctx, "a"); err == nil || strings.Contains(err.Error(), old) || strings.Contains(err.Error(), sent) {
		t.Errorf("after the change: %v", err)
	}
	// Read with the new one, twice; and by a reading that began before the change.
	for _, held = range []string{sent, sent, old, sent} {
		one, err := c.Connector(ctx, "a")
		if err != nil {
			t.Fatal(err)
		}
		if got := one.Tasks[0].Trace; got != "refused with "+Masked+" or "+Masked+" by USER_INFO" {
			t.Errorf("read with %s: %s", held, got)
		}
	}
	// One change more, and the first is forgotten: what is kept is bounded.
	held = third
	for range 2 {
		if _, err := c.Connector(ctx, "a"); err != nil {
			t.Fatal(err)
		}
	}
	if got := hideIn(old+" "+sent+" "+third, c.hiddenOf("a")); got != old+" "+Masked+" "+Masked {
		t.Errorf("kept: %s", got)
	}
}

// A change that Connect refuses replaces nothing: the secret that the last one replaced is still hidden.
func TestARefusedChangeForgetsNoSecret(t *testing.T) {
	const first, second, refused = "Zq7wKVb8", "Mx3cLp9d", "Rt5yGh2j"
	held, status := first, http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/validate"):
			_, _ = w.Write([]byte(`{"configs":[]}`))
		case r.Method == http.MethodPut && status != http.StatusOK:
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`{"error_code":400,"message":"refused"}`))
		default:
			_, _ = w.Write([]byte(`{"connector.class":"x.Sink","db.password":"` + held + `","name":"a"}`))
		}
	}))
	defer srv.Close()
	c, err := New(config.Connect{Name: "main", URLs: []string{srv.URL}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	put := func(password string) error {
		return c.PutConfig(context.Background(), "a", map[string]string{"connector.class": "x.Sink", "name": "a", "db.password": password})
	}
	if err := put(second); err != nil {
		t.Fatal(err)
	}
	held, status = second, http.StatusBadRequest
	for _, password := range []string{refused, refused, second} {
		if err := put(password); err == nil {
			t.Fatal("the change is not refused")
		}
		if got := hideIn(first+" "+second, c.hiddenOf("a")); got != Masked+" "+Masked {
			t.Errorf("after the refusal of %s: %s", password, got)
		}
	}
	// It may still come after a 500, and what it sent is hidden.
	status = http.StatusInternalServerError
	if err := put(refused); err == nil || hideIn(refused+" "+second, c.hiddenOf("a")) != Masked+" "+Masked {
		t.Errorf("after a 500: %v, kept %d", err, len(c.hiddenOf("a")))
	}
}

// A list that was asked for before a connector was created does not know it, and forgets nothing of it.
func TestAListAskedBeforeACreationForgetsNothing(t *testing.T) {
	const secret = "Zq7wKVb8"
	asked, answer := make(chan struct{}), make(chan struct{})
	var once sync.Once
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodGet && r.URL.Path == "/connectors" {
			once.Do(func() { close(asked); <-answer })
		}
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	c, err := New(config.Connect{Name: "main", URLs: []string{srv.URL}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	listed := make(chan error, 1)
	go func() { _, err := c.Connectors(ctx); listed <- err }()
	<-asked
	if err := c.Create(ctx, "b", map[string]string{"connector.class": "x.Sink", "db.password": secret}); err != nil {
		t.Error(err)
	}
	close(answer)
	if err := <-listed; err != nil || hideIn(secret, c.hiddenOf("b")) != Masked {
		t.Errorf("after the list asked for before: %v, kept %d", err, len(c.hiddenOf("b")))
	}
	// The next one does not have it: it is gone.
	if _, err := c.Connectors(ctx); err != nil || len(c.hiddenOf("b")) != 0 {
		t.Errorf("after the next list: %v, kept %d", err, len(c.hiddenOf("b")))
	}
}

// The end of a name that says no secret does not uncover a value that may be one, and a word is found after a \n written in full.
func TestTheEndOfANameUncoversNoSecret(t *testing.T) {
	const hook = "https://hooks.slack.com/services/T0/B0/Zq7wKVb8nM4t"
	for trace, c := range map[string]struct{ key, value, want string }{
		"refused: connection.password.source=Zq7wKVb8, then with Zq7wKVb8": {"connection.password.source", "Zq7wKVb8", "refused: connection.password.source=" + Masked + ", then with " + Masked},
		"403 for URL: " + hook:                                          {"slack.token.url", hook, "403 for URL: " + Masked},
		"no answer of https://idp.shop/oauth2/token":                    {"token.endpoint.url", "https://idp.shop/oauth2/token", "no answer of https://idp.shop/oauth2/token"},
		`{"reason":"login refused with:\nmonkey"}`:                      {"db.password", "monkey", `{"reason":"login refused with:\n` + Masked + `"}`},
		"Access denied for user 'kc'@'10.0.0.4' (using password: YES)":  {"db.password", "Zq7wKVb8", "Access denied for user 'kc'@'10.0.0.4' (using password: YES)"},
		"Access denied for user 'kc'@'10.0.0.4' (using password: YES1)": {"db.password", "Zq7wKVb8", "Access denied for user 'kc'@'10.0.0.4' (using password: " + Masked + ")"},
	} {
		if _, secrets := MaskConfig(map[string]string{c.key: c.value}); hideIn(trace, secrets) != c.want {
			t.Errorf("%s\n got %s\nwant %s", trace, hideIn(trace, secrets), c.want)
		}
	}
}

// A setting that its plugin types PASSWORD, or that the cluster names, is hidden whole even when a part of it alone
// looks like a secret.
func TestANamedSecretIsHiddenWhole(t *testing.T) {
	got, secrets := maskWith(map[string]string{"entry": "https://admin:Zq7wKVb8@es/Mx3cLp9d"}, []string{"entry"})
	if got["entry"] != Masked || leaked(hideIn("GET Mx3cLp9d or https://admin:Zq7wKVb8@es/Mx3cLp9d", secrets), "Zq7wKVb8") != "" {
		t.Errorf("%v, %q", got, secrets)
	}
}

// The failures already recorded are read under the mask of the traces: what an older one left goes too.
func TestARecordedFailureIsMaskedAgain(t *testing.T) {
	const secret = "Zq7wKVb8"
	for _, left := range []string{
		"cannot reach https://es1,https://admin:" + secret + "@es2:9200",
		"Authorization: " + Masked + " " + secret,
		"Authorization: Maison " + secret,
		`{"authorization":"` + secret + `"}`,
		"https://es1,https://admin:" + secret + "…", // cut when it was written
	} {
		details, _ := json.Marshal(map[string]any{"seq": 9007199254740993, "trace": left, "trace_full": left, "tasks": []any{map[string]any{"id": 1, "trace": left}},
			"changed": []any{map[string]any{"key": "es.url", "before": left, "after": left}, map[string]any{"key": "db.password", "after": secret}}})
		got := RereadFailure(details)
		if strings.Contains(string(got), secret) || !strings.Contains(string(got), "9007199254740993") {
			t.Errorf("%s gives %s", details, got)
		}
		if again := RereadFailure(got); string(again) != string(got) {
			t.Errorf("read again: %s then %s", got, again)
		}
	}
}

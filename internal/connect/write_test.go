package connect

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"koncierge/internal/config"
	"koncierge/internal/connect/fake"
)

// blank serves an empty fake Connect on the network, and gives its client.
func blank(t *testing.T) (*Client, *fake.Connect) {
	t.Helper()
	f := fake.New()
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	c, err := New(config.Connect{Name: "main", URLs: []string{srv.URL}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return c, f
}

func TestThePluginsAreTheConnectors(t *testing.T) {
	c, _ := blank(t)
	list, err := c.Plugins(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, p := range list {
		names = append(names, p.Class+" "+p.Type)
	}
	if !slices.Contains(names, "org.apache.kafka.connect.file.FileStreamSourceConnector source") ||
		!slices.Contains(names, "org.apache.kafka.connect.file.FileStreamSinkConnector sink") || len(list) != 6 {
		t.Errorf("plugins: %v", names)
	}
	if !slices.IsSortedFunc(list, func(a, b Plugin) int { return strings.Compare(a.Class, b.Class) }) {
		t.Errorf("not sorted: %v", names)
	}
}

func fileSource(extra map[string]string) map[string]string {
	cfg := map[string]string{"connector.class": "org.apache.kafka.connect.file.FileStreamSourceConnector", "file": "/tmp/in.txt", "topic": "lines"}
	for k, v := range extra {
		cfg[k] = v
	}
	return cfg
}

func fieldOf(v Validation, name string) Field {
	for _, f := range v.Fields {
		if f.Name == name {
			return f
		}
	}
	return Field{}
}

func TestValidationSaysTheErrorsOfEachField(t *testing.T) {
	c, _ := blank(t)
	ctx := context.Background()
	ok, err := c.Validate(ctx, "lines", fileSource(nil))
	if err != nil || ok.Errors != 0 || len(ok.Invalid()) != 0 || len(ok.Fields) < 5 {
		t.Fatalf("a good configuration: %+v %v", ok, err)
	}
	if f := fieldOf(ok, "batch.size"); f.Type != "INT" || f.Default != "2000" || f.Required {
		t.Errorf("batch.size: %+v", f)
	}

	cfg := fileSource(map[string]string{"tasks.max": "many"})
	delete(cfg, "topic")
	bad, err := c.Validate(ctx, "lines", cfg)
	if err != nil {
		t.Fatal(err)
	}
	if bad.Errors != 2 || len(bad.Invalid()) != 2 {
		t.Fatalf("validation: %+v", bad)
	}
	if f := fieldOf(bad, "topic"); !f.Required || len(f.Errors) != 1 || !strings.Contains(f.Errors[0], "Missing required configuration") {
		t.Errorf("topic: %+v", f)
	}
	if f := fieldOf(bad, "tasks.max"); f.Type != "INT" || len(f.Errors) != 1 || !strings.Contains(f.Errors[0], "Not a number of type INT") || f.Value != "many" {
		t.Errorf("tasks.max: %+v", f)
	}
	if _, err := c.Validate(ctx, "x", map[string]string{"file": "x"}); err == nil || !strings.Contains(err.Error(), "connector.class is required") {
		t.Errorf("no class: %v", err)
	}
	if _, err := c.Validate(ctx, "x", map[string]string{"connector.class": "no.such.Connector"}); err == nil || !strings.Contains(err.Error(), "HTTP 400") {
		t.Errorf("unknown plugin: %v", err)
	}
}

func TestValidationHoldsNoSecret(t *testing.T) {
	c, f := blank(t)
	f.AddPlugin(fake.Plugin{Class: "x.VaultSinkConnector", Type: "sink", Fields: []fake.Field{
		{Name: "api.key", Type: "PASSWORD"},
		{Name: "endpoint", Type: "STRING"},
		{Name: "retries", Type: "INT"},
	}})
	cfg := map[string]string{
		"connector.class": "x.VaultSinkConnector", "api.key": "k-4e8a1c7d-do-not-leak",
		"endpoint": "https://svc:ep-s3cr3t-pass@vault.internal/v1", "retries": "ep-s3cr3t-pass",
		"connection.password": "pw-plain-d0-not-leak",
	}
	v, err := c.Validate(context.Background(), "v", cfg)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(v)
	for _, s := range []string{"k-4e8a1c7d-do-not-leak", "ep-s3cr3t-pass", "pw-plain-d0-not-leak"} {
		if strings.Contains(string(raw), s) {
			t.Errorf("the validation holds %q: %s", s, raw)
		}
	}
	// The type says what the name does not: the secret is found by it, and its value is hidden.
	if f := fieldOf(v, "api.key"); f.Type != PasswordType || f.Value != Masked || !f.Secret() {
		t.Errorf("api.key: %+v", f)
	}
	if !slices.Equal(v.Secrets(), []string{"api.key"}) {
		t.Errorf("secrets by type: %v", v.Secrets())
	}
	// The error of retries says its value, in which the secret of the address is no more.
	if f := fieldOf(v, "retries"); len(f.Errors) != 1 || strings.Contains(f.Errors[0], "ep-s3cr3t-pass") || !strings.Contains(f.Errors[0], Masked) {
		t.Errorf("retries: %+v", f)
	}
}

func TestACreationAndItsRefusals(t *testing.T) {
	c, f := blank(t)
	ctx := context.Background()
	if err := c.Create(ctx, "lines", fileSource(nil)); err != nil {
		t.Fatal(err)
	}
	got, ok := f.Config("lines")
	if !ok || got["topic"] != "lines" {
		t.Fatalf("created: %v %v", got, ok)
	}
	cn, err := c.Connector(ctx, "lines")
	if err != nil || cn.Type != Source || cn.State != Running || cn.Class != "org.apache.kafka.connect.file.FileStreamSourceConnector" {
		t.Errorf("read back: %+v %v", cn, err)
	}
	err = c.Create(ctx, "lines", fileSource(nil))
	var e *Error
	if !errors.As(err, &e) || e.Status != http.StatusConflict || !strings.Contains(e.Message, "already exists") {
		t.Errorf("a name that exists: %v", err)
	}
	// An invalid one says the errors of the plugin.
	err = c.Create(ctx, "other", fileSource(map[string]string{"batch.size": "lots"}))
	if !errors.As(err, &e) || e.Status != http.StatusBadRequest || !strings.Contains(e.Message, "Not a number of type INT") {
		t.Errorf("an invalid one: %v", err)
	}
	if _, ok := f.Config("other"); ok {
		t.Error("an invalid connector was created")
	}
	// The workers rebalance: 409, nothing created.
	f.Rebalance(true)
	err = c.Create(ctx, "later", fileSource(nil))
	if !errors.As(err, &e) || e.Status != http.StatusConflict || StateUnknown(err) {
		t.Errorf("rebalance: %v", err)
	}
}

func TestTheReasonOfARefusalHoldsNoSecretThatWasSent(t *testing.T) {
	c, f := blank(t)
	f.AddPlugin(fake.Plugin{Class: "x.VaultSinkConnector", Type: "sink", Fields: []fake.Field{{Name: "vault.entry", Type: "PASSWORD"}}})
	// No class: Connect says the configuration it was given, secrets in it, as the real one does.
	err := c.Create(context.Background(), "v", map[string]string{
		"vault.entry": "k-4e8a1c7d-do-not-leak", "connection.url": "postgres://app:url-pass-do-not-leak@db/x", "connection.password": "pw-plain-d0-not-leak",
	}, "vault.entry")
	if err == nil || !strings.Contains(err.Error(), "contains no connector type") {
		t.Fatalf("error: %v", err)
	}
	for _, s := range []string{"k-4e8a1c7d-do-not-leak", "url-pass-do-not-leak", "pw-plain-d0-not-leak"} {
		if strings.Contains(err.Error(), s) {
			t.Errorf("the error holds %q: %v", s, err)
		}
	}
	if !strings.Contains(err.Error(), "app:"+Masked+"@db") {
		t.Errorf("the address without its secret: %v", err)
	}
	// Without the name of the secret, the value of a setting that does not say it is one is not known.
	err = c.Create(context.Background(), "v", map[string]string{"vault.entry": "k-4e8a1c7d-do-not-leak"})
	if err == nil || !strings.Contains(err.Error(), "k-4e8a1c7d-do-not-leak") {
		t.Errorf("without the names: %v", err)
	}
}

func TestAnswerCleansWhatWasSent(t *testing.T) {
	body := []byte(`{"error_code":500,"message":"cannot reach jdbc:oracle:thin:scott/tiger-pw@//db:1521/x and ftp://u:ftp-pw-1@h with token=abc123XYZ and sent-secret-9"}`)
	err := answer(500, body, nil, "sent-secret-9")
	for _, s := range []string{"tiger-pw", "ftp-pw-1", "abc123XYZ", "sent-secret-9"} {
		if strings.Contains(err.Error(), s) {
			t.Errorf("%q is in %v", s, err)
		}
	}
	if !strings.Contains(err.Error(), "ftp://u:"+Masked+"@h") {
		t.Errorf("%v", err)
	}
}

func TestMerge(t *testing.T) {
	actual := map[string]string{
		"connector.class":     "io.confluent.connect.jdbc.JdbcSinkConnector",
		"connection.url":      "jdbc:postgresql://db:5432/x?user=a&password=s3cr3t-in-url",
		"connection.password": "p4ss-plain",
		"api.url":             "https://svc:url-secret@api.internal/v1",
		"topics":              "orders",
		"ref":                 "${file:/etc/secrets:x}",
	}
	masked, _ := MaskConfig(actual)
	sent := func(change map[string]string, drop ...string) map[string]string {
		out := map[string]string{}
		for k, v := range masked {
			out[k] = v
		}
		for k, v := range change {
			out[k] = v
		}
		for _, k := range drop {
			delete(out, k)
		}
		return out
	}

	// What was read and is sent back as it was keeps every value in place.
	got, err := Merge(actual, sent(nil))
	if err != nil || len(got) != len(actual) {
		t.Fatalf("unchanged: %v %v", got, err)
	}
	for k, v := range actual {
		if got[k] != v {
			t.Errorf("%s: %q, want %q", k, got[k], v)
		}
	}
	// A secret is changed by entering it again; a value that is not one, by writing it.
	got, err = Merge(actual, sent(map[string]string{"connection.password": "new-p4ss", "topics": "orders,payments"}))
	if err != nil || got["connection.password"] != "new-p4ss" || got["topics"] != "orders,payments" || got["api.url"] != actual["api.url"] || got["connection.url"] != actual["connection.url"] {
		t.Errorf("changed: %v %v", got, err)
	}
	// A key that is not sent is removed.
	if got, err = Merge(actual, sent(nil, "topics", "ref")); err != nil || got["topics"] != "" || len(got) != len(actual)-2 {
		t.Errorf("removed: %v %v", got, err)
	}
	// Part of a masked value changed: refused, whatever the secret.
	for name, change := range map[string]map[string]string{
		"a piece of the address":      {"api.url": "https://svc:" + Masked + "@other.internal/v1"},
		"the host of a JDBC address":  {"connection.url": "jdbc:postgresql://other:5432/x?user=a&password=" + Masked},
		"a mask where none was":       {"topics": "orders" + Masked},
		"a mask on a key that is new": {"fresh": Masked},
	} {
		_, err := Merge(actual, sent(change))
		var m *MaskedError
		if !errors.As(err, &m) {
			t.Errorf("%s: %v", name, err)
			continue
		}
		for _, s := range []string{"s3cr3t-in-url", "p4ss-plain", "url-secret"} {
			if strings.Contains(err.Error(), s) {
				t.Errorf("%s: the error holds a secret: %v", name, err)
			}
		}
		if !strings.Contains(err.Error(), "enter the whole secret again") {
			t.Errorf("%s: %v", name, err)
		}
	}
	// A secret that is entered whole again with its address is accepted.
	got, err = Merge(actual, sent(map[string]string{"api.url": "https://svc:other-secret@api.internal/v1"}))
	if err != nil || got["api.url"] != "https://svc:other-secret@api.internal/v1" {
		t.Errorf("entered again: %v %v", got, err)
	}
}

// demoClient serves the demonstration cluster on the network and gives its client.
func demoClient(t *testing.T) (*Client, *fake.Connect) {
	t.Helper()
	return demo(t)
}

func TestAConfigurationIsReplacedWithItsSecretsKept(t *testing.T) {
	c, f := demoClient(t)
	ctx := context.Background()
	cn, err := c.Connector(ctx, "orders-source")
	if err != nil || cn.Config["connection.password"] != Masked {
		t.Fatalf("read: %v %v", cn.Config, err)
	}
	// The configuration is read masked, changed in one place and sent back.
	sent := map[string]string{}
	for k, v := range cn.Config {
		sent[k] = v
	}
	sent["topic.prefix"] = "shop."
	if err := c.PutConfig(ctx, "orders-source", sent); err != nil {
		t.Fatal(err)
	}
	got, _ := f.Config("orders-source")
	if got["connection.password"] != fake.Secret || got["topic.prefix"] != "shop." {
		t.Errorf("held: %v", got)
	}
	// A secret entered again.
	sent["connection.password"] = "a-new-p4ssword"
	if err := c.PutConfig(ctx, "orders-source", sent); err != nil {
		t.Fatal(err)
	}
	if got, _ := f.Config("orders-source"); got["connection.password"] != "a-new-p4ssword" {
		t.Errorf("held: %v", got)
	}
	// A masked piece of a value: refused, and nothing is written.
	sent["connection.password"] = Masked
	sent["connection.url"] = "jdbc:postgresql://db.shop.internal:5432/shop?password=" + Masked
	err = c.PutConfig(ctx, "orders-source", sent)
	var m *MaskedError
	if !errors.As(err, &m) || m.Key != "connection.url" {
		t.Errorf("a masked piece: %v", err)
	}
	if got, _ := f.Config("orders-source"); got["connection.url"] != "jdbc:postgresql://db.shop.internal:5432/shop" {
		t.Errorf("written: %v", got)
	}
}

func TestARevisionSaysWhatChanges(t *testing.T) {
	c, f := demoClient(t)
	ctx := context.Background()
	cn, _ := c.Connector(ctx, "orders-source")
	sent := map[string]string{}
	for k, v := range cn.Config {
		sent[k] = v
	}

	rev, err := c.Revise(ctx, "orders-source", sent)
	if err != nil || len(rev.Changes) != 0 || rev.Validation.Errors != 0 || rev.Digest == "" {
		t.Fatalf("nothing changed: %+v %v", rev, err)
	}
	if !slices.Equal(rev.Secrets, []string{"connection.password"}) || rev.Merged["connection.password"] != Masked {
		t.Errorf("secrets: %v %v", rev.Secrets, rev.Merged)
	}

	sent["mode"] = "timestamp"
	sent["batch.max.rows"] = "500"
	delete(sent, "topic.prefix")
	sent["connection.password"] = "a-new-p4ssword"
	rev, err = c.Revise(ctx, "orders-source", sent)
	if err != nil {
		t.Fatal(err)
	}
	byKey := map[string]Change{}
	for _, ch := range rev.Changes {
		byKey[ch.Key] = ch
	}
	if len(byKey) != 4 || byKey["mode"].Kind != "changed" || byKey["mode"].Before != "incrementing" || byKey["mode"].After != "timestamp" ||
		byKey["batch.max.rows"].Kind != "added" || byKey["topic.prefix"].Kind != "removed" {
		t.Errorf("changes: %+v", rev.Changes)
	}
	// The secret entered again is changed, and shows no value on either side.
	if ch := byKey["connection.password"]; ch.Kind != "changed" || !ch.Secret || ch.Before != Masked || ch.After != Masked {
		t.Errorf("the secret: %+v", ch)
	}
	raw, _ := json.Marshal(rev)
	for _, s := range []string{fake.Secret, "a-new-p4ssword"} {
		if strings.Contains(string(raw), s) {
			t.Errorf("the revision holds %q: %s", s, raw)
		}
	}
	if !slices.IsSortedFunc(rev.Changes, func(a, b Change) int { return strings.Compare(a.Key, b.Key) }) {
		t.Errorf("not sorted: %+v", rev.Changes)
	}
	// Nothing was written.
	if got, _ := f.Config("orders-source"); got["mode"] != "incrementing" {
		t.Errorf("written: %v", got)
	}
	// A masked piece is refused before anything is asked.
	sent["connection.url"] = "jdbc:postgresql://x/y?password=" + Masked
	if _, err := c.Revise(ctx, "orders-source", sent); err == nil {
		t.Error("a masked piece was taken")
	}
	if _, err := c.Revise(ctx, "nobody", sent); !NotFound(err) {
		t.Errorf("no connector: %v", err)
	}
}

func TestTheDigestMovesWithTheConfigurationAndShowsNothingOfIt(t *testing.T) {
	c, _ := demoClient(t)
	ctx := context.Background()
	a, err := c.ConfigDigest(ctx, "orders-source")
	if err != nil || len(a) != 64 || strings.Contains(a, fake.Secret) {
		t.Fatalf("digest: %q %v", a, err)
	}
	if b, _ := c.ConfigDigest(ctx, "orders-source"); b != a {
		t.Errorf("the same configuration, two digests: %s %s", a, b)
	}
	// Only a secret moves: the digest does.
	cn, _ := c.Connector(ctx, "orders-source")
	sent := cn.Config
	sent["connection.password"] = "another-p4ss"
	if err := c.PutConfig(ctx, "orders-source", sent); err != nil {
		t.Fatal(err)
	}
	if b, _ := c.ConfigDigest(ctx, "orders-source"); b == a {
		t.Error("a secret changed and the digest did not")
	}
	if _, err := c.ConfigDigest(ctx, "nobody"); !NotFound(err) {
		t.Errorf("no connector: %v", err)
	}
}

func TestADeletion(t *testing.T) {
	c, f := blank(t)
	ctx := context.Background()
	if err := c.Create(ctx, "lines", fileSource(nil)); err != nil {
		t.Fatal(err)
	}
	if err := c.Delete(ctx, "lines"); err != nil {
		t.Fatal(err)
	}
	if _, ok := f.Config("lines"); ok {
		t.Error("still there")
	}
	if err := c.Delete(ctx, "lines"); !NotFound(err) {
		t.Errorf("twice: %v", err)
	}
}

// A write goes to one address and is not sent to the next one when it fails.
func TestAWriteIsNotSentAgain(t *testing.T) {
	f := fake.New()
	var mu sync.Mutex
	writes := map[string]int{}
	count := func(who string, r *http.Request) {
		if r.Method != http.MethodGet {
			mu.Lock()
			writes[who]++
			mu.Unlock()
		}
	}
	first := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		count("first", r)
		if r.Method != http.MethodGet {
			http.Error(w, "gateway", http.StatusBadGateway)
			return
		}
		f.ServeHTTP(w, r)
	}))
	defer first.Close()
	second := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		count("second", r)
		f.ServeHTTP(w, r)
	}))
	defer second.Close()
	c, _ := New(config.Connect{Name: "main", URLs: []string{first.URL, second.URL}}, nil)
	err := c.Create(context.Background(), "lines", fileSource(nil))
	if !StateUnknown(err) || Unreachable(err) {
		t.Fatalf("a 502 on a write: %v", err)
	}
	mu.Lock()
	first1, second1 := writes["first"], writes["second"]
	mu.Unlock()
	if first1 != 1 || second1 != 0 {
		t.Errorf("writes: %v", writes)
	}
	if _, ok := f.Config("lines"); ok {
		t.Error("created on the other address")
	}

	// The first address that does not answer a read is passed over: the write goes to the next.
	first.Close()
	if err := c.Create(context.Background(), "lines", fileSource(nil)); err != nil {
		t.Fatalf("with the first one down: %v", err)
	}
	mu.Lock()
	second2 := writes["second"]
	mu.Unlock()
	if second2 != 1 {
		t.Errorf("writes: %v", writes)
	}

	// No address answers a read: nothing was sent, which is not an unknown state.
	second.Close()
	err = c.Delete(context.Background(), "lines")
	if !Unreachable(err) || StateUnknown(err) {
		t.Errorf("nobody: %v", err)
	}
}

func TestAWriteThatTimesOutHasAnUnknownState(t *testing.T) {
	f := fake.New()
	var writes atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			writes.Add(1)
			f.ServeHTTP(httptest.NewRecorder(), r) // done, and the answer is lost
			time.Sleep(300 * time.Millisecond)
			return
		}
		f.ServeHTTP(w, r)
	}))
	defer srv.Close()
	c, _ := New(config.Connect{Name: "main", URLs: []string{srv.URL}}, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	err := c.Create(ctx, "lines", fileSource(nil))
	if !StateUnknown(err) || Unreachable(err) || !strings.Contains(err.Error(), "unknown") {
		t.Fatalf("a delay that ran out: %v", err)
	}
	if writes.Load() != 1 {
		t.Errorf("sent %d times", writes.Load())
	}
	// Read again, the connector is there: the write was done.
	if _, err := c.Connector(context.Background(), "lines"); err != nil {
		t.Errorf("read again: %v", err)
	}
}

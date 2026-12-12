package connect

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"koncierge/internal/config"
	"koncierge/internal/connect/fake"
)

// A setting that its plugin types PASSWORD is a secret whatever its name: it is masked in every
// reading of the connector, kept when the masked form is sent back, and the plugin is asked once
// by class, not at every reading.
func TestAPasswordTypedSettingIsMaskedByItsType(t *testing.T) {
	const key = "k-4e8a1c7d-do-not-leak"
	f := fake.New()
	f.AddPlugin(fake.Plugin{Class: "x.VaultSinkConnector", Type: "sink", Fields: []fake.Field{
		{Name: "api.key", Type: "PASSWORD"}, {Name: "endpoint", Type: "STRING"},
	}})
	f.Add(fake.Spec{Name: "vault", Type: Sink, Tasks: 1, Config: map[string]string{
		"connector.class": "x.VaultSinkConnector", "api.key": key, "endpoint": "https://vault.internal/v1",
	}})
	var validations atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/config/validate") {
			validations.Add(1)
		}
		f.ServeHTTP(w, r)
	}))
	defer srv.Close()
	c, err := New(config.Connect{Name: "main", URLs: []string{srv.URL}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	cn, err := c.Connector(ctx, "vault")
	if err != nil {
		t.Fatal(err)
	}
	if cn.Config["api.key"] != Masked || cn.Config["endpoint"] != "https://vault.internal/v1" {
		t.Fatalf("the detail: %v", cn.Config)
	}
	list, err := c.Connectors(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if raw, _ := json.Marshal(list); strings.Contains(string(raw), key) {
		t.Errorf("the list holds the key: %s", raw)
	}
	if validations.Load() != 1 {
		t.Errorf("the plugin was asked %d times for one class", validations.Load())
	}

	// What is read masked and sent back keeps the secret, and a revision shows it masked on both sides.
	sent := maps.Clone(cn.Config)
	sent["endpoint"] = "https://vault.internal/v2"
	rev, err := c.Revise(ctx, "vault", sent)
	if err != nil {
		t.Fatal(err)
	}
	if raw, _ := json.Marshal(rev); strings.Contains(string(raw), key) {
		t.Errorf("the revision holds the key: %s", raw)
	}
	if err := c.PutConfig(ctx, "vault", sent); err != nil {
		t.Fatalf("a masked setting of a typed secret sent back: %v", err)
	}
	if got, _ := f.Config("vault"); got["api.key"] != key || got["endpoint"] != "https://vault.internal/v2" {
		t.Errorf("held: %v", got)
	}
	// A piece of it is refused.
	sent["api.key"] = Masked + "x"
	var m *MaskedError
	if err := c.PutConfig(ctx, "vault", sent); !errors.As(err, &m) || m.Key != "api.key" {
		t.Errorf("a masked piece: %v", err)
	}
}

// A class that its plugin cannot be asked for is masked by the names alone, and is asked again
// later, not at every reading.
func TestAClassThatCannotBeAskedFallsBackOnTheNames(t *testing.T) {
	f := fake.New()
	f.Add(fake.Spec{Name: "ghost", Type: Sink, Tasks: 1, Config: map[string]string{
		"connector.class": "x.NotInstalledConnector", "api.key": "k-1234", "db.password": "p-5678",
	}})
	var validations atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/config/validate") {
			validations.Add(1)
		}
		f.ServeHTTP(w, r)
	}))
	defer srv.Close()
	c, _ := New(config.Connect{Name: "main", URLs: []string{srv.URL}}, nil)
	for range 3 {
		cn, err := c.Connector(context.Background(), "ghost")
		if err != nil {
			t.Fatal(err)
		}
		if cn.Config["db.password"] != Masked {
			t.Errorf("by its name: %v", cn.Config)
		}
	}
	if validations.Load() != 1 {
		t.Errorf("asked %d times in a minute", validations.Load())
	}
}

// A pause, a resume and a restart change Connect: like any write they go to one address and are
// not sent to the next one when the first one fails.
func TestAPauseOrARestartIsNotSentAgain(t *testing.T) {
	f := fake.Demo()
	var mu sync.Mutex
	writes := map[string]int{}
	handler := func(who string, fail bool) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet && !strings.HasSuffix(r.URL.Path, "/validate") {
				mu.Lock()
				writes[who]++
				mu.Unlock()
				if fail {
					http.Error(w, "gateway", http.StatusBadGateway)
					return
				}
			}
			f.ServeHTTP(w, r)
		})
	}
	first := httptest.NewServer(handler("first", true))
	defer first.Close()
	second := httptest.NewServer(handler("second", false))
	defer second.Close()
	c, _ := New(config.Connect{Name: "main", URLs: []string{first.URL, second.URL}}, nil)
	ctx := context.Background()
	for name, err := range map[string]error{
		"pause": c.Pause(ctx, "orders-source"), "resume": c.Resume(ctx, "orders-source"),
		"restart": c.Restart(ctx, "orders-source", true, false), "task": c.RestartTask(ctx, "orders-source", 0),
	} {
		if !StateUnknown(err) || Unreachable(err) {
			t.Errorf("%s on a 502: %v", name, err)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if writes["first"] != 4 || writes["second"] != 0 {
		t.Errorf("writes: %v", writes)
	}
}

// withSecretSettings serves f and gives the client of a cluster that names secret_settings.
func withSecretSettings(t *testing.T, f *fake.Connect, names ...string) *Client {
	t.Helper()
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	c, err := New(config.Connect{Name: "main", URLs: []string{srv.URL}, SecretSettings: names}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// A setting whose name says nothing and that the plugin types STRING is a secret when the cluster
// names it (secret_settings): exact name, whatever the case, in every reading and revision of
// the connector and in the validation. Without the name nothing changes: it is in clear.
func TestASettingNamedByTheConfigurationIsMasked(t *testing.T) {
	const foo = "foo-9c2b7e41-do-not-leak"
	newFake := func() *fake.Connect {
		f := fake.New()
		f.AddPlugin(fake.Plugin{Class: "x.MirrorSourceConnector", Type: "source", Fields: []fake.Field{
			{Name: "source.cluster.foo", Type: "STRING", Default: "foo-default-do-not-leak"}, {Name: "endpoint", Type: "STRING"},
		}})
		f.Add(fake.Spec{Name: "mirror", Type: Source, Tasks: 1, Config: map[string]string{
			"connector.class": "x.MirrorSourceConnector", "source.cluster.foo": foo, "endpoint": "https://hub.internal/v1",
		}})
		return f
	}
	ctx := context.Background()

	// Without the list: in clear, as in v18.
	plain := withSecretSettings(t, newFake())
	cn, err := plain.Connector(ctx, "mirror")
	if err != nil {
		t.Fatal(err)
	}
	if cn.Config["source.cluster.foo"] != foo {
		t.Errorf("without the list the setting is not masked: %v", cn.Config)
	}

	for _, named := range []string{"source.cluster.foo", "SOURCE.Cluster.FOO"} {
		f := newFake()
		c := withSecretSettings(t, f, named)
		cn, err := c.Connector(ctx, "mirror")
		if err != nil {
			t.Fatal(err)
		}
		if cn.Config["source.cluster.foo"] != Masked || cn.Config["endpoint"] != "https://hub.internal/v1" {
			t.Fatalf("%s, the detail: %v", named, cn.Config)
		}
		list, err := c.Connectors(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if raw, _ := json.Marshal(list); strings.Contains(string(raw), foo) {
			t.Errorf("%s, the list holds the value: %s", named, raw)
		}

		// A revision shows it masked on both sides, flags it, and the masked form sent back keeps it.
		sent := maps.Clone(cn.Config)
		sent["endpoint"] = "https://hub.internal/v2"
		rev, err := c.Revise(ctx, "mirror", sent)
		if err != nil {
			t.Fatal(err)
		}
		if raw, _ := json.Marshal(rev); strings.Contains(string(raw), foo) || strings.Contains(string(raw), "foo-default-do-not-leak") {
			t.Errorf("%s, the revision holds the value: %s", named, raw)
		}
		if !slices.Contains(rev.Secrets, "source.cluster.foo") {
			t.Errorf("%s, secrets of the revision: %v", named, rev.Secrets)
		}
		for _, ch := range rev.Changes {
			if ch.Secret != (ch.Key == "source.cluster.foo") {
				t.Errorf("%s, change %+v", named, ch)
			}
		}
		if err := c.PutConfig(ctx, "mirror", sent); err != nil {
			t.Fatalf("%s, the masked form sent back: %v", named, err)
		}
		if got, _ := f.Config("mirror"); got["source.cluster.foo"] != foo || got["endpoint"] != "https://hub.internal/v2" {
			t.Errorf("%s, held: %v", named, got)
		}

		// A new configuration is validated with the value hidden, the default too, and its
		// names include the one of the list.
		cfg := map[string]string{"connector.class": "x.MirrorSourceConnector", "source.cluster.foo": foo}
		val, err := c.Validate(ctx, "m2", cfg)
		if err != nil {
			t.Fatal(err)
		}
		if raw, _ := json.Marshal(val); strings.Contains(string(raw), foo) || strings.Contains(string(raw), "foo-default-do-not-leak") {
			t.Errorf("%s, the validation holds the value: %s", named, raw)
		}
		if got := c.SecretNames(cfg, val); !slices.Equal(got, []string{"source.cluster.foo"}) {
			t.Errorf("%s, SecretNames: %v", named, got)
		}
		fields, err := c.Fields(ctx, "x.MirrorSourceConnector")
		if err != nil {
			t.Fatal(err)
		}
		if f := fieldOf(Validation{Fields: fields}, "source.cluster.foo"); f.Default != Masked {
			t.Errorf("%s, the default of the plugin: %+v", named, f)
		}
	}
}

// The names of the list hold when the plugin does not answer: the settings of a class that is not
// installed are masked by their name and by the list.
func TestANamedSettingIsMaskedWhenThePluginIsSilent(t *testing.T) {
	const foo = "foo-9c2b7e41-do-not-leak"
	f := fake.New()
	f.Add(fake.Spec{Name: "ghost", Type: Source, Tasks: 1, Config: map[string]string{
		"connector.class": "x.NotInstalledConnector", "Source.Cluster.Foo": foo, "db.password": "p-5678", "endpoint": "https://hub.internal/v1",
	}})
	ctx := context.Background()
	c := withSecretSettings(t, f, "source.cluster.foo")
	for range 2 {
		cn, err := c.Connector(ctx, "ghost")
		if err != nil {
			t.Fatal(err)
		}
		if cn.Config["Source.Cluster.Foo"] != Masked || cn.Config["db.password"] != Masked || cn.Config["endpoint"] != "https://hub.internal/v1" {
			t.Errorf("the detail: %v", cn.Config)
		}
	}
	// Without the list the same setting is in clear, as it is in v18.
	plain := withSecretSettings(t, f)
	cn, _ := plain.Connector(ctx, "ghost")
	if cn.Config["Source.Cluster.Foo"] != foo {
		t.Errorf("without the list: %v", cn.Config)
	}
}

package registry_test

import (
	"context"
	"encoding/pem"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"koncierge/internal/config"
	"koncierge/internal/registry"
	"koncierge/internal/registry/fake"
)

// demo serves the demonstration registry over HTTP and gives its client.
func demo(t *testing.T, cfg config.SchemaRegistry) (*registry.Client, *httptest.Server) {
	t.Helper()
	srv := httptest.NewServer(fake.Demo())
	t.Cleanup(srv.Close)
	cfg.URLs = append([]string{srv.URL}, cfg.URLs...)
	c, err := registry.New(cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	return c, srv
}

func TestTheClientReadsTheSubjectsAndTheirVersions(t *testing.T) {
	c, _ := demo(t, config.SchemaRegistry{})
	ctx := context.Background()

	subjects, err := c.Subjects(ctx)
	if err != nil || !slices.Contains(subjects, "orders-value") || !slices.Contains(subjects, "common-money") || len(subjects) != 8 {
		t.Fatalf("subjects: %v %v", subjects, err)
	}
	versions, err := c.Versions(ctx, "orders-value")
	if err != nil || !slices.Equal(versions, []int{1, 2}) {
		t.Fatalf("versions: %v %v", versions, err)
	}
	v1, err := c.Version(ctx, "orders-value", 1)
	if err != nil || v1.Version != 1 || v1.Subject != "orders-value" || v1.Type != registry.Avro || strings.Contains(v1.Schema, "channel") {
		t.Fatalf("version 1: %+v %v", v1, err)
	}
	latest, err := c.Version(ctx, "orders-value", registry.Latest)
	if err != nil || latest.Version != 2 || !strings.Contains(latest.Schema, "channel") || latest.ID == v1.ID {
		t.Fatalf("latest: %+v %v", latest, err)
	}
	// The type of a schema that the wire leaves out is Avro; the others say it, with their references.
	pay, err := c.Version(ctx, "payments-value", registry.Latest)
	if err != nil || pay.Type != registry.Protobuf || len(pay.References) != 1 || pay.References[0] != (registry.Reference{Name: "common/money.proto", Subject: "common-money", Version: 1}) {
		t.Fatalf("protobuf: %+v %v", pay, err)
	}
	click, err := c.Version(ctx, "clickstream-value", registry.Latest)
	if err != nil || click.Type != registry.JSONSchema {
		t.Fatalf("json schema: %+v %v", click, err)
	}
	// By its identifier, as a message carries it: no subject, no version.
	byID, err := c.SchemaByID(ctx, pay.ID)
	if err != nil || byID.ID != pay.ID || byID.Schema != pay.Schema || byID.Type != registry.Protobuf || byID.Subject != "" || len(byID.References) != 1 {
		t.Fatalf("by id: %+v %v", byID, err)
	}
}

func TestTheClientReadsTheLevels(t *testing.T) {
	c, _ := demo(t, config.SchemaRegistry{})
	ctx := context.Background()
	if l, err := c.Level(ctx, ""); err != nil || l != "BACKWARD" {
		t.Errorf("global: %q %v", l, err)
	}
	// A subject follows the global level, or has its own.
	if l, err := c.Level(ctx, "orders-value"); err != nil || l != "BACKWARD" {
		t.Errorf("orders-value: %q %v", l, err)
	}
	if l, err := c.Level(ctx, "audit-log-value"); err != nil || l != "FULL" {
		t.Errorf("audit-log-value: %q %v", l, err)
	}
	if l, err := c.OwnLevel(ctx, "orders-value"); err != nil || l != "" {
		t.Errorf("own level of a subject that has none: %q %v", l, err)
	}
	if l, err := c.OwnLevel(ctx, "audit-log-value"); err != nil || l != "FULL" {
		t.Errorf("own level: %q %v", l, err)
	}
	if m, err := c.Mode(ctx); err != nil || m != "READWRITE" {
		t.Errorf("mode: %q %v", m, err)
	}
}

func TestWhatTheRegistryRefusesIsTold(t *testing.T) {
	c, _ := demo(t, config.SchemaRegistry{})
	ctx := context.Background()
	_, err := c.Versions(ctx, "nobody")
	var e *registry.Error
	if !registry.NotFound(err) || registry.Unreachable(err) || !asError(err, &e) || e.Status != 404 || e.Code != 40401 || !strings.Contains(e.Message, "nobody") {
		t.Errorf("unknown subject: %v", err)
	}
	if _, err = c.Version(ctx, "orders-value", 9); !registry.NotFound(err) || !strings.Contains(err.Error(), "Version 9 not found") {
		t.Errorf("unknown version: %v", err)
	}
	if _, err = c.SchemaByID(ctx, 999); !registry.NotFound(err) {
		t.Errorf("unknown schema: %v", err)
	}
	// A subject with a slash in its name goes through, escaped.
	if _, err = c.Versions(ctx, "a/b"); !registry.NotFound(err) || !strings.Contains(err.Error(), "a/b") {
		t.Errorf("subject with a slash: %v", err)
	}
}

func asError(err error, into **registry.Error) bool { return errors.As(err, into) }

func TestTheCredentialsAreSent(t *testing.T) {
	var got atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got.Store(r.Header.Get("Authorization"))
		if r.Header.Get("Authorization") == "" {
			http.Error(w, `{"error_code":401,"message":"Unauthorized"}`, http.StatusUnauthorized)
			return
		}
		w.Write([]byte(`["a"]`))
	}))
	defer srv.Close()
	for name, c := range map[string]struct {
		cfg  config.SchemaRegistry
		want string
	}{
		"basic":  {config.SchemaRegistry{Username: "kon", Password: "pw"}, "Basic a29uOnB3"},
		"bearer": {config.SchemaRegistry{Token: "tok"}, "Bearer tok"},
	} {
		c.cfg.URLs = []string{srv.URL}
		client, err := registry.New(c.cfg, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := client.Subjects(context.Background()); err != nil || got.Load() != c.want {
			t.Errorf("%s: sent %v, want %q (%v)", name, got.Load(), c.want, err)
		}
	}
	// Without credentials, the refusal is told and is not a reason to try elsewhere.
	client, _ := registry.New(config.SchemaRegistry{URLs: []string{srv.URL}}, nil)
	_, err := client.Subjects(context.Background())
	var e *registry.Error
	if !asError(err, &e) || e.Status != 401 || registry.Unreachable(err) || !strings.Contains(err.Error(), "Unauthorized") {
		t.Errorf("refused: %v", err)
	}
}

func TestSeveralAddressesAreTriedInTurn(t *testing.T) {
	var asked [3]atomic.Int32
	down := httptest.NewServer(http.NotFoundHandler())
	down.Close() // nobody listens there any more
	busy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked[1].Add(1)
		http.Error(w, "busy", http.StatusServiceUnavailable)
	}))
	defer busy.Close()
	good := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked[2].Add(1)
		w.Write([]byte(`["a","b"]`))
	}))
	defer good.Close()

	c, err := registry.New(config.SchemaRegistry{URLs: []string{down.URL, busy.URL, good.URL}, Username: "kon", Password: "s3cret"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for range 3 {
		if s, err := c.Subjects(context.Background()); err != nil || len(s) != 2 {
			t.Fatalf("subjects: %v %v", s, err)
		}
	}
	// The address that answered is asked first afterwards: the dead ones are not tried every time.
	if asked[1].Load() != 1 || asked[2].Load() != 3 {
		t.Errorf("asked: busy %d, good %d", asked[1].Load(), asked[2].Load())
	}

	// None answers: the reasons are told, and no secret with them.
	good.Close()
	_, err = c.Subjects(context.Background())
	if !registry.Unreachable(err) || !strings.Contains(err.Error(), down.URL) || !strings.Contains(err.Error(), "HTTP 503") {
		t.Errorf("none answers: %v", err)
	}
	if strings.Contains(err.Error(), "s3cret") || strings.Contains(err.Error(), "kon") {
		t.Errorf("the error tells the credentials: %v", err)
	}
}

func TestACancelledCallIsNotAnUnreachableRegistry(t *testing.T) {
	c, _ := demo(t, config.SchemaRegistry{})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.Subjects(ctx); err == nil || registry.Unreachable(err) {
		t.Errorf("cancelled: %v", err)
	}
}

func TestOverTLS(t *testing.T) {
	srv := httptest.NewTLSServer(fake.Demo())
	defer srv.Close()
	dir := t.TempDir()
	ca := filepath.Join(dir, "ca.pem")
	if err := os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	// The system roots do not know this server.
	c, err := registry.New(config.SchemaRegistry{URLs: []string{srv.URL}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = c.Subjects(ctx); !registry.Unreachable(err) || !strings.Contains(err.Error(), "certificate") {
		t.Errorf("an unknown CA: %v", err)
	}
	// Its CA does.
	c, err = registry.New(config.SchemaRegistry{URLs: []string{srv.URL}, TLS: config.ClientTLS{CAFile: ca}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if s, err := c.Subjects(ctx); err != nil || len(s) != 8 {
		t.Errorf("with the CA: %v %v", s, err)
	}
	// The certificate is for 127.0.0.1 and example.com, not localhost: refused, unless the host name is not verified.
	local := strings.Replace(srv.URL, "127.0.0.1", "localhost", 1)
	c, _ = registry.New(config.SchemaRegistry{URLs: []string{local}, TLS: config.ClientTLS{CAFile: ca}}, nil)
	if _, err = c.Subjects(ctx); !registry.Unreachable(err) {
		t.Errorf("a wrong host name: %v", err)
	}
	c, _ = registry.New(config.SchemaRegistry{URLs: []string{local}, TLS: config.ClientTLS{CAFile: ca, SkipHostnameVerify: true}}, nil)
	if s, err := c.Subjects(ctx); err != nil || len(s) != 8 {
		t.Errorf("host name not verified: %v %v", s, err)
	}
	// ... while the chain still is.
	c, _ = registry.New(config.SchemaRegistry{URLs: []string{local}, TLS: config.ClientTLS{SkipHostnameVerify: true}}, nil)
	if _, err = c.Subjects(ctx); !registry.Unreachable(err) {
		t.Errorf("an unknown CA with the host name not verified: %v", err)
	}
	// Files that are not what they should be are told when the client is built.
	for name, tls := range map[string]config.ClientTLS{
		"missing CA":          {CAFile: filepath.Join(dir, "nope.pem")},
		"CA that is no PEM":   {CAFile: filepath.Join(dir, "empty.pem")},
		"missing certificate": {CertFile: filepath.Join(dir, "nope.pem"), KeyFile: filepath.Join(dir, "nope.key")},
	} {
		os.WriteFile(filepath.Join(dir, "empty.pem"), []byte("nothing"), 0o600)
		if _, err := registry.New(config.SchemaRegistry{URLs: []string{srv.URL}, TLS: tls}, nil); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestASimulatedRegistryNeedsNoNetwork(t *testing.T) {
	c, err := registry.New(config.SchemaRegistry{URLs: []string{fake.SimURL}}, fake.Demo().Transport())
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if s, err := c.Subjects(ctx); err != nil || len(s) != 8 {
		t.Errorf("subjects: %v %v", s, err)
	}
	if v, err := c.Version(ctx, "orders-value", registry.Latest); err != nil || v.Version != 2 {
		t.Errorf("version: %+v %v", v, err)
	}
	if _, err := c.Versions(ctx, "nobody"); !registry.NotFound(err) {
		t.Errorf("unknown subject: %v", err)
	}
}

func TestNoAddressNoClient(t *testing.T) {
	if _, err := registry.New(config.SchemaRegistry{}, nil); err == nil {
		t.Error("a client without an address")
	}
}

func TestAnAvroSchemaIsIndentedAndAProtobufOneIsNot(t *testing.T) {
	got := registry.Pretty(registry.Avro, `{"type":"record","fields":[{"name":"a","type":"string"}]}`)
	want := "{\n  \"type\": \"record\",\n  \"fields\": [\n    {\n      \"name\": \"a\",\n      \"type\": \"string\"\n    }\n  ]\n}"
	if got != want {
		t.Errorf("avro:\n%s", got)
	}
	// The order of the keys is the one of the schema.
	if got := registry.Pretty(registry.JSONSchema, `{"z":1,"a":2}`); got != "{\n  \"z\": 1,\n  \"a\": 2\n}" {
		t.Errorf("order: %s", got)
	}
	if got := registry.Pretty(registry.Protobuf, "syntax = \"proto3\";\nmessage A {}\n"); got != "syntax = \"proto3\";\nmessage A {}\n" {
		t.Errorf("protobuf: %q", got)
	}
	if got := registry.Pretty(registry.Avro, "not json"); got != "not json" {
		t.Errorf("not JSON: %q", got)
	}
}

func TestAnAnswerThatIsNotTheAPIIsARegistryErrorNotASilentOne(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("<html>a proxy answers</html>"))
	}))
	defer srv.Close()
	c, _ := registry.New(config.SchemaRegistry{URLs: []string{srv.URL}}, nil)
	_, err := c.Subjects(context.Background())
	var e *registry.Error
	if !errors.As(err, &e) || e.Status != 200 || registry.Unreachable(err) || !strings.Contains(err.Error(), "not what the API says") {
		t.Errorf("a page that is not JSON: %v", err)
	}
	// What is not JSON and is refused says what it says, on one line, and not too long.
	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "<html>\n  forbidden "+strings.Repeat("x", 1000)+"\n</html>", http.StatusForbidden)
	}))
	defer srv2.Close()
	c, _ = registry.New(config.SchemaRegistry{URLs: []string{srv2.URL}}, nil)
	_, err = c.Subjects(context.Background())
	if !errors.As(err, &e) || e.Status != 403 || strings.Contains(err.Error(), "\n") || len(err.Error()) > 400 || !strings.Contains(err.Error(), "forbidden") {
		t.Errorf("a refusal that is not JSON: %v", err)
	}
}

func TestTheClientReadsWhereASchemaIsRegistered(t *testing.T) {
	c, _ := demo(t, config.SchemaRegistry{})
	ctx := context.Background()
	orders, err := c.Version(ctx, "orders-value", 2)
	if err != nil {
		t.Fatal(err)
	}
	places, err := c.SubjectsOfID(ctx, orders.ID)
	if err != nil || !slices.Equal(places, []registry.SubjectVersion{{Subject: "orders-value", Version: 2}}) {
		t.Errorf("places: %v %v", places, err)
	}
	// One identifier, two subjects.
	key, _ := c.Version(ctx, "orders-key", 1)
	if places, err = c.SubjectsOfID(ctx, key.ID); err != nil || len(places) != 2 || places[1].Subject != "payments-key" {
		t.Errorf("shared schema: %v %v", places, err)
	}
	if _, err = c.SubjectsOfID(ctx, 999); !registry.NotFound(err) {
		t.Errorf("unknown schema: %v", err)
	}
}

const (
	orderBase = `{"type":"record","name":"Order","namespace":"shop.orders","fields":[{"name":"id","type":"string"},{"name":"customer","type":"string"},{"name":"amount","type":"double"},{"name":"currency","type":"string"},{"name":"channel","type":"string","default":"web"}`
)

func TestASchemaIsTestedAgainstASubjectAndNothingIsRegistered(t *testing.T) {
	c, _ := demo(t, config.SchemaRegistry{})
	ctx := context.Background()

	ok, err := c.Compatibility(ctx, "orders-value", registry.Latest, registry.Schema{Type: registry.Avro, Schema: orderBase + `,{"name":"note","type":"string","default":""}]}`})
	if err != nil || !ok.Compatible || len(ok.Messages) != 0 {
		t.Fatalf("compatible: %+v %v", ok, err)
	}
	// The reasons of the registry come with the answer.
	bad, err := c.Compatibility(ctx, "orders-value", 2, registry.Schema{Schema: orderBase + `,{"name":"region","type":"string"}]}`})
	if err != nil || bad.Compatible || len(bad.Messages) != 1 || !strings.Contains(bad.Messages[0], "region") {
		t.Fatalf("incompatible: %+v %v", bad, err)
	}
	// Against a subject of another type, the type is what differs.
	other, err := c.Compatibility(ctx, "payments-value", registry.Latest, registry.Schema{Type: registry.JSONSchema, Schema: `{"type":"object"}`})
	if err != nil || other.Compatible || len(other.Messages) != 1 || !strings.Contains(other.Messages[0], "TYPE_MISMATCH") {
		t.Fatalf("another type: %+v %v", other, err)
	}
	// A subject the registry does not have is told apart from a version it does not have.
	_, err = c.Compatibility(ctx, "nobody", registry.Latest, registry.Schema{Schema: orderBase + `]}`})
	if !registry.SubjectNotFound(err) || !registry.NotFound(err) {
		t.Errorf("unknown subject: %v", err)
	}
	_, err = c.Compatibility(ctx, "orders-value", 9, registry.Schema{Schema: orderBase + `]}`})
	if registry.SubjectNotFound(err) || !registry.NotFound(err) {
		t.Errorf("unknown version: %v", err)
	}
	// A schema that is not one is refused by the registry, which is not a fault of it.
	_, err = c.Compatibility(ctx, "orders-value", registry.Latest, registry.Schema{Schema: "{not json"})
	if !registry.Refused(err) || registry.Unreachable(err) || registry.NotFound(err) {
		t.Errorf("not a schema: %v", err)
	}
	if v, err := c.Versions(ctx, "orders-value"); err != nil || !slices.Equal(v, []int{1, 2}) {
		t.Errorf("versions after the tests: %v %v", v, err)
	}
	if s, err := c.Subjects(ctx); err != nil || len(s) != 8 {
		t.Errorf("subjects after the tests: %v %v", s, err)
	}
}

// What is sent: the body, its type, and the verbose flag that gives the reasons.
func TestTheTestOfASchemaSendsTheSchemaItsTypeAndItsReferences(t *testing.T) {
	var path, query, method, content, auth, body atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		path.Store(r.URL.EscapedPath())
		query.Store(r.URL.RawQuery)
		method.Store(r.Method)
		content.Store(r.Header.Get("Content-Type"))
		auth.Store(r.Header.Get("Authorization"))
		body.Store(string(data))
		w.Write([]byte(`{"is_compatible":true}`))
	}))
	defer srv.Close()
	c, _ := registry.New(config.SchemaRegistry{URLs: []string{srv.URL}, Token: "tok"}, nil)
	refs := []registry.Reference{{Name: "common/money.proto", Subject: "common-money", Version: 1}}
	res, err := c.Compatibility(context.Background(), "a/b", registry.Latest, registry.Schema{Type: registry.Protobuf, Schema: `syntax = "proto3";`, References: refs})
	if err != nil || !res.Compatible || res.Messages != nil {
		t.Fatalf("answer: %+v %v", res, err)
	}
	if path.Load() != "/compatibility/subjects/a%2Fb/versions/latest" || query.Load() != "verbose=true" || method.Load() != "POST" ||
		content.Load() != "application/vnd.schemaregistry.v1+json" || auth.Load() != "Bearer tok" {
		t.Errorf("request: %v %v?%v %v %v", method.Load(), path.Load(), query.Load(), content.Load(), auth.Load())
	}
	if want := `{"schema":"syntax = \"proto3\";","schemaType":"PROTOBUF","references":[{"name":"common/money.proto","subject":"common-money","version":1}]}`; body.Load() != want {
		t.Errorf("body: %v", body.Load())
	}
	// Avro is the type the registry takes when none is said.
	if _, err = c.Compatibility(context.Background(), "s", 3, registry.Schema{Type: registry.Avro, Schema: `"string"`}); err != nil || body.Load() != `{"schema":"\"string\""}` || path.Load() != "/compatibility/subjects/s/versions/3" {
		t.Errorf("avro: %v %v %v", body.Load(), path.Load(), err)
	}
}

func TestTheLevelsAreSetAndRemoved(t *testing.T) {
	c, _ := demo(t, config.SchemaRegistry{})
	ctx := context.Background()
	if err := c.SetLevel(ctx, "orders-value", "FULL_TRANSITIVE"); err != nil {
		t.Fatal(err)
	}
	if own, err := c.OwnLevel(ctx, "orders-value"); err != nil || own != "FULL_TRANSITIVE" {
		t.Errorf("own: %q %v", own, err)
	}
	if err := c.DeleteLevel(ctx, "orders-value"); err != nil {
		t.Fatal(err)
	}
	if own, err := c.OwnLevel(ctx, "orders-value"); err != nil || own != "" {
		t.Errorf("own after the removal: %q %v", own, err)
	}
	if l, err := c.Level(ctx, "orders-value"); err != nil || l != "BACKWARD" {
		t.Errorf("effective after the removal: %q %v", l, err)
	}
	// The global level has no subject.
	if err := c.SetLevel(ctx, "", "NONE"); err != nil {
		t.Fatal(err)
	}
	if l, err := c.Level(ctx, ""); err != nil || l != "NONE" {
		t.Errorf("global: %q %v", l, err)
	}
	if l, err := c.Level(ctx, "orders-value"); err != nil || l != "NONE" {
		t.Errorf("a subject follows it: %q %v", l, err)
	}
	// What the registry refuses is told with its reason; so is a level that was never set.
	if err := c.SetLevel(ctx, "orders-value", "STRICT"); !registry.Refused(err) || !strings.Contains(err.Error(), "Invalid compatibility level") {
		t.Errorf("a level that is not one: %v", err)
	}
	if err := c.DeleteLevel(ctx, "orders-value"); !registry.NotFound(err) || registry.SubjectNotFound(err) {
		t.Errorf("removing a level that is not set: %v", err)
	}
}

// A write is sent to the next address when the first does not answer, as a read is.
func TestALevelIsSetOnTheAddressThatAnswers(t *testing.T) {
	var got atomic.Value
	good := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		got.Store(r.Method + " " + r.URL.Path + " " + string(data))
		w.Write([]byte(`{"compatibility":"FULL"}`))
	}))
	defer good.Close()
	busy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "busy", http.StatusServiceUnavailable)
	}))
	defer busy.Close()
	c, _ := registry.New(config.SchemaRegistry{URLs: []string{busy.URL, good.URL}}, nil)
	if err := c.SetLevel(context.Background(), "s", "FULL"); err != nil || got.Load() != `PUT /config/s {"compatibility":"FULL"}` {
		t.Errorf("set: %v %v", got.Load(), err)
	}
	if err := c.DeleteLevel(context.Background(), "s"); err != nil || got.Load() != "DELETE /config/s " {
		t.Errorf("delete: %v %v", got.Load(), err)
	}
}

// A schema comes from the registry, written by whoever may: nested to 10,000 levels (20 KB) it would
// be about 200 MB once laid out. Past 32 levels it is given compact.
func TestAnAvroSchemaNestedToTheLimitIsNotIndentedToAHugeText(t *testing.T) {
	deep := strings.Repeat(`{"a":`, 10_000) + "1" + strings.Repeat("}", 10_000)
	for _, typ := range []string{registry.Avro, registry.JSONSchema} {
		if got := registry.Pretty(typ, deep); got != deep {
			t.Errorf("%s: %d bytes", typ, len(got))
		}
	}
}

// The contexts are read from /contexts (404 is none: Karapace), and a schema is read within one by the subject qualified with it.
func TestTheClientReadsTheContextsAndASchemaWithinOne(t *testing.T) {
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.RequestURI())
		switch {
		case r.URL.Path == "/contexts":
			_, _ = io.WriteString(w, `[".",".paris"]`)
		case r.URL.Path == "/schemas/ids/42":
			_, _ = io.WriteString(w, `{"schema":"\"string\""}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c, err := registry.New(config.SchemaRegistry{URLs: []string{srv.URL}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if got, err := c.Contexts(ctx); err != nil || !slices.Equal(got, []string{".", ".paris"}) {
		t.Fatalf("contexts: %v %v", got, err)
	}
	if s, err := c.SchemaByIDIn(ctx, 42, ".paris"); err != nil || s.ID != 42 {
		t.Fatalf("in a context: %+v %v", s, err)
	}
	for _, in := range []string{"", registry.DefaultContext} {
		if _, err := c.SchemaByIDIn(ctx, 42, in); err != nil {
			t.Fatalf("context %q: %v", in, err)
		}
	}
	want := []string{"/contexts", "/schemas/ids/42?subject=%3A.paris%3A", "/schemas/ids/42", "/schemas/ids/42"}
	if !slices.Equal(asked, want) {
		t.Errorf("asked %v, want %v", asked, want)
	}
	// A registry without the route has no context.
	none := httptest.NewServer(http.NotFoundHandler())
	defer none.Close()
	k, _ := registry.New(config.SchemaRegistry{URLs: []string{none.URL}}, nil)
	if got, err := k.Contexts(ctx); err != nil || len(got) != 0 {
		t.Errorf("no route: %v %v", got, err)
	}
}

// The fake registry has two contexts besides the default one: the identifier 1 is a schema of each.
func TestTheFakeRegistryHasTwoContextsWithTheirOwnIdentifiers(t *testing.T) {
	srv := httptest.NewServer(fake.DemoContexts())
	defer srv.Close()
	c, _ := registry.New(config.SchemaRegistry{URLs: []string{srv.URL}}, nil)
	ctx := context.Background()
	if got, err := c.Contexts(ctx); err != nil || !slices.Equal(got, []string{".", ".paris", ".reprise-2025"}) {
		t.Fatalf("contexts: %v %v", got, err)
	}
	def, err := c.SchemaByIDIn(ctx, 1, "")
	paris, err2 := c.SchemaByIDIn(ctx, 1, ".paris")
	rep, err3 := c.SchemaByIDIn(ctx, 1, ".reprise-2025")
	if err != nil || err2 != nil || err3 != nil {
		t.Fatal(err, err2, err3)
	}
	if def.Schema == paris.Schema || paris.Schema == rep.Schema || !strings.Contains(paris.Schema, "Paris") {
		t.Errorf("one identifier, three schemas expected: %q %q %q", def.Schema, paris.Schema, rep.Schema)
	}
	if _, err := c.SchemaByIDIn(ctx, 2, ".paris"); !registry.NotFound(err) {
		t.Errorf("unknown in the context: %v", err)
	}
	// Without context, the demonstration registry lists only the default one.
	plain := httptest.NewServer(fake.Demo())
	defer plain.Close()
	p, _ := registry.New(config.SchemaRegistry{URLs: []string{plain.URL}}, nil)
	if got, _ := p.Contexts(ctx); !slices.Equal(got, []string{"."}) {
		t.Errorf("plain: %v", got)
	}
}

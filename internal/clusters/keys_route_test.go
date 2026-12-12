package clusters

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"koncierge/internal/config"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

func keysRouteRig(t *testing.T) *maskRig {
	t.Helper()
	return newMaskRig(t)
}

func (m *maskRig) keys(p *person, topic, query string) (int, keysOut, string) {
	m.t.Helper()
	req, _ := http.NewRequest("POST", p.r.srv.URL+"/api/v1/clusters/demo/topics/"+topic+"/messages/keys"+query, nil)
	req.Header.Set("X-CSRF-Token", p.csrf)
	req.Header.Set("X-Requested-With", "koncierge")
	resp, err := p.http.Do(req)
	if err != nil {
		m.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	var out keysOut
	json.Unmarshal(b, &out)
	return resp.StatusCode, out, string(b)
}

// The keys of the last minutes are counted, with their share, on a topic that no rule hides.
func TestKeysRouteCountsTheKeysOfTheWindow(t *testing.T) {
	m := keysRouteRig(t)
	for _, k := range []string{"client-0", "client-0", "client-0", "client-1"} {
		m.produce("hot-events", k, []byte(`{"id":1}`))
	}
	status, out, body := m.keys(m.alice, "hot-events", "?window=10m")
	if status != 200 || out.KeyHidden || len(out.Keys) == 0 || out.Keys[0].Key != "client-0" || out.Keys[0].Messages < 3 {
		t.Fatalf("%d %s", status, body)
	}
	if out.Keys[0].Size == nil || *out.Keys[0].Size != len("client-0") {
		t.Errorf("size: %s", body)
	}
}

// A key that a rule hides for the caller: no key, no size, no distinct count; only the messages with and without one. The exempted
// account reads the keys.
func TestKeysRouteHiddenKeyGivesNoKeyNorSize(t *testing.T) {
	m := keysRouteRig(t)
	for _, k := range []string{"tok-alpha", "tok-alpha", "tok-beta"} {
		m.produce("legacy-events", k, []byte(`{"id":1}`))
	}
	status, out, body := m.keys(m.alice, "legacy-events", "")
	if status != 200 || !out.KeyHidden || out.Messages != 3 || len(out.Keys) != 0 || out.Distinct != 0 {
		t.Fatalf("%d %s", status, body)
	}
	if strings.Contains(body, "tok-") || strings.Contains(body, `"size"`) || strings.Contains(body, "rest_") {
		t.Errorf("a key, a size or a count of keys leaked: %s", body)
	}
	if _, clear, _ := m.keys(m.carol, "legacy-events", ""); clear.KeyHidden || len(clear.Keys) != 2 {
		t.Errorf("exempted: %+v", clear)
	}
}

// One analysis at a time on a cluster, and a window that is not one is refused.
func TestKeysRouteOneAtATimeAndKnownWindows(t *testing.T) {
	m := keysRouteRig(t)
	m.c.keysBusy.Store(true)
	if status, _, body := m.keys(m.alice, "hot-events", ""); status != 409 {
		t.Errorf("busy: %d %s", status, body)
	}
	m.c.keysBusy.Store(false)
	if status, _, _ := m.keys(m.alice, "hot-events", "?window=5m"); status != 400 {
		t.Errorf("window: %d", status)
	}
	if status, _, body := m.keys(m.alice, "hot-events", ""); status != 200 || m.c.keysBusy.Load() {
		t.Errorf("free after: %d %s", status, body)
	}
}

// slowKeys is a log that gives a message of the partition every few milliseconds, and calls before reports the first time it is read.
type probeSource struct {
	source.Source
	once  sync.Once
	first func()
	every time.Duration
}

func (s *probeSource) Scan(ctx context.Context, topic string, p int32, from int64, fn func(source.Record) bool) error {
	s.once.Do(func() {
		if s.first != nil {
			s.first()
		}
	})
	if s.every == 0 {
		return s.Source.Scan(ctx, topic, p, from, fn)
	}
	return s.Source.Scan(ctx, topic, p, from, func(r source.Record) bool {
		select {
		case <-ctx.Done():
			return false
		case <-time.After(s.every):
		}
		return fn(r)
	})
}

func keysAudits(m *maskRig) []store.AuditEntry {
	all, _ := m.server.Store().AuditsOf(context.Background(), "demo/hot-events", 10, 0)
	return all
}

// The analysis is journaled before anything is read: when the log is first read, the entry is already there.
func TestKeysRouteAuditIsWrittenBeforeTheReading(t *testing.T) {
	m := keysRouteRig(t)
	m.produce("hot-events", "client-0", []byte(`{"id":1}`))
	var atFirstRead int
	m.c.src = &probeSource{Source: m.c.src, first: func() {
		for _, e := range keysAudits(m) {
			if e.Action == "messages.keys" {
				atFirstRead++
			}
		}
	}}
	if status, _, body := m.keys(m.alice, "hot-events", ""); status != 200 || atFirstRead != 1 {
		t.Fatalf("%d, entries seen at the first read: %d, %s", status, atFirstRead, body)
	}
}

// A masking that changes while the keys are read gives 409, and nothing of what was counted.
func TestKeysRouteMaskingChangedWhileReadingGives409(t *testing.T) {
	m := keysRouteRig(t)
	m.produce("hot-events", "client-0", []byte(`{"id":1}`))
	m.c.src = &probeSource{Source: m.c.src, first: func() { m.clusters.SetMasking(nil) }}
	status, _, body := m.keys(m.alice, "hot-events", "")
	if status != 409 || strings.Contains(body, "client-0") || !strings.Contains(body, "masking_changed") {
		t.Fatalf("%d %s", status, body)
	}
	if m.c.keysBusy.Load() {
		t.Error("the analysis is still marked as running")
	}
}

// The author stops an analysis by its id: it ends, tells that it was stopped, and the memory for MCP says that what it holds is partial.
// The log gives one message and holds the reading until it is stopped: no clock decides the order.
func TestKeysRouteStopsByID(t *testing.T) {
	m := keysRouteRig(t)
	for i := 0; i < 6; i++ {
		m.produce("hot-events", "client-0", []byte(`{"id":1}`))
	}
	hold := &holdSource{Source: m.c.src, emitted: make(chan struct{})}
	m.c.src = hold
	type answer struct {
		status int
		out    keysOut
	}
	done := make(chan answer, 1)
	go func() {
		status, out, _ := m.keys(m.alice, "hot-events", "?id=stop-me")
		done <- answer{status, out}
	}()
	<-hold.emitted
	// The stop is the real route of the readings in flight.
	for m.delAs(m.alice, "/api/v1/clusters/demo/topics/hot-events/messages/running/stop-me") != http.StatusNoContent {
	}
	a := <-done
	if a.status != 200 || !a.out.Stopped {
		t.Errorf("%d %+v", a.status, a.out)
	}
	m.c.analyses.mu.Lock()
	defer m.c.analyses.mu.Unlock()
	kept := 0
	for _, e := range m.c.analyses.keys {
		kept++
		if !e.Stopped {
			t.Errorf("the memory does not say that the count was stopped: %+v", e)
		}
	}
	if kept != 1 {
		t.Errorf("entries kept: %d", kept)
	}
}

func keysHashRig(t *testing.T) *maskRig {
	t.Helper()
	path := filepath.Join(t.TempDir(), "hash.key")
	if err := os.WriteFile(path, []byte("0123456789abcdef0123456789abcdef\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	m := newMaskRigYAML(t, "auth:\n  mode: local\nmasking:\n  hash_key_file: "+path+"\n"+`  rules:
    - {name: key-hash, topics: [hot-events], fields: [key], method: hash, category: pii}
  exempt:
    users: [carol]
clusters:
  - {id: demo, sim: small, schema_registry: {sim: true}}
`)
	return m
}

var keyPrint = regexp.MustCompile(`^h:[0-9a-f]{16}$`)

// Under the method hash, with its key, the keys are counted by their fingerprint: the same key, the same fingerprint, and no key, no
// size, in clear in the answer. Without the key of the method, hash hides as all does.
func TestKeysRouteHashedKeyIsToldByItsFingerprint(t *testing.T) {
	m := keysHashRig(t)
	for _, k := range []string{"client-0", "client-0", "client-0", "client-1"} {
		m.produce("hot-events", k, []byte(`{"id":1}`))
	}
	status, out, body := m.keys(m.alice, "hot-events", "")
	if status != 200 || out.KeyHidden || !out.KeyHashed || len(out.Keys) != 2 || out.Keys[0].Messages != 3 || out.Keys[1].Messages != 1 {
		t.Fatalf("%d %s", status, body)
	}
	for _, k := range out.Keys {
		if !keyPrint.MatchString(k.Key) || k.Size != nil {
			t.Errorf("key %+v", k)
		}
	}
	if strings.Contains(body, "client-") || strings.Contains(body, `"size"`) {
		t.Errorf("a key in clear or a size: %s", body)
	}
	if _, clear, _ := m.keys(m.carol, "hot-events", ""); clear.KeyHashed || len(clear.Keys) != 2 || clear.Keys[0].Key != "client-0" {
		t.Errorf("exempted: %+v", clear)
	}
	if tx := m.one(m.alice, "hot-events", m.produce("hot-events", "client-1", []byte(`{"id":1}`))); tx.Key.Text != out.Keys[1].Key {
		t.Errorf("the fingerprint is not the one of the reading: %q, %q", tx.Key.Text, out.Keys[1].Key)
	}

	nokey := keysHashRig(t)
	nokey.clusters.SetMasking([]config.MaskRule{{Name: "key-hash", Topics: []string{"hot-events"}, Fields: []string{"key"}, Method: "hash", Category: "pii"}})
	for _, k := range []string{"client-0", "client-1"} {
		nokey.produce("hot-events", k, []byte(`{"id":1}`))
	}
	if status, out, body := nokey.keys(nokey.alice, "hot-events", ""); status != 200 || !out.KeyHidden || out.KeyHashed || len(out.Keys) != 0 || strings.Contains(body, "client-") {
		t.Errorf("hash without its key: %d %s", status, body)
	}
}

// Under hash, a key that the reading shows as the mark (an object) is not told apart by the analysis either: no equality the reading refuses.
func TestKeysRouteHashedObjectKeysAreNotToldApart(t *testing.T) {
	m := keysHashRig(t)
	for _, k := range []string{`{"id":1}`, `{"id":2}`, `{"id":2}`} {
		m.produce("hot-events", k, []byte(`{"v":1}`))
	}
	status, out, body := m.keys(m.alice, "hot-events", "")
	if status != 200 || len(out.Keys) != 1 || out.Keys[0].Messages != 3 || keyPrint.MatchString(out.Keys[0].Key) {
		t.Fatalf("%d %s", status, body)
	}
}

// keysNumbers reads the numbers of the keys that the analysis route gives back to the caller (nil: none kept).
func (m *maskRig) keysNumbers(p *person, topic string) (map[string]any, string) {
	m.t.Helper()
	_, body := m.analysis(p, topic)
	var o struct {
		Keys map[string]any `json:"keys"`
	}
	if err := json.Unmarshal([]byte(body), &o); err != nil {
		m.t.Fatal(err)
	}
	return o.Keys, body
}

// Decision 14: after a count of the caller, the analysis route gives the numbers, never a key nor a size; before it, none; another account
// has none.
func TestKeysNumbersAreKeptForTheCaller(t *testing.T) {
	m := keysRouteRig(t)
	for _, k := range []string{"client-0", "client-0", "client-0", "client-1"} {
		m.produce("hot-events", k, []byte(`{"id":1}`))
	}
	if k, body := m.keysNumbers(m.alice, "hot-events"); k != nil {
		t.Fatalf("nothing counted yet: %s", body)
	}
	if status, _, body := m.keys(m.alice, "hot-events", "?window=10m"); status != 200 {
		t.Fatalf("%d %s", status, body)
	}
	k, body := m.keysNumbers(m.alice, "hot-events")
	if k == nil || k["messages"] != float64(4) || k["distinct"] != float64(2) || k["window"] != "10m" || k["top_keys"] != float64(2) {
		t.Fatalf("numbers: %s", body)
	}
	for _, leak := range []string{"client-", `"size"`, `"key"`} {
		if strings.Contains(body, leak) {
			t.Errorf("the numbers hold %q: %s", leak, body)
		}
	}
	if k, _ := m.keysNumbers(m.carol, "hot-events"); k != nil {
		t.Error("the count of another account")
	}
}

// A key that a rule hides: the numbers say only the messages with and without a key (no distinct count, no share of the first keys).
func TestKeysNumbersUnderAHiddenKeyHoldNoCountOfKeys(t *testing.T) {
	m := keysRouteRig(t)
	for _, k := range []string{"tok-alpha", "tok-alpha", "tok-beta"} {
		m.produce("legacy-events", k, []byte(`{"id":1}`))
	}
	m.keys(m.alice, "legacy-events", "")
	k, body := m.keysNumbers(m.alice, "legacy-events")
	if k == nil || k["messages"] != float64(3) {
		t.Fatalf("numbers: %s", body)
	}
	for _, leak := range []string{"tok-", "distinct", "top_", `"size"`} {
		if strings.Contains(body, leak) {
			t.Errorf("a hidden key leaks %q: %s", leak, body)
		}
	}
}

// A masking that changes while the keys are read keeps no number (same refusal as the forms), and a change afterwards forgets them.
func TestKeysNumbersForgottenWhenTheMaskingChanges(t *testing.T) {
	m := keysRouteRig(t)
	m.produce("hot-events", "client-0", []byte(`{"id":1}`))
	m.keys(m.alice, "hot-events", "")
	if k, _ := m.keysNumbers(m.alice, "hot-events"); k == nil {
		t.Fatal("not kept")
	}
	m.clusters.SetMasking(nil)
	if k, body := m.keysNumbers(m.alice, "hot-events"); k != nil {
		t.Errorf("kept past a change of the masking: %s", body)
	}
	m.c.src = &probeSource{Source: m.c.src, first: func() { m.clusters.SetMasking(nil) }}
	if status, _, _ := m.keys(m.alice, "hot-events", ""); status != 409 {
		t.Fatalf("status %d", status)
	}
	if k, body := m.keysNumbers(m.alice, "hot-events"); k != nil {
		t.Errorf("kept after a 409: %s", body)
	}
}

// The numbers are kept under the lock that the clear takes: a masking that changes just before the store, after the handler looked, keeps none.
func TestKeysNumbersNeverKeptAfterTheMaskingChanged(t *testing.T) {
	m := keysRouteRig(t)
	k := analysisKey{topic: "hot-events", account: "alice"}
	gone := m.clusters.MaskingWatch()
	m.c.analyses.beforeStore = func() { m.clusters.SetMasking(nil) }
	m.c.analyses.putKeysUnlessGone(gone, k, keysSummary{Messages: 3})
	m.c.analyses.beforeStore = nil
	if _, ok := m.c.analyses.getKeys(k); ok {
		t.Error("numbers kept after the masking changed")
	}
}

// The window read is told by the clock of the server, and one partition may be asked for: only it is counted; a number that the topic
// does not have is refused.
func TestKeysRouteTellsTheWindowAndCountsOnePartition(t *testing.T) {
	m := keysRouteRig(t)
	for _, k := range []string{"client-0", "client-1", "client-2", "client-3"} {
		m.produce("hot-events", k, []byte(`{"id":1}`))
	}
	status, all, body := m.keys(m.alice, "hot-events", "?window=1h")
	if status != 200 || all.ToMs <= all.FromMs || all.ToMs-all.FromMs > int64(time.Hour/time.Millisecond)+60_000 || all.Partition != nil {
		t.Fatalf("%d %s", status, body)
	}
	if len(all.Partitions) < 2 {
		t.Fatalf("the topic has one partition: %s", body)
	}
	one := all.Partitions[len(all.Partitions)-1].Partition
	status, out, body := m.keys(m.alice, "hot-events", "?window=1h&partition="+strconv.Itoa(int(one)))
	if status != 200 || out.Partition == nil || *out.Partition != one || len(out.Partitions) != 1 || out.Partitions[0].Partition != one {
		t.Fatalf("%d %s", status, body)
	}
	for _, bad := range []string{"?partition=9999", "?partition=x", "?partition=-1"} {
		if status, _, body := m.keys(m.alice, "hot-events", bad); status != 400 {
			t.Errorf("%s: %d %s", bad, status, body)
		}
	}
}

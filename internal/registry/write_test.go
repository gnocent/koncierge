package registry_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"koncierge/internal/config"
	"koncierge/internal/registry"
	"koncierge/internal/registry/fake"
)

const (
	orderV3  = `{"type":"record","name":"Order","namespace":"shop.orders","fields":[{"name":"id","type":"string"},{"name":"customer","type":"string"},{"name":"amount","type":"double"},{"name":"currency","type":"string"},{"name":"channel","type":"string","default":"web"},{"name":"note","type":"string","default":""}]}`
	orderBad = `{"type":"record","name":"Order","namespace":"shop.orders","fields":[{"name":"id","type":"string"},{"name":"customer","type":"string"},{"name":"amount","type":"double"},{"name":"currency","type":"string"},{"name":"channel","type":"string","default":"web"},{"name":"region","type":"string"}]}`
)

// writable serves a demonstration registry that the test keeps hold of, to set its modes.
func writable(t *testing.T) (*registry.Client, *fake.Registry) {
	t.Helper()
	reg := fake.Demo()
	srv := httptest.NewServer(reg)
	t.Cleanup(srv.Close)
	c, err := registry.New(config.SchemaRegistry{URLs: []string{srv.URL}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return c, reg
}

func codeOf(err error) int {
	var e *registry.Error
	if errors.As(err, &e) {
		return e.Code
	}
	return -1
}

func TestASchemaIsRegisteredAndFoundAgain(t *testing.T) {
	c, _ := writable(t)
	ctx := context.Background()
	id, err := c.Register(ctx, "orders-value", registry.Schema{Type: registry.Avro, Schema: orderV3})
	if err != nil || id == 0 {
		t.Fatalf("register: %d %v", id, err)
	}
	found, err := c.Lookup(ctx, "orders-value", registry.Schema{Schema: orderV3})
	if err != nil || found.ID != id || found.Version != 3 || found.Subject != "orders-value" || found.Type != registry.Avro {
		t.Fatalf("lookup: %+v %v", found, err)
	}
	// The same schema is not registered again: the identifier is the same, and there is no version 4.
	if again, err := c.Register(ctx, "orders-value", registry.Schema{Schema: orderV3}); err != nil || again != id {
		t.Errorf("again: %d %v", again, err)
	}
	if v, _ := c.Versions(ctx, "orders-value"); !slices.Equal(v, []int{1, 2, 3}) {
		t.Errorf("versions: %v", v)
	}
	// A schema that the subject does not hold, a subject that does not exist: not found.
	if _, err := c.Lookup(ctx, "orders-value", registry.Schema{Schema: orderBad}); !registry.NotFound(err) || codeOf(err) != 40403 {
		t.Errorf("unknown schema: %v", err)
	}
	if _, err := c.Lookup(ctx, "nobody", registry.Schema{Schema: orderV3}); !registry.SubjectNotFound(err) {
		t.Errorf("unknown subject: %v", err)
	}
	// A first version creates the subject.
	if _, err := c.Register(ctx, "fresh-value", registry.Schema{Schema: orderBad}); err != nil {
		t.Errorf("a new subject: %v", err)
	}
}

func TestAnIncompatibleSchemaIsAConflictAndAnInvalidOneIsRefused(t *testing.T) {
	c, _ := writable(t)
	ctx := context.Background()
	_, err := c.Register(ctx, "orders-value", registry.Schema{Schema: orderBad})
	if !registry.Conflict(err) || registry.Unreachable(err) || !strings.Contains(err.Error(), "region") {
		t.Errorf("incompatible: %v", err)
	}
	if _, err := c.Register(ctx, "orders-value", registry.Schema{Schema: "{not json"}); !registry.Refused(err) || codeOf(err) != 42201 {
		t.Errorf("invalid: %v", err)
	}
	if v, _ := c.Versions(ctx, "orders-value"); !slices.Equal(v, []int{1, 2}) {
		t.Errorf("versions: %v", v)
	}
}

func TestAVersionIsDeletedSoftlyThenForGood(t *testing.T) {
	c, _ := writable(t)
	ctx := context.Background()

	// For good first: the registry wants the soft deletion before.
	if _, err := c.DeleteVersion(ctx, "orders-value", 1, true); codeOf(err) != 40407 {
		t.Errorf("permanent first: %v", err)
	}
	if n, err := c.DeleteVersion(ctx, "orders-value", 1, false); err != nil || n != 1 {
		t.Fatalf("soft: %d %v", n, err)
	}
	if v, _ := c.Versions(ctx, "orders-value"); !slices.Equal(v, []int{2}) {
		t.Errorf("versions: %v", v)
	}
	if v, err := c.AllVersions(ctx, "orders-value"); err != nil || !slices.Equal(v, []int{1, 2}) {
		t.Errorf("all versions: %v %v", v, err)
	}
	if _, err := c.Version(ctx, "orders-value", 1); !registry.NotFound(err) || codeOf(err) != 40402 {
		t.Errorf("the version is out of sight: %v", err)
	}
	if s, err := c.AnyVersion(ctx, "orders-value", 1); err != nil || s.Version != 1 || strings.Contains(s.Schema, "channel") {
		t.Errorf("read a deleted version: %+v %v", s, err)
	}
	if _, err := c.DeleteVersion(ctx, "orders-value", 1, false); codeOf(err) != 40406 {
		t.Errorf("soft twice: %v", err)
	}
	if _, err := c.DeleteVersion(ctx, "orders-value", 9, false); codeOf(err) != 40402 {
		t.Errorf("unknown version: %v", err)
	}
	if _, err := c.DeleteVersion(ctx, "nobody", 1, false); !registry.SubjectNotFound(err) {
		t.Errorf("unknown subject: %v", err)
	}
	if n, err := c.DeleteVersion(ctx, "orders-value", 1, true); err != nil || n != 1 {
		t.Fatalf("permanent: %d %v", n, err)
	}
	if v, _ := c.AllVersions(ctx, "orders-value"); !slices.Equal(v, []int{2}) {
		t.Errorf("all versions after: %v", v)
	}
	// A number is not given again.
	if _, err := c.Register(ctx, "orders-value", registry.Schema{Schema: orderV3}); err != nil {
		t.Fatal(err)
	}
	if v, _ := c.Versions(ctx, "orders-value"); !slices.Equal(v, []int{2, 3}) {
		t.Errorf("versions: %v", v)
	}
}

func TestASubjectIsDeletedSoftlyThenForGood(t *testing.T) {
	c, _ := writable(t)
	ctx := context.Background()
	if _, err := c.DeleteSubject(ctx, "orders-value", true); codeOf(err) != 40405 {
		t.Errorf("permanent first: %v", err)
	}
	got, err := c.DeleteSubject(ctx, "orders-value", false)
	if err != nil || !slices.Equal(got, []int{1, 2}) {
		t.Fatalf("soft: %v %v", got, err)
	}
	if s, _ := c.Subjects(ctx); slices.Contains(s, "orders-value") || len(s) != 7 {
		t.Errorf("subjects: %v", s)
	}
	if s, err := c.AllSubjects(ctx); err != nil || !slices.Contains(s, "orders-value") || len(s) != 8 {
		t.Errorf("all subjects: %v %v", s, err)
	}
	if _, err := c.Versions(ctx, "orders-value"); !registry.SubjectNotFound(err) {
		t.Errorf("versions of a deleted subject: %v", err)
	}
	if v, err := c.AllVersions(ctx, "orders-value"); err != nil || !slices.Equal(v, []int{1, 2}) {
		t.Errorf("all versions: %v %v", v, err)
	}
	if s, err := c.AnyVersion(ctx, "orders-value", registry.Latest); err != nil || s.Version != 2 {
		t.Errorf("latest of a deleted subject: %+v %v", s, err)
	}
	if _, err := c.DeleteSubject(ctx, "orders-value", false); codeOf(err) != 40404 {
		t.Errorf("soft twice: %v", err)
	}
	if _, err := c.DeleteSubject(ctx, "nobody", false); !registry.SubjectNotFound(err) {
		t.Errorf("unknown: %v", err)
	}
	if got, err := c.DeleteSubject(ctx, "orders-value", true); err != nil || !slices.Equal(got, []int{1, 2}) {
		t.Fatalf("permanent: %v %v", got, err)
	}
	if s, _ := c.AllSubjects(ctx); slices.Contains(s, "orders-value") {
		t.Errorf("still there: %v", s)
	}
}

func TestASchemaThatOthersReferToIsNotDeleted(t *testing.T) {
	c, _ := writable(t)
	ctx := context.Background()
	ids, err := c.ReferencedBy(ctx, "common-money", 1)
	pay, _ := c.Version(ctx, "payments-value", registry.Latest)
	if err != nil || !slices.Equal(ids, []int{pay.ID}) {
		t.Fatalf("referenced by: %v %v (payments %d)", ids, err, pay.ID)
	}
	where, err := c.SubjectsOfID(ctx, ids[0])
	if err != nil || len(where) != 1 || where[0] != (registry.SubjectVersion{Subject: "payments-value", Version: 1}) {
		t.Errorf("where: %v %v", where, err)
	}
	if ids, err := c.ReferencedBy(ctx, "orders-value", 1); err != nil || len(ids) != 0 {
		t.Errorf("nobody refers to orders: %v %v", ids, err)
	}
	if _, err := c.DeleteVersion(ctx, "common-money", 1, false); codeOf(err) != 42206 || !registry.Refused(err) {
		t.Errorf("a version: %v", err)
	}
	if _, err := c.DeleteSubject(ctx, "common-money", false); codeOf(err) != 42206 {
		t.Errorf("a subject: %v", err)
	}
	// Once the one that refers is deleted, the other goes.
	if _, err := c.DeleteSubject(ctx, "payments-value", false); err != nil {
		t.Fatal(err)
	}
	if _, err := c.DeleteSubject(ctx, "common-money", false); err != nil {
		t.Errorf("after: %v", err)
	}
}

func TestTheModeOfASubjectWinsOverTheGlobalOne(t *testing.T) {
	c, reg := writable(t)
	ctx := context.Background()
	if m, err := c.SubjectMode(ctx, "orders-value"); err != nil || m != "READWRITE" {
		t.Errorf("follows the global: %q %v", m, err)
	}
	reg.SetMode("", "READONLY")
	if m, _ := c.SubjectMode(ctx, "orders-value"); m != "READONLY" {
		t.Errorf("global: %q", m)
	}
	if m, _ := c.Mode(ctx); m != "READONLY" {
		t.Errorf("global mode: %q", m)
	}
	reg.SetMode("orders-value", "READWRITE")
	if m, _ := c.SubjectMode(ctx, "orders-value"); m != "READWRITE" {
		t.Errorf("its own: %q", m)
	}
	if m, _ := c.SubjectMode(ctx, "orders-key"); m != "READONLY" {
		t.Errorf("another subject: %q", m)
	}
	if !registry.ReadOnly("READONLY") || !registry.ReadOnly("READONLY_OVERRIDE") || registry.ReadOnly("IMPORT") {
		t.Error("ReadOnly")
	}

	// The registry refuses the writes in READONLY: its own mode decides.
	if _, err := c.Register(ctx, "orders-key", registry.Schema{Schema: `{"type":"int"}`}); codeOf(err) != 42205 {
		t.Errorf("register: %v", err)
	}
	if _, err := c.DeleteSubject(ctx, "orders-key", false); codeOf(err) != 42205 {
		t.Errorf("delete subject: %v", err)
	}
	if _, err := c.DeleteVersion(ctx, "orders-key", 1, false); codeOf(err) != 42205 {
		t.Errorf("delete version: %v", err)
	}
	if _, err := c.Register(ctx, "orders-value", registry.Schema{Schema: orderV3}); err != nil {
		t.Errorf("a subject in READWRITE of its own: %v", err)
	}
}

// A write is sent to one address: when it is not answered, it may have been applied, and no
// other address is asked in its place.
func TestAWriteIsNotSentAgainToAnotherAddress(t *testing.T) {
	var busy, good atomic.Int32
	first := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		busy.Add(1)
		http.Error(w, "busy", http.StatusServiceUnavailable)
	}))
	defer first.Close()
	second := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		good.Add(1)
		if r.Method == http.MethodGet {
			w.Write([]byte(`["a"]`))
			return
		}
		w.Write([]byte(`{"id":7}`))
	}))
	defer second.Close()
	c, err := registry.New(config.SchemaRegistry{URLs: []string{first.URL, second.URL}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	_, err = c.Register(ctx, "a-value", registry.Schema{Schema: `{"type":"int"}`})
	if !registry.StateUnknown(err) || !registry.Unreachable(err) || !strings.Contains(err.Error(), "state unknown") {
		t.Fatalf("write: %v", err)
	}
	if _, err := c.DeleteSubject(ctx, "a-value", false); !registry.StateUnknown(err) {
		t.Errorf("delete subject: %v", err)
	}
	if _, err := c.DeleteVersion(ctx, "a-value", 1, false); !registry.StateUnknown(err) {
		t.Errorf("delete version: %v", err)
	}
	if busy.Load() != 3 || good.Load() != 0 {
		t.Fatalf("asked: first %d, second %d", busy.Load(), good.Load())
	}
	// A read passes on to the next address, as it always did, and a write goes there afterwards.
	if s, err := c.Subjects(ctx); err != nil || len(s) != 1 {
		t.Errorf("read: %v %v", s, err)
	}
	if id, err := c.Register(ctx, "a-value", registry.Schema{Schema: `{"type":"int"}`}); err != nil || id != 7 {
		t.Errorf("write after the read: %d %v", id, err)
	}
	// An address that is gone says the same: nothing says that the request did not arrive.
	second.Close()
	if _, err := c.Register(ctx, "a-value", registry.Schema{Schema: `{"type":"int"}`}); !registry.StateUnknown(err) {
		t.Errorf("closed: %v", err)
	}
	// A refusal of the registry is not an unknown state.
	if err := (&registry.Error{Status: 409}); registry.StateUnknown(err) || !registry.Conflict(err) {
		t.Errorf("a refusal: %v", err)
	}
}

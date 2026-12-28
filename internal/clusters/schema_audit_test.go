package clusters

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"

	"koncierge/internal/registry"
	"koncierge/internal/store"
)

// A history that cannot be read leaves the counts of the changes out: 0 would say that nothing changed.
func TestTheCountsOfChangesAreAbsentWhenTheHistoryIsNotRead(t *testing.T) {
	r := schemasRig(t)
	r.c.schemaSt.lastChanges = func(context.Context, int64) (map[string]store.SchemaLastChange, error) {
		return nil, errors.New("database is locked")
	}
	status, body := r.rawGet("/api/v1/clusters/demo/schemas")
	var out struct {
		Summary map[string]any `json:"summary"`
	}
	if err := json.Unmarshal(body, &out); status != 200 || err != nil {
		t.Fatalf("%d %v", status, err)
	}
	for _, k := range []string{"changed", "broken", "unsigned", "registered"} {
		if v, ok := out.Summary[k]; ok {
			t.Errorf("%s: %v", k, v)
		}
	}
}

// The listing of the minute is fresher than a detail: it says which subjects are deleted, and those it contradicts are read first.
func TestTheListingWinsOverAnOlderDetail(t *testing.T) {
	r, _ := stateRig(t, 150)
	r.c.schemaPass(r.ctx)
	r.c.schemaPass(r.ctx)
	const name = "s0149-value"
	s := &r.c.schemaSt
	s.mu.Lock()
	st := *s.subject[name]
	st.Detail.Versions, st.ReadMs = nil, r.clk.Now().UnixMilli()+1 // read last, and deleted then
	s.subject[name] = &st
	s.mu.Unlock()
	if it := r.c.schemaSnapshot().item(name); it.Deleted {
		t.Error("a subject made again stays deleted")
	}
	budget := schemaDetailBudget
	schemaDetailBudget = 1
	defer func() { schemaDetailBudget = budget }()
	r.c.schemaPass(r.ctx)
	if r.c.schemaSnapshot().subject[name].Detail.Deleted() {
		t.Error("the contradicted subject was not read first")
	}
}

// A reference that could not be read: nothing is counted nor compared, and it is said.
func TestAReferenceThatIsNotReadComparesNothing(t *testing.T) {
	main := `{"type":"object","properties":{"m":{"$ref":"money.json"}}}`
	ref := []registry.Reference{{Name: "money.json", Subject: "s", Version: 9}}
	shapes := []schemaShape{{Version: 1}}
	countShape(context.Background(), "s", shapes, 0, func(_ string, v int) (registry.Schema, error) {
		if v == 9 {
			return registry.Schema{}, errors.New("the registry answers 500")
		}
		return registry.Schema{Type: "JSON", Schema: main, References: ref}, nil
	})
	if shapes[0].Fields != nil || !shapes[0].Unread {
		t.Errorf("counted without its reference: %+v", shapes[0])
	}
	r := schemasRig(t)
	s := registry.Schema{Type: "JSON", Schema: main, References: []registry.Reference{{Name: "money.json", Subject: "nowhere", Version: 1}}}
	out, err := r.c.diffTexts(r.ctx, s, s)
	if err != nil || out.Comparable || out.Reason != unjudgedReference || out.Unjudged != unjudgedReference || out.Result != nil {
		t.Errorf("%v %+v", err, out)
	}
}

// A version whose text failed is tried again once its subject is read again.
func TestAnUnreadShapeIsTriedAgain(t *testing.T) {
	c := &Cluster{}
	d := schemaDetail{Versions: []int{1}, Shapes: []schemaShape{{Version: 1, Unread: true}}}
	c.schemaSt.subject = map[string]*subjectState{"s": {ReadMs: 1, Detail: d}}
	details := map[string]schemaDetail{"s": d}
	c.fillShapes([]string{"s"}, details)
	if !details["s"].missingShapes() || details["s"].Shapes[0].Unread {
		t.Errorf("%+v", details["s"].Shapes)
	}
}

// Without from and to, the last live version is compared, with the one before it; one that has none is not compared.
func TestTheDefaultDifferenceIsOfTheLastLiveVersion(t *testing.T) {
	r := schemasRig(t)
	s := &r.c.schemaSt
	s.mu.Lock()
	st := *s.subject["orders-value"]
	st.Detail.Versions, st.Detail.DeletedVersions = []int{1}, []int{2}
	st.Detail.Latest.Version = 1
	s.subject["orders-value"] = &st
	s.mu.Unlock()
	for _, q := range []string{"", "?to=1"} {
		status, body := r.rawGet("/api/v1/clusters/demo/schemas/orders-value/diff" + q)
		if status != http.StatusBadRequest || !strings.Contains(string(body), "no version before") {
			t.Errorf("%q: %d %s", q, status, body)
		}
	}
	var d diffOut
	if status := r.get("/api/v1/clusters/demo/schemas/orders-value/diff?from=2", &d); status != 200 || !slices.Equal([]int{d.From, d.To}, []int{2, 1}) {
		t.Errorf("%d %d -> %d", status, d.From, d.To)
	}
}

package clusters

import (
	"net/http"
	"net/url"
	"strconv"
	"sync/atomic"
	"testing"
)

func TestTheSearchFindsASchemaByItsIdentifierFromTheCollectionAndAsksTheRegistryOnlyOnTheClick(t *testing.T) {
	var asked atomic.Int64 // the collection reads several schemas at once
	r, _ := writeRig(t, func(rt http.RoundTripper) http.RoundTripper {
		return roundTripper(func(req *http.Request) (*http.Response, error) {
			asked.Add(1)
			return rt.RoundTrip(req)
		})
	})
	r.c.CollectSchemas(r.ctx)
	st := r.c.schemaSnapshot().subject["orders-value"]
	if st.Detail.Latest.ID == 0 {
		t.Fatalf("orders-value was not detailed: %+v", st)
	}
	id := st.Detail.Latest.ID
	asked.Store(0)
	for _, q := range []string{strconv.Itoa(id), "id " + strconv.Itoa(id), "#" + strconv.Itoa(id), "ID" + strconv.Itoa(id)} {
		var out struct {
			Items []searchHit `json:"items"`
		}
		if status := r.get("/api/v1/search?q="+url.QueryEscape(q), &out); status != 200 {
			t.Fatalf("%q: %d", q, status)
		}
		var found *searchHit
		for i, it := range out.Items {
			if it.Kind == "schema" && it.Value == "orders-value" {
				found = &out.Items[i]
			}
		}
		if found == nil || found.SchemaID != id || found.Version != st.Detail.Latest.Version || found.Cluster != "demo" {
			t.Errorf("%q: %+v", q, out.Items)
		}
	}
	if asked.Load() != 0 {
		t.Errorf("the registry was asked %d times while typing", asked.Load())
	}
	// An identifier that no last version carries finds no schema.
	var none struct {
		Items []searchHit `json:"items"`
	}
	r.get("/api/v1/search?q=987654", &none)
	for _, it := range none.Items {
		if it.Kind == "schema" {
			t.Errorf("unknown identifier: %+v", it)
		}
	}
	// The click: the registry says the schema and where it is.
	var got schemaByIDOut
	if status := r.get("/api/v1/clusters/demo/schema-ids/"+strconv.Itoa(id), &got); status != 200 || got.ID != id || len(got.Subjects) == 0 || got.Subjects[0].Subject != "orders-value" {
		t.Errorf("by id: %d %+v", status, got)
	}
	if status := r.get("/api/v1/clusters/demo/schema-ids/987654", nil); status != 404 {
		t.Errorf("unknown id: %d", status)
	}
	if status := r.get("/api/v1/clusters/demo/schema-ids/abc", nil); status != 400 {
		t.Errorf("bad id: %d", status)
	}
}

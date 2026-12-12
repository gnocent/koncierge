package clusters

import (
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"koncierge/internal/config"
	"koncierge/internal/registry"
	"koncierge/internal/registry/decode"
	"koncierge/internal/registry/fake"
	"koncierge/internal/source"
)

// A reading follows the context of the registry that it names: the same identifier is another schema there. The context filters
// nothing and is not a cause to read again; a name that is not a context is a 400.
func TestSchemaContextReadsTheIdentifierInThatContext(t *testing.T) {
	m := newMaskRig(t)
	srv := httptest.NewServer(fake.DemoContexts())
	t.Cleanup(srv.Close)
	client, err := registry.New(config.SchemaRegistry{URLs: []string{srv.URL}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	m.c.decoder = decode.New(client, nil)
	at := m.produce("orders", "k", []byte{0, 0, 0, 0, 1, 2, 'a'})
	paris := m.page(m.carol, "orders", at, "&schema_context=.paris")
	if len(paris) != 1 || !strings.Contains(paris[0].Value.Text, `"id": "a"`) || paris[0].Value.Schema == nil || paris[0].Value.Schema.ID != 1 {
		t.Fatalf(".paris: %+v", paris)
	}
	if other := m.page(m.carol, "orders", at, "&schema_context=.reprise-2025"); len(other) != 1 || strings.Contains(other[0].Value.Text, `"id": "a"`) {
		t.Errorf(".reprise-2025 reads the schema of .paris: %+v", other)
	}
	if def := m.page(m.carol, "orders", at, ""); len(def) != 1 || strings.Contains(def[0].Value.Text, `"id": "a"`) {
		t.Errorf("the default context reads the schema of .paris: %+v", def)
	}
	if status, _ := m.carol.do("GET", "/api/v1/clusters/demo/topics/orders/messages?partition=0&offset=0&schema_context=paris", nil); status != 400 {
		t.Errorf("a name that is not a context: %d", status)
	}
	f, err := readFilters(url.Values{"schema_context": {".paris"}})
	if err != nil || f.any() || f.schemaContext != ".paris" {
		t.Errorf("filters %+v %v", f, err)
	}
}

// A record of an internal topic of Kafka begins with a byte 0, as its version does: it is not the wire format of the registry, and
// no identifier of schema is given to it, whatever the decoding asked for.
func TestInternalTopicRecordNamesNoSchema(t *testing.T) {
	c := &Cluster{}
	rec := []byte{0, 3, 0x01, 0x02, 0x03, 0x04, 0x05} // would read as the identifier 50331648
	for _, f := range []filters{{}, {valueAs: asKafka}} {
		v := c.seeValue(t.Context(), rec, rec, "__consumer_offsets", f, nil)
		if id := valueSchemaID(&callerView{value: v}); id != -1 {
			t.Errorf("%+v: schema id %d on an internal record", f, id)
		}
		if m := message(source.Record{}, seen{}, v, nil); m.SchemaID != nil || m.Value.Schema != nil {
			t.Errorf("%+v: the message names a schema: %+v", f, m)
		}
	}
	// The control: the same bytes on another topic do name the identifier of their header.
	v := c.seeValue(t.Context(), nil, rec, "orders", filters{}, nil)
	if id := valueSchemaID(&callerView{value: v}); id < 0 {
		t.Error("the control does not name the identifier of the header: the test proves nothing")
	}
}

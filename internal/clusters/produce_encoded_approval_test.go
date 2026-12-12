package clusters

import (
	"strings"
	"testing"

	"koncierge/internal/config"
	"koncierge/internal/registry"
	"koncierge/internal/registry/decode"
	"koncierge/internal/registry/fake"
	"koncierge/internal/store"
)

// A request to produce an encoded message keeps the schema asked for and no content; its approver
// previews it with the registry of now, and the message that runs is the encoded one.
func TestARequestToProduceAnEncodedMessageRunsEncodedAfterTheApproval(t *testing.T) {
	r := newApprovalRig(t)
	fr := fake.New()
	fr.Add("events-key", fake.Avro, `"string"`)
	_, version := fr.Add("events-value", fake.Avro, eventSchema)
	c := r.mustCluster("b")
	client, err := registry.New(config.SchemaRegistry{URLs: []string{fake.SimURL}}, fr.Transport())
	if err != nil {
		t.Fatal(err)
	}
	c.Cfg.SchemaRegistry = &config.SchemaRegistry{}
	c.schemas, c.decoder = client, decode.New(client, nil)

	req := r.accepted(r.alice, "b", actionBody{Kind: actProduce, Topic: "orders", Key: `"key-4711"`, Value: eventJSON,
		ValueSchema: &producedSchema{Subject: "events-value", Version: version}, KeySchema: &producedSchema{Subject: "events-key", Latest: true}}, "")
	row := r.state("b", req.ID)
	for _, leak := range []string{"key-4711", "123e4567"} {
		if strings.Contains(string(row.Preview), leak) {
			t.Errorf("the kept preview holds %q: %s", leak, row.Preview)
		}
	}
	if !strings.Contains(string(row.Preview), `"value_schema"`) || !strings.Contains(string(row.Preview), `"key_schema"`) {
		t.Errorf("the kept preview does not say the schemas: %s", row.Preview)
	}
	if status, out := r.approve(r.carol, "b", req.ID, ""); status != 200 {
		t.Fatalf("approve: %d %s", status, out)
	}
	done := r.state("b", req.ID)
	if done.State != store.ApprovalExecuted || string(done.Request) != "{}" {
		t.Errorf("after the run: %s %s", done.State, done.Request)
	}
}

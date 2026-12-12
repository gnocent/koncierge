package clusters

import (
	"fmt"
	"strings"
	"testing"

	"koncierge/internal/config"
	"koncierge/internal/registry"
	"koncierge/internal/registry/decode"
	"koncierge/internal/registry/fake"
)

// The approver of a request to produce reads the content of the message in its preview (through their
// masking), but a reason does not repeat it: when the schema of now no longer takes the value, the reason
// that the preview of now gives (encode_failed) says where and what was expected, and not the value, which
// a masking rule may hide from the approver. The author reads the whole text of the reason of their own
// request, and the refusal that the approver gets when they try to approve says it without the value too.
func TestTheApproverDoesNotReadTheValueThatTheSchemaRefusesNow(t *testing.T) {
	r := newApprovalRig(t)
	fr := fake.New()
	_, _ = fr.Add("events-value", fake.Avro, eventSchema)
	c := r.mustCluster("b")
	client, err := registry.New(config.SchemaRegistry{URLs: []string{fake.SimURL}}, fr.Transport())
	if err != nil {
		t.Fatal(err)
	}
	c.Cfg.SchemaRegistry = &config.SchemaRegistry{}
	c.schemas, c.decoder = client, decode.New(client, nil)

	req := r.accepted(r.alice, "b", actionBody{Kind: actProduce, Topic: "orders", Value: eventJSON,
		ValueSchema: &producedSchema{Subject: "events-value", Latest: true}}, "")

	// A new version of the schema takes a whole number for the birth: the date of the request no longer fits.
	fr.Add("events-value", fake.Avro, strings.Replace(eventSchema, `["null",{"type":"int","logicalType":"date"}]`, `"int"`, 1))

	blocker := func(who *person) string {
		t.Helper()
		d := r.detail(who, "b", req.ID)
		if d.PreviewNow == nil {
			t.Fatal("no preview of now")
		}
		for _, b := range d.PreviewNow.Blockers {
			if b.Code == "encode_failed" {
				return b.Detail
			}
		}
		t.Fatalf("no encode_failed: %+v %+v", d.PreviewNow.Blockers, d.PreviewNow.Error)
		return ""
	}
	if got := blocker(r.alice); !strings.Contains(got, "1984-02-29") || !strings.Contains(got, "customer.birth") {
		t.Errorf("the author reads the whole reason: %q", got)
	}
	got := blocker(r.carol)
	if strings.Contains(got, "1984-02-29") || !strings.Contains(got, "value: customer.birth: (value hidden) is not a whole number") {
		t.Errorf("the approver reads the reason without the value: %q", got)
	}
	// The value is in the content that the approver reads, and nowhere else in what they are given.
	text := r.get(t, r.carol, "/api/v1/clusters/b/approvals/"+fmt.Sprint(req.ID))
	if strings.Count(text, "1984-02-29") != 1 || !strings.Contains(text, `"content"`) {
		t.Errorf("the approver's detail: %s", text)
	}
	// And what the approver is told when they try to approve.
	status, out := r.approveWith(r.carol, "b", req.ID, "x", "")
	if status != 409 || strings.Contains(out, "1984-02-29") {
		t.Errorf("approve: %d %s", status, out)
	}
}

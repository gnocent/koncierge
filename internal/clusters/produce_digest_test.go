package clusters

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"testing"
)

// The digest of what is sent is given to the person who previews the gesture, in the answer to their own preview, and to no one
// else: not in the journal, not in the preview that a request keeps, not in what an approver or the author read of a request.

var hex64 = regexp.MustCompile(`^[0-9a-f]{64}$`)

func TestThePersonWhoPreviewsAGestureReadsTheDigestOfWhatIsSent(t *testing.T) {
	t.Run("one message", func(t *testing.T) {
		r := produceRig(t)
		p := r.plan(actionBody{Kind: actProduce, Topic: "orders", Key: "cle-1", Value: "contenu-secret"})
		var after struct {
			Sha string `json:"sha256"`
		}
		if err := json.Unmarshal(p.After, &after); err != nil || after.Sha != hexSum("contenu-secret") {
			t.Errorf("digest %q (%v), want %s: %s", after.Sha, err, hexSum("contenu-secret"), p.After)
		}
	})
	t.Run("a list", func(t *testing.T) {
		r := produceRig(t)
		body := batchOf(3)
		p := r.plan(body)
		var after struct {
			Messages []struct {
				Sha string `json:"sha256"`
			} `json:"messages"`
		}
		if err := json.Unmarshal(p.After, &after); err != nil || len(after.Messages) != 3 {
			t.Fatalf("%v: %s", err, p.After)
		}
		for i, m := range after.Messages {
			if m.Sha != hexSum(body.Messages[i].Value) {
				t.Errorf("message %d: digest %q, want %s", i, m.Sha, hexSum(body.Messages[i].Value))
			}
		}
	})
	t.Run("encoded", func(t *testing.T) {
		r, _ := encodedRig(t)
		part := int32(1)
		p := r.plan(actionBody{Kind: actProduce, Topic: "orders", Partition: &part, Key: `"C-0042"`, Value: eventJSON,
			ValueSchema: &producedSchema{Subject: "events-value", Latest: true}, KeySchema: &producedSchema{Subject: "events-key", Version: 1}})
		var after struct {
			Sha         string `json:"sha256"`
			ValueSchema struct {
				Sha string `json:"sha256"`
			} `json:"value_schema"`
			KeySchema struct {
				Sha string `json:"sha256"`
			} `json:"key_schema"`
		}
		if err := json.Unmarshal(p.After, &after); err != nil {
			t.Fatal(err)
		}
		// The bytes sent are the ones that the schema made, not the text typed.
		if !hex64.MatchString(after.ValueSchema.Sha) || !hex64.MatchString(after.KeySchema.Sha) || after.ValueSchema.Sha == hexSum(eventJSON) || after.Sha != after.ValueSchema.Sha {
			t.Errorf("digests: %+v", after)
		}
	})
}

// Whoever else reads the gesture does not: the digest is in no kept preview, no detail of a request (the author's included), no
// preview of now, and in no answer to an execution.
func TestTheDigestIsGivenToNoOneButToTheOneWhoPreviews(t *testing.T) {
	r := maskedProduceRig(t, "")
	body := actionBody{Kind: actProduce, Topic: "orders", Messages: []producedMessage{{Key: "cus-1", Value: customer("zorglub@x.org")}, {Key: "cus-2", Value: customer("lucie@y.org")}}}
	status, out := r.alice.do("POST", "/api/v1/clusters/b/actions/plan", body)
	if status != 200 {
		t.Fatalf("plan: %d %s", status, out)
	}
	for _, m := range body.Messages {
		if !strings.Contains(out, hexSum(m.Value)) {
			t.Errorf("the author's own preview lacks the digest of %q: %s", m.Value, out)
		}
	}
	var p planIn
	_ = json.Unmarshal([]byte(out), &p)
	// Sent to the cluster, the plan becomes a request.
	status, out = r.alice.do("POST", "/api/v1/clusters/b/actions/execute", executeBody{actionBody: body, Fingerprint: p.Fingerprint})
	if status != 202 {
		t.Fatalf("execute: %d %s", status, out)
	}
	var req struct {
		Approval approvalOut `json:"approval"`
	}
	_ = json.Unmarshal([]byte(out), &req)
	reads := []string{out, string(r.state("b", req.Approval.ID).Preview)}
	for _, who := range []*person{r.alice, r.carol} {
		_, d := who.do("GET", fmt.Sprintf("/api/v1/clusters/b/approvals/%d", req.Approval.ID), nil)
		reads = append(reads, d)
	}
	for i, got := range reads {
		for _, m := range body.Messages {
			if strings.Contains(got, "sha256") || strings.Contains(got, hexSum(m.Value)) {
				t.Errorf("read %d gives a digest: %s", i, got)
			}
		}
	}
	// The run of the request by the approver, and its journal.
	d := r.detail(r.carol, "b", req.Approval.ID)
	if status, out := r.approveWith(r.carol, "b", req.Approval.ID, d.PreviewNow.Fingerprint, ""); status != 200 || strings.Contains(out, "sha256") {
		t.Errorf("approval: %d %s", status, out)
	}
	for _, e := range r.auditsOf("action.message.produce") {
		if strings.Contains(string(e.Details), "sha256") {
			t.Errorf("the journal holds a digest: %s", e.Details)
		}
	}
}

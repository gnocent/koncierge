package clusters

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"testing"
)

// What the journal and the preview that a request keeps carry of a message: its index, where it goes, its sizes,
// its schema and its conformity. Neither the key, which a rule of masking may aim at, nor a digest of the key or of
// the value, which would let whoever reads it test a guess of a field that has few values.

func hexSum(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// The rules of the masking that aim at orders, one at a time: a field of the value, the key, a header.
var maskingRulesOnOrders = map[string]string{
	"value":  "masking:\n  rules:\n    - {name: card, topics: [orders], fields: [value.card], method: all, category: secret}\n",
	"key":    "masking:\n  rules:\n    - {name: key-tail, topics: [orders], fields: [key], method: last-3, category: pii}\n",
	"header": "masking:\n  rules:\n    - {name: tok, topics: [orders], fields: [headers.token], method: all, category: secret}\n",
}

// With a rule of the masking on the topic (on the key, the value or a header), the key typed and a digest of what was typed are in no
// entry of the journal, for the one message and for a gesture, and the entry says so (26-X2: with no rule, it keeps them).
func TestProduceJournalOfAMaskedTopicHoldsNeitherTheKeyNorADigest(t *testing.T) {
	for name, rule := range maskingRulesOnOrders {
		t.Run(name, func(t *testing.T) {
			r := rigWith(t, rule+produceCluster)
			r.run(1)
			one := actionBody{Kind: actProduce, Topic: "orders", Key: "key-for-the-journal-1", Value: `{"card":"4111"}`}
			batch := actionBody{Kind: actProduce, Topic: "orders", Messages: []producedMessage{{Key: "key-for-the-journal-2", Value: `{"card":"4222"}`}, {Key: "key-for-the-journal-3", Value: "v3"}}}
			r.apply(one)
			r.apply(batch)
			entries := r.produceEntries()
			if len(entries) != 2 {
				t.Fatalf("entries: %d", len(entries))
			}
			for _, e := range entries {
				d := string(e.Details)
				for _, leak := range []string{"key-for-the-journal", `"sha256"`, `"key":`, hexSum(`{"card":"4111"}`), hexSum("key-for-the-journal-1"), hexSum("v3")} {
					if strings.Contains(d, leak) {
						t.Errorf("%s holds %q: %s", e.Action, leak, d)
					}
				}
				// What stays says where, how big and whether it conforms, and that the rest is withheld.
				for _, want := range []string{`"partition"`, `"partition_by"`, `"key_size"`, `"bytes"`, `"conformity"`, `"content_withheld":"masking"`} {
					if !strings.Contains(d, want) {
						t.Errorf("%s lacks %s: %s", e.Action, want, d)
					}
				}
			}
		})
	}
}

// The preview of a request that waits on a masked topic, kept and as the approver reads it, has no digest, and the kept one no key.
func TestRequestToProduceOnAMaskedTopicKeepsAndServesNoDigest(t *testing.T) {
	r := maskedProduceRig(t, "carol")
	req := r.accepted(r.alice, "b", actionBody{Kind: actProduce, Topic: "orders", Key: "key-4711", Value: `{"v":"value-4712"}`}, "")
	row := r.state("b", req.ID)
	if strings.Contains(string(row.Preview), "sha256") || strings.Contains(string(row.Preview), "key-4711") || !strings.Contains(string(row.Preview), `"content_withheld":"masking"`) {
		t.Errorf("the kept preview: %s", row.Preview)
	}
	for _, who := range []*person{r.alice, r.carol} {
		_, out := who.do("GET", fmt.Sprintf("/api/v1/clusters/b/approvals/%d", req.ID), nil)
		if strings.Contains(out, "sha256") || strings.Contains(out, hexSum(`{"v":"value-4712"}`)) {
			t.Errorf("the detail gives a digest: %s", out)
		}
		// The content is still there for them, once.
		if strings.Count(out, "key-4711") != 1 || strings.Count(out, "value-4712") != 1 {
			t.Errorf("the content: %s", out)
		}
	}
}

// The fingerprint of a plan that holds content is signed with a secret of the server: the plain hash of the request, which
// whoever reads a fingerprint could compute for a guess, is not it.
func TestProduceFingerprintIsKeyedByAServerSecret(t *testing.T) {
	r := produceRig(t)
	h := &handlers{s: r.server, reg: r.reg}
	body := actionBody{Kind: actProduce, Topic: "orders", Value: "guessable"}
	p, err := h.prepare(r.ctx, r.c, body)
	if err != nil {
		t.Fatal(err)
	}
	if p.fpKey == nil {
		t.Fatal("no key")
	}
	key := p.fpKey
	p.fpKey = nil
	if plain := fingerprint(p); plain == p.plan.Fingerprint {
		t.Errorf("the fingerprint is the plain hash of the request: %s", plain)
	}
	p.fpKey = key
	if again := fingerprint(p); again != p.plan.Fingerprint {
		t.Error("the keyed fingerprint is not stable")
	}
	// The same body on a server with its own secret (another database) has another fingerprint.
	o := produceRig(t)
	if other := o.plan(body); other.Fingerprint == p.plan.Fingerprint {
		t.Error("two servers with their own secret sign the same plan the same way")
	}
}

package clusters

import (
	"fmt"
	"strings"
	"testing"
)

// What the journal and the preview that a request keeps hold of a message.produce depends on the masking in force when the entry is
// written. With no rule of the masking aiming at the topic (for no one) there is nothing to protect: the journal keeps the key typed
// and the sha256 of each message (the key is not kept when a schema encodes it: the digest of what was sent stands for it), and a
// request keeps the digests and no key (its content is erased once it is decided). With a rule on the key, the value or a header,
// neither is kept, and the entry says content_withheld: "masking". A rule added later does not rewrite the entries already written: the
// decision is the one of the moment of the writing.

func TestTheJournalOfAnUnmaskedTopicKeepsTheKeyAndTheDigests(t *testing.T) {
	r := produceRig(t)
	one := actionBody{Kind: actProduce, Topic: "orders", Key: "cle-1", Value: "contenu-1"}
	batch := batchOf(3)
	r.apply(one)
	r.apply(batch)
	entries := r.produceEntries()
	if len(entries) != 2 {
		t.Fatalf("entries: %d", len(entries))
	}
	for _, e := range entries {
		d := string(e.Details)
		if strings.Contains(d, "content_withheld") || strings.Contains(d, "contenu-1") || strings.Contains(d, `{\"n\":`) {
			t.Errorf("%s: %s", e.Action, d)
		}
	}
	// The entries come latest first.
	if d := string(entries[len(entries)-1].Details); !strings.Contains(d, `"key":"cle-1"`) || !strings.Contains(d, `"sha256":"`+hexSum("contenu-1")+`"`) {
		t.Errorf("the one message: %s", d)
	}
	d := string(entries[0].Details)
	for i, m := range batch.Messages {
		if !strings.Contains(d, fmt.Sprintf(`"key":%q`, m.Key)) || !strings.Contains(d, `"sha256":"`+hexSum(m.Value)+`"`) {
			t.Errorf("message %d: %s", i, d)
		}
	}
}

// A request on a topic that no rule masks keeps the digests and no key; on a masked topic neither, and says so. The entry of the journal
// that the approval writes follows the same decision.
func TestARequestToProduceFollowsTheMaskingOfTheTopicInItsPreviewAndJournal(t *testing.T) {
	body := func() actionBody {
		return actionBody{Kind: actProduce, Topic: "orders", Messages: []producedMessage{{Key: "cle-1", Value: customer("zorglub@x.org")}, {Key: "cle-2", Value: customer("lucie@y.org")}}}
	}
	for _, tc := range []struct {
		name   string
		rig    func(t *testing.T) *approvalRig
		masked bool
	}{
		{"no rule", newApprovalRig, false},
		{"rule on the value", func(t *testing.T) *approvalRig {
			return newApprovalRigOf(t, "masking:\n  rules:\n    - {name: email, topics: [orders], fields: [value.customer.email], method: email, category: pii}\n")
		}, true},
		{"rule on the key", func(t *testing.T) *approvalRig {
			return newApprovalRigOf(t, "masking:\n  rules:\n    - {name: key-tail, topics: [orders], fields: [key], method: last-3, category: pii}\n")
		}, true},
		{"rule on another topic", func(t *testing.T) *approvalRig {
			return newApprovalRigOf(t, "masking:\n  rules:\n    - {name: x, topics: [payments], fields: [key], method: last-3, category: pii}\n")
		}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := tc.rig(t)
			b := body()
			req := r.accepted(r.alice, "b", b, "")
			kept := string(r.state("b", req.ID).Preview)
			for _, m := range b.Messages {
				if strings.Contains(kept, m.Key) {
					t.Errorf("the kept preview holds the key %q: %s", m.Key, kept)
				}
			}
			if got := strings.Contains(kept, `"content_withheld":"masking"`); got != tc.masked {
				t.Errorf("content_withheld is %v in the kept preview: %s", got, kept)
			}
			if got := strings.Contains(kept, `"sha256":"`+hexSum(b.Messages[0].Value)+`"`); got == tc.masked {
				t.Errorf("the digest is kept: %v, the topic is masked: %v: %s", got, tc.masked, kept)
			}
			d := r.detail(r.carol, "b", req.ID)
			if status, out := r.approveWith(r.carol, "b", req.ID, d.PreviewNow.Fingerprint, ""); status != 200 {
				t.Fatalf("approve: %d %s", status, out)
			}
			entries := r.auditsOf("action.message.produce")
			if len(entries) != 1 {
				t.Fatalf("entries: %d", len(entries))
			}
			journal := string(entries[0].Details)
			if got := strings.Contains(journal, `"content_withheld":"masking"`); got != tc.masked {
				t.Errorf("content_withheld is %v in the journal: %s", got, journal)
			}
			for _, m := range b.Messages {
				has := strings.Contains(journal, fmt.Sprintf(`"key":%q`, m.Key)) && strings.Contains(journal, `"sha256":"`+hexSum(m.Value)+`"`)
				if has == tc.masked {
					t.Errorf("key and digest in the journal: %v, the topic is masked: %v: %s", has, tc.masked, journal)
				}
			}
		})
	}
}

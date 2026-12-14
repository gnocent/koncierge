package clusters

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"koncierge/internal/auth/ldaptest"
	"koncierge/internal/config"
	"koncierge/internal/masking"
	"koncierge/internal/registry"
	"koncierge/internal/registry/decode"
	"koncierge/internal/registry/fake"
	"koncierge/internal/store"
)

// The approver of a request to produce reads the messages that they approve (key, value, headers),
// through the masking of their own rights on the topic. The author reads their own as typed; the
// others read nothing; and nothing of it goes into the journal, nor stays once the request is decided.

// maskedProduceRules aim at orders: a field of the value, the key, a header and a field of the value that an
// Avro message carries.
const maskedProduceRules = `masking:
  rules:
    - {name: pii-email, topics: [orders], fields: [value.customer.email], method: email, category: pii}
    - {name: key-tail, topics: [orders], fields: [key], method: last-3, category: pii}
    - {name: card, topics: [orders], fields: ["headers.card"], method: all, category: secret}
    - {name: id-head, topics: [orders], fields: [value.id], method: first-4, category: pii}
`

// maskedProduceRig is the rig of the approvals with those rules on orders; exempt names who reads in the clear.
func maskedProduceRig(t *testing.T, exempt string) *approvalRig {
	t.Helper()
	top := maskedProduceRules
	if exempt != "" {
		top += "  exempt:\n    users: [" + exempt + "]\n"
	}
	return newApprovalRigOf(t, top)
}

// shownIn is a key or a value of a message as the preview of now gives it.
type shownIn struct {
	Text   string `json:"text"`
	Format string `json:"format"`
	Size   int    `json:"size"`
	Reason string `json:"reason"`
}

// contentIn is the content of a message in the preview of now.
type contentIn struct {
	Key     shownIn           `json:"key"`
	Value   shownIn           `json:"value"`
	Headers map[string]string `json:"headers"`
	Masked  []maskedOut       `json:"masked"`
}

func (c *contentIn) hid(path string) *maskedOut {
	for i := range c.Masked {
		if c.Masked[i].Path == path {
			return &c.Masked[i]
		}
	}
	return nil
}

// contents reads the request as who and gives the content of each message of its preview of now (a nil
// for a message that has none), with the whole text of the answer.
func (r *approvalRig) contents(who *person, id int64) ([]*contentIn, string) {
	r.t.Helper()
	status, out := who.do("GET", fmt.Sprintf("/api/v1/clusters/b/approvals/%d", id), nil)
	if status != 200 {
		r.t.Fatalf("detail %d: %d %s", id, status, out)
	}
	var d struct {
		PreviewNow *struct {
			After struct {
				Content  *contentIn `json:"content"`
				Messages []struct {
					Content *contentIn `json:"content"`
				} `json:"messages"`
			} `json:"after"`
		} `json:"preview_now"`
	}
	if err := json.Unmarshal([]byte(out), &d); err != nil {
		r.t.Fatal(err)
	}
	if d.PreviewNow == nil {
		return nil, out
	}
	if d.PreviewNow.After.Messages == nil {
		return []*contentIn{d.PreviewNow.After.Content}, out
	}
	var got []*contentIn
	for _, m := range d.PreviewNow.After.Messages {
		got = append(got, m.Content)
	}
	return got, out
}

// customer is a plain JSON value that the rule on value.customer.email aims at.
func customer(email string) string {
	return fmt.Sprintf(`{"customer":{"email":%q,"name":"Dupont"}}`, email)
}

func TestAnApproverReadsTheMessagesOfARequestToProduce(t *testing.T) {
	r := newApprovalRig(t)
	body := batchOf(3)
	body.Messages[1].Value = `{"secret":"s3cr3t-value"}`
	req := r.accepted(r.alice, "b", body, "")
	for _, who := range []*person{r.alice, r.carol} {
		got, out := r.contents(who, req.ID)
		if len(got) != 3 {
			t.Fatalf("%d messages: %s", len(got), out)
		}
		for i, c := range got {
			if c == nil {
				t.Fatalf("message %d has no content: %s", i, out)
			}
			if c.Key.Text != body.Messages[i].Key || c.Headers["trace-id"] != fmt.Sprint("t", i) || len(c.Masked) != 0 {
				t.Errorf("message %d: %+v", i, c)
			}
		}
		if !strings.Contains(got[1].Value.Text, "s3cr3t-value") || got[1].Value.Format != "json" || got[1].Value.Size != len(body.Messages[1].Value) {
			t.Errorf("the value of message 1: %+v", got[1].Value)
		}
		// The plain key is gone from the summary: it is in the content, where the masking reaches it.
		if strings.Count(out, "cus-10000") != 1 {
			t.Errorf("the key is given more than once: %s", out)
		}
	}
	// A reader of the cluster is not an operator of it: nothing of the request, whatever it says of itself.
	status, out := r.bob.do("GET", fmt.Sprintf("/api/v1/clusters/b/approvals/%d", req.ID), nil)
	if status != 403 || strings.Contains(out, "s3cr3t-value") || strings.Contains(out, "cus-") {
		t.Errorf("a reader: %d %s", status, out)
	}
}

func TestAnApproverReadsTheMessageOfARequestToProduceInTheFirstForm(t *testing.T) {
	r := newApprovalRig(t)
	req := r.accepted(r.alice, "b", actionBody{Kind: actProduce, Topic: "orders", Key: "key-4711", Value: `{"v":"value-4712"}`, Headers: map[string]string{"h": "x"}}, "")
	for _, who := range []*person{r.alice, r.carol} {
		got, out := r.contents(who, req.ID)
		if len(got) != 1 || got[0] == nil || got[0].Key.Text != "key-4711" || !strings.Contains(got[0].Value.Text, "value-4712") || got[0].Headers["h"] != "x" {
			t.Errorf("the content: %s", out)
		}
	}
}

func TestTheApproverReadsTheMessagesThroughTheirOwnMasking(t *testing.T) {
	typed := func() actionBody {
		return actionBody{Kind: actProduce, Topic: "orders", Messages: []producedMessage{
			{Key: "cus-10492", Value: customer("zorglub@x.org"), Headers: map[string]string{"card": "4970-1010", "trace": "t-1"}},
			{Key: "cus-20311", Value: customer("lucie@y.org"), Headers: map[string]string{"trace": "t-2"}},
		}}
	}
	t.Run("masked", func(t *testing.T) {
		r := maskedProduceRig(t, "")
		req := r.accepted(r.alice, "b", typed(), "")
		got, out := r.contents(r.carol, req.ID)
		if len(got) != 2 || got[0] == nil || got[1] == nil {
			t.Fatalf("content: %s", out)
		}
		// "4970-" and not "4970": the answer holds a ticket of 64 random hexadecimal characters, in which four digits fall once in a thousand; a ticket has no hyphen, and the prefix still catches a number leaked in part.
		for _, leak := range []string{"zorglub", "lucie", "cus-", "4970-"} {
			if strings.Contains(out, leak) {
				t.Errorf("the approver reads %q: %s", leak, out)
			}
		}
		c := got[0]
		if c.Key.Text != "••••••492" || c.Headers["card"] != masking.Mark || c.Headers["trace"] != "t-1" || !strings.Contains(c.Value.Text, "z•••@x.org") || !strings.Contains(c.Value.Text, "Dupont") {
			t.Errorf("message 0: %+v", c)
		}
		for _, path := range []string{"key", "headers.card", "value.customer.email"} {
			if m := c.hid(path); m == nil || m.Rule == "" || m.Method == "" {
				t.Errorf("message 0 does not say that %s is hidden: %+v", path, c.Masked)
			}
		}
		if got[1].hid("headers.card") != nil || got[1].hid("value.customer.email") == nil {
			t.Errorf("message 1: %+v", got[1].Masked)
		}
		// The author reads what they typed, masked or not.
		own, out := r.contents(r.alice, req.ID)
		if len(own) != 2 || own[0].Key.Text != "cus-10492" || own[0].Headers["card"] != "4970-1010" || !strings.Contains(own[0].Value.Text, "zorglub@x.org") || len(own[0].Masked) != 0 {
			t.Errorf("the author: %s", out)
		}
	})
	t.Run("exempted", func(t *testing.T) {
		r := maskedProduceRig(t, "carol")
		req := r.accepted(r.alice, "b", typed(), "")
		got, out := r.contents(r.carol, req.ID)
		if len(got) != 2 || got[0] == nil || got[0].Key.Text != "cus-10492" || got[0].Headers["card"] != "4970-1010" || !strings.Contains(got[0].Value.Text, "zorglub@x.org") || len(got[0].Masked) != 0 {
			t.Errorf("the exempted approver: %s", out)
		}
	})
	t.Run("exempted author, masked approver", func(t *testing.T) {
		// The rights that count are the approver's: an author who reads in the clear does not lift the masking for them.
		r := maskedProduceRig(t, "alice")
		req := r.accepted(r.alice, "b", typed(), "")
		got, out := r.contents(r.carol, req.ID)
		if strings.Contains(out, "zorglub") || strings.Contains(out, "4970-") || strings.Contains(out, "cus-10492") {
			t.Errorf("the approver reads what their rights hide: %s", out)
		}
		// The read succeeded and each field is masked: the fields, not only the absence of the clear text in the answer.
		if len(got) != 2 || got[0] == nil {
			t.Fatalf("content: %s", out)
		}
		if c := got[0]; c.Key.Text != "••••••492" || c.Headers["card"] != masking.Mark || !strings.Contains(c.Value.Text, "z•••@x.org") {
			t.Errorf("message 0: %+v", c)
		}
	})
}

// A rule aims at a field of the value, which cannot be reached when the value is not decoded: the whole
// value is hidden, and the preview says so. The key and the headers keep their own rules.
func TestAnUndecodableValueIsHiddenWholeFromTheApproverOfARequestToProduce(t *testing.T) {
	r := maskedProduceRig(t, "")
	req := r.accepted(r.alice, "b", actionBody{Kind: actProduce, Topic: "orders", Key: "cus-10492", Value: "plain text for zorglub@x.org",
		Headers: map[string]string{"trace": "t-1"}}, "")
	got, out := r.contents(r.carol, req.ID)
	if len(got) != 1 || got[0] == nil {
		t.Fatalf("content: %s", out)
	}
	c := got[0]
	if strings.Contains(out, "zorglub") || c.Value.Text != masking.Mark || c.Value.Reason != masking.ReasonUndecodable {
		t.Errorf("the value: %+v (%s)", c.Value, out)
	}
	if m := c.hid("value"); m == nil || len(m.Targets) == 0 || m.Targets[0].Path != "value.customer.email" {
		t.Errorf("the preview does not say what hid it: %+v", c.Masked)
	}
	if c.Key.Text != "••••••492" || c.Headers["trace"] != "t-1" {
		t.Errorf("key and headers: %+v", c)
	}
	if own, _ := r.contents(r.alice, req.ID); own[0].Value.Text != "plain text for zorglub@x.org" || own[0].Value.Reason != "" {
		t.Errorf("the author: %+v", own[0])
	}
}

// A message that a schema encodes is masked on the value that a reader decodes of it, as on a reading.
func TestTheApproverReadsAnEncodedMessageThroughTheMaskingOfItsDecodedValue(t *testing.T) {
	r := maskedProduceRig(t, "")
	fr := fake.New()
	_, version := fr.Add("orders-value", fake.Avro, eventSchema)
	c := r.mustCluster("b")
	client, err := registry.New(config.SchemaRegistry{URLs: []string{fake.SimURL}}, fr.Transport())
	if err != nil {
		t.Fatal(err)
	}
	c.Cfg.SchemaRegistry = &config.SchemaRegistry{}
	c.schemas, c.decoder = client, decode.New(client, nil)

	req := r.accepted(r.alice, "b", actionBody{Kind: actProduce, Topic: "orders", Key: "cus-1", Value: eventJSON,
		ValueSchema: &producedSchema{Subject: "orders-value", Version: version}}, "")
	got, out := r.contents(r.carol, req.ID)
	if len(got) != 1 || got[0] == nil {
		t.Fatalf("content: %s", out)
	}
	v := got[0].Value
	if strings.Contains(out, "e89b-12d3") || !strings.Contains(v.Text, "123e") || !strings.Contains(v.Text, "1984-02-29") || got[0].hid("value.id") == nil {
		t.Errorf("the value: %+v (%s)", v, out)
	}
	if own, _ := r.contents(r.alice, req.ID); len(own) != 1 || !strings.Contains(own[0].Value.Text, "e89b-12d3") {
		t.Errorf("the author: %+v", own)
	}
}

// What was approved, refused, withdrawn or let expire has no content to read for anyone, and the journal
// never had any.
func TestTheContentOfARequestToProduceIsGoneOnceDecidedAndNeverInTheJournal(t *testing.T) {
	r := maskedProduceRig(t, "carol")
	ask := func(tag string) approvalOut {
		return r.accepted(r.alice, "b", actionBody{Kind: actProduce, Topic: "orders", Key: "key-" + tag, Value: customer(tag + "@x.org")}, "")
	}
	approved, refused, withdrawn, expiring := ask("approved"), ask("refused"), ask("withdrawn"), ask("expiring")
	tags := []string{"approved", "refused", "withdrawn", "expiring"}
	for _, req := range []approvalOut{approved, refused, withdrawn, expiring} {
		for _, who := range []*person{r.alice, r.carol} {
			if got, out := r.contents(who, req.ID); len(got) != 1 || got[0] == nil {
				t.Fatalf("a request that waits has no content: %s", out)
			}
		}
	}
	var outs []string
	status, out := r.approve(r.carol, "b", approved.ID, "")
	outs = append(outs, out)
	if status != 200 {
		t.Fatalf("approve: %d %s", status, out)
	}
	status, out = r.carol.do("POST", approvalPath("b", refused.ID, "refuse"), map[string]string{"reason": "no"})
	outs = append(outs, out)
	if status != 200 {
		t.Fatalf("refuse: %d %s", status, out)
	}
	status, out = r.alice.do("POST", approvalPath("b", withdrawn.ID, "withdraw"), struct{}{})
	outs = append(outs, out)
	if status != 200 {
		t.Fatalf("withdraw: %d %s", status, out)
	}
	for _, o := range outs {
		for _, tag := range tags {
			if strings.Contains(o, tag+"@x.org") || strings.Contains(o, "key-"+tag) {
				t.Errorf("a decision gives the content of %s: %s", tag, o)
			}
		}
	}
	// Past its date, before the sweep: the request is expired, and does not give what it keeps.
	r.clk.Advance(store.ApprovalTTL + time.Second)
	carol := r.must("carol", ldaptest.CarolPassword)
	alice := r.must("alice", ldaptest.AlicePassword)
	check := func(stage string) {
		t.Helper()
		for _, req := range []approvalOut{approved, refused, withdrawn, expiring} {
			for _, who := range []*person{alice, carol} {
				got, out := r.contents(who, req.ID)
				if len(got) != 0 {
					t.Errorf("%s: request %d gives content: %s", stage, req.ID, out)
				}
				for _, tag := range tags {
					if strings.Contains(out, tag+"@x.org") || strings.Contains(out, "key-"+tag) {
						t.Errorf("%s: request %d gives the content of %s: %s", stage, req.ID, tag, out)
					}
				}
			}
			if row := r.state("b", req.ID); string(row.Request) != "{}" || strings.Contains(string(row.Preview), "@x.org") || strings.Contains(string(row.Preview), "key-") {
				t.Errorf("%s: the row of %d keeps content: %s %s", stage, req.ID, row.Request, row.Preview)
			}
		}
	}
	check("expired, not swept")
	r.reg.expireApprovals(t.Context())
	check("swept")
	// The journal keeps no content of what was written: no value, no key and no digest (26-R2, which changes what this test
	// allowed: the key of what was written was kept before); and reading the request, as the author or as the approver,
	// writes nothing to it.
	for _, e := range r.audits() {
		for _, tag := range tags {
			if strings.Contains(string(e.Details), tag+"@x.org") || strings.Contains(e.Target, tag) {
				t.Errorf("the content of %s is in the journal: %s %s", tag, e.Action, e.Details)
			}
			if strings.Contains(string(e.Details), "key-"+tag) {
				t.Errorf("the key of %s is in the journal: %s %s", tag, e.Action, e.Details)
			}
		}
	}
}

// The other gestures that wait for an approval keep a preview with no content in it.
func TestTheApprovalOfOtherGesturesGivesNoContent(t *testing.T) {
	r := newApprovalRig(t)
	req := r.accepted(r.alice, "a", deleteOrders, "")
	if out := r.get(t, r.carol, fmt.Sprintf("/api/v1/clusters/a/approvals/%d", req.ID)); strings.Contains(out, `"content"`) {
		t.Errorf("the preview of a deletion: %s", out)
	}
}

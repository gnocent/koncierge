package clusters

import (
	"encoding/json"
	"fmt"
	"math/bits"
	"strings"
	"testing"
)

// The approver of a request to produce, whom a rule masks a field from, must not be able to find the field again by trying
// the values it may have: not through the fingerprint (which they could compare with the one that the preview of a guess
// gives), nor through the sizes (which give the length of what is hidden).

// leaves gives every string that a JSON holds, as the keys of a set.
func leaves(t *testing.T, raw string) map[string]bool {
	t.Helper()
	var v any
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		t.Fatal(err)
	}
	out := map[string]bool{}
	var walk func(any)
	walk = func(v any) {
		switch x := v.(type) {
		case string:
			out[x] = true
		case []any:
			for _, e := range x {
				walk(e)
			}
		case map[string]any:
			for _, e := range x {
				walk(e)
			}
		}
	}
	walk(v)
	return out
}

// planBy previews a gesture on cluster b as who and gives the fingerprint of the answer.
func (r *approvalRig) planBy(who *person, body actionBody) string {
	r.t.Helper()
	status, out := who.do("POST", "/api/v1/clusters/b/actions/plan", body)
	if status != 200 {
		r.t.Fatalf("plan: %d %s", status, out)
	}
	var p planIn
	if err := json.Unmarshal([]byte(out), &p); err != nil {
		r.t.Fatal(err)
	}
	return p.Fingerprint
}

// The attack: the approver is masked on value.customer.email. They read the request (all of it, as the screen does), then
// preview, as themselves, the same gesture with each email they can think of, and compare the fingerprint of each guess with
// every string that the request gave them. None may be equal, the right guess included.
func TestAMaskedApproverCannotFindAMaskedFieldByThePreviewOfAGuess(t *testing.T) {
	r := maskedProduceRig(t, "")
	typed := func(email string) actionBody {
		return actionBody{Kind: actProduce, Topic: "orders", Messages: []producedMessage{
			{Key: "cus-10492", Value: customer(email), Headers: map[string]string{"trace": "t-1"}},
			{Key: "cus-20311", Value: customer("lucie@y.org"), Headers: map[string]string{"trace": "t-2"}},
		}}
	}
	req := r.accepted(r.alice, "b", typed("zorglub@x.org"), "")
	status, out := r.carol.do("GET", fmt.Sprintf("/api/v1/clusters/b/approvals/%d", req.ID), nil)
	if status != 200 {
		t.Fatalf("detail: %d %s", status, out)
	}
	given := leaves(t, out)
	if strings.Contains(out, "zorglub") {
		t.Fatalf("the approver reads the masked field: %s", out)
	}
	guesses := []string{"anna@x.org", "bob@x.org", "zorglub@x.org", "lucie@y.org"}
	for _, email := range guesses {
		if fp := r.planBy(r.carol, typed(email)); given[fp] {
			t.Errorf("the fingerprint of the guess %q is in what the request gave the approver: the field is found", email)
		}
	}
	// What the author was given is not given to anyone else either.
	if fp := r.planBy(r.alice, typed("zorglub@x.org")); given[fp] {
		t.Errorf("the fingerprint of the author is in what the approver was given")
	}
	// And the same content planned by two persons has two fingerprints.
	if a, c := r.planBy(r.alice, typed("zorglub@x.org")), r.planBy(r.carol, typed("zorglub@x.org")); a == c {
		t.Errorf("alice and carol have the same fingerprint for the same plan: %s", a)
	}
	// The approval still works with what the screen was given, and only with that.
	d := r.detail(r.carol, "b", req.ID)
	if d.PreviewNow == nil || d.PreviewNow.Fingerprint == "" || !d.CanApprove {
		t.Fatalf("preview of now: %+v", d.PreviewNow)
	}
	if status, out := r.approveWith(r.carol, "b", req.ID, r.planBy(r.carol, typed("zorglub@x.org")), ""); status != 409 || !strings.Contains(out, "plan_stale") {
		t.Errorf("the fingerprint of a plan of their own approves the request: %d %s", status, out)
	}
	if status, out := r.approveWith(r.carol, "b", req.ID, d.PreviewNow.Fingerprint, ""); status != 200 {
		t.Errorf("approval with what the screen was given: %d %s", status, out)
	}
}

// The same content on another cluster is another fingerprint, and the key is the server's (see produceKey).
func TestTheFingerprintOfAGestureIsOfOnePersonOnOneCluster(t *testing.T) {
	r := produceRig(t)
	h := &handlers{s: r.server, reg: r.reg}
	k := func(cluster, person string) string {
		key, err := h.produceKey(r.ctx, cluster, person)
		if err != nil {
			t.Fatal(err)
		}
		return string(key)
	}
	if k("demo", "alice") == k("demo", "carol") || k("demo", "alice") == k("other", "alice") || k("demo", "alice") != k("demo", "alice") {
		t.Error("the key does not tell persons and clusters apart, or is not stable")
	}
	// A cut between the parts: "ab"+"c" is not "a"+"bc".
	if k("ab", "c") == k("a", "bc") {
		t.Error("the parts of the key run into each other")
	}
}

// What moves the plan moves what the approver is given (the screen says "changed since the request"), and an approval
// of what was read before the move is refused.
func TestTheTicketOfAnApproverMovesWithThePlan(t *testing.T) {
	r := newApprovalRig(t)
	req := r.accepted(r.alice, "b", batchOf(3), "")
	before := r.detail(r.carol, "b", req.ID)
	again := r.detail(r.carol, "b", req.ID)
	var stored struct {
		Fingerprint string `json:"fingerprint"`
	}
	if err := json.Unmarshal(before.Preview, &stored); err != nil || stored.Fingerprint == "" {
		t.Fatalf("stored preview: %s %v", before.Preview, err)
	}
	if before.PreviewNow.Fingerprint != again.PreviewNow.Fingerprint || before.PreviewNow.Fingerprint != stored.Fingerprint {
		t.Errorf("an unmoved plan gives tickets that differ: now %q then %q, stored %q", before.PreviewNow.Fingerprint, again.PreviewNow.Fingerprint, stored.Fingerprint)
	}
	// The ticket is the approver's: another operator reads another.
	if other := r.detail(r.alice, "b", req.ID); other.PreviewNow == nil {
		t.Fatal("the author has no preview of now")
	} else if other.PreviewNow.Fingerprint == before.PreviewNow.Fingerprint {
		t.Error("the author and the approver read the same fingerprint")
	}
	if err := r.mustCluster("b").src.TopicPartitions(r.t.Context(), "orders", 13); err != nil {
		t.Fatal(err)
	}
	after := r.detail(r.carol, "b", req.ID)
	if after.PreviewNow.Fingerprint == before.PreviewNow.Fingerprint {
		t.Error("the ticket did not move with the partitions of the topic")
	}
	if status, out := r.approveWith(r.carol, "b", req.ID, before.PreviewNow.Fingerprint, ""); status != 409 || !strings.Contains(out, "plan_stale") {
		t.Errorf("approving what was read before the move: %d %s", status, out)
	}
	if status, out := r.approveWith(r.carol, "b", req.ID, after.PreviewNow.Fingerprint, ""); status != 200 {
		t.Errorf("approving what was read after: %d %s", status, out)
	}
}

// Sizes: whom the masking hides something from reads sizes rounded up to a power of two, and no size of the parts; whom it
// does not (the author, an exempted operator) reads them as they are.
func TestAMaskedApproverReadsTheSizesRoundedUp(t *testing.T) {
	body := func() actionBody {
		return actionBody{Kind: actProduce, Topic: "orders", Messages: []producedMessage{
			{Key: "cus-10492", Value: customer("zorglub@x.org"), Headers: map[string]string{"trace": "t-1"}},
			{Key: "cus-20311", Value: customer("lucie@y.org"), Headers: map[string]string{"trace": "t-2"}},
		}}
	}
	sizes := func(t *testing.T, r *approvalRig, who *person, id int64) (bytes []int, parts bool, valueSize []int) {
		t.Helper()
		status, out := who.do("GET", fmt.Sprintf("/api/v1/clusters/b/approvals/%d", id), nil)
		if status != 200 {
			t.Fatalf("detail: %d %s", status, out)
		}
		var d struct {
			PreviewNow struct {
				After struct {
					Messages []map[string]any `json:"messages"`
				} `json:"after"`
			} `json:"preview_now"`
		}
		if err := json.Unmarshal([]byte(out), &d); err != nil {
			t.Fatal(err)
		}
		for _, m := range d.PreviewNow.After.Messages {
			bytes = append(bytes, int(m["bytes"].(float64)))
			_, a := m["size"]
			_, b := m["key_size"]
			_, c := m["header_size"]
			parts = parts || a || b || c
			valueSize = append(valueSize, int(m["content"].(map[string]any)["value"].(map[string]any)["size"].(float64)))
		}
		return
	}
	pow2 := func(n int) bool { return n > 0 && bits.OnesCount(uint(n)) == 1 }
	t.Run("masked", func(t *testing.T) {
		r := maskedProduceRig(t, "")
		req := r.accepted(r.alice, "b", body(), "")
		exact, partsOf, exactValue := sizes(t, r, r.alice, req.ID)
		if !partsOf {
			t.Fatal("the author does not read the sizes of the parts")
		}
		got, parts, value := sizes(t, r, r.carol, req.ID)
		if parts {
			t.Error("the approver reads the size of a part of a message")
		}
		for i := range exact {
			if !pow2(got[i]) || got[i] < exact[i] || got[i] >= 2*exact[i] {
				t.Errorf("message %d: %d bytes read as %d, want the next power of two", i, exact[i], got[i])
			}
			if got[i] == exact[i] || value[i] == exactValue[i] || !pow2(value[i]) {
				t.Errorf("message %d: sizes exact or not rounded (bytes %d, value %d of %d)", i, got[i], value[i], exactValue[i])
			}
		}
	})
	t.Run("exempted", func(t *testing.T) {
		r := maskedProduceRig(t, "carol")
		req := r.accepted(r.alice, "b", body(), "")
		exact, _, exactValue := sizes(t, r, r.alice, req.ID)
		got, parts, value := sizes(t, r, r.carol, req.ID)
		if !parts || fmt.Sprint(got) != fmt.Sprint(exact) || fmt.Sprint(value) != fmt.Sprint(exactValue) {
			t.Errorf("an exempted approver reads %v %v, want %v %v", got, value, exact, exactValue)
		}
	})
}

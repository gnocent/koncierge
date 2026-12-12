//go:build bench

package recette

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/sasl/plain"

	"koncierge/internal/masking"
)

// The approval of a gesture of messages (the 26-3 and 26-B of the v26), played inside TestGovernanceOnARealKafka: see the comment
// of gov_test.go. The topic gov-batch has three partitions and a masking rule on the e-mail of the value and on the header
// x-token; the cluster opens actions.produce and submits the family messages to approval.

const govBatchTopic = "gov-batch"

// govGesture is what the gesture holds: three messages, two keys (the first and the third are the same, so on the same partition),
// each with an e-mail in its value and a token in a header. Nothing else of the run holds these strings: a scan finds them.
var (
	govGestureKeys   = []string{"g-1", "g-2", "g-1"}
	govGestureEmails = []string{"gest.un@example.com", "gest.deux@example.org", "gest.trois@example.net"}
	govGestureTokens = []string{"tok-secret-un", "tok-secret-deux", "tok-secret-trois"}
	// govGestureSecrets are what no file, no log and no entry of the journal of Koncierge may hold once the request is decided.
	govGestureSecrets = append(slices.Clone(govGestureEmails), govGestureTokens...)
)

func govGestureValue(i int) string {
	return fmt.Sprintf(`{"id":"G%d","customer":{"email":%q,"name":"Dupont"}}`, i, govGestureEmails[i])
}

func govGestureAction() action {
	msgs := make([]map[string]any, len(govGestureKeys))
	for i, k := range govGestureKeys {
		msgs[i] = map[string]any{"key": k, "value": govGestureValue(i), "headers": map[string]string{"x-token": govGestureTokens[i], "trace-id": "t" + strconv.Itoa(i)}}
	}
	return action{"kind": "message.produce", "topic": govBatchTopic, "messages": msgs, "reason": "recette: rejeu de trois commandes"}
}

// govContent is one message of the gesture as the preview of now of the request gives it to a person.
type govContent struct {
	Key     struct{ Text string } `json:"key"`
	Value   struct{ Text string } `json:"value"`
	Headers map[string]string     `json:"headers"`
	Masked  []json.RawMessage     `json:"masked"`
}

// gesture reads the request as the person and gives the partition that the preview announces for each message, its content
// (a nil for a message that has none), and the whole text of the answer.
func (p *govPerson) gesture(id int64) (partitions []int, contents []*govContent, raw string) {
	p.run.t.Helper()
	status, body := p.run.c.do("GET", p.cluster(fmt.Sprintf("/approvals/%d", id)), nil)
	if status != 200 {
		p.run.t.Fatalf("%s reads the request %d: %d %s", p.name, id, status, body)
	}
	var d struct {
		PreviewNow *struct {
			After struct {
				Messages []struct {
					Partition int         `json:"partition"`
					Content   *govContent `json:"content"`
				} `json:"messages"`
			} `json:"after"`
		} `json:"preview_now"`
	}
	if err := json.Unmarshal(body, &d); err != nil {
		p.run.t.Fatalf("the request %d: %v: %s", id, err, body)
	}
	if d.PreviewNow != nil {
		for _, m := range d.PreviewNow.After.Messages {
			partitions, contents = append(partitions, m.Partition), append(contents, m.Content)
		}
	}
	return partitions, contents, string(body)
}

// govEnd counts the messages that a topic holds, by the tool of Kafka (nothing is deleted on the bench).
func govEnd(b *secureBench, topic string) int64 {
	var n int64
	for _, line := range strings.Split(b.tool("kafka-get-offsets.sh", "--topic", topic, "--time", "-1"), "\n") {
		if f := strings.Split(strings.TrimSpace(line), ":"); len(f) == 3 && f[0] == topic {
			if o, err := strconv.ParseInt(f[2], 10, 64); err == nil {
				n += o
			}
		}
	}
	return n
}

// govRecordAt reads the record that Kafka holds at an offset of a partition, with a client of its own (the super user).
func govRecordAt(t *testing.T, b *secureBench, topic string, partition int32, offset int64) *kgo.Record {
	t.Helper()
	cl := b.client(plain.Auth{User: "admin", Pass: "admin-banc"}.AsMechanism(),
		kgo.ConsumePartitions(map[string]map[int32]kgo.Offset{topic: {partition: kgo.NewOffset().At(offset)}}))
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	fetches := cl.PollFetches(ctx)
	if err := fetches.Err0(); err != nil {
		t.Fatalf("read %s/%d@%d: %v", topic, partition, offset, err)
	}
	var rec *kgo.Record
	fetches.EachRecord(func(r *kgo.Record) {
		if rec == nil {
			rec = r
		}
	})
	if rec == nil || rec.Offset != offset {
		t.Fatalf("read %s/%d@%d: %+v", topic, partition, offset, rec)
	}
	return rec
}

// govGestureApproval plays the approval of a gesture of messages: see the comment of the file.
func govGestureApproval(t *testing.T, b *secureBench, auteur, approbateur, exempte *govPerson) {
	t.Helper()
	t.Logf("--- v26: a gesture of messages waits for a second operator, who reads it through their own masking")
	status, body := auteur.request(govGestureAction())
	var asked govSubmitted
	if status != 202 || json.Unmarshal(body, &asked) != nil || asked.Approval.State != "pending" || asked.Approval.Kind != "message.produce" {
		t.Fatalf("the gesture by auteur: %d %s", status, body)
	}
	id := asked.Approval.ID
	if n := govEnd(b, govBatchTopic); n != 0 {
		t.Fatalf("%s holds %d messages before any approval", govBatchTopic, n)
	}
	t.Logf("fact: a message.produce of 3 messages by auteur answers 202, request %d pending, nothing written to Kafka", id)

	// What each reads of the messages that wait.
	announced, own, _ := auteur.gesture(id)
	if len(own) != 3 {
		t.Fatalf("auteur reads %d messages of his own request", len(own))
	}
	for i, c := range own {
		if c == nil || c.Key.Text != govGestureKeys[i] || !strings.Contains(c.Value.Text, govGestureEmails[i]) || c.Headers["x-token"] != govGestureTokens[i] || len(c.Masked) != 0 {
			t.Errorf("auteur reads his message %d as %+v: he reads what he typed", i, c)
		}
	}
	_, approver, rawApprover := approbateur.gesture(id)
	if len(approver) != 3 {
		t.Fatalf("approbateur reads %d messages", len(approver))
	}
	for i, c := range approver {
		// The first letter of the e-mail stays, the rest is hidden (method email).
		if c == nil || c.Key.Text != govGestureKeys[i] || strings.Contains(c.Value.Text, govGestureEmails[i]) || !strings.Contains(c.Value.Text, `"email": "`+govGestureEmails[i][:1]+`•••@`) ||
			!strings.Contains(c.Value.Text, `"name": "Dupont"`) || c.Headers["x-token"] != masking.Mark || c.Headers["trace-id"] != "t"+strconv.Itoa(i) || len(c.Masked) < 2 {
			t.Errorf("approbateur reads the message %d as %+v: the e-mail and the token are to be masked, the rest not", i, c)
		}
	}
	for _, secret := range govGestureSecrets {
		if strings.Contains(rawApprover, secret) {
			t.Errorf("the answer to approbateur holds %s, which his masking hides", secret)
		}
	}
	_, clear, _ := exempte.gesture(id)
	for i, c := range clear {
		if c == nil || !strings.Contains(c.Value.Text, `"email": "`+govGestureEmails[i]+`"`) || c.Headers["x-token"] != govGestureTokens[i] || len(c.Masked) != 0 {
			t.Errorf("exempte reads the message %d as %+v: he is exempted from the rules", i, c)
		}
	}
	t.Logf("fact: the preview of now gives the content of the 3 messages: auteur reads what he typed, approbateur reads %q and the header x-token as %q, exempte reads it all in the clear",
		approver[0].Value.Text, approver[0].Headers["x-token"])

	// The approval writes what was typed, where the preview said, with the header of Koncierge.
	if status, body := approbateur.approve(id); status != 200 {
		t.Fatalf("approbateur approves the gesture: %d %s", status, body)
	} else {
		var done v26Done
		if json.Unmarshal(body, &done) != nil || done.Warning != nil || done.Result.Status != "written" || done.Result.Written != 3 || len(done.Result.Messages) != 3 {
			t.Fatalf("the approval of the gesture: %s", body)
		}
		var trail []struct {
			ID      int64           `json:"id"`
			Actor   string          `json:"actor"`
			Action  string          `json:"action"`
			Target  string          `json:"target"`
			Details json.RawMessage `json:"details"`
		}
		if status := approbateur.run.c.get("/api/v1/audit?limit=500", &trail); status != 200 {
			t.Fatalf("audit: %d", status)
		}
		var entry int64
		for _, e := range trail {
			if e.Action == "action.message.produce" && e.Actor == "approbateur" && strings.Contains(e.Target, govBatchTopic) && bytes.Contains(e.Details, []byte(`"requested_by":"auteur"`)) {
				entry = e.ID
			}
		}
		if entry == 0 {
			t.Fatalf("no action.message.produce by approbateur with requested_by auteur in the audit")
		}
		for i, m := range done.Result.Messages {
			if m.State != "written" || m.Partition == nil || m.Offset == nil || int(*m.Partition) != announced[i] {
				t.Errorf("the message %d: the preview said the partition %d, the answer says %+v", i, announced[i], m)
				continue
			}
			rec := govRecordAt(t, b, govBatchTopic, *m.Partition, *m.Offset)
			headers := map[string]string{}
			for _, h := range rec.Headers {
				headers[h.Key] = string(h.Value)
			}
			if string(rec.Key) != govGestureKeys[i] || string(rec.Value) != govGestureValue(i) || headers["x-token"] != govGestureTokens[i] || headers["koncierge-produced"] != "act-"+strconv.FormatInt(entry, 10) {
				t.Errorf("the message %d at %d/%d in Kafka: key %q value %q headers %v, wanted what was typed and koncierge-produced=act-%d", i, *m.Partition, *m.Offset, rec.Key, rec.Value, headers, entry)
			}
		}
		if announced[0] != announced[2] {
			t.Errorf("the same key goes to the partitions %d and %d", announced[0], announced[2])
		}
		// gov-batch is masked: the entry keeps neither the key nor a digest, and says so (26-X2).
		for _, e := range trail {
			if e.ID != entry {
				continue
			}
			if !bytes.Contains(e.Details, []byte(`"content_withheld":"masking"`)) || bytes.Contains(e.Details, []byte(`"sha256"`)) || bytes.Contains(e.Details, []byte(`"key":`)) {
				t.Errorf("the entry of the approved gesture on a masked topic: %s", e.Details)
			}
		}
		for _, e := range trail {
			for _, secret := range govGestureSecrets {
				if bytes.Contains(e.Details, []byte(secret)) {
					t.Errorf("the journal (%s) holds %s", e.Action, secret)
				}
			}
		}
		t.Logf("fact: after the approval by approbateur the 3 messages are in Kafka at the partitions the preview announced (%v), as typed (e-mail and token in the clear), each with koncierge-produced=act-%d; the journal holds none of the e-mails or tokens", announced, entry)
	}
	if n := govEnd(b, govBatchTopic); n != 3 {
		t.Errorf("%s holds %d messages after the approval, wanted 3", govBatchTopic, n)
	}

	// Decided: nobody reads the content any more.
	for _, p := range []*govPerson{auteur, approbateur, exempte} {
		_, contents, raw := p.gesture(id)
		if len(contents) != 0 {
			t.Errorf("%s still reads %d messages of a request that was decided", p.name, len(contents))
		}
		for _, secret := range govGestureSecrets {
			if strings.Contains(raw, secret) {
				t.Errorf("the answer to %s about a decided request holds %s", p.name, secret)
			}
		}
	}
	t.Logf("fact: once decided, the request gives no content to auteur, approbateur or exempte")
}

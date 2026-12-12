package clusters

import (
	"context"
	"encoding/binary"
	"fmt"
	"net/url"
	"strings"
	"testing"

	"koncierge/internal/source"

	"github.com/twmb/franz-go/pkg/kmsg"
)

// The key is read in the format that the caller asks for: text, Long, UUID or hexadecimal. The filters on the key look at the
// same text as the screen, a key that does not fit the format is shown as it is and says so, and a rule of the masking that aims at
// the key makes the format ignored.
func TestKeyAs(t *testing.T) {
	m := newMaskRig(t)
	ctx := context.Background()
	long := make([]byte, 8)
	binary.BigEndian.PutUint64(long, uint64(1234567890123))
	neg := make([]byte, 8)
	binary.BigEndian.PutUint64(neg, ^uint64(41)) // -42
	uid := []byte{0x7f, 0x3a, 0x91, 0xc2, 0x5d, 0x0b, 0x4e, 0x1a, 0x9c, 0x7e, 0x0b, 0x2f, 0x6d, 0x83, 0xa4, 0xc1}
	first := int64(-1)
	for _, k := range [][]byte{long, neg, uid, []byte("hello"), nil, {0xff, 0x00, 0x41}} {
		_, off, err := m.sim.Produce(ctx, "audit-log", source.Record{Key: k, Value: []byte("v")})
		if err != nil {
			t.Fatal(err)
		}
		if first < 0 {
			first = off
		}
	}
	read := func(p *person, query string) []messageOut { return m.page(p, "audit-log", first, query) }
	texts := func(items []messageOut) string {
		var out []string
		for _, it := range items {
			out = append(out, fmt.Sprintf("%s/%s/%t", it.Key.Text, it.Key.Format, it.Key.AsFailed))
		}
		return strings.Join(out, " | ")
	}
	const hexLong = "0000011f71fb04cb"
	const uuidText = "7f3a91c2-5d0b-4e1a-9c7e-0b2f6d83a4c1"
	// Long: the two keys of 8 bytes; the others are shown as they are, and say it.
	got := texts(read(m.carol, "&key_as=long"))
	for _, want := range []string{"1234567890123/text/false", "-42/text/false", "hello/text/true"} {
		if !strings.Contains(got, want) {
			t.Errorf("long: %s, want %s", got, want)
		}
	}
	if got := texts(read(m.carol, "&key_as=uuid")); !strings.Contains(got, uuidText+"/text/false") || !strings.Contains(got, "hello/text/true") {
		t.Errorf("uuid: %s", got)
	}
	if got := texts(read(m.carol, "&key_as=hex")); !strings.Contains(got, hexLong+"/text/false") || !strings.Contains(got, "ff0041/text/false") || !strings.Contains(got, "68656c6c6f") {
		t.Errorf("hex: %s", got)
	}
	if got := texts(read(m.carol, "&key_as=text")); !strings.Contains(got, "hello/text/false") {
		t.Errorf("text: %s", got)
	}
	// Auto, and none, are the reading as it was: the 8 bytes are no text, they show in hexadecimal.
	auto, none := read(m.carol, "&key_as=auto"), read(m.carol, "")
	if texts(auto) != texts(none) || auto[0].Key.Format != "binary" {
		t.Errorf("auto: %s; none: %s", texts(auto), texts(none))
	}
	// The null key stays null in every format.
	for _, as := range keyFormats {
		it := read(m.carol, "&key_as="+as)[4]
		if !it.KeyNull || it.Key.Text != "" || it.Key.AsFailed {
			t.Errorf("%s: a null key: %+v", as, it)
		}
	}

	// The filters see the key as it is read: the number finds the Long, and no other key.
	if items := read(m.carol, "&key_as=long&key=1234567890123"); len(items) != 1 || items[0].Key.Text != "1234567890123" {
		t.Errorf("filter key on a Long: %v", texts(items))
	}
	if items := read(m.carol, "&key=1234567890123"); len(items) != 0 {
		t.Errorf("without the format the number is not in the bytes: %v", texts(items))
	}
	where := `{"and":[{"on":"key","op":"eq","value":"` + uuidText + `"}]}`
	if items := read(m.carol, "&key_as=uuid&where="+url.QueryEscape(where)); len(items) != 1 || items[0].Key.Text != uuidText {
		t.Errorf("block on the key as a UUID: %v", texts(items))
	}

	// A format that does not exist is a 400.
	if status, _ := m.carol.do("GET", fmt.Sprintf("/api/v1/clusters/demo/topics/audit-log/messages?partition=0&offset=%d&key_as=ebcdic", first), nil); status != 400 {
		t.Errorf("a format that does not exist: %d", status)
	}
	// The audit says it.
	entries, _ := m.server.Store().AuditsOf(ctx, "demo/audit-log/0", 20, 0)
	said := false
	for _, e := range entries {
		said = said || strings.Contains(string(e.Details), `"key_as":"long"`)
	}
	if !said {
		t.Errorf("audit: %+v", entries)
	}
}

// Masking: where a rule aims at the key (legacy-events), the format is ignored for a masked caller, who reads the mask and finds
// nothing in the bytes; the exempted caller reads the format.
func TestKeyAsIgnoredWhereTheKeyIsMasked(t *testing.T) {
	m := newMaskRig(t)
	long := make([]byte, 8)
	binary.BigEndian.PutUint64(long, 77)
	_, first, err := m.sim.Produce(context.Background(), "legacy-events", source.Record{Key: long, Value: []byte("v")})
	if err != nil {
		t.Fatal(err)
	}
	a := m.page(m.alice, "legacy-events", first, "&key_as=long")[0]
	if strings.Contains(a.Key.Text, "77") || a.Key.AsFailed || a.Key.Text == "" {
		t.Errorf("alice reads the key as it is masked: %+v", a.Key)
	}
	if got := m.page(m.alice, "legacy-events", first, "&key_as=long&key=77"); len(got) != 0 {
		t.Errorf("alice finds the clear key through the format: %+v", got)
	}
	if c := m.page(m.carol, "legacy-events", first, "&key_as=long")[0]; c.Key.Text != "77" {
		t.Errorf("carol: %+v", c.Key)
	}
}

// value_as=kafka reads the records of __consumer_offsets and __transaction_state in their own format, key and value: a commit, a
// group, a transaction. What a client wrote (the metadata of a commit, the subscription and the assignment of a member) is never
// given, only its size. A kind that Kafka writes and that is not decoded is named; an unknown one is said (as_failed).
func TestInternalDecodeKafka(t *testing.T) {
	c := &Cluster{}
	f := filters{valueAs: asKafka}
	ctx := context.Background()
	text := func(s seen) string { return s.forced.shown.Text }

	ck := kmsg.OffsetCommitKey{Version: 1, Group: "payments", Topic: "orders", Partition: 3}
	cv := kmsg.OffsetCommitValue{Version: 3, Offset: 42, LeaderEpoch: 2, Metadata: "secret-from-the-client", CommitTimestamp: 1_731_000_000_000}
	k := c.seeKey(ctx, ck.AppendTo(nil), "__consumer_offsets", f, nil)
	v := c.seeValue(ctx, ck.AppendTo(nil), cv.AppendTo(nil), "__consumer_offsets", f, nil)
	for _, want := range []string{`"type": "offset_commit"`, `"group": "payments"`, `"topic": "orders"`, `"partition": 3`} {
		if !strings.Contains(text(k), want) {
			t.Errorf("commit key: %q is not in %s", want, text(k))
		}
	}
	for _, want := range []string{`"offset": 42`, `"leader_epoch": 2`, `"metadata_size": 22`} {
		if !strings.Contains(text(v), want) {
			t.Errorf("commit value: %q is not in %s", want, text(v))
		}
	}
	if strings.Contains(text(v), "secret-from-the-client") || k.forced.shown.AsFailed || v.forced.shown.AsFailed {
		t.Errorf("the metadata of a commit is user data: %s", text(v))
	}

	gk := kmsg.GroupMetadataKey{Version: 2, Group: "payments"}
	proto, leader := "range", "m-1"
	gv := kmsg.GroupMetadataValue{Version: 3, ProtocolType: "consumer", Generation: 7, Protocol: &proto, Leader: &leader,
		Members: []kmsg.GroupMetadataValueMember{{MemberID: "m-1", ClientID: "app", ClientHost: "/10.0.0.1", SessionTimeoutMillis: 45000,
			RebalanceTimeoutMillis: 60000, Subscription: []byte("topics-and-user-data"), Assignment: []byte("assignment-bytes")}}}
	g := text(c.seeValue(ctx, gk.AppendTo(nil), gv.AppendTo(nil), "__consumer_offsets", f, nil))
	for _, want := range []string{`"type": "group_metadata"`, `"generation": 7`, `"client_id": "app"`, `"subscription_size": 20`, `"assignment_size": 16`} {
		if !strings.Contains(g, want) {
			t.Errorf("group value: %q is not in %s", want, g)
		}
	}
	if strings.Contains(g, "topics-and-user-data") || strings.Contains(g, "assignment-bytes") {
		t.Errorf("the subscription and the assignment are user data: %s", g)
	}

	tk := kmsg.TxnMetadataKey{Version: 0, TransactionalID: "tx-1"}
	tv := kmsg.TxnMetadataValue{Version: 0, ProducerID: 9, ProducerEpoch: 1, TimeoutMillis: 60000, State: 1,
		Topics: []kmsg.TxnMetadataValueTopic{{Topic: "orders", Partitions: []int32{0, 1}}}, LastUpdateTimestamp: 5, StartTimestamp: 4}
	if s := text(c.seeKey(ctx, tk.AppendTo(nil), "__transaction_state", f, nil)); !strings.Contains(s, `"transactional_id": "tx-1"`) {
		t.Errorf("transaction key: %s", s)
	}
	if s := text(c.seeValue(ctx, tk.AppendTo(nil), tv.AppendTo(nil), "__transaction_state", f, nil)); !strings.Contains(s, `"state": "Ongoing"`) || !strings.Contains(s, `"producer_id": 9`) {
		t.Errorf("transaction value: %s", s)
	}

	// Known and not decoded: named. Unknown: said, as it is.
	named := c.seeKey(ctx, []byte{0, 5, 0, 1, 'g'}, "__consumer_offsets", f, nil)
	if !strings.Contains(text(named), "consumer_group_member_metadata") || !strings.Contains(text(named), `"decoded": false`) || named.forced.shown.AsFailed {
		t.Errorf("a known kind is named: %s", text(named))
	}
	unknown := c.seeKey(ctx, []byte{0, 99, 1}, "__consumer_offsets", f, nil)
	if !unknown.forced.shown.AsFailed || !strings.Contains(text(unknown), `"unknown"`) {
		t.Errorf("an unknown kind is said: %+v", unknown.forced.shown)
	}
	cut := c.seeValue(ctx, ck.AppendTo(nil), []byte{0, 3, 1}, "__consumer_offsets", f, nil)
	if !cut.forced.shown.AsFailed {
		t.Errorf("a cut value is said: %+v", cut.forced.shown)
	}

	// A caller whose masking aims at the key or the value is never given the decoding (the routes refuse it; here nothing is forced).
	if s := c.seeKey(ctx, ck.AppendTo(nil), "__consumer_offsets", f, &maskView{key: true}); s.forced != nil {
		t.Error("a masked key was decoded")
	}
	if s := c.seeValue(ctx, ck.AppendTo(nil), cv.AppendTo(nil), "__consumer_offsets", f, &maskView{value: true}); s.forced != nil {
		t.Error("a masked value was decoded")
	}
	if _, err := valueAsParam("kafka"); err != nil {
		t.Error(err)
	}
}

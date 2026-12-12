package clusters

import (
	"encoding/json"
	"net/url"
	"testing"

	"koncierge/internal/kafkaclient"
)

func whereOf(t *testing.T, raw string) filters {
	t.Helper()
	w, err := parseWhere(raw)
	if err != nil {
		t.Fatal(err)
	}
	return filters{where: w}
}

// The estimate names the partition of an exact key for one block "key equals", on a key read as text, and says nothing in any other
// case: two blocks, another operator or target, a key read as a Long, another filter beside it, a masking that aims at the key.
func TestEstimateKeyPartition(t *testing.T) {
	eq := `{"and":[{"on":"key","op":"eq","value":"client-004812"}]}`
	want := kafkaclient.KeyPartition([]byte("client-004812"), 24)
	if got := exactKeyPartition(whereOf(t, eq), 24, nil); got == nil || *got != want {
		t.Fatalf("one block: %v, want %d", got, want)
	}
	// The partitioner depends on the number of partitions.
	if a, b := exactKeyPartition(whereOf(t, eq), 24, nil), exactKeyPartition(whereOf(t, eq), 7, nil); *a == *b && want >= 7 {
		t.Errorf("the same partition for 24 and 7 partitions: %d", *a)
	}
	for name, f := range map[string]filters{
		"two blocks":       whereOf(t, `{"and":[{"on":"key","op":"eq","value":"a"},{"on":"key","op":"eq","value":"b"}]}`),
		"an or block":      whereOf(t, `{"or":[{"on":"key","op":"eq","value":"a"}]}`),
		"contains":         whereOf(t, `{"and":[{"on":"key","op":"contains","value":"a"}]}`),
		"not equal":        whereOf(t, `{"and":[{"on":"key","op":"ne","value":"a"}]}`),
		"a field":          whereOf(t, `{"and":[{"on":"field","name":"a","op":"eq","value":"a"}]}`),
		"no block":         {},
		"a filter beside":  func() filters { f := whereOf(t, eq); f.value = "x"; return f }(),
		"key read as Long": func() filters { f := whereOf(t, eq); f.keyAs = asLong; return f }(),
		"key read as hex":  func() filters { f := whereOf(t, eq); f.keyAs = asHex; return f }(),
	} {
		if got := exactKeyPartition(f, 24, nil); got != nil {
			t.Errorf("%s: partition %d, want none", name, *got)
		}
	}
	if got := exactKeyPartition(func() filters { f := whereOf(t, eq); f.keyAs = asText; return f }(), 24, nil); got == nil || *got != want {
		t.Errorf("key read as text: %v", got)
	}
	// A masking that aims at the key: the block judges the mask, the partition would mislead.
	if got := exactKeyPartition(whereOf(t, eq), 24, &maskView{key: true}); got != nil {
		t.Errorf("masked key: %d", *got)
	}
	if got := exactKeyPartition(whereOf(t, eq), 24, &maskView{value: true}); got == nil {
		t.Errorf("a masking of the value alone closes it")
	}
}

// The route gives it with the cost, for the caller whom the masking of the key does not concern.
func TestEstimateKeyPartitionRoute(t *testing.T) {
	r := newRig(t)
	r.run(2)
	where := url.QueryEscape(`{"and":[{"on":"key","op":"eq","value":"C0042"}]}`)
	var e struct {
		KeyPartition *int `json:"key_partition"`
		Partitions   int  `json:"partitions"`
		Brokers      int  `json:"brokers"`
	}
	if status := r.get("/api/v1/clusters/demo/topics/orders/messages/estimate?mode=last&last=100&where="+where, &e); status != 200 {
		t.Fatalf("estimate: %d", status)
	}
	if e.KeyPartition == nil || *e.KeyPartition != kafkaclient.KeyPartition([]byte("C0042"), e.Partitions) || e.Brokers < 1 {
		t.Errorf("estimate: %+v", e)
	}
	var none map[string]json.RawMessage
	r.get("/api/v1/clusters/demo/topics/orders/messages/estimate?mode=last&last=100&key=C0042", &none)
	if _, has := none["key_partition"]; has {
		t.Errorf("the plain filter on the key gives a partition")
	}

	// Masking: legacy-events hides the key for alice, not for carol.
	m := newMaskRig(t)
	for who, want := range map[*person]bool{m.alice: false, m.carol: true} {
		status, out := who.do("GET", "/api/v1/clusters/demo/topics/legacy-events/messages/estimate?mode=last&last=100&where="+where, nil)
		var got map[string]json.RawMessage
		_ = json.Unmarshal([]byte(out), &got)
		if _, has := got["key_partition"]; status != 200 || has != want {
			t.Errorf("%p: %d, key_partition %v, want %v: %s", who, status, has, want, out)
		}
	}
}

// The estimate gives the partition of the key for the two default partitioners, the Java one (murmur2) and librdkafka's (CRC32), and the
// second only where it differs from the first: one partition says both.
func TestEstimateKeyPartitionForTwoPartitioners(t *testing.T) {
	var java, librd int
	for _, key := range []string{"client-004812", "C0042", "k-1", "k-2", "k-3", "order-77", "order-78"} {
		java, librd = kafkaclient.KeyPartition([]byte(key), 12), kafkaclient.KeyPartitionCRC32([]byte(key), 12)
		in := estimateIn{Mode: "last", N: 50, Partitions: []int32{0, 1}, KeyPartition: &java, KeyPartitionCRC32: &librd}
		out := estimateRead(in)
		switch {
		case java == librd && out.KeyPartitionCRC32 != nil:
			t.Errorf("%s: the two agree on %d and the second is told", key, java)
		case java != librd && (out.KeyPartitionCRC32 == nil || *out.KeyPartitionCRC32 != librd || *out.KeyPartition != java):
			t.Errorf("%s: java %d, librdkafka %d, told %v / %v", key, java, librd, out.KeyPartition, out.KeyPartitionCRC32)
		}
	}
	// The route gives the second one when the two differ, for a key where they do.
	r := newRig(t)
	r.run(2)
	var seen bool
	for _, key := range []string{"C0042", "C0043", "C0044", "C0045", "C0046", "C0047"} {
		var e struct {
			KeyPartition      *int `json:"key_partition"`
			KeyPartitionCRC32 *int `json:"key_partition_crc32"`
			Partitions        int  `json:"partitions"`
		}
		where := url.QueryEscape(`{"and":[{"on":"key","op":"eq","value":"` + key + `"}]}`)
		if status := r.get("/api/v1/clusters/demo/topics/orders/messages/estimate?mode=last&last=100&where="+where, &e); status != 200 || e.KeyPartition == nil {
			t.Fatalf("estimate: %d %+v", status, e)
		}
		want := kafkaclient.KeyPartitionCRC32([]byte(key), e.Partitions)
		switch {
		case want == *e.KeyPartition && e.KeyPartitionCRC32 != nil:
			t.Errorf("%s: same partition and told twice", key)
		case want != *e.KeyPartition && (e.KeyPartitionCRC32 == nil || *e.KeyPartitionCRC32 != want):
			t.Errorf("%s: librdkafka %d, told %v", key, want, e.KeyPartitionCRC32)
		case want != *e.KeyPartition:
			seen = true
		}
	}
	if !seen {
		t.Error("no key of the sample has two partitions: the route says nothing of the second")
	}
}

package clusters

import (
	"testing"
)

// The size of the messages judged is told, kept or not: a filter that keeps one message in ten still
// reports what it went through. It is the size of the keys, values and headers as Kafka gave them.
// sizes is what the messages weigh as Kafka gave them, when they carry no header: key and value.
func sizes(items []messageOut) (n int) {
	for _, m := range items {
		n += m.Key.Size + m.Value.Size
	}
	return n
}

func TestScannedBytes(t *testing.T) {
	r := newRig(t)
	r.run(2)
	var plain struct {
		Items        []messageOut `json:"items"`
		Scanned      int          `json:"scanned"`
		ScannedBytes int          `json:"scanned_bytes"`
	}
	if status := r.get("/api/v1/clusters/demo/topics/orders/messages?partition=2&offset=100&limit=20", &plain); status != 200 {
		t.Fatalf("messages: %d", status)
	}
	if plain.Scanned != 20 || plain.ScannedBytes <= 0 {
		t.Fatalf("plain: %d scanned, %d bytes", plain.Scanned, plain.ScannedBytes)
	}
	// With no filter everything judged is kept: the bytes are those of the messages kept.
	if kept := sizes(plain.Items); kept != plain.ScannedBytes {
		t.Errorf("kept %d bytes, scanned %d", kept, plain.ScannedBytes)
	}
	var filtered struct {
		Items        []messageOut `json:"items"`
		Scanned      int          `json:"scanned"`
		ScannedBytes int          `json:"scanned_bytes"`
	}
	if status := r.get("/api/v1/clusters/demo/topics/orders/messages?partition=2&offset=100&limit=20&value=PAID", &filtered); status != 200 {
		t.Fatalf("filtered: %d", status)
	}
	if len(filtered.Items) == 0 || filtered.Scanned <= len(filtered.Items) {
		t.Fatalf("filter: %d of %d", len(filtered.Items), filtered.Scanned)
	}
	keptBytes := sizes(filtered.Items)
	if filtered.ScannedBytes <= keptBytes {
		t.Errorf("scanned %d bytes, kept %d: the messages left out count too", filtered.ScannedBytes, keptBytes)
	}

	// Every partition: the sum over the partitions read.
	var all struct {
		Scanned      int `json:"scanned"`
		ScannedBytes int `json:"scanned_bytes"`
	}
	if status := r.get("/api/v1/clusters/demo/topics/orders/messages?from=0&limit=50", &all); status != 200 {
		t.Fatalf("every partition: %d", status)
	}
	if all.Scanned == 0 || all.ScannedBytes <= 0 {
		t.Errorf("every partition: %+v", all)
	}
}

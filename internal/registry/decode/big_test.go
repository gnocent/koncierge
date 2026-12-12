package decode_test

import (
	"strings"
	"testing"
	"time"

	"koncierge/internal/registry/fake"
)

// A string or bytes of several mebibytes, in a message that the broker took (message.max.bytes
// raised), is read: the library caps them at a mebibyte unless told, and the message was
// refused as one that "does not fit". A length that claims more than the message holds is still
// refused, and quickly.
func TestAnAvroStringAboveAMebibyteIsRead(t *testing.T) {
	r := fake.New()
	id, _ := r.Add("big-value", fake.Avro, `{"type":"record","name":"R","fields":[{"name":"s","type":"string"},{"name":"b","type":"bytes"}]}`)
	dec, _ := served(t, r, nil)

	const n = 6 << 20
	msg := zigzag(header(id), n)
	msg = append(msg, strings.Repeat("a", n)...)
	msg = zigzag(msg, 2)
	msg = append(msg, 'o', 'k')
	res, err, _ := decodeSoon(dec, msg)
	if err != nil || len(res.Text) < n || !strings.Contains(res.Text, `"s": "aaaa`) {
		t.Fatalf("6 MiB string: %v (%d bytes of JSON)", err, len(res.Text))
	}

	// Claims 7 MiB, holds 10 bytes.
	msg = append(zigzag(header(id), 7<<20), []byte("0123456789")...)
	if _, err, took := decodeSoon(dec, msg); err == nil || took > 2*time.Second {
		t.Errorf("a length beyond the message: %v after %s", err, took)
	}
}

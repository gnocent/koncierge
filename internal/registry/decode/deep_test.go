package decode_test

import (
	"encoding/binary"
	"strings"
	"testing"

	"koncierge/internal/registry/fake"
)

// What a message says is laid out by the decoder, and the layout grows with the depth: 20 KB of JSON
// nested to 10,000 levels, or a Protobuf message that holds itself 5,000 times in 20 KB, gave 200 MB and 50 MB
// of text. Nested deeper than 32 levels, the text is the compact one.
const bound = 1 << 20

func TestAJsonSchemaMessageNestedToTheLimitIsNotIndentedToAHugeText(t *testing.T) {
	reg := fake.Demo()
	dec, _ := served(t, reg, nil)
	id := reg.ID("clickstream-value", 1)
	deep := strings.Repeat("[", 10_000) + strings.Repeat("]", 10_000)
	res, err, _ := decodeSoon(dec, append(header(id), deep...))
	if err != nil || len(res.Text) > bound || res.Text != deep {
		t.Errorf("%v, %d bytes of text", err, len(res.Text))
	}
}

func TestAProtobufMessageThatHoldsItselfFiveThousandTimesIsNotIndentedToAHugeText(t *testing.T) {
	r := fake.New()
	id, _ := r.Add("chain-value", fake.Protobuf, "syntax = \"proto3\";\nmessage N { N next = 1; }\n")
	dec, _ := served(t, r, nil)
	body := []byte{}
	for range 5_000 { // each level wraps the one inside: field 1, its length, its bytes
		body = append(append([]byte{0x0a}, binary.AppendUvarint(nil, uint64(len(body)))...), body...)
	}
	res, err, _ := decodeSoon(dec, append(append(header(id), 0), body...))
	if err != nil || len(res.Text) > bound || strings.Contains(res.Text, "\n") {
		t.Errorf("%v, %d bytes of text", err, len(res.Text))
	}
}

func TestAShallowMessageIsStillIndented(t *testing.T) {
	reg := fake.Demo()
	dec, _ := served(t, reg, nil)
	id := reg.ID("clickstream-value", 1)
	res, err, _ := decodeSoon(dec, append(header(id), `{"a":{"b":[1]}}`...))
	if err != nil || !strings.Contains(res.Text, "\n    \"b\": [") {
		t.Errorf("%v, %q", err, res.Text)
	}
}

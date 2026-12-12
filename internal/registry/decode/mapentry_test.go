package decode_test

import (
	"strings"
	"testing"

	"koncierge/internal/registry/fake"
)

// Found by the real run of the serializer of Confluent (recette/eco_v9_test.go, Kafka 4.4.0, Schema Registry
// 7.9.1): KafkaProtobufSerializer registers a map field of a Java class as the repeated message that protoc makes of
// it, with option map_entry = true in the nested message, which Confluent's own parser reads and protoc (the
// compiler of Koncierge) refuses ("map_entry option should not be set explicitly"). Every message of such a file
// was then shown in hexadecimal, the ones with no map in them too. The text below is what the registry gave back,
// and the bytes are those that the serializer wrote for the last message of the file (the third, so path [2]).
const serializerSchema = `syntax = "proto3";
package eco;

message Ping {
  string id = 1 [json_name = "id"];
}
message Shipment {
  string id = 1 [json_name = "id"];
  .eco.Shipment.Address to = 2 [json_name = "to"];

  message Address {
    string city = 1 [json_name = "city"];
  }
}
message Invoice {
  int64 number = 1 [json_name = "number"];
  repeated string lines = 2 [json_name = "lines"];
  repeated .eco.Invoice.TagsEntry tags = 3 [json_name = "tags"];

  message TagsEntry {
    option map_entry = true;

    string key = 1 [json_name = "key"];
    int32 value = 2 [json_name = "value"];
  }
}
`

var serializerInvoice = []byte{
	0x02, 0x04, // the path: one level, the message of index 2
	0x08, 0x81, 0xa0, 0x88, 0x9c, 0x9e, 0x7a, // number
	0x12, 0x01, 'a', 0x12, 0x01, 'b', // lines
	0x1a, 0x05, 0x0a, 0x01, 'x', 0x10, 0x01, 0x1a, 0x05, 0x0a, 0x01, 'y', 0x10, 0x02, // tags: x=1, y=2
}

func TestAMapThatTheSerializerOfConfluentRegistersAsItsEntryIsRead(t *testing.T) {
	reg := fake.New()
	id, _ := reg.Add("invoices-value", fake.Protobuf, serializerSchema)
	dec, _ := served(t, reg, nil)
	msg := append([]byte{0, byte(id >> 24), byte(id >> 16), byte(id >> 8), byte(id)}, serializerInvoice...)
	got := must(dec.Decode(bg, msg, "invoices-value"))
	same(t, got.Text, `{"number":"4200000000001","lines":["a","b"],"tags":{"x":1,"y":2}}`)
	// The messages of the file that hold no map are read too.
	ping := []byte{0, byte(id >> 24), byte(id >> 16), byte(id >> 8), byte(id), 0, 0x0a, 0x03, 'p', '-', '1'}
	same(t, must(dec.Decode(bg, ping, "invoices-value")).Text, `{"id":"p-1"}`)
	// And it goes back the same way.
	back := must(dec.Encode(bg, id, []byte(`{"number":"1","tags":{"k":5}}`), 2))
	same(t, must(dec.Decode(bg, back, "invoices-value")).Text, `{"number":"1","tags":{"k":5}}`)
}

// Two messages may each have an entry of the same name with other types: each field takes the types of its own entry,
// the value of a map may be a message, and a schema that never had an entry is left as it is.
func TestTheEntriesOfSeveralMapsAreEachFoldedIntoTheirOwnField(t *testing.T) {
	reg := fake.New()
	id, _ := reg.Add("maps-value", fake.Protobuf, `syntax = "proto3";
package eco;

message Counts {
  repeated .eco.Counts.TagsEntry tags = 1 [json_name = "tags"];
  message TagsEntry {
    option map_entry = true;
    string key = 1;
    int32 value = 2;
  }
}
message Labels {
  message TagsEntry {
    option map_entry = true;
    string key = 1;
    string value = 2;
  }
  repeated TagsEntry tags = 1;
  repeated .eco.Labels.OwnersEntry owners = 2;
  message OwnersEntry {
    option map_entry = true;
    int64 key = 1;
    .eco.Counts value = 2;
  }
}
`)
	dec, _ := served(t, reg, nil)
	counts := must(dec.Encode(bg, id, []byte(`{"tags":{"a":1}}`), 0))
	same(t, must(dec.Decode(bg, counts, "maps-value")).Text, `{"tags":{"a":1}}`)
	labels := must(dec.Encode(bg, id, []byte(`{"tags":{"a":"b"},"owners":{"7":{"tags":{"z":3}}}}`), 1))
	same(t, must(dec.Decode(bg, labels, "maps-value")).Text, `{"tags":{"a":"b"},"owners":{"7":{"tags":{"z":3}}}}`)
}

// pathed gives the start of a message of the wire format: the magic byte, the identifier of the schema and
// the path of the message in its file.
func pathed(id int, path ...byte) []byte {
	return append([]byte{0, byte(id >> 24), byte(id >> 16), byte(id >> 8), byte(id)}, path...)
}

// The serializer puts the nested messages after the fields of their message, so that the nearest field before
// an entry is the one of its own message, and the nearest one after it belongs to the next message. Here the
// two messages have an entry of the same name with other types, and Counts has a field between its map and
// its entry: each field must take the types of the entry of its own message, found by the message that holds
// both, not by the distance. The bytes are those that the serializer writes.
func TestAnEntryIsFoldedIntoTheFieldOfItsOwnMessageWhateverIsNearer(t *testing.T) {
	reg := fake.New()
	id, _ := reg.Add("maps-value", fake.Protobuf, `syntax = "proto3";
package eco;

message Counts {
  repeated .eco.Counts.TagsEntry tags = 1 [json_name = "tags"];
  string name = 2 [json_name = "name"];

  message TagsEntry {
    option map_entry = true;

    string key = 1 [json_name = "key"];
    int32 value = 2 [json_name = "value"];
  }
}
message Labels {
  repeated .eco.Labels.TagsEntry tags = 1 [json_name = "tags"];

  message TagsEntry {
    option map_entry = true;

    string key = 1 [json_name = "key"];
    string value = 2 [json_name = "value"];
  }
}
`)
	dec, _ := served(t, reg, nil)
	for _, c := range []struct {
		name string
		msg  int
		wire []byte
		json string
	}{
		{"Counts", 0, append(pathed(id, 0), 0x0a, 0x05, 0x0a, 0x01, 'a', 0x10, 0x01, 0x12, 0x01, 'n'), `{"tags":{"a":1},"name":"n"}`},
		{"Labels", 1, append(pathed(id, 0x02, 0x02), 0x0a, 0x06, 0x0a, 0x01, 'a', 0x12, 0x01, 'b'), `{"tags":{"a":"b"}}`},
	} {
		got, err := dec.Decode(bg, c.wire, "maps-value")
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		same(t, got.Text, c.json)
		// And it goes back the same way.
		back, err := dec.Encode(bg, id, []byte(c.json), c.msg)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got, err = dec.Decode(bg, back, "maps-value"); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		same(t, got.Text, c.json)
	}
}

// An entry is folded into a field of its own message only, at the same level of nesting, and whose type, when
// it is qualified, names that message. Where there is none the text is given back as it is, and the compiler
// says what is wrong: the field of the next message, or one nested deeper, must not be taken for it.
func TestAnEntryIsLeftAloneWhenNoFieldOfItsOwnMessageRepeatsIt(t *testing.T) {
	entry := `
    option map_entry = true;
    string key = 1;
    string value = 2;
  }
`
	for name, schema := range map[string]string{
		"the field is in the next message": `message Counts {
  message TagsEntry {` + entry + `}
message Labels {
  repeated .eco.Counts.TagsEntry tags = 1;
}
`,
		"the field is in a message nested in the one of the entry": `message Counts {
  message Inner {
    repeated TagsEntry tags = 1;
  }
  message TagsEntry {` + entry + `}
`,
		"the type names another message": `message Counts {
  repeated .eco.Labels.TagsEntry tags = 1;
  message TagsEntry {` + entry + `}
message Labels {
  string name = 1;
}
`,
		"the type is relative to another message": `message Counts {
  repeated Labels.TagsEntry tags = 1;
  message TagsEntry {` + entry + `}
message Labels {
  string name = 1;
}
`,
		"the type names an entry at the top of the package": `message Counts {
  repeated .eco.TagsEntry tags = 1;
  message TagsEntry {` + entry + `}
`,
	} {
		t.Run(name, func(t *testing.T) {
			reg := fake.New()
			id, _ := reg.Add("maps-value", fake.Protobuf, "syntax = \"proto3\";\npackage eco;\n\n"+schema)
			dec, _ := served(t, reg, nil)
			_, err := dec.Decode(bg, append(pathed(id, 0), 0x0a, 0x00), "maps-value")
			if err == nil || !strings.Contains(err.Error(), "map_entry") {
				t.Errorf("folded into a field that is not its own, or refused for another reason: %v", err)
			}
		})
	}
}

// The type of the field may be written whole, from its package, or from a message above the one that holds it.
func TestAnEntryIsFoldedWhateverTheQualifiedNameOfItsType(t *testing.T) {
	for _, typ := range []string{".eco.Outer.Inner.TagsEntry", "eco.Outer.Inner.TagsEntry", "Outer.Inner.TagsEntry", "Inner.TagsEntry", "TagsEntry"} {
		t.Run(typ, func(t *testing.T) {
			reg := fake.New()
			id, _ := reg.Add("maps-value", fake.Protobuf, `syntax = "proto3";
package eco;

message Outer {
  message Inner {
    repeated `+typ+` tags = 1;
    string name = 2;
    message TagsEntry {
      option map_entry = true;
      string key = 1;
      int32 value = 2;
    }
  }
  repeated string others = 1;
}
`)
			dec, _ := served(t, reg, nil)
			// The path of the message: Outer, then Inner.
			msg := append(pathed(id, 0x04, 0x00, 0x00), 0x0a, 0x05, 0x0a, 0x01, 'a', 0x10, 0x01)
			got, err := dec.Decode(bg, msg, "maps-value")
			if err != nil {
				t.Fatal(err)
			}
			same(t, got.Text, `{"tags":{"a":1}}`)
		})
	}
}

// A brace in a comment or in a string is no brace of the message.
func TestABraceInACommentOrInAStringDoesNotChangeTheLevelOfAnEntry(t *testing.T) {
	reg := fake.New()
	id, _ := reg.Add("maps-value", fake.Protobuf, `syntax = "proto3";
package eco;

message Counts {
  // } the end of the message, as it may be said
  /* and { the start of another */
  repeated TagsEntry tags = 1 [json_name = "}"];
  message TagsEntry {
    option map_entry = true;
    string key = 1;
    int32 value = 2;
  }
}
`)
	dec, _ := served(t, reg, nil)
	got, err := dec.Decode(bg, append(pathed(id, 0), 0x0a, 0x05, 0x0a, 0x01, 'a', 0x10, 0x01), "maps-value")
	if err != nil {
		t.Fatal(err)
	}
	same(t, got.Text, `{"tags":{"a":1}}`)
}

// The registry describes a proto2 schema with optional before the key and the value of an entry, and the
// whole file was refused for it too.
func TestAnEntryOfAProto2SchemaIsFolded(t *testing.T) {
	reg := fake.New()
	id, _ := reg.Add("parcels-value", fake.Protobuf, `syntax = "proto2";
package eco;

message Parcel {
  optional string id = 1 [json_name = "id"];
  repeated .eco.Parcel.TagsEntry tags = 2 [json_name = "tags"];

  message TagsEntry {
    option map_entry = true;

    optional string key = 1 [json_name = "key"];
    optional int32 value = 2 [json_name = "value"];
  }
}
`)
	dec, _ := served(t, reg, nil)
	msg := append(pathed(id, 0), 0x0a, 0x02, 'p', '1', 0x12, 0x05, 0x0a, 0x01, 'x', 0x10, 0x07)
	got, err := dec.Decode(bg, msg, "parcels-value")
	if err != nil {
		t.Fatal(err)
	}
	same(t, got.Text, `{"id":"p1","tags":{"x":7}}`)
	back, err := dec.Encode(bg, id, []byte(`{"id":"p2","tags":{"k":5}}`), 0)
	if err != nil {
		t.Fatal(err)
	}
	if got, err = dec.Decode(bg, back, "parcels-value"); err != nil {
		t.Fatal(err)
	}
	same(t, got.Text, `{"id":"p2","tags":{"k":5}}`)
}

package clusters

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"koncierge/internal/api"
	"koncierge/internal/offsetstream"
	"koncierge/internal/registry"
	"koncierge/internal/registry/decode"
)

// The format of the key of a reading ("key_as"): the way a person who knows the type of the keys of a topic asks to read them.
// Kafka keys are bytes; the screen shows text where it can, and these formats say how to read the others (a Long, a UUID). It is
// done here, once, so that the filters on the key look at the same text as the screen: a filter on "client-42" and a key shown
// as 42 are not two different things.
const (
	asAuto = "auto"
	asText = "text"
	asLong = "long"
	asUUID = "uuid"
	asHex  = "hex"
)

// keyFormats are the values of key_as.
var keyFormats = []string{asAuto, asText, asLong, asUUID, asHex}

// The decoding of the value of a reading ("value_as"): the way to read a value that the registry does not give, when it does not
// answer, or when the bytes are JSON that nobody registered. The header of the registry, 5 bytes, is ignored by json and text;
// base64 and hex give all the bytes, the header included.
const (
	asJSON   = "json"
	asBase64 = "base64"
	// asKafka reads the records of an internal topic of Kafka (__consumer_offsets, __transaction_state) in their own format, key and
	// value: see forceKafka.
	asKafka = "kafka"
)

// valueFormats are the values of value_as.
var valueFormats = []string{asJSON, asText, asBase64, asHex, asKafka}

// forcedView is a key or a value read in a format that the caller asked for.
type forcedView struct {
	// shown is what the screen gets.
	shown shownValue
	// text is what the filters look at: the text as shown.
	text string
	// json is the bytes of a value read as JSON object or array, for the filters on a field and the table; nil otherwise.
	json []byte
}

// keyAsParam reads key_as: "" for none, and a 400 for a value that is not a format.
func keyAsParam(raw string) (string, error) {
	if raw == "" {
		return "", nil
	}
	for _, f := range keyFormats {
		if raw == f {
			return raw, nil
		}
	}
	return "", api.BadRequest("key_as is " + strings.Join(keyFormats, ", "))
}

// valueAsParam reads value_as: "" for none, and a 400 for a value that is not a format.
func valueAsParam(raw string) (string, error) {
	if raw == "" {
		return "", nil
	}
	for _, f := range valueFormats {
		if raw == f {
			return raw, nil
		}
	}
	return "", api.BadRequest("value_as is " + strings.Join(valueFormats, ", "))
}

// schemaContextParam reads schema_context: "" for none, and a 400 for what is not the name of a context of a registry (".", or a dot and
// a name: letters, digits, dash, underscore and dot).
func schemaContextParam(raw string) (string, error) {
	if raw == "" || raw == registry.DefaultContext {
		return "", nil
	}
	if len(raw) < 2 || len(raw) > 128 || raw[0] != '.' || strings.Trim(raw[1:], "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_.") != "" {
		return "", api.BadRequest("schema_context is the name of a context of the registry, like .paris")
	}
	return raw, nil
}

// inContext carries the context of a reading to the decoder.
func inContext(ctx context.Context, f filters) context.Context {
	if f.schemaContext == "" {
		return ctx
	}
	return decode.WithContext(ctx, f.schemaContext)
}

// forceKey reads a key as the format says. A key that does not fit it (a Long is 8 bytes, a UUID 16) is shown as it is without a
// format, and says so (as_failed): the screen tells that it does not read as that.
func forceKey(b []byte, as string) *forcedView {
	var text string
	switch as {
	case asText:
		text = strings.ToValidUTF8(string(b), "�")
	case asLong:
		if len(b) == 8 {
			text = strconv.FormatInt(int64(binary.BigEndian.Uint64(b)), 10)
		}
	case asUUID:
		if len(b) == 16 {
			text = fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
		}
	case asHex:
		text = hex.EncodeToString(b)
	default:
		return nil
	}
	if text == "" && len(b) > 0 {
		shown := show(b)
		shown.AsFailed = true
		return &forcedView{shown: shown, text: shown.Text}
	}
	out := shownValue{Text: text, Format: "text", Size: len(b)}
	out.cut()
	return &forcedView{shown: out, text: out.Text}
}

// seeKey is see for a key, read in the format the filters carry. Nothing is forced for a caller whose masking aims at the key: the
// rule hides what the key says, and a format would only tell it again (key_as is ignored, and the screen greys the block).
func (c *Cluster) seeKey(ctx context.Context, b []byte, topic string, f filters, mv *maskView) seen {
	if f.valueAs == asKafka && b != nil && (mv == nil || !mv.key) {
		text, ok := offsetstream.DecodeKey(topic, b)
		return seen{raw: b, forced: forceKafka(b, text, ok), internal: true}
	}
	if f.keyAs != "" && f.keyAs != asAuto && b != nil && (mv == nil || !mv.key) {
		if fv := forceKey(b, f.keyAs); fv != nil {
			return seen{raw: b, forced: fv}
		}
	}
	return c.see(inContext(ctx, f), b, topic+"-key")
}

// forceValue reads a value as the format says. JSON that is not JSON is shown as it is, and says so (as_failed).
func forceValue(b []byte, as string) *forcedView {
	content := b
	if decode.HasHeader(b) {
		content = b[5:]
	}
	var out shownValue
	var tree []byte
	switch as {
	case asJSON:
		if !json.Valid(content) || len(strings.TrimSpace(string(content))) == 0 {
			out = show(b)
			out.AsFailed = true
			return &forcedView{shown: out, text: out.Text}
		}
		out = show(content)
		if out.Format == "json" && !out.Truncated {
			tree = content
		}
	case asText:
		out = shownValue{Text: strings.ToValidUTF8(string(content), "�"), Format: "text"}
		out.cut()
	case asBase64:
		out = shownValue{Text: base64.StdEncoding.EncodeToString(b), Format: "text"}
		out.cut()
	case asHex:
		out = shownValue{Text: hex.EncodeToString(b), Format: "text"}
		out.cut()
	default:
		return nil
	}
	out.Size = len(b)
	return &forcedView{shown: out, text: out.Text, json: tree}
}

// forceKafka gives what offsetstream read of a key or a value of an internal topic: the JSON, or, when it could not be read (a kind
// nobody knows, bytes that are cut), as_failed with the size and the text that says what is known of it, if any; never the bytes.
func forceKafka(b []byte, text string, ok bool) *forcedView {
	if !ok {
		// Never the bytes: they hold what a client wrote (subscription, assignment, metadata). What is told of it is a kind with its
		// version; failing that, only its size.
		out := shownValue{Format: "text", Size: len(b)}
		if text != "" {
			out = show([]byte(text))
			out.Size = len(b)
		}
		out.AsFailed = true
		return &forcedView{shown: out, text: out.Text}
	}
	out := show([]byte(text))
	out.Size = len(b)
	return &forcedView{shown: out, text: out.Text, json: []byte(text)}
}

// seeValue is see for a value, read in the format the filters carry. A caller whose masking aims at the value never gets it (the
// routes refuse it, see refuseForcedValue); here too, in case a reading gets through, nothing is forced.
func (c *Cluster) seeValue(ctx context.Context, key, b []byte, topic string, f filters, mv *maskView) seen {
	if f.valueAs == asKafka && b != nil && (mv == nil || !mv.value) {
		text, ok := offsetstream.DecodeValue(topic, key, b)
		return seen{raw: b, forced: forceKafka(b, text, ok), internal: true}
	}
	if f.valueAs != "" && b != nil && (mv == nil || !mv.value) {
		if fv := forceValue(b, f.valueAs); fv != nil {
			return seen{raw: b, forced: fv}
		}
	}
	return c.see(inContext(ctx, f), b, topic+"-value")
}

// refuseForcedValue answers a reading that forces the decoding of a value or the context of the registry, when it must not be: 403 when a rule aims at the key or the value and the reading names a context (schema_context); 403 when a rule of the masking aims at
// the value for this caller (the rule hides fields of the value, and bytes read as text or JSON without the registry would give them
// back); value_as=kafka decodes the key and the value, so a rule that aims at the key refuses it too; and 400 when value_as=kafka
// is asked of a topic that is not an internal topic of Kafka. It says whether it refused.
func (h *handlers) refuseForcedValue(w http.ResponseWriter, r *http.Request, want filters, mv *maskView, topic string) bool {
	if want.schemaContext != "" && mv != nil && (mv.key || mv.value) {
		// Another context reads the identifier of the header as another schema: a rule written for the schema of the default context
		// would not find its field there, and the value would come out whole.
		h.s.Fail(w, r, api.Error(http.StatusForbidden, "schema_context_masked", "a masking rule aims at the key or the value of this topic: it is read in the default context of the registry only"))
		return true
	}
	if want.valueAs == "" {
		return false
	}
	if want.valueAs == asKafka && !offsetstream.InternalTopic(topic) {
		h.s.Fail(w, r, api.BadRequest("value_as=kafka reads the internal topics of Kafka (__consumer_offsets, __transaction_state) only"))
		return true
	}
	if mv == nil || !(mv.value || want.valueAs == asKafka && mv.key) {
		return false
	}
	h.s.Fail(w, r, api.Error(http.StatusForbidden, "value_as_masked", "a masking rule aims at the key or the value of this topic: its decoding cannot be forced"))
	return true
}

package clusters

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"

	"koncierge/internal/api"
	"koncierge/internal/jsonindent"
	"koncierge/internal/masking"
	"koncierge/internal/offsetstream"
	"koncierge/internal/registry/decode"
	"koncierge/internal/source"
)

// maxReason bounds the reason given for bytes that cannot be read.
const maxReason = 400

// shownSchema says which schema a key or a value was read with.
type shownSchema struct {
	// Subject and Version are left out when the registry does not say them.
	Subject string `json:"subject,omitempty"`
	Version int    `json:"version,omitempty"`
	ID      int    `json:"id"`
	// Type is AVRO, PROTOBUF or JSON, as the registry names them.
	Type string `json:"type"`
}

// seen is a key or a value as a reading has it: its bytes, and, when they
// follow the wire format of the Schema Registry of the cluster, what they say
// or why that cannot be told.
type seen struct {
	raw    []byte
	text   string // the decoded JSON
	schema *shownSchema
	why    string
	// pending says that the reason may pass: the registry did not answer, or the time
	// ran out. The bytes may well be readable.
	pending bool
	// hidden says that the masking changed it: hiddenText is then what the caller
	// reads (whole: a scalar shown as text, with reason, and no bytes, no schema);
	// raw stays for its size. fields are the fields the masking hit.
	hidden     bool
	hiddenText string
	whole      bool
	reason     string
	fields     []masking.Field
	// forced is the key or the value read in the format that the caller asked for (see messages_as.go): it is never set on
	// what the masking changes.
	forced *forcedView
	// internal says that the bytes are a record of an internal topic of Kafka, whose format is its own: they are not in the wire format
	// of the registry whatever their first byte, and name no schema.
	internal bool
}

// see reads a key or a value. Only bytes that begin with the header of the wire
// format, and only on a cluster with a registry, are decoded; the others are
// left as they are. subject is the one the topic name strategy gives, to name
// when the schema is registered under several.
func (c *Cluster) see(ctx context.Context, b []byte, subject string) seen {
	s := seen{raw: b}
	if t, ok := strings.CutSuffix(subject, "-key"); ok && offsetstream.InternalTopic(t) {
		s.internal = true
		return s
	}
	if t, ok := strings.CutSuffix(subject, "-value"); ok && offsetstream.InternalTopic(t) {
		s.internal = true
		return s
	}
	if c.decoder == nil || !decode.HasHeader(b) {
		return s
	}
	res, err := c.decoder.Decode(ctx, b, subject)
	if err != nil {
		s.why, s.pending = err.Error(), decode.Unavailable(err)
		if len(s.why) > maxReason {
			s.why = strings.ToValidUTF8(s.why[:maxReason], "") + "…"
		}
		return s
	}
	s.text = res.Text
	s.schema = &shownSchema{Subject: res.Info.Subject, Version: res.Info.Version, ID: res.Info.ID, Type: res.Info.Type}
	return s
}

// contains says whether the key or the value holds a text, given in lower case:
// the decoded text when there is one, the bytes otherwise.
func (s seen) contains(needle string) bool {
	if s.forced != nil {
		return strings.Contains(strings.ToLower(s.forced.text), needle)
	}
	if s.hidden { // a filter sees what the caller sees
		return strings.Contains(strings.ToLower(s.hiddenText), needle)
	}
	if s.schema != nil {
		return strings.Contains(strings.ToLower(s.text), needle)
	}
	return containsFold(s.raw, needle)
}

// tree gives the JSON that the caller reads in a key or a value, parsed: what a
// filter on a field looks at. It is the masked text when the masking changed it (a
// whole content hidden, a mark in the place of the bytes, is not JSON), the decoded
// text of the registry, or the bytes when they are an object or an array, as hide
// has it, with no space taken off.
func (s seen) tree() (any, bool) {
	switch {
	case s.forced != nil:
		if s.forced.json == nil {
			return nil, false
		}
		return masking.ParseJSON(s.forced.json)
	case s.hidden:
		if s.whole {
			return nil, false
		}
		return masking.ParseJSON([]byte(s.hiddenText))
	case s.schema != nil:
		return masking.ParseJSON([]byte(s.text))
	case s.why == "" && len(s.raw) > 0 && (s.raw[0] == '{' || s.raw[0] == '['):
		return masking.ParseJSON(s.raw)
	}
	return nil, false
}

// show prepares it for display. Decoded, it is JSON; with a reason, it is
// hexadecimal, as it always was, with the reason; otherwise as show does.
func (s seen) show() shownValue {
	switch {
	case s.forced != nil:
		return s.forced.shown
	case s.hidden:
		// A value that the masking changed, field by field as well as whole, says nothing of the schema it was decoded with: no
		// identifier, no subject, no version (the schema is no more shown than schema_id and the count of the schemas are).
		out := shownValue{Text: s.hiddenText, Format: "json", Size: len(s.raw)}
		if s.whole {
			out.Format, out.Reason = "text", s.reason
		} else {
			out.Unindented = jsonindent.TooDeep(s.hiddenText, jsonindent.MaxDepth)
		}
		out.cut()
		return out
	case s.schema != nil:
		out := shownValue{Text: s.text, Format: "json", Size: len(s.raw), Schema: s.schema}
		// The decoder leaves a JSON nested deeper than jsonindent.MaxDepth compact.
		out.Unindented = jsonindent.TooDeep(s.text, jsonindent.MaxDepth)
		out.cut()
		return out
	case s.why != "":
		why := "message"
		if s.pending {
			why = "registry"
		}
		return shownValue{
			Text: hex.Dump(s.raw[:min(len(s.raw), 4096)]), Format: "binary", Size: len(s.raw),
			Truncated: len(s.raw) > maxShown, Undecoded: s.why, UndecodedWhy: why,
		}
	}
	return show(s.raw)
}

// cut keeps the first maxShown bytes of a text: a cut JSON is text.
func (v *shownValue) cut() {
	if len(v.Text) <= maxShown {
		return
	}
	n := maxShown
	for n > 0 && !utf8.RuneStart(v.Text[n]) {
		n--
	}
	// A copy: the part kept must not hold the whole text (an indent can be many times the message).
	v.Text, v.Format, v.Truncated = strings.Clone(v.Text[:n]), "text", true
}

// maskOf is the masking of one side of a message: Plan.MaskKey or Plan.MaskValue.
type maskOf func(raw []byte, decoded any, ok bool) masking.Result

// hide applies the masking to what was seen, once decoded and before any cut
// for display, so that the part cut off is not the part that hides. The tree is
// the decoded text of the registry, or the JSON of the bytes (an object or an
// array, as show has it); anything else is not decoded, and the masking hides it
// whole when a rule aims at a field inside it.
func (s seen) hide(mask maskOf) seen {
	var tree any
	var ok bool
	switch {
	case s.schema != nil:
		tree, ok = masking.ParseJSON([]byte(s.text))
	case s.why == "" && len(s.raw) > 0 && (s.raw[0] == '{' || s.raw[0] == '['):
		tree, ok = masking.ParseJSON(s.raw)
	}
	res := mask(s.raw, tree, ok)
	for _, f := range res.Fields {
		if f.Method != "none" { // it follows the field, it hides nothing
			s.fields = append(s.fields, f)
		}
	}
	if !res.Changed {
		return s
	}
	s.hidden, s.whole, s.reason = true, res.Whole, res.Reason
	if res.Whole {
		s.hiddenText = wholeText(res.Value)
		return s
	}
	b, err := masking.MarshalIndent(res.Value)
	if err != nil { // hide too much rather than nothing
		s.whole, s.hiddenText = true, masking.Mark
		return s
	}
	s.hiddenText = string(b)
	return s
}

// wholeText is a scalar that replaces a whole content, as text.
func wholeText(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case nil:
		return "null"
	}
	if b, err := masking.Marshal(v); err == nil {
		return string(b)
	}
	return masking.Mark
}

// maskView is what hides the contents of a topic from the caller of a reading:
// nil when nothing does, because the caller is exempted or no rule aims at the
// topic. It says which sides have a rule, so that a side with none is not even
// parsed.
type maskView struct {
	plan                *masking.Plan
	key, value, headers bool
}

// maskView gives the masking of a topic for the caller of the request.
func (h *handlers) maskView(r *http.Request, topic string) *maskView {
	if h.s.User(r).Unmasked {
		return nil
	}
	return maskViewOf(h.reg.maskerNow().For(topic))
}

// maskViewOf gives the masking of a plan: nil when it hides nothing.
func maskViewOf(plan *masking.Plan) *maskView {
	if plan.Empty() {
		return nil
	}
	mv := &maskView{plan: plan}
	for _, a := range plan.Rules() {
		if a.Method == "none" { // a rule that shows the field hides nothing: the reader sees it, and no filter is held back
			continue
		}
		switch {
		case a.Field == "key":
			mv.key = true
		case a.Field == "value" || strings.HasPrefix(a.Field, "value."):
			mv.value = true
		case strings.HasPrefix(a.Field, "headers."):
			mv.headers = true
		}
	}
	return mv
}

func (mv *maskView) onKey(s seen) seen {
	if mv == nil || !mv.key {
		return s
	}
	return s.hide(mv.plan.MaskKey)
}

func (mv *maskView) onValue(s seen) seen {
	if mv == nil || !mv.value {
		return s
	}
	return s.hide(mv.plan.MaskValue)
}

// applied says whether the masking is on for the reading, for the audit trail.
func (mv *maskView) applied() bool { return mv != nil }

// topicMaskingOut is what topicMasking answers.
type topicMaskingOut struct {
	Rules    []masking.Applied `json:"rules"`
	Unmasked bool              `json:"unmasked"`
	ExemptBy *string           `json:"exempt_by"`
}

// topicMasking tells what hides the contents of a topic from the caller: the rules
// that aim at it (the ones that only follow a field included) and whether the
// caller is exempted from them, and why. It shows no content, but it is the map of
// what the teams consider sensitive: it asks what a reading of the messages asks.
func (h *handlers) topicMasking(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	// Reading off on the cluster is not a refusal of role: it says so (the interface does not ask for it, and the journal of the refusals ignores it).
	if !c.Cfg.MessagesEnabled() {
		h.s.Fail(w, r, api.Error(http.StatusForbidden, "messages_disabled", "reading messages is disabled on this cluster"))
		return
	}
	if !h.canRead(r, c) {
		h.s.Fail(w, r, api.Error(http.StatusForbidden, "forbidden", "the masking of the messages is shown to who may read them"))
		return
	}
	topic := r.PathValue("name")
	if !h.knownTopic(w, r, c, topic) {
		return
	}
	u := h.s.User(r)
	rules := h.reg.maskerNow().For(topic).Rules()
	if rules == nil {
		rules = []masking.Applied{}
	}
	out := topicMaskingOut{Rules: rules, Unmasked: u.Unmasked}
	if u.Unmasked && u.ExemptBy != "" {
		out.ExemptBy = &u.ExemptBy
	}
	api.WriteJSON(w, http.StatusOK, out)
}

// headerOf gives the value of a header as the caller reads it, and the field that was
// hidden in it, if any.
func (mv *maskView) headerOf(hd source.Header) (string, *masking.Field) {
	v := hd.Value
	var hidden *masking.Field
	if mv != nil && mv.headers {
		if masked, f, hit := mv.plan.MaskHeader(hd.Key, v); hit {
			v = masked
			if f.Method != "none" {
				hidden = &f
			}
		}
	}
	return strings.ToValidUTF8(string(v), "�"), hidden
}

// headersOf gives the headers of a record as the caller reads them, and the fields
// that were hidden in them.
func (mv *maskView) headersOf(rec source.Record) (map[string]string, []masking.Field) {
	out := make(map[string]string, len(rec.Headers))
	var fields []masking.Field
	for _, hd := range rec.Headers {
		// Kafka allows a name twice: the first one is the one that the screen shows, the one that the bytes download gives (see rawDownload).
		if _, dup := out[hd.Key]; dup {
			continue
		}
		v, f := mv.headerOf(hd)
		if f != nil {
			fields = append(fields, *f)
		}
		out[hd.Key] = v
	}
	return out, fields
}

// maskedOut is a field of a message that the masking hid.
type maskedOut struct {
	Path     string `json:"path"`
	Rule     string `json:"rule"`
	Method   string `json:"method"`
	Category string `json:"category"`
	// Targets is set when the whole value was hidden for want of a way to reach
	// the fields the rules aim at: the front says which ones.
	Targets []masking.Target `json:"targets,omitempty"`
}

// message builds what a reading returns for a record: the key, the value, and the
// fields that the masking hid in them and in the headers.
func message(rec source.Record, key, value seen, headers []masking.Field) messageOut {
	m := messageOut{Partition: rec.Partition, Offset: rec.Offset, Timestamp: rec.Timestamp, Key: key.show(), Value: value.show(),
		Size: recordBytes(rec), KeyNull: rec.Key == nil, ValueNull: rec.Value == nil, InvalidJSON: jsonFaultOf(value), Meta: metaOf(rec.Meta)}
	// Not on a value that the masking changed, even by a field: the column of the schemas of a masked value says nothing.
	if id := valueSchemaID(&callerView{value: value}); id >= 0 && !value.hidden {
		m.SchemaID = &id
	}
	for _, group := range [][]masking.Field{key.fields, value.fields, headers} {
		for _, f := range group {
			m.Masked = append(m.Masked, maskedOut{Path: f.Path, Rule: f.Rule, Method: f.Method, Category: f.Category, Targets: f.Targets})
		}
	}
	return m
}

// metaOut is how the batch that holds a message was written. It says nothing of the content: it is given to a masked caller as to
// the others.
type metaOut struct {
	// ProducerID and ProducerEpoch are left out when the producer had none (it is not idempotent).
	ProducerID    *int64 `json:"producer_id,omitempty"`
	ProducerEpoch *int16 `json:"producer_epoch,omitempty"`
	// LeaderEpoch is left out when the format of the log has none.
	LeaderEpoch *int32 `json:"leader_epoch,omitempty"`
	// Compression is none, gzip, snappy, lz4 or zstd.
	Compression string `json:"compression"`
	// TimestampType is create_time (the date of the producer) or log_append_time (the date of the broker); left out when there is none.
	TimestampType string `json:"timestamp_type,omitempty"`
}

var compressions = []string{"none", "gzip", "snappy", "lz4", "zstd"}

// metaOf is the account of how a record was written, nil when the source does not tell it.
func metaOf(m source.RecordMeta) *metaOut {
	if !m.Known {
		return nil
	}
	out := &metaOut{Compression: "none"}
	if int(m.Compression) < len(compressions) {
		out.Compression = compressions[m.Compression]
	}
	// A negative identifier says that the batch has no producer (a producer that is not idempotent): neither id nor epoch.
	if m.ProducerID >= 0 {
		out.ProducerID, out.ProducerEpoch = &m.ProducerID, &m.ProducerEpoch
	}
	if m.LeaderEpoch >= 0 {
		out.LeaderEpoch = &m.LeaderEpoch
	}
	switch m.TimestampType {
	case 0:
		out.TimestampType = "create_time"
	case 1:
		out.TimestampType = "log_append_time"
	}
	return out
}

// jsonFault is the place where a value that begins like JSON is not JSON: the line and the column (in characters, from 1) of
// the first character that does not fit, and that character. The character is left out when the masking hides the value, and
// when the value ends too soon.
type jsonFault struct {
	Line   int    `json:"line"`
	Column int    `json:"column"`
	Char   string `json:"char,omitempty"`
}

// jsonFaultOf says where the value stops being JSON, when it begins like JSON, is not decoded by the registry and is not JSON.
func jsonFaultOf(s seen) *jsonFault {
	b := s.raw
	if s.schema != nil || s.why != "" || len(b) == 0 || (b[0] != '{' && b[0] != '[') {
		return nil
	}
	var syn *json.SyntaxError
	var v any
	if err := json.Unmarshal(b, &v); !errors.As(err, &syn) {
		return nil
	}
	end := int(syn.Offset)
	f := &jsonFault{Line: 1, Column: 1}
	if end > len(b) || end < 1 {
		end = len(b)
	}
	at := end - 1 // the byte that was refused
	atEnd := syn.Error() == "unexpected end of JSON input"
	if atEnd {
		at = len(b)
	}
	for at > 0 && at < len(b) && !utf8.RuneStart(b[at]) {
		at--
	}
	start := 0
	for i := 0; i < at; i++ {
		if b[i] == '\n' {
			f.Line++
			start = i + 1
		}
	}
	f.Column = utf8.RuneCount(b[start:at]) + 1
	if !atEnd && !s.hidden && at < len(b) {
		r, _ := utf8.DecodeRune(b[at:])
		f.Char = string(r)
	}
	return f
}

// filters are what a reading of messages, or the tail, asks for. The texts are in lower
// case (empty: none), so that a message is judged without lowering them again.
type filters struct {
	key, value string
	// keyAs is the format that the caller asks the key to be read in (key_as), "" for none.
	keyAs string
	// valueAs is the decoding that the caller forces on the value (value_as), "" for none.
	valueAs string
	// schemaContext is the context of the registry whose identifiers the reading follows (schema_context), "" for the default one. Like
	// keyAs and valueAs it filters nothing: it is not in any(), and a reading is not read again for it.
	schemaContext string
	// decoded is a text that a value of a field of the decoded value must hold, names left aside.
	decoded string
	header  *headerFilter
	field   *fieldFilter
	// where is the typed blocks of the parameter where (see messages_where.go), nil for none.
	where *whereSpec
}

// headerFilter is the filter `header=name` or `header=name=text`: a header called
// name, whose value holds the text (an empty text is held by every value).
type headerFilter struct {
	name, text string
}

// fieldFilter is the filter `field=path` or `field=path=text` on the value read as JSON:
// path is a field name, or names separated by dots as the masking rules write them,
// from the root of the value; an array on the way is crossed, and one element that
// fits is enough. With a text, the field must be a scalar that holds it (a number, a
// boolean or null as JSON writes it); with none, the field must be there.
type fieldFilter struct {
	path []string
	text string
}

// readFilters reads the filters of a request. A header filter with no name, and a
// field filter with no path, are a 400.
func readFilters(q url.Values) (filters, error) {
	f := filters{key: strings.ToLower(q.Get("key")), value: strings.ToLower(q.Get("value")), decoded: strings.ToLower(q.Get("decoded"))}
	var err error
	if f.keyAs, err = keyAsParam(q.Get("key_as")); err != nil {
		return f, err
	}
	if f.valueAs, err = valueAsParam(q.Get("value_as")); err != nil {
		return f, err
	}
	if f.schemaContext, err = schemaContextParam(q.Get("schema_context")); err != nil {
		return f, err
	}
	if f.where, err = parseWhere(q.Get("where")); err != nil {
		return f, err
	}
	if q.Has("header") {
		name, text, _ := strings.Cut(strings.ToLower(q.Get("header")), "=")
		if name == "" {
			return f, api.BadRequest("header is the name of a header, or name=text")
		}
		f.header = &headerFilter{name: name, text: text}
	}
	if q.Has("field") {
		path, text, _ := strings.Cut(strings.ToLower(q.Get("field")), "=")
		if path == "" {
			return f, api.BadRequest("field is the path of a field, or path=text")
		}
		f.field = &fieldFilter{path: strings.Split(path, "."), text: text}
	}
	return f, nil
}

// any says whether there is a filter at all.
func (f filters) any() bool {
	return f.key != "" || f.value != "" || f.decoded != "" || f.header != nil || f.field != nil || f.where != nil
}

// countsNotJSON says whether a reading tells how many of its messages were left out for want of a
// JSON value: the filters that look in the fields of the value are the ones that leave them out.
func (f filters) countsNotJSON() bool {
	return f.field != nil || f.decoded != "" || f.where.reachesJSON()
}

// holdsDecoded says whether a value of a field of the tree holds the text (lower case), and whether
// the value is JSON at all. The names are not searched, the arrays and the objects are crossed, and
// the scalars are read as JSON writes them: it is the field filter without a path.
func holdsDecoded(value seen, text string) (fits, isJSON bool) {
	tree, ok := value.tree()
	if !ok {
		return false, false
	}
	return treeHolds(tree, text), true
}

func treeHolds(n any, text string) bool {
	switch t := n.(type) {
	case []any:
		for _, e := range t {
			if treeHolds(e, text) {
				return true
			}
		}
		return false
	case masking.Object:
		for _, m := range t {
			if treeHolds(m.Value, text) {
				return true
			}
		}
		return false
	}
	s, ok := scalarText(n)
	return ok && strings.Contains(s, text)
}

// holds says whether the value fits the filter, and whether it is JSON at all: a value
// that is not cannot fit, and a reading counts it apart from the others.
func (f *fieldFilter) holds(value seen) (fits, isJSON bool) {
	tree, ok := value.tree()
	if !ok {
		return false, false
	}
	return f.reach(tree, f.path), true
}

// reach follows the path from a node of the tree. The names are compared ignoring the
// case, and a name that an object holds twice is tried each time.
func (f *fieldFilter) reach(n any, path []string) bool {
	if len(path) == 0 && f.text == "" {
		return true
	}
	if a, ok := n.([]any); ok {
		for _, e := range a {
			if f.reach(e, path) {
				return true
			}
		}
		return false
	}
	if len(path) == 0 {
		text, ok := scalarText(n)
		return ok && strings.Contains(text, f.text)
	}
	o, ok := n.(masking.Object)
	if !ok {
		return false
	}
	for _, m := range o {
		if strings.EqualFold(m.Key, path[0]) && f.reach(m.Value, path[1:]) {
			return true
		}
	}
	return false
}

// scalarText is a scalar of a JSON tree as JSON writes it, in lower case; an object is
// no scalar, and a text is not looked for in it.
func scalarText(n any) (string, bool) {
	switch t := n.(type) {
	case string:
		return strings.ToLower(t), true
	case json.Number:
		return strings.ToLower(t.String()), true
	case bool:
		if t {
			return "true", true
		}
		return "false", true
	case nil:
		return "null", true
	}
	return "", false
}

// holds says whether one of the headers of a record is called as the filter says (case
// ignored, duplicates included) and holds its text, as the caller reads it: a masked
// header is judged on its masked text.
func (h *headerFilter) holds(rec source.Record, mv *maskView) bool {
	for _, hd := range rec.Headers {
		if strings.ToLower(hd.Key) != h.name {
			continue
		}
		if v, _ := mv.headerOf(hd); strings.Contains(strings.ToLower(v), h.text) {
			return true
		}
	}
	return false
}

// passes judges a message by the filters of a reading: it holds the text asked for in
// its key and in its value, as each decodes to, has the header asked for, and has the
// field asked for in its value read as JSON. It gives the key and the value as they
// were seen, so that a caller that shows them does not decode them twice; the side with
// no filter is only decoded once the message passes, and the headers, which are not
// decoded, are judged first. notJSON is set when the message was left out only because
// its value is not JSON, with a field filter; the reading counts those (a value that the
// registry cannot decode for now is not one of them: it is kept). It serves the
// reading and the tail of messages; a replay judges with matches, which does not drop a
// message for want of a registry.
//
// mv hides from the caller what the rules aim at, and the filters look at what is
// left: the text of the masked key, value and headers, never the clear one.
func (c *Cluster) passes(ctx context.Context, topic string, rec source.Record, f filters, mv *maskView) (key, value seen, ok, notJSON bool) {
	if f.header != nil && !f.header.holds(rec, mv) {
		return key, value, false, false
	}
	if f.key != "" {
		// A key that the registry cannot decode for now is kept, as a value is (see below), not searched
		// in its bytes: the filter cannot judge it, and does not drop it silently.
		if key = mv.onKey(c.seeKey(ctx, rec.Key, topic, f, mv)); !key.pending && !key.contains(f.key) {
			return key, value, false, false
		}
	}
	if f.value != "" || f.field != nil || f.decoded != "" {
		value = mv.onValue(c.seeValue(ctx, rec.Key, rec.Value, topic, f, mv))
		if f.value != "" && !value.pending && !value.contains(f.value) {
			return key, value, false, false
		}
		// A value that the registry cannot decode for now (it does not answer, the time ran
		// out) is neither JSON nor not JSON: the filter cannot judge it, so it does not drop
		// it, and the message is shown as it is, undecoded, with the reason.
		if f.field != nil && !value.pending {
			if fits, isJSON := f.field.holds(value); !fits {
				return key, value, false, !isJSON
			}
		}
		if f.decoded != "" && !value.pending {
			if fits, isJSON := holdsDecoded(value, f.decoded); !fits {
				return key, value, false, !isJSON
			}
		}
	}
	if f.key == "" {
		key = mv.onKey(c.seeKey(ctx, rec.Key, topic, f, mv))
	}
	if f.value == "" && f.field == nil && f.decoded == "" {
		value = mv.onValue(c.seeValue(ctx, rec.Key, rec.Value, topic, f, mv))
	}
	// The blocks of where judge last, on both sides as the caller reads them (the other filters have passed).
	if f.where != nil {
		if ok, notJSON := f.where.judge(newCallerView(rec, key, value, mv)); !ok {
			return key, value, false, notJSON
		}
	}
	return key, value, true, false
}

// errUndecodable says that a replay cannot tell whether a message passes its filters:
// the key or the value should be decoded for that, and the registry cannot give its
// schema for now (it does not answer, or the time ran out).
type errUndecodable struct{ side, reason string }

func (e *errUndecodable) Error() string {
	return "the " + e.side + " of the message cannot be decoded to be filtered: " + e.reason
}

// judge judges a message for a replay, as passes does, with one difference that
// matters to it: a message must not be dropped because the registry was not there. When
// a side that a filter looks at should be decoded and its reason may pass (the registry
// does not answer, the time ran out), it is an error, *errUndecodable, and the
// message is neither kept nor dropped. A message that is not in the wire format, or
// whose schema the registry answers that it has not or that it cannot read, is
// searched in its bytes, as the reading of messages does.
//
// mv is the masking of the one who starts the replay, nil when none: the filters then look
// at the masked key and value, as a reading does, so that the messages kept do not tell
// what the masking hides. Only the judgement is masked; the message kept stays as it is.
func (c *Cluster) judge(ctx context.Context, topic string, rec source.Record, wantKey, wantValue string, mv *maskView) (bool, error) {
	if wantKey != "" {
		key := c.see(ctx, rec.Key, topic+"-key")
		if key.pending {
			return false, &errUndecodable{"key", key.why}
		}
		if !mv.onKey(key).contains(wantKey) {
			return false, nil
		}
	}
	if wantValue != "" {
		value := c.see(ctx, rec.Value, topic+"-value")
		if value.pending {
			return false, &errUndecodable{"value", value.why}
		}
		if !mv.onValue(value).contains(wantValue) {
			return false, nil
		}
	}
	return true, nil
}

// matches judges a message for a replay in the clear, as an exempted account sees it.
func (c *Cluster) matches(ctx context.Context, topic string, rec source.Record, wantKey, wantValue string) (bool, error) {
	return c.judge(ctx, topic, rec, wantKey, wantValue, nil)
}

package clusters

import (
	"bytes"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"koncierge/internal/api"
	"koncierge/internal/store"
)

// A saved reading is the address of a reading of messages that an account keeps on a topic, under a name: opening it fills the form and
// reads nothing. The spec holds only what the allowlist below says (never a message), the filters are the ones that the person typed, and
// a filter that aims at a side hidden from the reader is not given to that reader (readingView).

const (
	maxReadingName = 80
	maxReadingSpec = 8 << 10
	maxReadingText = 256
	maxReadingWord = 64
)

// readingSpec is the address of a reading: the only fields a saved reading keeps.
type readingSpec struct {
	Mode      string          `json:"mode,omitempty"`
	Partition any             `json:"partition,omitempty"` // a number, "all", or a list such as "5,8-15"
	Window    map[string]any  `json:"window,omitempty"`
	Filters   *readingFilters `json:"filters,omitempty"`
	Formats   *readingFormats `json:"formats,omitempty"`
	View      string          `json:"view,omitempty"`
}

type readingFilters struct {
	Key     string `json:"key,omitempty"`
	Value   string `json:"value,omitempty"`
	Header  string `json:"header,omitempty"`
	Field   string `json:"field,omitempty"`
	Decoded string `json:"decoded,omitempty"`
	Where   string `json:"where,omitempty"`
}

type readingFormats struct {
	KeyAs   string `json:"key_as,omitempty"`
	ValueAs string `json:"value_as,omitempty"`
}

var readingModes = map[string]bool{"last": true, "date": true, "offset": true, "tail": true}

var readingWindowKeys = map[string]bool{"from": true, "until": true, "from_span": true, "offset": true, "until_offset": true, "around": true, "before": true, "after": true, "last": true, "limit": true}

func plainLine(s string) bool {
	return utf8.ValidString(s) && !strings.ContainsFunc(s, unicode.IsControl)
}

// parseReadingSpec checks a spec against the allowlist and gives it in its canonical JSON: an unknown field, a text too long, a filter that
// the reading itself would refuse, is a 400.
func parseReadingSpec(raw json.RawMessage) (readingSpec, json.RawMessage, error) {
	var s readingSpec
	if len(raw) > maxReadingSpec {
		return s, nil, api.Error(http.StatusRequestEntityTooLarge, "too_large", "the address of a reading is "+strconv.Itoa(maxReadingSpec)+" bytes at most")
	}
	bad := func(why string) (readingSpec, json.RawMessage, error) {
		return readingSpec{}, nil, api.BadRequest("spec: " + why)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&s); err != nil || dec.More() {
		return bad("is the object {mode, partition, window, filters, formats, view}")
	}
	if s.Mode != "" && !readingModes[s.Mode] {
		return bad("mode is last, date, offset or tail")
	}
	switch p := s.Partition.(type) {
	case nil:
	case string:
		if _, ok := partitionRanges(p); p != "all" && !(ok && strings.ContainsAny(p, ",-")) {
			return bad("partition is a number, a list such as 5,8-15, or all")
		}
		if p != "all" && (s.Mode == "tail" || s.Mode == "offset") {
			return bad("a " + s.Mode + " takes one partition, not a list")
		}
	case float64:
		if p < 0 || p > math.MaxInt32 || p != math.Trunc(p) {
			return bad("partition is a number or all")
		}
	default:
		return bad("partition is a number or all")
	}
	for k, v := range s.Window {
		if !readingWindowKeys[k] {
			return bad("window has no field " + k)
		}
		switch t := v.(type) {
		case float64:
		case string:
			if len(t) > maxReadingWord || !plainLine(t) {
				return bad("window " + k + " is a short line")
			}
		default:
			return bad("window " + k + " is a number or a text")
		}
	}
	if len(s.View) > 32 || !plainLine(s.View) {
		return bad("view is a short word")
	}
	if f := s.Filters; f != nil {
		for _, t := range []string{f.Key, f.Value, f.Header, f.Field, f.Decoded} {
			if utf8.RuneCountInString(t) > maxReadingText || !plainLine(t) {
				return bad("a filter is one line of " + strconv.Itoa(maxReadingText) + " characters at most")
			}
		}
		if _, err := parseWhere(f.Where); err != nil {
			return readingSpec{}, nil, err
		}
		if f.Header != "" && strings.HasPrefix(f.Header, "=") || f.Field != "" && strings.HasPrefix(f.Field, "=") {
			return bad("a header or a field filter has a name")
		}
		if *f == (readingFilters{}) {
			s.Filters = nil
		}
	}
	if f := s.Formats; f != nil {
		if _, err := keyAsParam(f.KeyAs); err != nil {
			return readingSpec{}, nil, err
		}
		if _, err := valueAsParam(f.ValueAs); err != nil {
			return readingSpec{}, nil, err
		}
		if *f == (readingFormats{}) {
			s.Formats = nil
		}
	}
	out, err := json.Marshal(s)
	if err != nil {
		return bad("cannot be written")
	}
	return s, out, nil
}

// sides says which sides of a message the filters and the formats of a spec look at. A block on the message (its size, its schema, its
// tombstone) looks at both the key and the value: the size of a side that is hidden would come by subtraction.
func (s readingSpec) sides() (key, value, headers bool) {
	if f := s.Filters; f != nil {
		key = f.Key != ""
		value = f.Value != "" || f.Decoded != "" || f.Field != ""
		headers = f.Header != ""
		if w, err := parseWhere(f.Where); err == nil && w != nil {
			for _, group := range [][]whereCond{w.And, w.Or} {
				for _, c := range group {
					switch c.On {
					case onKey:
						key = true
					case onValue, onField:
						value = true
					case onHeader:
						headers = true
					default:
						key, value = true, true
					}
				}
			}
		} else if f.Where != "" {
			key, value, headers = true, true, true // not read: held back for whoever has a rule
		}
	}
	if f := s.Formats; f != nil {
		key = key || f.KeyAs != ""
		value = value || f.ValueAs != ""
	}
	return
}

// withheldFrom says whether a rule hides, from the reader, a side that the spec looks at: then none of its filters is given.
func (s readingSpec) withheldFrom(mv *maskView) bool {
	if mv == nil {
		return false
	}
	key, value, headers := s.sides()
	return key && mv.key || value && mv.value || headers && mv.headers
}

// readingOut is a saved reading as a reader is given it. FiltersWithheld: the filters (and the formats) are held back, for a rule hides a
// side that they look at.
type readingOut struct {
	ID              int64           `json:"id"`
	Name            string          `json:"name"`
	Author          string          `json:"author"`
	Shared          bool            `json:"shared"`
	Mine            bool            `json:"mine"`
	Spec            json.RawMessage `json:"spec"`
	FiltersWithheld bool            `json:"filters_withheld,omitempty"`
	Created         int64           `json:"created"`
	Updated         int64           `json:"updated"`
}

// readingStoredWithheld says whether the stored address of a reading is held back from a reader; one that cannot be read is.
func readingStoredWithheld(m store.MessageReading, mv *maskView) bool {
	var s readingSpec
	if err := json.Unmarshal(m.Spec, &s); err != nil {
		return true
	}
	return s.withheldFrom(mv)
}

// readingView gives a saved reading to a reader: its address without the filters and the formats when a rule hides what they look at.
// Everything that leaves a route goes through it.
func (h *handlers) readingView(r *http.Request, mv *maskView, m store.MessageReading) readingOut {
	out := readingOut{ID: m.ID, Name: m.Name, Author: m.Author, Shared: m.Shared, Mine: m.Author == h.s.User(r).Name, Spec: m.Spec, Created: m.Created, Updated: m.Updated}
	var s readingSpec
	if err := json.Unmarshal(m.Spec, &s); err != nil {
		out.Spec, out.FiltersWithheld = json.RawMessage(`{}`), true
		return out
	}
	if s.withheldFrom(mv) {
		s.Filters, s.Formats = nil, nil
		out.FiltersWithheld = true
		out.Spec, _ = json.Marshal(s)
	}
	return out
}

// readingBody is what a person sends to keep a reading, or to change one (spec absent: the address is kept).
type readingBody struct {
	Name   string          `json:"name"`
	Shared *bool           `json:"shared"` // absent on a PUT: the scope stays as it is, absent on a POST: private
	Spec   json.RawMessage `json:"spec"`
}

func cleanReadingName(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" || utf8.RuneCountInString(s) > maxReadingName || !plainLine(s) {
		return "", api.BadRequest("a reading has a name of one line of " + strconv.Itoa(maxReadingName) + " characters at most")
	}
	return s, nil
}

// readingsList gives the readings of the topic that the caller may open: its own, and the shared ones.
func (h *handlers) readingsList(w http.ResponseWriter, r *http.Request) {
	c, topic, ok := h.messageAccess(w, r)
	if !ok {
		return
	}
	all, err := h.s.Store().MessageReadings(r.Context(), c.Cfg.ID, topic)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	mv, me := h.maskView(r, topic), h.s.User(r).Name
	items := []readingOut{}
	for _, m := range all {
		if m.Shared || m.Author == me {
			items = append(items, h.readingView(r, mv, m))
		}
	}
	api.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

// readingsPost keeps a reading of the caller on the topic.
func (h *handlers) readingsPost(w http.ResponseWriter, r *http.Request) {
	c, topic, ok := h.messageAccess(w, r)
	if !ok {
		return
	}
	var body readingBody
	if err := api.DecodeJSON(r, &body); err != nil {
		h.s.Fail(w, r, err)
		return
	}
	name, err := cleanReadingName(body.Name)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	if len(bytes.TrimSpace(body.Spec)) == 0 {
		h.s.Fail(w, r, api.BadRequest("a reading has its address (spec)"))
		return
	}
	_, spec, err := parseReadingSpec(body.Spec)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	m, err := h.s.Store().AddMessageReading(r.Context(), store.MessageReading{Cluster: c.Cfg.ID, Topic: topic, Name: name, Author: h.s.User(r).Name, Shared: body.Shared != nil && *body.Shared, Spec: spec})
	switch {
	case errors.Is(err, store.ErrTooMany):
		h.s.Fail(w, r, api.Error(http.StatusConflict, "too_many_readings", "an account keeps "+strconv.Itoa(store.MaxMessageReadings)+" readings at most on a topic"))
		return
	case errors.Is(err, store.ErrExists):
		h.s.Fail(w, r, api.Error(http.StatusConflict, "reading_exists", "you keep a reading of that name on this topic"))
		return
	case err != nil:
		h.s.Fail(w, r, err)
		return
	}
	// Never the address, the filters least: the journal says who kept what, not what they looked for.
	h.s.Audit(r, "messages.saved.add", c.Cfg.ID+"/"+topic, map[string]any{"id": m.ID, "name": m.Name, "shared": m.Shared})
	api.WriteJSON(w, http.StatusCreated, h.readingView(r, h.maskView(r, topic), m))
}

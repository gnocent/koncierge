package clusters

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"koncierge/internal/api"
	"koncierge/internal/kafkaclient"
	"koncierge/internal/offsetstream"
	"koncierge/internal/source"
)

// rawBytes are the bytes of a key, a value or a header as Kafka gave them, in base64 and
// cut where the display of a value is cut.
type rawBytes struct {
	Base64 string `json:"base64"`
	// Size is the size of the original, in bytes.
	Size      int  `json:"size"`
	Truncated bool `json:"truncated,omitempty"`
}

// rawOut is the RAW view of a message: its bytes, before any decoding or masking. It is
// only ever given for a topic that no rule of the masking aims at, or to a caller who is
// exempted from the rules (see rawShown).
type rawOut struct {
	// Key and Value are left out when the message has none (a tombstone has no value).
	Key     *rawBytes           `json:"key,omitempty"`
	Value   *rawBytes           `json:"value,omitempty"`
	Headers map[string]rawBytes `json:"headers,omitempty"`
}

func rawOfBytes(b []byte) rawBytes {
	out := rawBytes{Size: len(b)}
	if len(b) > maxShown {
		b, out.Truncated = b[:maxShown], true
	}
	out.Base64 = base64.StdEncoding.EncodeToString(b)
	return out
}

// rawOf gives the RAW view of a record.
func rawOf(rec source.Record) *rawOut {
	out := &rawOut{}
	if rec.Key != nil {
		k := rawOfBytes(rec.Key)
		out.Key = &k
	}
	if rec.Value != nil {
		v := rawOfBytes(rec.Value)
		out.Value = &v
	}
	if len(rec.Headers) > 0 {
		out.Headers = make(map[string]rawBytes, len(rec.Headers))
		for _, h := range rec.Headers {
			if _, dup := out.Headers[h.Key]; !dup { // the first of a name given twice, as everywhere
				out.Headers[h.Key] = rawOfBytes(h.Value)
			}
		}
	}
	return out
}

// rawShown says whether the RAW view goes with the messages of a reading: it does unless a rule of
// the masking aims at the topic for this caller (mv is not nil). The bytes of an Avro, Protobuf or
// JSON Schema message cannot be masked field by field, so they would show what the rules hide: no
// message then carries them, and the answer says why (raw_masked) so that the screen can grey the
// view. A caller who is exempted, or a topic with no rule, has them. It is so for the page and the
// live tail; the export carries no bytes at all.
func rawShown(mv *maskView) bool { return mv == nil }

// rawShownFor is rawShown for a reading that carries these filters: value_as=kafka reads the internal topics of Kafka for what they
// say of the offsets and the transactions, never the bytes where a client's subscription, assignment and metadata are.
func rawShownFor(mv *maskView, want filters) bool { return rawShown(mv) && want.valueAs != asKafka }

// rawDownload gives the bytes of the key, of the value or of a header of one message, whole and as Kafka gave them, for a person to
// save: the RAW view of a page is cut where the display is. The message is the one at the offset that the request names: a log that
// has none there (compaction, a transaction that was aborted) answers 404, and never the next message. It goes to the audit trail, as
// the messages it comes from do.
//
// It gives the bytes before any masking, so it is closed for a caller whose masking aims at the topic, as the RAW view is (see
// rawShown); it is not even given for a bare reading.
func (h *handlers) rawDownload(w http.ResponseWriter, r *http.Request) {
	c, topic, partition, ok := h.messageTarget(w, r)
	if !ok {
		return
	}
	if !rawShown(h.maskView(r, topic)) {
		h.s.Fail(w, r, api.Error(http.StatusForbidden, "raw_masked", "a masking rule aims at this topic for you: the bytes of its messages are not given"))
		return
	}
	if offsetstream.InternalTopic(topic) {
		h.s.Fail(w, r, api.Error(http.StatusForbidden, "raw_internal", "the bytes of the internal topics of Kafka are not given: they hold the subscriptions and the assignments of the clients"))
		return
	}
	q := r.URL.Query()
	offset, err := strconv.ParseInt(q.Get("offset"), 10, 64)
	if err != nil || offset < 0 {
		h.s.Fail(w, r, api.BadRequest("offset is required: the offset of the message"))
		return
	}
	part, name := q.Get("part"), q.Get("name")
	switch part {
	case "key", "value":
	case "header":
		if name == "" {
			h.s.Fail(w, r, api.BadRequest("name is required with part=header: the name of the header"))
			return
		}
	default:
		h.s.Fail(w, r, api.BadRequest("part is key, value or header"))
		return
	}
	rec, found, err := h.recordAt(r.Context(), c, topic, partition, offset)
	switch {
	case err != nil && r.Context().Err() != nil:
		return // the client left
	case err != nil:
		h.s.Fail(w, r, api.Error(http.StatusBadGateway, "cluster_unreachable", err.Error()))
		return
	case !found:
		h.s.Fail(w, r, api.NotFound("no message at this offset"))
		return
	}
	var b []byte
	switch part {
	case "key":
		b = rec.Key
	case "value":
		b = rec.Value
	default:
		found = false
		for _, hd := range rec.Headers {
			if hd.Key == name {
				b, found = hd.Value, true
				break
			}
		}
		if !found {
			h.s.Fail(w, r, api.NotFound("the message has no such header"))
			return
		}
	}
	if b == nil {
		h.s.Fail(w, r, api.NotFound("the message has no "+part))
		return
	}
	details := map[string]any{"offset": offset, "part": part, "size": len(b)}
	if part == "header" {
		details["name"] = name
	}
	if _, err := h.s.AuditBegin(r, "messages.raw", c.Cfg.ID+"/"+topic+"/"+strconv.Itoa(int(partition)), details); err != nil {
		h.s.Fail(w, r, errJournal)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Length", strconv.Itoa(len(b)))
	w.Header().Set("Content-Disposition", `attachment; filename="`+rawFileName(topic, partition, offset, part, name)+`"`)
	_, _ = w.Write(b)
}

// recordAt reads the record at an offset of a partition: found is false when the log holds none there (the next one is not given).
func (h *handlers) recordAt(parent context.Context, c *Cluster, topic string, partition int32, offset int64) (rec source.Record, found bool, err error) {
	ctx, cancel := context.WithTimeout(parent, scanBudget)
	defer cancel()
	err = c.src.Scan(ctx, topic, partition, offset, func(x source.Record) bool {
		rec, found = x, x.Offset == offset
		return false
	})
	// A silence that ends where the log ends says that nothing is left after the offset: no record there, and no failure of the cluster.
	if errors.Is(err, kafkaclient.ErrScanIdle) && !found && h.silenceIsEnd(parent, c, topic, partition, offset) {
		return rec, false, nil
	}
	return rec, found, err
}

// rawFileName is the name that the browser gives the file: where the bytes come from, with nothing that a path could use.
func rawFileName(topic string, partition int32, offset int64, part, name string) string {
	clean := func(s string) string {
		return strings.Map(func(r rune) rune {
			if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '-' || r == '_' {
				return r
			}
			return '_'
		}, s)
	}
	out := clean(topic) + "-" + strconv.Itoa(int(partition)) + "-" + strconv.FormatInt(offset, 10) + "-" + part
	if name != "" {
		out += "-" + clean(name)
	}
	return out + ".bin"
}

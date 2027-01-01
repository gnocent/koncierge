package clusters

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"koncierge/internal/api"
	"koncierge/internal/source"
)

// exportSlots bounds the exports running at once (each holds up to 50 MiB): the third is refused
// at once with 429 throttled.
var exportSlots = make(chan struct{}, 2)

// messagesExport reads a window of one partition in one request, for a file: the
// same readings as /messages (same rights, filters, masking and window), chained
// from next until the end of the log, the bound until, exportMessages messages kept,
// exportBytes of answer (stopped: cap) or exportBudget of time. A cluster that goes
// silent or is lost on the way is a 502: a partial export is never given as whole; a
// silence that only has the markers of transactions left before the end of the log is
// that end (see silenceIsEnd).
// It carries no RAW view and no cells of the table: an export is the messages as the JSON view shows
// them (the file draws its own table from the value), and the bytes of the others would double or
// worse what the 50 MiB hold.
// One entry goes to the audit trail, at the end, whatever ended the export.
func (h *handlers) messagesExport(w http.ResponseWriter, r *http.Request) {
	c, topic, partition, ok := h.messageTarget(w, r)
	if !ok {
		return
	}
	select {
	case exportSlots <- struct{}{}:
		defer func() { <-exportSlots }()
	default:
		h.s.Fail(w, r, api.Error(http.StatusTooManyRequests, "throttled", "two exports are running: try again when one is done"))
		return
	}
	q := r.URL.Query()
	// Taken before the masking: a change of the masking ends this export, which is given whole or not
	// at all (see MaskingWatch).
	gone := h.reg.MaskingWatch()
	mv := h.maskView(r, topic)
	// The flow ends with the request and with the server's stop; the loss of the client stays read on r.Context().
	flow, end := h.s.Stream(r)
	defer end()
	ctx, cancel := context.WithTimeout(flow, exportBudget)
	defer cancel()
	wctx, wcancel := context.WithTimeout(ctx, scanBudget)
	from, until, err := h.resolveWindow(wctx, r, c, topic, partition)
	wcancel()
	if err != nil {
		if flow.Err() != nil && r.Context().Err() == nil {
			err = errServerStopping
		}
		h.s.Fail(w, r, err)
		return
	}
	want, err := readFilters(q)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	if h.refuseForcedValue(w, r, want, mv, topic) {
		return
	}

	items := make([]messageOut, 0, defaultMessages)
	next, scanned, scannedBytes, notJSON, size := from, 0, 0, 0, 0
	stopped := ""
	var failure error
	for stopped == "" {
		pctx, pcancel := context.WithTimeout(ctx, scanBudget)
		res, err := h.readPage(pctx, c, pageSpec{
			topic: topic, partition: partition, from: next, until: until, want: want, mv: mv,
			limit: exportMessages - len(items), maxBytes: exportBytes - size,
		})
		pcancel()
		items = append(items, res.items...)
		next, size = res.next, size+res.bytes
		scanned, scannedBytes, notJSON = scanned+res.scanned, scannedBytes+res.scannedBytes, notJSON+res.notJSON
		switch {
		case maskingChanged(gone):
			stopped = "masking_changed"
		case err != nil && r.Context().Err() != nil:
			stopped = "client_left"
		case err != nil:
			stopped, failure = "error", err
		case res.stopped == "disconnected" || res.stopped == "connecting":
			stopped, failure = "error", res.cause
		case res.stopped == "idle" && h.silenceIsEnd(ctx, c, topic, partition, next):
			stopped = "end"
		case res.stopped == "idle":
			stopped, failure = "error", errExportSilent
		case res.stopped == "limit" || res.stopped == "bytes":
			stopped = "cap"
		case res.stopped == "end" || res.stopped == "until":
			stopped = res.stopped
		case res.stopped == "time" && ctx.Err() != nil:
			stopped = "time"
		}
		// scan, or time of the page alone: the export goes on from next.
		if stopped == "" && size >= exportBytes {
			// The page that crossed the cap ended on its budget before another message came: the
			// pages after it would no longer count the bytes (a bound of 0 is no bound).
			stopped = "cap"
		}
	}

	if (stopped == "error" || stopped == "time") && flow.Err() != nil && r.Context().Err() == nil {
		// The server is stopping, not the cluster failing: a 503, and no partial export given as whole.
		stopped, failure = "server_stopping", nil
	}
	if stopped != "client_left" && maskingChanged(gone) {
		stopped, failure = "masking_changed", nil
	}

	details := h.readDetails(q, from, until, want, mv)
	details["next"], details["read"], details["scanned"], details["stopped"] = next, len(items), scanned, stopped
	if want.countsNotJSON() {
		details["not_json"] = notJSON
	}
	if failure != nil {
		details["error"] = failure.Error()
	}
	h.s.Audit(r, "messages.export", c.Cfg.ID+"/"+topic+"/"+strconv.Itoa(int(partition)), details)

	switch stopped {
	case "client_left":
		return
	case "error":
		h.s.Fail(w, r, api.Error(http.StatusBadGateway, "cluster_unreachable", failure.Error()))
		return
	case "server_stopping":
		h.s.Fail(w, r, errServerStopping)
		return
	case "masking_changed":
		h.s.Fail(w, r, api.Error(http.StatusConflict, "masking_changed", maskingMessage))
		return
	}
	var nj *int // told only with a field filter, where 0 is an answer
	if want.countsNotJSON() {
		nj = &notJSON
	}
	page := exportPage(items, from, next, scanned, stopped, nj)
	page.ScannedBytes = scannedBytes
	api.WriteJSON(w, http.StatusOK, page)
}

// errServerStopping is the answer when the server stops before the export is given.
var errServerStopping = api.Error(http.StatusServiceUnavailable, "server_stopping", "the server is stopping: the export is not given, try again when it is back")

// errJournal is the answer when the journal does not take the entry that must precede what leaves the server for a person to keep (a
// file made from the messages, the bytes of one): the contents are not given without a trace of who took them.
var errJournal = api.Error(http.StatusServiceUnavailable, "audit_unavailable", "the journal does not take the entry of this export: nothing is given, try again")

// errExportSilent says why an export was not given: the cluster did not answer before
// the end of the log.
var errExportSilent = errors.New("the cluster went silent before the end of the log: nothing is exported, try again")

// silenceIsEnd tells whether a silence that ended a page at next is the end of the log: what is
// left of it, from next to its end, is the marker of a transaction, or several, and nothing
// else. A log that ends on a marker always ends on a silence for a scan in read_uncommitted (the
// marker is not given), which is no failure of the cluster.
//
// It is asked at the silence only: the export pays nothing for it before. What is left is read as
// a consumer in read_committed reads it, which gives the markers, up to the end offset that the
// scan itself aims at, and only if the last stable offset is that same end (no transaction open
// between them, which that read could not judge). It is the end when that read gives nothing but
// markers, the last of them just before the end. A silence of the cluster, a message left to give
// (the last one that did not come, a hole that a slow leader makes) or an answer that cannot be
// had is no end, whatever its place, and the export stays an error. What it cannot tell: records
// of an aborted transaction between next and the last marker, which a read_committed skips.
func (h *handlers) silenceIsEnd(ctx context.Context, c *Cluster, topic string, partition int32, next int64) bool {
	ctx, cancel := context.WithTimeout(ctx, scanBudget)
	defer cancel()
	sample, err := c.src.Offsets(ctx, []string{topic}, []string{})
	if err != nil || sample == nil {
		return false
	}
	end, ok := sample.End[topic][partition]
	if !ok {
		return false
	}
	if _, stable, err := c.src.StableOffsets(ctx, topic); err != nil || stable[partition] != end {
		return false
	}
	if next >= end {
		return true
	}
	lastMarker, only := int64(-1), true
	err = c.src.ScanCommittedTo(ctx, topic, partition, next, end, func(rec source.Record) bool {
		if !rec.Control {
			only = false
			return false
		}
		lastMarker = rec.Offset
		return true
	})
	return err == nil && only && lastMarker == end-1
}

// exportPage is the answer of an export: the page of a reading, with no RAW view, no cells and so no columns.
func exportPage(items []messageOut, from, next int64, scanned int, stopped string, notJSON *int) messagePage {
	return pageOf(items, from, next, scanned, stopped, notJSON, nil, nil)
}

// selectionIn is the body of an export of a selection: the places of the messages that the screen holds, never their content.
type selectionIn struct {
	// Format is csv or json, what the file is made as.
	Format string `json:"format"`
	// Messages are the partition and the offset of each message of the file.
	Messages []selectedMessage `json:"messages"`
}

type selectedMessage struct {
	Partition int32 `json:"partition"`
	Offset    int64 `json:"offset"`
}

// exportSelection writes to the audit trail the export of messages that the screen made itself from a page it holds, a selection of its lines
// or the whole page: the same entry (messages.export) as the export of the server, which says it is a selection (selection: true), how many
// messages, where they are and whether the masking applied. The file is made in the browser after this answer, from text the server already
// gave masked: no content comes here, and none is asked of the cluster. Refused, nothing is exported.
func (h *handlers) exportSelection(w http.ResponseWriter, r *http.Request) {
	c, topic, ok := h.messageAccess(w, r)
	if !ok {
		return
	}
	var in selectionIn
	if err := api.DecodeJSON(r, &in); err != nil {
		h.s.Fail(w, r, err)
		return
	}
	switch {
	case in.Format != "csv" && in.Format != "json":
		h.s.Fail(w, r, api.BadRequest("format is csv or json"))
		return
	case len(in.Messages) < 1 || len(in.Messages) > exportMessages:
		h.s.Fail(w, r, api.BadRequest("a selection holds 1 to "+strconv.Itoa(exportMessages)+" messages"))
		return
	}
	places := make([]messageOut, len(in.Messages))
	for i, m := range in.Messages {
		if m.Partition < 0 || m.Offset < 0 {
			h.s.Fail(w, r, api.BadRequest("a partition and an offset are positive numbers"))
			return
		}
		places[i] = messageOut{Partition: m.Partition, Offset: m.Offset}
	}
	offsets, parts := rangesOf(places)
	// The entry comes first and its failure is the answer: a file that the journal does not know of is not made.
	if _, err := h.s.AuditBegin(r, "messages.export", c.Cfg.ID+"/"+topic+"/selection", map[string]any{
		"selection": true, "format": in.Format, "read": len(places), "masked": h.maskView(r, topic).applied(),
		"offsets": offsets, "offsets_partitions": parts,
	}); err != nil {
		h.s.Fail(w, r, errJournal)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

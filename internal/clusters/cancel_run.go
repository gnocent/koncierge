package clusters

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/twmb/franz-go/pkg/kerr"

	"koncierge/internal/api"
	"koncierge/internal/kafkaclient"
	"koncierge/internal/source"
)

// cancelBatch is the number of partitions in one request: Kafka bounds the records of a request of the controller.
var cancelBatch = 1000

// cancelObjectsShown bounds the partitions that a group of refusals names.
const cancelObjectsShown = 20

// cancelRefusal groups the partitions that Kafka refused for one reason.
type cancelRefusal struct {
	Code    string   `json:"code"`
	Text    string   `json:"text,omitempty"`
	N       int      `json:"n"`
	Objects []string `json:"objects"`
}

// cancelOutcome is the result of a cancel. Status is "done" when everything that could be cancelled is, "partial" when Kafka refused
// some partitions, "unknown" when the connection was cut: the batch with no answer may have been applied, the next ones were not sent.
type cancelOutcome struct {
	Status    string          `json:"status"`
	Cancelled int             `json:"cancelled"`
	Skipped   int             `json:"skipped"`
	Refused   []cancelRefusal `json:"refused"`
	Unknown   int             `json:"unknown"`
	NotSent   int             `json:"not_sent"`
	Error     string          `json:"error,omitempty"`
	// UnknownObjects and NotSentObjects name the partitions of Unknown and NotSent, the first journalObjectsShown of them.
	UnknownObjects []string `json:"unknown_objects,omitempty"`
	NotSentObjects []string `json:"not_sent_objects,omitempty"`
}

// journalObjectsShown bounds the objects that a result names for what has no answer or was not sent (the entry of the journal
// keeps the whole list of what was asked).
const journalObjectsShown = 1000

// refNames names partitions as topic/partition, the first journalObjectsShown of them.
func refNames(refs []source.PartitionRef) []string {
	out := make([]string, 0, min(len(refs), journalObjectsShown))
	for _, r := range refs[:min(len(refs), journalObjectsShown)] {
		out = append(out, r.Topic+"/"+strconv.Itoa(int(r.Partition)))
	}
	return out
}

func (o *cancelOutcome) refusedN() int {
	n := 0
	for _, r := range o.Refused {
		n += r.N
	}
	return n
}

// Partial says that a cancel which Kafka took in part, or did not answer, is neither done nor failed.
func (o *cancelOutcome) Partial() *partialEnd {
	if o.Status == "done" {
		return nil
	}
	return &partialEnd{State: o.Status, Error: o.Error, Warning: &note{Code: "partial_cancel", Detail: fmt.Sprintf(
		"%d reassignments cancelled, %d left, %d refused, %d with no answer (they may be cancelled), %d not sent",
		o.Cancelled, o.Skipped, o.refusedN(), o.Unknown, o.NotSent)}}
}

// refuse counts a partition that Kafka refused, grouped by code and text.
func (o *cancelOutcome) refuse(ref source.PartitionRef, err error) {
	groupRefusal(&o.Refused, ref.Topic+"/"+strconv.Itoa(int(ref.Partition)), err)
}

// groupRefusal counts an object that Kafka refused in the group of its code and text, naming the first of them.
func groupRefusal(list *[]cancelRefusal, object string, err error) {
	var code, text string
	var r *kafkaclient.Refusal
	if errors.As(err, &r) {
		code, text = r.Code, r.Text
	} else {
		code, text = "error", err.Error()
	}
	i := slices.IndexFunc(*list, func(g cancelRefusal) bool { return g.Code == code && g.Text == text })
	if i < 0 {
		*list = append(*list, cancelRefusal{Code: code, Text: text, Objects: []string{}})
		i = len(*list) - 1
	}
	g := &(*list)[i]
	g.N++
	if len(g.Objects) < cancelObjectsShown {
		g.Objects = append(g.Objects, object)
	}
}

// nothingDone is a cancel of which Kafka refused everything: nothing cancelled, nothing unknown, nothing skipped (a partition that was
// not moving is not a refusal of the whole) and something refused.
func (o *cancelOutcome) nothingDone() bool {
	return o.Cancelled == 0 && o.Unknown == 0 && o.Skipped == 0 && o.refusedN() > 0
}

// allRefused is the end of a gesture of which Kafka refused everything: an error for the journal and the caller (nothing was done),
// that keeps the groups (code, text of the broker, objects) so that the answer says them instead of an English line.
type allRefused struct {
	Gesture string
	Refused []cancelRefusal
	Result  any
}

func (e *allRefused) Error() string {
	var parts []string
	for _, g := range e.Refused {
		part := fmt.Sprintf("%s x%d", g.Code, g.N)
		if g.Text != "" {
			part += " (" + g.Text + ")"
		}
		parts = append(parts, part+": "+strings.Join(g.Objects, ", "))
	}
	return "kafka refused every object of the " + e.Gesture + ": " + strings.Join(parts, "; ")
}

// passingRefusal says that an error of Kafka on an object does not tell whether the object was written.
func passingRefusal(err error) bool {
	var r *kafkaclient.Refusal
	return errors.As(err, &r) && r.Uncertain()
}

// cancelRun sends the cancel: it reads the cluster again, cancels what still moves toward the target named, by batches of 1,000, and
// tells what was refused. A cut connection stops the sending. Nothing cancelled and something refused is an error.
func (c *Cluster) cancelRun(b actionBody) func(context.Context) (any, error) {
	return func(ctx context.Context) (any, error) {
		from := c.clk.Now().UnixMilli()
		topo, err := c.src.Topology(ctx)
		if err != nil {
			return nil, err
		}
		// As at the preview: reassignments that Kafka did not give just now, or read before this reading, are an old state.
		if topo.MovesUnread || (topo.MovesAt > 0 && topo.MovesAt < from) {
			return nil, api.Error(http.StatusConflict, "cancel_unread", "cancel_unread: the reassignments were not read just now: nothing was cancelled, prepare the cancel again")
		}
		set := cancelOf(topo, b.Reassigned)
		out := &cancelOutcome{Status: "done", Refused: []cancelRefusal{}, Skipped: set.View.Asked - set.View.Partitions}
		var unsure []source.PartitionRef // the partitions with no answer, of every batch
		if len(set.Refs) == 0 {
			return nil, api.Error(http.StatusConflict, "cancel_nothing", "cancel_nothing: the reassignments named have finished, moved elsewhere or could lose messages")
		}
		for i := 0; i < len(set.Refs); i += cancelBatch {
			batch := set.Refs[i:min(i+cancelBatch, len(set.Refs))]
			refused, err := c.src.ReplicasCancel(ctx, batch)
			var whole *kafkaclient.Refusal
			if errors.As(err, &whole) && !whole.Uncertain() {
				// Kafka refused the whole request for good: nothing of it was taken, nor will the next batches be.
				for _, ref := range set.Refs[i:] {
					out.refuse(ref, whole)
				}
				break
			}
			if err != nil {
				out.Status, out.Error = "unknown", err.Error()
				out.Unknown += len(batch) // the passing codes of the batches before it stay counted
				out.NotSent = len(set.Refs) - i - len(batch)
				unsure = append(unsure, batch...)
				out.NotSentObjects = refNames(set.Refs[i+len(batch):])
				break
			}
			slices.SortFunc(batch, func(x, y source.PartitionRef) int {
				return cmp.Or(cmp.Compare(x.Topic, y.Topic), cmp.Compare(x.Partition, y.Partition))
			})
			for _, ref := range batch {
				e, bad := refused[ref]
				switch {
				case !bad:
					out.Cancelled++
				case errors.Is(e, kerr.NoReassignmentInProgress):
					out.Skipped++ // finished in the meantime
				case passingRefusal(e):
					out.Unknown++ // a passing code: the partition may have been taken
					unsure = append(unsure, ref)
				default:
					out.refuse(ref, e)
				}
			}
		}
		if len(unsure) > 0 {
			out.UnknownObjects = refNames(unsure)
		}
		switch {
		case out.Unknown > 0:
			out.Status = "unknown"
		case out.Status == "done" && out.refusedN() > 0:
			out.Status = "partial"
		}
		if out.nothingDone() {
			// The result goes with the error: the journal keeps the groups (details.result).
			return out, &allRefused{Gesture: "cancel", Refused: out.Refused, Result: out}
		}
		return out, nil
	}
}

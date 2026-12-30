package clusters

import (
	"cmp"
	"context"
	"errors"
	"fmt"

	"github.com/twmb/franz-go/pkg/kerr"

	"koncierge/internal/kafkaclient"
	"koncierge/internal/source"
)

// electOutcome is the result of an election of preferred leaders. Status is "done" when every partition was elected, "partial" when
// Kafka refused some, "unknown" when an answer was lost or a code does not say (a leader may have changed), the partitions after
// the cut being "not sent". Failed is the number of partitions refused, as it always was; Job is the job of an even-out that
// elected at once.
type electOutcome struct {
	Status         string          `json:"status"`
	Elected        int             `json:"elected"`
	Failed         int             `json:"failed"`
	Refused        []cancelRefusal `json:"refused"`
	Unknown        int             `json:"unknown"`
	NotSent        int             `json:"not_sent"`
	Error          string          `json:"error,omitempty"`
	UnknownObjects []string        `json:"unknown_objects,omitempty"`
	NotSentObjects []string        `json:"not_sent_objects,omitempty"`
	Job            int64           `json:"job,omitempty"`
	// NotStarted is the number of partitions whose order of replicas was not changed because the job of the even-out did not start
	// (the election was cut, or the job failed to start); JobError says why, when the job itself failed.
	NotStarted int    `json:"not_started,omitempty"`
	JobError   string `json:"job_error,omitempty"`
}

// Partial says that an election which Kafka refused in part, or did not answer, is neither done nor failed.
func (o *electOutcome) Partial() *partialEnd {
	if o.Status == "done" {
		return nil
	}
	detail := fmt.Sprintf("%d partitions elected, %d refused, %d with no answer (they may be elected), %d not sent",
		o.Elected, o.Failed, o.Unknown, o.NotSent)
	if o.NotStarted > 0 {
		detail += fmt.Sprintf(", the job of %d partitions did not start", o.NotStarted)
	}
	return &partialEnd{State: o.Status, Error: cmp.Or(o.Error, o.JobError), Warning: &note{Code: "partial_elect", Detail: detail}}
}

// cut says that the sending was interrupted: a request failed, so the next ones were not sent. A passing code of one partition
// does not cut anything: the other batches were sent and answered.
func (o *electOutcome) cut() bool { return o.Error != "" || o.NotSent > 0 }

// refuse counts a partition that Kafka refused.
func (o *electOutcome) refuse(ref source.PartitionRef, err error) {
	o.Failed++
	groupRefusal(&o.Refused, refNames([]source.PartitionRef{ref})[0], err)
}

// electRefused says that the code of one partition is a refusal: Kafka says some of them passing (retriable), but then nothing
// was elected. Any other passing code does not tell.
func electRefused(err error) bool {
	return errors.Is(err, kerr.PreferredLeaderNotAvailable) || errors.Is(err, kerr.EligibleLeadersNotAvailable) ||
		errors.Is(err, kerr.UnknownTopicOrPartition) || !passingRefusal(err)
}

// elect gives partitions back to their first replica, by batches of cancelBatch, and tells what Kafka refused. A request that
// Kafka refused as a whole refuses its batch and the next ones; any other failure of a request leaves its batch unknown and the
// next ones not sent, and the batches already elected stay counted. Nothing elected, nothing refused and a failure: the error
// alone, of an unanswered write. Everything refused: an allRefused.
func (c *Cluster) elect(ctx context.Context, refs []source.PartitionRef) (*electOutcome, error) {
	out := &electOutcome{Status: "done", Refused: []cancelRefusal{}}
	var (
		cutErr error
		unsure []source.PartitionRef
	)
	for i := 0; i < len(refs); i += cancelBatch {
		batch := refs[i:min(i+cancelBatch, len(refs))]
		refused, err := c.src.LeadersElect(ctx, batch)
		var whole *kafkaclient.Refusal
		if errors.As(err, &whole) && !whole.Uncertain() {
			// Kafka refused the whole request for good: nothing of it was taken, nor will the next batches be.
			for _, ref := range refs[i:] {
				out.refuse(ref, whole)
			}
			break
		}
		if err != nil {
			cutErr = err
			out.Error = err.Error()
			out.Unknown += len(batch) // the passing codes of the batches before it stay counted
			out.NotSent = len(refs) - i - len(batch)
			unsure = append(unsure, batch...)
			out.NotSentObjects = refNames(refs[i+len(batch):])
			break
		}
		for _, ref := range batch {
			switch e, bad := refused[ref]; {
			case !bad:
				out.Elected++
			case electRefused(e):
				out.refuse(ref, e)
			default:
				out.Unknown++
				unsure = append(unsure, ref)
			}
		}
	}
	if len(unsure) > 0 {
		out.UnknownObjects = refNames(unsure)
	}
	switch {
	case out.Unknown > 0 || out.cut():
		out.Status = "unknown"
	case out.Failed > 0:
		out.Status = "partial"
	}
	if cutErr != nil && out.Elected == 0 && out.Failed == 0 {
		return out, &uncertainWrite{cutErr}
	}
	if out.Elected == 0 && out.Unknown == 0 && out.NotSent == 0 && !out.cut() && out.Failed > 0 {
		return out, &allRefused{Gesture: "election", Refused: out.Refused, Result: out}
	}
	return out, nil
}

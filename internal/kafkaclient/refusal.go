package kafkaclient

import (
	"errors"

	"github.com/twmb/franz-go/pkg/kerr"
)

// Refusal is what Kafka refused, with the text the broker gave: the code is the name of
// the error of Kafka ("INVALID_REPLICATION_FACTOR"), Text the message it added (often empty).
// It unwraps to the error of kerr, so errors.Is keeps working.
type Refusal struct {
	Code string
	Text string
	err  error
}

func (r *Refusal) Error() string {
	if r.Text != "" {
		return r.Err().Error() + ": " + r.Text
	}
	return r.Err().Error()
}

// Err is the error of kerr behind the refusal.
func (r *Refusal) Err() error { return r.err }

func (r *Refusal) Unwrap() error { return r.err }

// Uncertain says that the code does not tell whether the request was taken: a passing error (the controller moved, a timeout)
// or an error of the broker that is not named. A definitive refusal says that nothing was done.
func (r *Refusal) Uncertain() bool {
	var ke *kerr.Error
	if errors.As(r.err, &ke) {
		return ke.Retriable || errors.Is(ke, kerr.UnknownServerError) || errors.Is(ke, kerr.RequestTimedOut)
	}
	return true // a code that kerr does not know
}

// NewRefusal makes the refusal of a code of Kafka with the message of the broker (may be nil).
// A code that kerr does not know keeps its number as its name.
func NewRefusal(code int16, text *string) *Refusal {
	err := kerr.ErrorForCode(code)
	if err == nil {
		return nil
	}
	r := &Refusal{err: err}
	var ke *kerr.Error
	if errors.As(err, &ke) {
		r.Code = ke.Message
	}
	if text != nil {
		r.Text = *text
	}
	return r
}

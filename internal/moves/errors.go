package moves

import (
	"errors"
	"regexp"
	"strings"

	"koncierge/internal/kafkaclient"
)

// CodedPrefix opens the error of a move that Kafka refused: kafka:<CODE>: <text of the broker>.
const CodedPrefix = "kafka:"

// Coded gives the error as it is kept in a move and in the reason of a job: for a refusal of
// Kafka, kafka:<CODE> followed by the text the broker gave when it gave one; any other error
// is kept as it is. The screens read the code, and keep the text for a click.
func Coded(err error) string {
	if r := refusalOf(err); r != nil && r.Code != "" {
		if r.Text != "" {
			return CodedPrefix + r.Code + ": " + r.Text
		}
		return CodedPrefix + r.Code
	}
	return err.Error()
}

func refusalOf(err error) *kafkaclient.Refusal {
	var r *kafkaclient.Refusal
	if errors.As(err, &r) {
		return r
	}
	return nil
}

// LotRefusal counts the partitions of a lot that Kafka refused for one code and one text.
type LotRefusal struct {
	Code string `json:"code"`
	Text string `json:"text,omitempty"`
	N    int    `json:"n"`
}

// tally adds an error to the refusals of a lot, grouped by code and text; what is not a
// refusal of Kafka is not counted.
func tally(list []LotRefusal, err error) []LotRefusal {
	r := refusalOf(err)
	if r == nil || r.Code == "" {
		return list
	}
	for i := range list {
		if list[i].Code == r.Code && list[i].Text == r.Text {
			list[i].N++
			return list
		}
	}
	return append(list, LotRefusal{Code: r.Code, Text: r.Text, N: 1})
}

var oldCoded = regexp.MustCompile(`^([A-Z][A-Z0-9]*(?:_[A-Z0-9]+)+)(?::|$)`)

// ReasonSubject gives a reason of a job as the problem and the alerts keep it: a refusal of Kafka is
// kafka:<CODE>, without the text of the broker, so that alerts, channels, silences and tools have a stable
// object (older rows, <CODE>: <text>, are read too); any other reason is kept as it is.
func ReasonSubject(reason string) string {
	if rest, ok := strings.CutPrefix(reason, CodedPrefix); ok {
		code, _, _ := strings.Cut(rest, ": ")
		return CodedPrefix + code
	}
	if m := oldCoded.FindStringSubmatch(reason); m != nil {
		return CodedPrefix + m[1]
	}
	return reason
}

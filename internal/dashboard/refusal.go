package dashboard

import (
	"errors"
	"fmt"
)

// Codes of a refusal: the page and the assistant tell them apart without reading the text.
const (
	CodeObject    = "object"    // does not suit this object
	CodeMeasure   = "measure"   // does not suit this measure
	CodeWindow    = "window"    // not over this window
	CodeObjects   = "objects"   // from Min to Max objects, N chosen
	CodeSelection = "selection" // not with this selection
	CodeReduce    = "reduce"    // not with this reduction
	CodeRetention = "retention" // beyond what the cluster keeps
	CodeAgent     = "agent"     // no agent plugged in
	CodeOther     = "other"     // does not suit this choice
)

// Refusal is an error of the catalogue or of the validation: its text is the one the assistant reads, its code is
// the one the page translates. Min, Max and N are set for the code objects.
type Refusal struct {
	Code     string
	Min, Max int
	N        int
	msg      string
}

// Error is the original text of the refusal.
func (r Refusal) Error() string { return r.msg }

func refuse(code, format string, args ...any) error {
	return Refusal{Code: code, msg: fmt.Sprintf(format, args...)}
}

func refuseObjects(min, max, n int, format string, args ...any) error {
	return Refusal{Code: CodeObjects, Min: min, Max: max, N: n, msg: fmt.Sprintf(format, args...)}
}

// CodeOf gives the refusal an error carries (found through wrapping); any other error is the code other.
func CodeOf(err error) Refusal {
	var r Refusal
	if errors.As(err, &r) {
		return r
	}
	return Refusal{Code: CodeOther, msg: errString(err)}
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

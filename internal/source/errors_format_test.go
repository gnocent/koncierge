package source_test

import (
	"errors"
	"testing"

	"koncierge/internal/selfwatch"
	"koncierge/internal/source"
)

// The page of the health of Koncierge reads "refused" in the text of the partial errors of the topology (selfwatch.ParseRefused):
// this test holds the end that writes them and the end that reads them to the same format. A lot that changes what enters the
// errors of the topology breaks it here, instead of having the state "refused" vanish without a word.
func TestErrorsFormatRefusedIsRead(t *testing.T) {
	denied := errors.New("GROUP_AUTHORIZATION_FAILED: Not authorized to access group.")
	lines := source.SumErrors("members", map[string]error{"g1": denied, "g2": denied})
	if len(lines) != 1 {
		t.Fatalf("lines: %v", lines)
	}
	r, ok := selfwatch.ParseRefused(lines[0])
	if !ok || r.String() != "Describe on Group" {
		t.Errorf("%q read as %v %v", lines[0], r, ok)
	}
	for what, want := range map[string]string{"topic configs": "DescribeConfigs on Topic", "broker configs": "DescribeConfigs on Cluster"} {
		res := "TOPIC"
		if what == "broker configs" {
			res = "CLUSTER"
		}
		l := source.SumErrors(what, map[string]error{"x": errors.New(res + "_AUTHORIZATION_FAILED: Not authorized.")})
		if r, ok := selfwatch.ParseRefused(l[0]); !ok || r.String() != want {
			t.Errorf("%q read as %v %v, want %s", l[0], r, ok, want)
		}
	}
	// What other lines say is not a refusal.
	if _, ok := selfwatch.ParseRefused(source.SumErrors("members", map[string]error{"g": errors.New("REQUEST_TIMED_OUT: slow")})[0]); ok {
		t.Error("a timeout read as a refusal")
	}
}

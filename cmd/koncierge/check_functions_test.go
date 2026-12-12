package main

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"koncierge/internal/kafkaclient"
	"koncierge/internal/selfwatch"
)

// The check reads its lines as functions of Koncierge: what was read, what is refused with its right, and the gestures it never tries.
func TestCheckFunctionsReadsTheLines(t *testing.T) {
	lines := []kafkaclient.CheckLine{
		{Step: "connection", State: kafkaclient.CheckOK, Detail: "3 brokers"},
		{Step: "topics", State: kafkaclient.CheckOK, Right: "Describe on the topics"},
		{Step: "groups", State: kafkaclient.CheckDenied, Right: "Describe on the groups", Detail: "GROUP_AUTHORIZATION_FAILED"},
		{Step: "quorum", State: kafkaclient.CheckFailed, Detail: "timeout"},
		{Step: "something else", State: kafkaclient.CheckOK},
	}
	var out bytes.Buffer
	checkFunctions(lines, &out)
	got := out.String()
	for _, want := range []string{
		"ok      metadata             Describe on Topic",
		"denied  groups               Describe on the groups is missing",
		"failed  quorum               timeout",
		"gestures, never tried by this check (each needs an operator's click):",
		"topic-create (Create on Topic)",
		"offsets-write (Read on Group, Read on Topic)",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	if strings.Contains(got, "something else") {
		t.Errorf("a step the table does not know is listed:\n%s", got)
	}
	n := 0
	for _, f := range selfwatch.Functions {
		if f.Group == "write" {
			n++
		}
	}
	if !strings.Contains(got, fmt.Sprintf("click): %d", n)) {
		t.Errorf("the count of the gestures is not %d:\n%s", n, got)
	}
}

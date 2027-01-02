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
		{Step: "offsets", State: kafkaclient.CheckOK, Right: "Describe on the topics", Detail: "2 topics"},
		{Step: "groups", State: kafkaclient.CheckOK, Right: "Describe on the groups", Detail: "1 groups"}, // listed by the right on the cluster
		{Step: "commits", State: kafkaclient.CheckDenied, Right: "Describe on the groups", Detail: "1 of 1 groups refused, first billing"},
		{Step: "quorum", State: kafkaclient.CheckFailed, Detail: "timeout"},
		{Step: "something else", State: kafkaclient.CheckOK},
	}
	var out bytes.Buffer
	checkFunctions(lines, &out)
	got := out.String()
	for _, want := range []string{
		"ok      metadata             Describe on Topic",
		"denied  groups               Describe on the groups is missing",
		"denied  group-offsets        Describe on the groups is missing",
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

// The commits read say nothing of the topics: an account that sees groups and no topic has not proved the offsets of the groups.
func TestCheckFunctionsAnOkDoesNotHideAnEarlierStepNotProved(t *testing.T) {
	var out bytes.Buffer
	checkFunctions([]kafkaclient.CheckLine{
		{Step: "connection", State: kafkaclient.CheckOK, Detail: "1 brokers"},
		{Step: "features", State: kafkaclient.CheckNone, Detail: "no feature finalized"}, // nor does this one cast a doubt on the connection
		{Step: "offsets", State: kafkaclient.CheckNone, Right: "Describe on the topics", Detail: "no topic to read"},
		{Step: "groups", State: kafkaclient.CheckOK, Right: "Describe on the groups", Detail: "1 groups"},
		{Step: "commits", State: kafkaclient.CheckOK, Right: "Describe on the groups", Detail: "1 groups"},
	}, &out)
	for _, want := range []string{"ok      connection ", "none    group-offsets        no topic to read", "ok      groups "} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q in:\n%s", want, out.String())
		}
	}
}

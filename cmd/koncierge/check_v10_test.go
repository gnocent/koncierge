package main

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kmsg"
)

// volatile is what a run of check writes that is not the same twice: the port of the fake, the
// durations and the counts of the requests of the cycle.
var volatile = []struct {
	re *regexp.Regexp
	to string
}{
	{regexp.MustCompile(`127\.0\.0\.1:\d+`), "ADDR"},
	{regexp.MustCompile(`\((\d+(\.\d+)?(ns|µs|ms|s|m))+\)`), "(DURATION)"},
	{regexp.MustCompile(`capture \S+, offsets \S+; \d+ requests and \d+ KiB`), "capture DURATION, offsets DURATION; N requests and N KiB"},
}

func steady(out string) string {
	for _, v := range volatile {
		out = v.re.ReplaceAllString(out, v.to)
	}
	return out
}

// checkV10 runs check on two clusters without a controller section, as the version 10 knew them:
// one that gives everything, one whose account lacks rights.
func checkV10(t *testing.T) string {
	t.Helper()
	var b strings.Builder
	fc, err := kfake.NewCluster(kfake.NumBrokers(2), kfake.SeedTopics(2, "orders", "payments"))
	if err != nil {
		t.Fatal(err)
	}
	defer fc.Close()
	code, out := checkRun(t, fmt.Sprintf("  - id: plain\n    bootstrap: [%s]\n    messages: {enabled: false}\n", fc.ListenAddrs()[0]))
	fmt.Fprintf(&b, "exit %d\n%s", code, steady(out))

	allow := func(res kmsg.ACLResourceType, name string, pattern kmsg.ACLResourcePatternType, op kmsg.ACLOperation) kfake.ACL {
		return kfake.ACL{Resource: res, Name: name, Pattern: pattern, Operation: op, Allow: true}
	}
	rc, err := kfake.NewCluster(kfake.NumBrokers(1), kfake.EnableSASL(), kfake.EnableACLs(), kfake.Superuser("PLAIN", "root", "root"),
		kfake.User("PLAIN", "watch", "watch",
			allow(kmsg.ACLResourceTypeCluster, "kafka-cluster", kmsg.ACLResourcePatternTypeLiteral, kmsg.ACLOperationDescribe),
			allow(kmsg.ACLResourceTypeTopic, "a", kmsg.ACLResourcePatternTypePrefixed, kmsg.ACLOperationDescribe)),
		kfake.SeedTopics(1, "a1", "a2"))
	if err != nil {
		t.Fatal(err)
	}
	defer rc.Close()
	code, out = checkRun(t, fmt.Sprintf(`  - id: restricted
    bootstrap: [%s]
    sasl: {mechanism: PLAIN, username: watch, password: watch}
    messages: {enabled: false}
`, rc.ListenAddrs()[0]))
	fmt.Fprintf(&b, "exit %d\n%s", code, steady(out))
	return b.String()
}

// Without a controller section the output of check is that of the version 10, byte for byte but
// for the figures that change from one run to the next: the golden file was written before the
// line of the controllers was added, and is not rewritten.
func TestCheckWithoutAControllerSectionIsTheOneOfV10(t *testing.T) {
	want, err := os.ReadFile("testdata/check_v10.golden")
	if err != nil {
		t.Fatal(err)
	}
	if got := checkV10(t); got != string(want) {
		t.Errorf("check changed for a cluster without a controller section\n--- got\n%s--- want\n%s", got, want)
	}
}

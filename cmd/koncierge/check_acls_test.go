package main

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kmsg"
)

// checkOf runs koncierge check on a cluster that answers at addr as user, and
// gives the exit code and what it wrote.
func checkOf(t *testing.T, addr, user string) (int, string) {
	t.Helper()
	path := checkConfig(t, fmt.Sprintf(`  - id: acls
    bootstrap: [%s]
    sasl: {mechanism: PLAIN, username: %s, password: %s}
    messages: {enabled: false}
`, addr, user, user))
	var out, errs bytes.Buffer
	code := run(context.Background(), []string{"check", "-config", path}, func(string) string { return "" }, nil, &out, &errs)
	return code, out.String() + errs.String()
}

// The line of the ACLs says whether they can be listed: yes for an account that
// may describe the cluster, a missing right for one that may not, and, when the
// cluster has no authorizer, that there is none.
func TestCheckACLsLine(t *testing.T) {
	describe := kfake.ACL{Resource: kmsg.ACLResourceTypeCluster, Name: "kafka-cluster", Pattern: kmsg.ACLResourcePatternTypeLiteral, Operation: kmsg.ACLOperationDescribe, Allow: true}
	fc, err := kfake.NewCluster(kfake.NumBrokers(1), kfake.EnableSASL(), kfake.EnableACLs(), kfake.Superuser("PLAIN", "root", "root"),
		kfake.User("PLAIN", "reader", "reader", describe),
		kfake.User("PLAIN", "blind", "blind"),
		kfake.SeedTopics(1, "t"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fc.Close)
	addr := fc.ListenAddrs()[0]

	_, out := checkOf(t, addr, "reader")
	if !strings.Contains(out, "ok      ACLs") || !strings.Contains(out, "1 ACLs readable") {
		t.Errorf("an account that describes the cluster:\n%s", out)
	}

	code, out := checkOf(t, addr, "blind")
	if code != 1 || !strings.Contains(out, "denied  ACLs") || !strings.Contains(out, "rights missing:") || !strings.Contains(out, "    Describe on the cluster") {
		t.Errorf("an account that does not: exit %d\n%s", code, out)
	}

	// Without an authorizer, Kafka answers SECURITY_DISABLED to the listing.
	// kfake does not (it lists none), so the answer is played as Kafka gives it.
	fc.ControlKey(int16(kmsg.DescribeACLs), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		resp := req.ResponseKind().(*kmsg.DescribeACLsResponse)
		resp.ErrorCode = kerr.SecurityDisabled.Code
		resp.ErrorMessage = kmsg.StringPtr("No Authorizer is configured on the broker")
		return resp, nil, true
	})
	_, out = checkOf(t, addr, "root")
	if !strings.Contains(out, "none    ACLs") || !strings.Contains(out, "no authorizer on this cluster") {
		t.Errorf("a cluster without an authorizer:\n%s", out)
	}
	if strings.Contains(out, "denied  ACLs") || strings.Contains(out, "failed  ACLs") {
		t.Errorf("no authorizer is not a failure:\n%s", out)
	}
}

package main

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kmsg"
)

// A broker that does not answer for its configuration, the others having
// answered, is a line that says how many did not and a check that goes on and
// ends well: the broker is down, no right is missing, and the collection reads
// the rest. It waits for the delay of a step, hence the long run only.
func TestCheckWithASilentBrokerEndsWell(t *testing.T) {
	if testing.Short() {
		t.Skip("waits for the delay of a step")
	}
	fc, err := kfake.NewCluster(kfake.NumBrokers(3), kfake.SeedTopics(1, "t"))
	if err != nil {
		t.Fatal(err)
	}
	defer fc.Close()
	release := make(chan struct{})
	defer close(release)
	fc.ControlKey(int16(kmsg.DescribeConfigs), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		r := req.(*kmsg.DescribeConfigsRequest)
		if fc.CurrentNode() == 1 && len(r.Resources) > 0 && r.Resources[0].ResourceType == kmsg.ConfigResourceTypeBroker {
			fc.SleepControl(func() { <-release })
			return nil, fmt.Errorf("muted"), true
		}
		return nil, nil, false
	})
	path := checkConfig(t, fmt.Sprintf("  - id: partly\n    bootstrap: [%s]\n    messages: {enabled: false}\n", strings.Join(fc.ListenAddrs(), ", ")))
	var out, errs bytes.Buffer
	code := run(context.Background(), []string{"check", "-config", path}, func(string) string { return "" }, nil, &out, &errs)
	if code != 0 || !strings.Contains(out.String(), "ok      broker configurations") || !strings.Contains(out.String(), "1 of 3 brokers did not answer") ||
		strings.Contains(out.String(), "rights missing") {
		t.Errorf("exit %d\n%s%s", code, out.String(), errs.String())
	}
}

package kafkaclient

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kmsg"
)

// muteBrokerConfigs leaves unanswered, until the test ends, the requests for the
// configuration of a broker that reach the brokers where says yes: they stay
// listed and connected, like brokers that are stuck.
func muteBrokerConfigs(t *testing.T, fc *kfake.Cluster, where func(node int32) bool) {
	t.Helper()
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	fc.ControlKey(int16(kmsg.DescribeConfigs), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		r := req.(*kmsg.DescribeConfigsRequest)
		if len(r.Resources) > 0 && r.Resources[0].ResourceType == kmsg.ConfigResourceTypeBroker && where(fc.CurrentNode()) {
			fc.SleepControl(func() { <-release })
			return nil, fmt.Errorf("muted"), true
		}
		return nil, nil, false
	})
}

// checkLine gives the line of a step of a check.
func checkLine(t *testing.T, lines []CheckLine, step string) CheckLine {
	t.Helper()
	for _, l := range lines {
		if l.Step == step {
			return l
		}
	}
	t.Fatalf("no %q among %+v", step, lines)
	return CheckLine{}
}

// A broker that does not answer for its configuration is not a right that is
// missing, and the others did answer: the line says how many did not, and does
// not fail the check. Nothing answering at all is a failure, still. The delay is
// that of the context, shorter than a step.
func TestACheckLineSaysHowManyBrokersDidNotAnswer(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		mute  func(node int32) bool
		state string
		want  string
	}{
		"one broker of three": {func(node int32) bool { return node == 1 }, CheckOK, "1 of 3 brokers did not answer"},
		"none of the brokers": {func(int32) bool { return true }, CheckFailed, "deadline"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			fc, cl := fake(t)
			muteBrokerConfigs(t, fc, tc.mute)
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			l := checkLine(t, cl.Check(ctx), "broker configurations")
			if l.State != tc.state || !strings.Contains(l.Detail, tc.want) {
				t.Errorf("%s: %q %q, want %q holding %q", name, l.State, l.Detail, tc.state, tc.want)
			}
		})
	}
}

// What came back of a list of objects: all of it is told by its count; what was
// refused is a right that is missing, even when other objects did not answer; what
// did not answer, with the rest read, is said and not a failure; nothing read is
// the failure of the step.
func TestReadingWordsWhatCameBack(t *testing.T) {
	lost := errors.Join(errors.New("broker 2: context deadline exceeded"), errors.New("broker 3: connection reset"))
	three := Configs{"a": nil, "b": nil, "c": nil}
	for name, tc := range map[string]struct {
		asked   int
		got     Configs
		refused map[string]error
		lost    error
		state   string
		detail  string
	}{
		"all read":               {3, three, nil, nil, CheckOK, "3 topics"},
		"some refused":           {5, three, map[string]error{"d": kerr.TopicAuthorizationFailed, "e": kerr.TopicAuthorizationFailed}, nil, CheckDenied, "2 of 5 topics refused"},
		"some silent":            {5, Configs{"a": nil, "b": nil, "c": nil}, nil, lost, CheckOK, "2 of 5 topics did not answer (broker 2: context deadline exceeded)"},
		"refused and silent":     {6, three, map[string]error{"d": kerr.TopicAuthorizationFailed}, lost, CheckDenied, "1 of 4 topics refused"},
		"another error in a map": {4, three, map[string]error{"d": errors.New("boom")}, nil, CheckFailed, "boom"},
		"none read":              {3, nil, nil, lost, CheckFailed, "broker 2: context deadline exceeded"},
	} {
		detail, state, err := reading(tc.asked, tc.got, tc.refused, tc.lost, "topics")
		if err != nil {
			state, detail = side(err), err.Error()
		}
		if state != tc.state || !strings.Contains(detail, tc.detail) {
			t.Errorf("%s: %q %q, want %q holding %q", name, state, detail, tc.state, tc.detail)
		}
	}
}

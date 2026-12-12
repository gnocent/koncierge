package offsetstream

import (
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/sasl/plain"
)

// On a cluster of several brokers each one answers the first fetches with the refusal, and the
// answers of the brokers other than the first to be read wait in the client. The retry that comes
// after the wait must not meet them: it would take them for a refusal of its own and wait again,
// once more for each broker (recorded on a bench of four brokers: still denied 5 minutes after the
// right was given, live 5 minutes later).
func TestARightGivenIsFoundByTheFirstRetryOnACluster(t *testing.T) {
	oldDenied, oldError, oldProbe := deniedRetry, errorRetry, probeWait
	deniedRetry, errorRetry, probeWait = 1500*time.Millisecond, 1500*time.Millisecond, 700*time.Millisecond
	t.Cleanup(func() { deniedRetry, errorRetry, probeWait = oldDenied, oldError, oldProbe })
	a := newACLsOn(t, true, kfake.NumBrokers(4))
	s := a.f.start(Options{}, kgo.SASL(plain.Auth{User: "app", Pass: "pw"}.AsMechanism()))

	eventually(t, "the refusal", func() bool { return s.Status().State == Denied })
	time.Sleep(300 * time.Millisecond) // the answers of every broker are in
	before := s.Status().Errors
	a.grantRead(t)
	begin := time.Now()
	eventually(t, "the stream live again", func() bool { return s.Status().State == Live })
	st := s.Status()
	if st.Errors != before {
		t.Errorf("%d refusals counted since the right was given, want none: the retry read answers that were waiting from before the wait", st.Errors-before)
	}
	if took := time.Since(begin); took > deniedRetry+probeWait+time.Second {
		t.Errorf("live %s after the right was given, want one retry (%s)", took, deniedRetry)
	}
}

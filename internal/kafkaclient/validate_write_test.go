package kafkaclient

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kmsg"
	"github.com/twmb/franz-go/pkg/kversion"

	"koncierge/internal/config"
	"koncierge/internal/security"
)

// The four tries, each with the key of its request and the answer it gets for a code.
type writeTry struct {
	name string
	key  int16
	call func(*Client, context.Context) error
	// answer fills the response of the control with the code.
	answer func(req kmsg.Request, code int16, text *string) (kmsg.Response, bool)
}

func writeTries() []writeTry {
	return []writeTry{
		{"create", kmsg.CreateTopics.Int16(),
			func(c *Client, ctx context.Context) error {
				return c.ValidateCreateTopic(ctx, "n", 3, 3, map[string]*string{"retention.ms": new("1")})
			},
			func(req kmsg.Request, code int16, text *string) (kmsg.Response, bool) {
				r := req.(*kmsg.CreateTopicsRequest)
				resp := req.ResponseKind().(*kmsg.CreateTopicsResponse)
				t := kmsg.NewCreateTopicsResponseTopic()
				t.Topic, t.ErrorCode, t.ErrorMessage = r.Topics[0].Topic, code, text
				resp.Topics = append(resp.Topics, t)
				return resp, r.ValidateOnly
			}},
		{"partitions", kmsg.CreatePartitions.Int16(),
			func(c *Client, ctx context.Context) error { return c.ValidateAddPartitions(ctx, "a", 9) },
			func(req kmsg.Request, code int16, text *string) (kmsg.Response, bool) {
				r := req.(*kmsg.CreatePartitionsRequest)
				resp := req.ResponseKind().(*kmsg.CreatePartitionsResponse)
				t := kmsg.NewCreatePartitionsResponseTopic()
				t.Topic, t.ErrorCode, t.ErrorMessage = r.Topics[0].Topic, code, text
				resp.Topics = append(resp.Topics, t)
				return resp, r.ValidateOnly
			}},
		{"config", kmsg.IncrementalAlterConfigs.Int16(),
			func(c *Client, ctx context.Context) error {
				return c.ValidateAlterTopicConfig(ctx, "a", map[string]*string{"retention.ms": new("1"), "cleanup.policy": nil})
			},
			func(req kmsg.Request, code int16, text *string) (kmsg.Response, bool) {
				r := req.(*kmsg.IncrementalAlterConfigsRequest)
				resp := req.ResponseKind().(*kmsg.IncrementalAlterConfigsResponse)
				t := kmsg.NewIncrementalAlterConfigsResponseResource()
				t.ResourceType, t.ResourceName, t.ErrorCode, t.ErrorMessage = r.Resources[0].ResourceType, r.Resources[0].ResourceName, code, text
				resp.Resources = append(resp.Resources, t)
				return resp, r.ValidateOnly
			}},
		{"quota", kmsg.AlterClientQuotas.Int16(),
			func(c *Client, ctx context.Context) error {
				return c.ValidateQuota(ctx, []security.QuotaEntity{{Type: "user", Name: "u"}}, map[string]float64{"producer_byte_rate": 5}, nil)
			},
			func(req kmsg.Request, code int16, text *string) (kmsg.Response, bool) {
				r := req.(*kmsg.AlterClientQuotasRequest)
				resp := req.ResponseKind().(*kmsg.AlterClientQuotasResponse)
				t := kmsg.NewAlterClientQuotasResponseEntry()
				t.ErrorCode, t.ErrorMessage = code, text
				resp.Entries = append(resp.Entries, t)
				return resp, r.ValidateOnly
			}},
	}
}

// tryWith runs a try against a broker that answers code, and gives the verdict, the number of
// requests of the key it received and whether they all carried ValidateOnly.
func tryWith(t *testing.T, w writeTry, code int16, text *string, mode string) (verdict error, seen int32, allValidate bool) {
	t.Helper()
	fc, cl := fake(t)
	var n atomic.Int32
	var bad atomic.Bool
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	fc.ControlKey(w.key, func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		n.Add(1)
		switch mode {
		case "cut":
			return nil, errors.New("cut"), true
		case "mute":
			<-release
			return nil, errors.New("mute"), true
		}
		resp, validate := w.answer(req, code, text)
		if !validate {
			bad.Store(true)
		}
		return resp, nil, true
	})
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if mode == "mute" {
		ctx, cancel = context.WithTimeout(ctx, 300*time.Millisecond)
		defer cancel()
	}
	verdict = w.call(cl, ctx)
	return verdict, n.Load(), !bad.Load()
}

// A ValidateOnly request is sent, Kafka's refusal comes back with its code and text, and an
// acceptance is nil.
func TestValidateWriteSaysWhatKafkaRefuses(t *testing.T) {
	for _, w := range writeTries() {
		t.Run(w.name, func(t *testing.T) {
			text := "no, says the policy"
			for _, code := range []int16{kerr.PolicyViolation.Code, kerr.InvalidPartitions.Code, kerr.InvalidReplicaAssignment.Code} {
				v, seen, validate := tryWith(t, w, code, &text, "")
				r, ok := RefusedForGood(v)
				if !ok || r.Text != text || r.Err() == nil {
					t.Errorf("code %d: a refusal of Kafka was expected, got %v", code, v)
				}
				if seen != 1 || !validate {
					t.Errorf("code %d: %d requests, ValidateOnly %v", code, seen, validate)
				}
			}
			if v, seen, validate := tryWith(t, w, 0, nil, ""); v != nil || seen != 1 || !validate {
				t.Errorf("accepted: %v, %d requests, ValidateOnly %v", v, seen, validate)
			}
		})
	}
}

// What the try cannot judge is no refusal, and the request goes once: a try that is throttled
// (89), sent to a broker that is not the controller, cut or left without an answer spends the
// quota of mutations, and does not start again.
func TestValidateWriteDoesNotJudgeWhatItCannotAndSendsOnce(t *testing.T) {
	for _, w := range writeTries() {
		for _, c := range []struct {
			name string
			code int16
			mode string
		}{
			{"throttled", kerr.ThrottlingQuotaExceeded.Code, ""},
			{"not the controller", kerr.NotController.Code, ""},
			{"unknown server error", kerr.UnknownServerError.Code, ""},
			{"cut", 0, "cut"},
			{"mute", 0, "mute"},
		} {
			t.Run(w.name+"/"+c.name, func(t *testing.T) {
				v, seen, _ := tryWith(t, w, c.code, nil, c.mode)
				if v == nil {
					t.Fatal("a try that could not judge is not an acceptance")
				}
				if _, refused := RefusedForGood(v); refused {
					t.Errorf("not judged is no refusal: %v", v)
				}
				if seen != 1 {
					t.Errorf("%d requests received, one expected", seen)
				}
			})
		}
	}
}

// A broker that does not know ValidateOnly for CreateTopics (v0): the request does not leave,
// since franz-go would encode it without the flag and the topic would be created.
func TestValidateCreateTopicNeverGoesToABrokerWithoutValidateOnly(t *testing.T) {
	old := kversion.Stable()
	old.SetMaxKeyVersion(kmsg.CreateTopics.Int16(), 0)
	fc, err := kfake.NewCluster(kfake.NumBrokers(3), kfake.MaxVersions(old))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fc.Close)
	cl, err := New(config.Cluster{ID: "fake", ClientID: "koncierge", Bootstrap: fc.ListenAddrs()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cl.Close)
	var n atomic.Int32
	fc.ControlKey(kmsg.CreateTopics.Int16(), func(kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		n.Add(1)
		return nil, nil, false
	})
	err = cl.ValidateCreateTopic(context.Background(), "n", 3, 3, nil)
	if !errors.Is(err, ErrValidateUnknown) {
		t.Errorf("verdict: %v", err)
	}
	if n.Load() != 0 {
		t.Errorf("%d CreateTopics requests left, none expected", n.Load())
	}
}

// An answer without any entry is not an acceptance: nothing was judged.
func TestValidateWriteAnAnswerWithoutEntryIsNotJudged(t *testing.T) {
	for _, w := range writeTries() {
		t.Run(w.name, func(t *testing.T) {
			fc, cl := fake(t)
			fc.ControlKey(w.key, func(req kmsg.Request) (kmsg.Response, error, bool) {
				fc.KeepControl()
				return req.ResponseKind(), nil, true
			})
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			v := w.call(cl, ctx)
			if !errors.Is(v, ErrNoVerdict) {
				t.Errorf("verdict %v, want ErrNoVerdict", v)
			}
			if _, refused := RefusedForGood(v); refused {
				t.Errorf("not judged is no refusal: %v", v)
			}
		})
	}
}

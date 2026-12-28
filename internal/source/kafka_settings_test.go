package source

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kmsg"

	"koncierge/internal/clock"
)

// The reading keeps every setting of a broker, secrets without their value, between the readings that do not ask again;
// Config stays what is followed.
func TestBrokerSettingsAreKept(t *testing.T) {
	fc, k := onFake(t, KafkaOptions{}, kfake.NumBrokers(1), kfake.SeedTopics(1, "t"))
	fc.ControlKey(int16(kmsg.DescribeConfigs), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		r := req.(*kmsg.DescribeConfigsRequest)
		if len(r.Resources) == 0 || r.Resources[0].ResourceType != kmsg.ConfigResourceTypeBroker {
			return nil, nil, false
		}
		resp := r.ResponseKind().(*kmsg.DescribeConfigsResponse)
		for _, res := range r.Resources {
			out := kmsg.NewDescribeConfigsResponseResource()
			out.ResourceType, out.ResourceName = res.ResourceType, res.ResourceName
			add := func(name, value string, sensitive, readOnly bool) {
				e := kmsg.NewDescribeConfigsResponseResourceConfig()
				e.Name, e.Value, e.IsSensitive, e.ReadOnly, e.Source = name, &value, sensitive, readOnly, kmsg.ConfigSourceStaticBrokerConfig
				out.Configs = append(out.Configs, e)
			}
			add("ssl.keystore.password", "witness-secret", true, false)
			add("ssl.keystore.location", "/witness-path.jks", false, false)
			add("background.threads", "12", false, false)
			add("log.retention.hours", "24", false, true)
			resp.Resources = append(resp.Resources, out)
		}
		return resp, nil, true
	})
	for reading := range 2 {
		topo, err := k.Topology(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		b := topo.Brokers[0]
		got := map[string]ConfigEntry{}
		for _, e := range b.Settings {
			got[e.Key] = e
		}
		if len(got) != 4 || got["background.threads"].Value != "12" || got["ssl.keystore.location"].Value != "/witness-path.jks" ||
			!got["log.retention.hours"].ReadOnly || got["log.retention.hours"].Source != ConfigStaticBroker {
			t.Errorf("reading %d: %+v", reading, b.Settings)
		}
		if e := got["ssl.keystore.password"]; !e.Sensitive || e.Value != "" {
			t.Errorf("reading %d, a secret: %+v", reading, e)
		}
		if len(b.Config) != 1 || b.Config["log.retention.hours"] != "24" {
			t.Errorf("reading %d, followed: %v", reading, b.Config)
		}
	}
}

// A broker that refuses its configuration is told with the reason and the time, until it answers again.
func TestARefusalIsDated(t *testing.T) {
	clk := clock.NewManual(time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC))
	fc, k := onFake(t, KafkaOptions{Clock: clk, ConfigInterval: time.Minute}, kfake.NumBrokers(2), kfake.SeedTopics(1, "t"))
	var refuse atomic.Bool
	refuse.Store(true)
	fc.ControlKey(int16(kmsg.DescribeConfigs), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		r := req.(*kmsg.DescribeConfigsRequest)
		if len(r.Resources) == 0 || r.Resources[0].ResourceType != kmsg.ConfigResourceTypeBroker {
			return nil, nil, false
		}
		resp := r.ResponseKind().(*kmsg.DescribeConfigsResponse)
		for _, res := range r.Resources {
			out := kmsg.NewDescribeConfigsResponseResource()
			out.ResourceType, out.ResourceName = res.ResourceType, res.ResourceName
			if res.ResourceName == "1" && refuse.Load() {
				out.ErrorCode = kerr.ClusterAuthorizationFailed.Code
			}
			resp.Resources = append(resp.Resources, out)
		}
		return resp, nil, true
	})
	read := func() map[int32]*ConfigFailure {
		topo, err := k.Topology(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		out := map[int32]*ConfigFailure{}
		for _, b := range topo.Brokers {
			out[b.ID] = b.ConfigErr
		}
		return out
	}
	at := clk.Now().UnixMilli()
	got := read()
	if got[0] != nil || got[1] == nil || got[1].Reason != ConfigDenied || got[1].At != at {
		t.Fatalf("after a refusal: %+v %+v", got[0], got[1])
	}
	refuse.Store(false)
	clk.Advance(2 * time.Minute)
	if got = read(); got[1] != nil {
		t.Errorf("answered again: %+v", got[1])
	}
}

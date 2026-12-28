package kafkaclient

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/twmb/franz-go/pkg/kmsg"
)

// A broker that says the value of a secret is not believed to hide it: nothing of it is kept, neither the value nor a synonym.
func TestASensitiveValueIsNeverKept(t *testing.T) {
	t.Parallel()
	fc, cl := fake(t)
	fc.ControlKey(int16(kmsg.DescribeConfigs), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		r := req.(*kmsg.DescribeConfigsRequest)
		resp := r.ResponseKind().(*kmsg.DescribeConfigsResponse)
		for _, res := range r.Resources {
			value := "witness-secret"
			e := kmsg.NewDescribeConfigsResponseResourceConfig()
			e.Name, e.Value, e.IsSensitive, e.ReadOnly = "ssl.keystore.password", &value, true, true
			sy := kmsg.NewDescribeConfigsResponseResourceConfigConfigSynonym()
			sy.Name, sy.Value = e.Name, &value
			e.ConfigSynonyms = append(e.ConfigSynonyms, sy)
			out := kmsg.NewDescribeConfigsResponseResource()
			out.ResourceType, out.ResourceName = res.ResourceType, res.ResourceName
			out.Configs = append(out.Configs, e)
			resp.Resources = append(resp.Resources, out)
		}
		return resp, nil, true
	})
	one, err := cl.BrokerConfigWithSynonyms(context.Background(), 0)
	if err != nil {
		t.Fatal(err)
	}
	all, _, err := cl.BrokerConfigs(context.Background(), []int32{0})
	if err != nil {
		t.Fatal(err)
	}
	for name, m := range map[string]map[string]ConfigValue{"one": one, "all": all["0"]} {
		v, ok := m["ssl.keystore.password"]
		if !ok || !v.Sensitive || !v.ReadOnly || strings.Contains(fmt.Sprintf("%+v", v), "witness") {
			t.Errorf("%s: %+v", name, v)
		}
	}
}

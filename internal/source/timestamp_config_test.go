package source

import (
	"math"
	"testing"

	"koncierge/internal/kafkaclient"
)

// The effective message.timestamp.after.max.ms and message.timestamp.type are kept whatever source sets them, and are absent when the
// configuration did not give them (a broker before 3.6, a refusal): nothing is then said of the limit.
func TestTopicConfigKeepsTheTimestampLimitAndType(t *testing.T) {
	c := reduceTopicConfig(map[string]kafkaclient.ConfigValue{
		"message.timestamp.after.max.ms": {Value: "3600000", Source: "DEFAULT_CONFIG"},
		"message.timestamp.type":         {Value: "LogAppendTime", Source: "DYNAMIC_TOPIC_CONFIG"},
		"cleanup.policy":                 {Value: "compact,delete", Source: "DEFAULT_CONFIG"},
	})
	if c.cleanup != "compact,delete" {
		t.Errorf("cleanup.policy: %q", c.cleanup)
	}
	if c.tsAfterMax == nil || *c.tsAfterMax != 3600000 || c.tsType != "LogAppendTime" {
		t.Errorf("read: %v %q", c.tsAfterMax, c.tsType)
	}
	c = reduceTopicConfig(map[string]kafkaclient.ConfigValue{"message.timestamp.after.max.ms": {Value: "9223372036854775807"}})
	if c.tsAfterMax == nil || *c.tsAfterMax != math.MaxInt64 {
		t.Errorf("no limit: %v", c.tsAfterMax)
	}
	c = reduceTopicConfig(map[string]kafkaclient.ConfigValue{"message.timestamp.after.max.ms": {Value: "x"}, "message.timestamp.type": {Value: "CreateTime", Sensitive: true}})
	if c.tsAfterMax != nil || c.tsType != "" {
		t.Errorf("unread: %v %q", c.tsAfterMax, c.tsType)
	}
}

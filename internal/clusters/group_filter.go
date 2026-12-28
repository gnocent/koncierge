package clusters

import (
	"regexp"
	"slices"
	"strconv"
	"strings"

	"koncierge/internal/source"
)

var filterNumber = regexp.MustCompile(`(?i)^p?(\d+)$`)

// groupFilter is the filter q of the page of a consumer group, the rules of web/src/lib/groupFilter.ts and the families:
// which partitions it keeps, given the member that holds each (zero when none does); nil without a filter. topics are
// those that the group reads and holders the members that hold their partitions. The exact name of a topic keeps it
// alone, the exact name of a family its topics, the exact name of a machine or of a member (its client.id and the last
// four letters of its id) what it holds, « p5 » or « 5 » this partition of every topic; else what the topic, the machine,
// the name of the member or its instance id hold, whatever the case.
func groupFilter(q string, topics []string, family func(string) string, holders []source.Member) func(topic string, partition int32, m source.Member) bool {
	q = strings.TrimSpace(q)
	if q == "" {
		return nil
	}
	if slices.Contains(topics, q) {
		return func(topic string, _ int32, _ source.Member) bool { return topic == q }
	}
	if slices.ContainsFunc(topics, func(t string) bool { return family(t) == q }) {
		return func(topic string, _ int32, _ source.Member) bool { return family(topic) == q }
	}
	if slices.ContainsFunc(holders, func(m source.Member) bool { return m.ClientHost == q }) {
		return func(_ string, _ int32, m source.Member) bool { return m.ClientHost == q }
	}
	if slices.ContainsFunc(holders, func(m source.Member) bool { return memberName(m) == q }) {
		return func(_ string, _ int32, m source.Member) bool { return memberName(m) == q }
	}
	if m := filterNumber.FindStringSubmatch(q); m != nil {
		n, err := strconv.Atoi(m[1])
		return func(_ string, partition int32, _ source.Member) bool { return err == nil && int(partition) == n }
	}
	low := strings.ToLower(q)
	return func(topic string, _ int32, m source.Member) bool {
		return slices.ContainsFunc([]string{topic, m.ClientHost, memberName(m), m.InstanceID}, func(v string) bool {
			return strings.Contains(strings.ToLower(v), low)
		})
	}
}

// memberName is the name of a member as the page of a consumer group writes it; empty for a partition held by nobody.
func memberName(m source.Member) string {
	if m.ID == "" {
		return ""
	}
	return m.ClientID + " · " + m.ID[max(len(m.ID)-4, 0):]
}

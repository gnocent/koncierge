package diag

import "regexp"

// The order matters: the first expression that matches names the domain.
var configDomains = []struct {
	name string
	keys *regexp.Regexp
}{
	{"security", regexp.MustCompile(`^(ssl|sasl|security|authorizer|super\.users|allow\.everyone|principal|delegation|password\.encoder|connections\.max\.reauth|early\.start|listener\.name|zookeeper\.ssl|zookeeper\.set\.acl)`)},
	{"groups", regexp.MustCompile(`^(group|offsets|offset|consumer|share|streams|transaction|transactional|producer)\b`)},
	{"replication", regexp.MustCompile(`^(replica|replication|leader|follower|num\.replica|default\.replication|min\.insync|auto\.leader|unclean|controlled\.shutdown|inter\.broker\.protocol|num\.recovery|alter\.log\.dirs|alter\.config)`)},
	{"storage", regexp.MustCompile(`^(log|remote|metadata\.log|metadata\.max|file|fetch\.purgatory|delete\.records|background)`)},
	{"network", regexp.MustCompile(`^(listeners?|advertised|num\.network|num\.io|socket|queued|connections?|max\.connections?|max\.incremental|max\.request|request|inter\.broker\.listener|controller\.listener|control\.plane|client\.quota|quota|fetch|early|host|port)`)},
	{"topics", regexp.MustCompile(`^(auto\.create|num\.partitions|delete\.topic|create\.topic|message|compression|cordoned|max\.message|purgatory)`)},
}

// ConfigDomain says which part of a broker a setting tunes: security, groups, replication, storage, network or topics,
// and broker for the rest.
func ConfigDomain(key string) string {
	for _, d := range configDomains {
		if d.keys.MatchString(key) {
			return d.name
		}
	}
	return "broker"
}

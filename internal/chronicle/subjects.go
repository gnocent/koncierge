package chronicle

import (
	"encoding/json"
	"strings"
)

// ACLAbout says whether an event acl_added or acl_removed (its details, as the collection writes them) is about an object:
// an ACL of topics covers a topic by its exact name, by a prefix (KIP-290) or by "*"; an ACL of groups names its group.
// The subject of such an event is not enough: it is the name of the resource, which a topic and a group may share.
func ACLAbout(o Object, details []byte) bool {
	var d struct {
		Type    string `json:"resource_type"`
		Name    string `json:"resource_name"`
		Pattern string `json:"pattern"`
	}
	if json.Unmarshal(details, &d) != nil {
		return false
	}
	switch {
	case o.Kind == KindTopic && d.Type == "topic":
		if d.Pattern == "prefixed" {
			return strings.HasPrefix(o.Name, d.Name)
		}
		return d.Name == o.Name || d.Name == "*"
	case o.Kind == KindGroup && d.Type == "group":
		if d.Pattern == "prefixed" { // KIP-290: "bill" covers "billing"
			return strings.HasPrefix(o.Name, d.Name)
		}
		return d.Name == o.Name || d.Name == "*"
	}
	return false
}

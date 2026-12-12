package clusters

import (
	"math"
	"strconv"
	"strings"
)

// Readable is the form of a configuration value that the screen and the MCP show, with no language: what kind of
// value it is, the number brought back to a base unit, and a code for what is not a number. It is computed here,
// once, from the key (and the type Kafka gives it): the web and the MCP only format and translate it.
type Readable struct {
	// Kind: duration (Value in milliseconds), bytes (Value in bytes), ratio (Value in percent), count (a
	// number with no unit), bool, enum, list, text.
	Kind  string   `json:"kind"`
	Value *float64 `json:"value,omitempty"`
	// Code names a special value: unlimited (-1, or the largest number Kafka holds, where it means no limit),
	// same_as_retention (-2 of local.retention.*), derived (-1 of remote.copy.lag.*: taken from the local
	// retention), never_forced (the largest number of flush.*: no forced flush), true and false for a bool,
	// the value itself for an enum.
	Code  string   `json:"code,omitempty"`
	Items []string `json:"items,omitempty"` // the elements of a list
}

const longMax = "9223372036854775807" // Long.MAX_VALUE, what Kafka uses for "never" and "no limit"

// Settings of a topic whose unit the name does not say, or whose special values are not the usual ones.
var (
	topicBools = map[string]bool{
		"preallocate": true, "unclean.leader.election.enable": true, "message.downconversion.enable": true,
		"remote.storage.enable": true, "remote.log.copy.disable": true, "remote.log.delete.on.disable": true,
		"errors.deadletterqueue.group.enable": true,
	}
	topicEnums = map[string]bool{"compression.type": true, "message.timestamp.type": true}
	topicLists = map[string]bool{
		"cleanup.policy": true, "leader.replication.throttled.replicas": true, "follower.replication.throttled.replicas": true,
	}
	topicRatios = map[string]bool{"min.cleanable.dirty.ratio": true}
	// flush.* : the largest number is "never forced", not "no limit".
	topicNeverForced = map[string]bool{"flush.ms": true, "flush.messages": true}
)

// readableValue gives the readable form of a value; nil when there is nothing to add to the raw text (a
// sensitive value, or a number that does not parse where one is expected).
func readableValue(key, typ, raw string, sensitive bool) *Readable {
	if sensitive || typ == "PASSWORD" {
		return nil
	}
	switch {
	case topicBools[key] || typ == "BOOLEAN" || strings.HasSuffix(key, ".enable"):
		if raw == "true" || raw == "false" {
			return &Readable{Kind: "bool", Code: raw}
		}
		return nil
	case topicEnums[key]:
		return &Readable{Kind: "enum", Code: raw}
	case topicLists[key] || typ == "LIST":
		r := &Readable{Kind: "list"}
		for _, it := range strings.Split(raw, ",") {
			if it = strings.TrimSpace(it); it != "" {
				r.Items = append(r.Items, it)
			}
		}
		return r
	case topicRatios[key] || strings.HasSuffix(key, ".ratio"):
		f, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
		if err != nil {
			return nil
		}
		return numberOf("ratio", f*100)
	}
	raw = strings.TrimSpace(raw) // Kafka trims what it reads as a number
	unit, factor := configUnitOf(key)
	if unit == "" {
		switch typ {
		case "INT", "LONG", "SHORT":
			unit, factor = "count", 1
		default:
			if typ == "" || typ == "STRING" || typ == "CLASS" || typ == "DOUBLE" {
				return &Readable{Kind: "text"}
			}
			return nil
		}
	}
	if raw == longMax {
		if topicNeverForced[key] {
			return &Readable{Kind: unit, Code: "never_forced"}
		}
		return &Readable{Kind: unit, Code: "unlimited"}
	}
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return nil
	}
	switch {
	case n == -2 && strings.HasPrefix(key, "local.retention."):
		return &Readable{Kind: unit, Code: "same_as_retention"}
	case n == -1 && strings.HasPrefix(key, "remote.copy.lag."):
		return &Readable{Kind: unit, Code: "derived"}
	case n == -1 && unit != "count":
		return &Readable{Kind: unit, Code: "unlimited"}
	}
	return numberOf(unit, float64(n)*factor)
}

func numberOf(kind string, v float64) *Readable {
	if math.IsInf(v, 0) || math.IsNaN(v) {
		return nil
	}
	return &Readable{Kind: kind, Value: &v}
}

// configUnitOf tells the kind and the factor to the base unit (milliseconds, bytes) that the name of a key gives: the
// ending of the name, as Kafka writes them (retention.ms, log.retention.hours, segment.bytes).
func configUnitOf(key string) (kind string, factor float64) {
	switch {
	case strings.HasSuffix(key, ".ms"):
		return "duration", 1
	case strings.HasSuffix(key, ".seconds"), strings.HasSuffix(key, ".sec"):
		return "duration", 1000
	case strings.HasSuffix(key, ".minutes"):
		return "duration", 60 * 1000
	case strings.HasSuffix(key, ".hours"):
		return "duration", 3600 * 1000
	case strings.HasSuffix(key, ".bytes"):
		return "bytes", 1
	case key == "flush.messages":
		return "count", 1
	}
	return "", 0
}

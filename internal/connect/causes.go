package connect

import (
	"regexp"
	"strings"
)

// Cause is what a trace of a failure probably comes from: a pattern of the table below, recognised in one of its lines. It is a
// lead to check, not a certainty. Line is the line that was recognised, cleaned of the secrets (for the screen only: what leaves for the
// assistant is the code and the exception class); Rank is 1 for the deepest cause recognised, 2 for the next one up, and so on.
type Cause struct {
	Code      string   `json:"code"`
	Exception string   `json:"exception"`
	Line      string   `json:"line"`
	Rank      int      `json:"rank"`
	Gestures  []string `json:"gestures"`
}

// The gestures that a cause points at, which the interface words: restart_task (the tasks that failed), edit_config (change the
// configuration of the connector: a dead letter queue, a converter, a credential), read_message (open the message at the position of its
// group), open_acls (the rights of the principal of Connect), open_topic.
const (
	GestureRestartTask = "restart_task"
	GestureEditConfig  = "edit_config"
	GestureReadMessage = "read_message"
	GestureOpenACLs    = "open_acls"
	GestureOpenTopic   = "open_topic"
)

type causePattern struct {
	code     string
	re       *regexp.Regexp
	gestures []string
}

func pattern(code, re string, gestures ...string) causePattern {
	return causePattern{code, regexp.MustCompile(`(?i)` + re), gestures}
}

// causes is the table, from the most specific pattern to the most general: a line takes the first that it matches. It is written in
// Koncierge, the same for everyone.
var causes = []causePattern{
	pattern("unreadable_message", `unknown magic byte|error deserializing|error retrieving avro|schema \d+ not found|error code: ?40403|JsonParseException|unrecognized token|malformed (json|avro)|invalid utf`,
		GestureReadMessage, GestureEditConfig, GestureRestartTask),
	pattern("schema_incompatible", `schema being registered is incompatible|incompatible schema|error code: ?409|SchemaProjectorException|schema.*(is|are) not compatible`,
		GestureReadMessage, GestureRestartTask),
	pattern("message_too_large", `RecordTooLargeException|MessageSizeTooLarge|larger than the maximum|request entity too large|\b413\b|immense term|max_content_length`,
		GestureReadMessage, GestureEditConfig),
	pattern("plugin_missing", `ClassNotFoundException|NoClassDefFoundError|failed to find any class that implements|class .* could not be found`,
		GestureEditConfig),
	pattern("topic_missing", `UnknownTopicOrPartition|topic .*(not present in metadata|does not exist)|topics? .* not found`,
		GestureOpenTopic, GestureRestartTask),
	pattern("kafka_acl", `TopicAuthorizationException|GroupAuthorizationException|ClusterAuthorizationException|not authorized to access|SaslAuthenticationException`,
		GestureOpenACLs, GestureRestartTask),
	pattern("invalid_config", `ConfigException|missing required configuration|invalid value .* for configuration|couldn't find or create file`,
		GestureEditConfig),
	pattern("timeout", `TimeoutException|timed? ?out|timeout expired`,
		GestureRestartTask),
	pattern("target_unreachable", `connection refused|UnknownHostException|NoRouteToHost|network is unreachable|connection reset|unable to connect|SocketException|no route to host|could not connect`,
		GestureRestartTask),
	pattern("target_auth", `authentication failed|access denied|login failed|invalid credentials|bad credentials|\bORA-01017\b|\b401\b|unauthorized|security_exception`,
		GestureEditConfig, GestureRestartTask),
	pattern("target_rejected", `mapper_parsing|cluster_block|BatchUpdateException|IntegrityConstraintViolation|constraint .*violat|violates|duplicate (entry|key)|data too long|DataTruncation|rejected|bulk request failed`,
		GestureReadMessage, GestureEditConfig, GestureRestartTask),
	pattern("data_conversion", `DataException|converting .* to kafka connect data|ClassCastException|SchemaBuilderException|cannot (cast|convert)|invalid type for`,
		GestureReadMessage, GestureEditConfig, GestureRestartTask),
}

// Codes are the codes of the table, in its order: what the interface and the assistant name.
func Codes() []string {
	out := make([]string, len(causes))
	for i, c := range causes {
		out[i] = c.code
	}
	return out
}

// causeLine is a line of a trace that names an exception: the first one, and each "Caused by:".
var causeLine = regexp.MustCompile(`^([A-Za-z_$][\w$]*(?:\.[A-Za-z_$][\w$]*)*)(?::\s*(.*))?$`)

// Classify says what a trace probably comes from, the deepest cause first. A line is read once (it takes the first pattern that
// matches), and a code is given once, at its deepest line. A trace with no known pattern gives none.
func Classify(trace string) []Cause {
	type frame struct{ class, text string }
	var frames []frame
	for i, raw := range strings.Split(trace, "\n") {
		line := strings.TrimSpace(raw)
		if i > 0 {
			rest, ok := strings.CutPrefix(line, "Caused by: ")
			if !ok {
				continue
			}
			line = rest
		}
		if line == "" {
			continue
		}
		class := ""
		if m := causeLine.FindStringSubmatch(line); m != nil {
			class = m[1]
		} else if head, _, ok := strings.Cut(line, ":"); ok && !strings.ContainsAny(head, " \t") {
			class = head
		}
		frames = append(frames, frame{class, line})
	}
	var out []Cause
	seen := map[string]bool{}
	for i := len(frames) - 1; i >= 0; i-- {
		for _, p := range causes {
			if !p.re.MatchString(frames[i].text) {
				continue
			}
			if !seen[p.code] {
				seen[p.code] = true
				out = append(out, Cause{Code: p.code, Exception: frames[i].class, Line: scrub(frames[i].text, nil), Rank: len(out) + 1, Gestures: append([]string(nil), p.gestures...)})
			}
			break
		}
	}
	return out
}

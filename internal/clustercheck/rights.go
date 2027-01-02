package clustercheck

import (
	"context"
	"os"
	"slices"
	"strings"
	"time"

	"koncierge/internal/config"
	"koncierge/internal/kafkaclient"
	"koncierge/internal/security"
)

// States of a right tile: unknown says that the check could not prove it either way.
const (
	RightOK      = "ok"
	RightMissing = "missing"
	RightUnknown = "unknown"
	// RightPartial and RightNone are the states of the tile of the messages only: the right is given on some of the topics (Have of
	// Of), or there is no topic to try it on.
	RightPartial = "partial"
	RightNone    = "none"
)

// Codes of the tiles, in the order Rights gives them.
const (
	TileTopics        = "topics"
	TileGroups        = "groups"
	TileBrokerConfigs = "broker_configs"
	TileTopicConfigs  = "topic_configs"
	TileACLs          = "acls"
	TileLogDirs       = "log_dirs"
	// TileMessages is always the seventh tile: the right to read the messages, optional, tried without reading any.
	TileMessages = "messages"
)

// RightTile is one thing Koncierge reads, and whether the account of the client may. For a missing
// right, Command is the kafka-acls.sh line that grants it. So it is for a right that is not proved because the account sees nothing
// (the state unknown of the topics, the groups and the configurations of the topics, when no line failed) and for the messages
// when the account sees no topic (none): Kafka answers an empty list, not a refusal. helpsUnproved says when those two are given.
type RightTile struct {
	Code    string `json:"code"`
	State   string `json:"state"`
	Cause   string `json:"cause,omitempty"`
	Command string `json:"command,omitempty"`
	// Have and Of count the topics that the account may read, out of those that it sees, for the state partial of the tile messages.
	Have int `json:"have,omitempty"`
	Of   int `json:"of,omitempty"`
}

// tileDef says which lines of Client.Check a tile sums up, and what grants it.
type tileDef struct {
	code      string
	steps     []string // CheckLine.Step
	operation string
	resource  security.ResourceType
	name      string
}

var tileDefs = []tileDef{
	{TileTopics, []string{"topics", "offsets"}, "Describe", security.Topic, security.Wildcard},
	{TileGroups, []string{"groups", "commits"}, "Describe", security.Group, security.Wildcard},
	{TileBrokerConfigs, []string{"broker configurations"}, "DescribeConfigs", security.Cluster, security.ClusterName},
	{TileTopicConfigs, []string{"topic configurations"}, "DescribeConfigs", security.Topic, security.Wildcard},
	{TileACLs, []string{"ACLs"}, "Describe", security.Cluster, security.ClusterName},
	{TileLogDirs, []string{"log dirs"}, "Describe", security.Cluster, security.ClusterName},
}

// Rights reads what the collection needs through the Check of the client and sums it up in seven tiles, the last one being the messages (optional), which it asks of the brokers without reading any.
// It writes nothing on the cluster. When the cluster cannot be joined, every tile is unknown, with
// the cause of the connection. cfg is not modified.
func Rights(ctx context.Context, cfg config.Cluster) []RightTile {
	out := make([]RightTile, len(tileDefs)+1)
	fill := func(cause string) []RightTile {
		for i, d := range tileDefs {
			out[i] = RightTile{Code: d.code, State: RightUnknown, Cause: cause}
		}
		out[len(tileDefs)] = RightTile{Code: TileMessages, State: RightUnknown, Cause: cause}
		return out
	}
	cfg = withPasswords(cfg)
	// The check reads one message unless the messages are off: this step reads none, and goes faster.
	noMessages := false
	cfg.Messages.Enabled = &noMessages
	cl, err := kafkaclient.New(cfg)
	if err != nil {
		return fill(err.Error())
	}
	defer cl.Close()
	cctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	lines := cl.Check(cctx)
	if len(lines) == 0 || lines[0].State != kafkaclient.CheckOK {
		cause := "connection failed"
		if len(lines) > 0 && lines[0].Detail != "" {
			cause = lines[0].Detail
		}
		return fill(cause)
	}
	byStep := map[string]kafkaclient.CheckLine{}
	for _, l := range lines {
		byStep[l.Step] = l
	}
	principal := principalOf(cfg)
	bootstrap := ""
	if len(cfg.Bootstrap) > 0 {
		bootstrap = cfg.Bootstrap[0]
	}
	// Only SASL says for sure the name that the brokers give: a listener may transform the one of a certificate.
	sure := ""
	if cfg.SASL.Mechanism != "" && cfg.SASL.Username != "" {
		sure = principal
	}
	helped := helpsUnproved(cctx, cl, byStep["ACLs"].State, sure)
	for i, d := range tileDefs {
		t := RightTile{Code: d.code, State: RightOK}
		failed := false
		for _, s := range d.steps {
			l, found := byStep[s]
			if !found {
				continue
			}
			switch l.State {
			case kafkaclient.CheckDenied:
				t.State, t.Cause = RightMissing, l.Detail
			case kafkaclient.CheckFailed, kafkaclient.CheckNone:
				failed = failed || l.State == kafkaclient.CheckFailed
				if t.State != RightMissing {
					t.State, t.Cause = RightUnknown, l.Detail
				}
			}
		}
		if t.State == RightMissing || t.State == RightUnknown && helped && !failed && d.resource != security.Cluster {
			t.Command = grantCommand(bootstrap, principal, d.operation, d.resource, d.name)
		}
		out[i] = t
	}
	out[len(tileDefs)] = messagesTile(cctx, cl, byStep["topics"], bootstrap, principal, helped)
	return out
}

// helpsUnproved says whether the command of a right that is not proved may be given, from the state of the line of the ACLs. Without an
// authorizer kafka-acls.sh fails; and where the brokers let everyone use what has no ACL (allow.everyone.if.no.acl.found), the first
// ACL on every topic, or on every group, closes them to all the other accounts. An account that is refused the ACLs lacks rights. One
// that reads them while no ACL of the cluster names it is a super user, or comes in by that default: it lacks none, and the command
// could only shut the others out. An account whose name is not sure (principal is empty) is taken as named by any ACL of the cluster:
// as soon as there is one, the default opens the cluster to nobody.
func helpsUnproved(ctx context.Context, cl *kafkaclient.Client, line, principal string) bool {
	if line != kafkaclient.CheckOK && line != kafkaclient.CheckNone {
		return line == kafkaclient.CheckDenied
	}
	acls, err := cl.ACLs(ctx)
	return err == nil && slices.ContainsFunc(acls, func(a security.ACL) bool {
		return a.ResourceType == security.Cluster && a.Permission == security.Allow &&
			(principal == "" || a.Principal == principal || a.Principal == security.WildcardPrincipal)
	})
}

// grantCommand is the command of kafka-acls.sh that grants one operation on one resource to the account (the names between
// apostrophes, the admin account of the tool), an option a line: on one, a narrow box cuts an option in two.
func grantCommand(bootstrap, principal, operation string, resource security.ResourceType, name string) string {
	return security.ACLCommands(bootstrap, []security.ACL{{ResourceType: resource, Pattern: security.Literal, Name: name,
		Principal: principal, Host: security.Wildcard, Operation: security.Operation(operation), Permission: security.Allow}}, false)[0]
}

// messagesTile asks the brokers which of the topics that the account sees it may read (the operations authorized of each, super.users
// included). No message is read, no group is touched, nothing is written. The topics whose name starts with __ are the brokers' own and
// are not counted.
func messagesTile(ctx context.Context, cl *kafkaclient.Client, topicsLine kafkaclient.CheckLine, bootstrap, principal string, helped bool) RightTile {
	t := RightTile{Code: TileMessages}
	unknown := func(cause string) RightTile {
		t.State, t.Cause = RightUnknown, cause
		return t
	}
	if err := ctx.Err(); err != nil {
		return unknown("the step ran out of time: " + err.Error())
	}
	ops, err := cl.AuthorizedOperations(ctx, nil)
	if err != nil {
		return unknown(err.Error())
	}
	if !ops.TopicsKnown {
		if topicsLine.State == kafkaclient.CheckNone {
			t.State, t.Cause = RightNone, topicsLine.Detail
			if helped {
				t.Command = grantCommand(bootstrap, principal, "Read", security.Topic, security.Wildcard)
			}
			return t
		}
		cause := ops.Err
		if cause == "" {
			cause = "the brokers do not say which operations are authorized"
		}
		return unknown(cause)
	}
	for name, granted := range ops.Topics {
		if strings.HasPrefix(name, "__") {
			continue
		}
		t.Of++
		if slices.Contains(granted, "Read") {
			t.Have++
		}
	}
	switch {
	case t.Of == 0:
		t.State, t.Cause = RightNone, "no topic to try"
		if helped {
			t.Command = grantCommand(bootstrap, principal, "Read", security.Topic, security.Wildcard)
		}
	case t.Have == t.Of:
		t.State = RightOK
	case t.Have == 0:
		t.State = RightMissing
	default:
		t.State = RightPartial
	}
	if t.State == RightMissing || t.State == RightPartial {
		t.Command = grantCommand(bootstrap, principal, "Read", security.Topic, security.Wildcard)
	}
	return t
}

// principalOf is the name Kafka gives the client: the principal of the settings, the SASL user, the
// subject of the certificate, or a placeholder to replace.
func principalOf(cfg config.Cluster) string {
	user := func(s string) string {
		if strings.HasPrefix(s, "User:") {
			return s
		}
		return "User:" + s
	}
	switch {
	case cfg.SASL.Mechanism != "" && cfg.SASL.Username != "":
		return user(cfg.SASL.Username)
	case cfg.Principal != "":
		return user(cfg.Principal)
	}
	if s, err := kafkaclient.ClientCertSubject(cfg.TLS); err == nil && s != "" {
		return user(s)
	}
	return "User:<principal>"
}

// withPasswords reads the passwords that the settings give by file, as Security does.
func withPasswords(cfg config.Cluster) config.Cluster {
	pwd := func(inline, file string) string {
		if inline == "" && file != "" {
			if b, err := os.ReadFile(file); err == nil {
				return strings.TrimRight(string(b), "\r\n")
			}
		}
		return inline
	}
	cfg.TLS.TruststorePassword = pwd(cfg.TLS.TruststorePassword, cfg.TLS.TruststorePasswordFile)
	cfg.TLS.KeystorePassword = pwd(cfg.TLS.KeystorePassword, cfg.TLS.KeystorePasswordFile)
	cfg.SASL.Password = pwd(cfg.SASL.Password, cfg.SASL.PasswordFile)
	return cfg
}

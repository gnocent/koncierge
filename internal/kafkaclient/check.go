package kafkaclient

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kversion"

	"koncierge/internal/config"
	"koncierge/internal/security"
)

// checkSample bounds what a check reads object by object: it says whether a
// right exists, it does not read the cluster twice.
const checkSample = 200

// Sides of a check line.
const (
	CheckOK     = "ok"
	CheckDenied = "denied" // a right is missing
	CheckFailed = "failed" // something else went wrong
	CheckNone   = "none"   // nothing to read here: the right is not proved
)

// CheckLine is one thing Koncierge needs from a cluster, and what it got.
type CheckLine struct {
	Step   string // what is read
	Right  string // the ACL it takes
	State  string
	Detail string
	Took   time.Duration
}

// refused says whether an error comes from a missing right.
func refused(err error) bool {
	return errors.Is(err, kerr.TopicAuthorizationFailed) || errors.Is(err, kerr.GroupAuthorizationFailed) ||
		errors.Is(err, kerr.ClusterAuthorizationFailed)
}

func side(err error) string {
	switch {
	case err == nil:
		return CheckOK
	case refused(err):
		return CheckDenied
	}
	return CheckFailed
}

// Check reads, one by one, what the collection needs, and says which rights
// are missing. It writes nothing on the cluster.
func (c *Client) Check(ctx context.Context) []CheckLine {
	var out []CheckLine
	add := func(step, right string, read func() (string, string, error)) {
		start := time.Now()
		detail, state, err := read()
		line := CheckLine{Step: step, Right: right, State: state, Detail: detail, Took: time.Since(start)}
		if err != nil {
			line.State, line.Detail = side(err), err.Error()
		}
		out = append(out, line)
	}

	var md Metadata
	add("connection", "", func() (string, string, error) {
		versions, err := c.adm.ApiVersions(ctx)
		if err != nil {
			return "", "", err
		}
		guess := ""
		versions.Each(func(v kadm.BrokerApiVersions) {
			if v.Err == nil && guess == "" {
				guess = kversion.FromApiVersionsResponse(v.Raw()).VersionGuess()
			}
		})
		if md, err = c.Metadata(ctx); err != nil {
			return "", "", err
		}
		return fmt.Sprintf("%d brokers, Kafka %s", len(md.Brokers), guess), CheckOK, nil
	})
	if out[0].State != CheckOK {
		return out
	}

	names := slices.Sorted(maps.Keys(md.Topics))
	sample := names[:min(len(names), checkSample)]
	add("topics", "Describe on the topics", func() (string, string, error) {
		if len(names) == 0 {
			return "no topic listed: nothing to read, or no Describe on any", CheckNone, nil
		}
		return fmt.Sprintf("%d topics", len(names)), CheckOK, nil
	})
	// The finalized features of Kafka 4.x (one ApiVersions request): a cluster without any is not
	// an error, and a broker that does not answer is a failure the page of the cluster shows as
	// "not read".
	add("features", "", func() (string, string, error) {
		f, err := c.Features(ctx)
		if err != nil {
			return "", "", err
		}
		if len(f.Levels) == 0 {
			return "no feature finalized", CheckNone, nil
		}
		return f.Summary(), CheckOK, nil
	})
	add("quorum", "Describe on the cluster", func() (string, string, error) {
		q, err := c.Quorum(ctx)
		if errors.Is(err, ErrNoQuorum) {
			return "not available: refused, or not KRaft", CheckNone, nil
		}
		if err != nil {
			return "", "", err
		}
		return fmt.Sprintf("leader %d, %d voters", q.LeaderID, len(q.Voters)), CheckOK, nil
	})
	add("topic configurations", "DescribeConfigs on the topics", func() (string, string, error) {
		if len(sample) == 0 {
			return "no topic to read", CheckNone, nil
		}
		cfgs, errs, err := c.TopicConfigs(ctx, sample)
		return reading(len(sample), cfgs, errs, err, "topics")
	})
	add("broker configurations", "DescribeConfigs on the cluster", func() (string, string, error) {
		ids := make([]int32, 0, len(md.Brokers))
		for _, b := range md.Brokers {
			ids = append(ids, b.ID)
		}
		cfgs, errs, err := c.BrokerConfigs(ctx, ids)
		return reading(len(ids), cfgs, errs, err, "brokers")
	})
	add("log dirs", "Describe on the cluster", func() (string, string, error) {
		dirs, err := c.LogDirs(ctx)
		if err != nil {
			return "", "", err
		}
		for _, d := range dirs {
			if d.Err != nil {
				return "", "", d.Err
			}
		}
		return fmt.Sprintf("%d directories", len(dirs)), CheckOK, nil
	})
	add("reassignments", "Describe on the cluster", func() (string, string, error) {
		moves, err := c.Reassignments(ctx)
		if errors.Is(err, ErrNoReassignments) {
			return "", "", kerr.ClusterAuthorizationFailed
		}
		if err != nil {
			return "", "", err
		}
		return fmt.Sprintf("%d running", len(moves)), CheckOK, nil
	})
	add("offsets", "Describe on the topics", func() (string, string, error) {
		if len(sample) == 0 {
			return "no topic to read", CheckNone, nil
		}
		ends, partial, err := c.EndOffsets(ctx, sample)
		if err != nil {
			return "", "", err
		}
		if len(partial) > 0 {
			return "", "", partial[0]
		}
		return fmt.Sprintf("%d topics", len(ends)), CheckOK, nil
	})
	var groups []string
	add("groups", "Describe on the groups", func() (string, string, error) {
		listed, errs, err := c.ListGroups(ctx)
		if err != nil {
			return "", "", err
		}
		if len(errs) > 0 {
			return "", "", errs[0]
		}
		groups = slices.Sorted(maps.Keys(listed))
		if len(groups) == 0 {
			return "no group listed: none yet, or no Describe on any", CheckNone, nil
		}
		return fmt.Sprintf("%d groups", len(groups)), CheckOK, nil
	})
	add("commits", "Describe on the groups", func() (string, string, error) {
		if len(groups) == 0 {
			return "no group to read", CheckNone, nil
		}
		read, errs, err := c.Commits(ctx, groups[:min(len(groups), checkSample)])
		// A group is refused when its coordinator is asked for: every request failed, and the errors of the groups say why.
		if err != nil && len(errs) == 0 {
			return "", "", err
		}
		return partly(len(read), errs, "groups")
	})
	// The ACLs are read by the screen Security and by the preview of every
	// change of the security: either the account may list them, the cluster
	// has no authorizer (nothing is refused, no ACL to read), or a right is
	// missing.
	add("ACLs", "Describe on the cluster", func() (string, string, error) {
		acls, err := c.ACLs(ctx)
		switch {
		case err == nil:
			if unnamed := unnamedPrincipal(c.cfg, acls); unnamed != "" {
				return fmt.Sprintf("%d ACLs readable, but %s", len(acls), unnamed), CheckNone, nil
			}
			return fmt.Sprintf("%d ACLs readable", len(acls)), CheckOK, nil
		case errors.Is(err, security.ErrNoAuthorizer):
			return "no authorizer on this cluster: nothing is refused, there is no ACL to read", CheckNone, nil
		case errors.Is(err, security.ErrDenied):
			// The collection reads them too, to tell the changes made outside Koncierge.
			return err.Error() + "; the changes of the ACLs will not be followed", CheckDenied, nil
		}
		return "", "", err
	})
	if c.cfg.Actions.Enabled {
		add("placement", "Alter and AlterConfigs on the cluster, AlterConfigs on the topics", func() (string, string, error) {
			rights, err := c.clusterRights(ctx)
			if err != nil {
				return "", "", err
			}
			for _, op := range []kadm.ACLOperation{kadm.OpAlter, kadm.OpAlterConfigs} {
				if !slices.Contains(rights, op) {
					return "", "", fmt.Errorf("no %s: %w", op, kerr.ClusterAuthorizationFailed)
				}
			}
			if len(sample) > 0 {
				topics, err := c.adm.Metadata(kadm.WithAuthorizedOps(ctx), sample...)
				if err != nil {
					return "", "", err
				}
				for _, name := range sample {
					if !slices.Contains(topics.Topics[name].AuthorizedOperations, kadm.OpAlterConfigs) {
						return "", "", fmt.Errorf("no AlterConfigs on %s: %w", name, kerr.TopicAuthorizationFailed)
					}
				}
			}
			return "may move replicas and set throttles", CheckOK, nil
		})
	}
	if c.cfg.MessagesEnabled() {
		add("messages", "Read on the topics", func() (string, string, error) {
			if len(names) == 0 {
				return "no topic to read", CheckNone, nil
			}
			return c.readOne(ctx, md, sample)
		})
	}
	return out
}

// unnamedPrincipal words the case of a cluster reached by a client certificate whose principal key
// no ACL names ("" otherwise): the key is believed as written, and one that Kafka does not give the
// certificate (elements of the name in another order, a rare field) protects another account. A
// super user has no ACL, so it is a hint, not a failure.
func unnamedPrincipal(cfg config.Cluster, acls []security.ACL) string {
	if !cfg.ByCertificate() || cfg.Principal == "" {
		return ""
	}
	principal := cfg.Principal
	if !strings.HasPrefix(principal, "User:") {
		principal = security.Principal(principal)
	}
	for _, a := range acls {
		if a.Principal == principal {
			return ""
		}
	}
	return fmt.Sprintf("no ACL names the principal %s: check it against the subject shown above, as the ACLs write it (a super user has none)", principal)
}

// readOneWait is how long a check waits for the message that it reads.
var readOneWait = 10 * time.Second

// readOne fetches one message of the first topic that holds some.
func (c *Client) readOne(ctx context.Context, md Metadata, topics []string) (string, string, error) {
	ends, _, err := c.EndOffsets(ctx, topics)
	if err != nil {
		return "", "", err
	}
	for _, topic := range topics {
		for p, end := range ends[topic] {
			if end == 0 {
				continue
			}
			read := fmt.Sprintf("%s/%d", topic, p)
			scan, cancel := context.WithTimeout(ctx, readOneWait)
			defer cancel()
			if err := c.ScanOne(scan, topic, p, end-1); err != nil {
				if ctx.Err() == nil && errors.Is(err, context.DeadlineExceeded) {
					// Nothing came: neither a message nor a refusal. No right is proved.
					return fmt.Sprintf("no message read within %d s", int(readOneWait.Seconds())), CheckNone, nil
				}
				return "", "", err
			}
			return "read one message of " + read, CheckOK, nil
		}
	}
	return "every topic is empty", CheckNone, nil
}

// reading words what came back of a reading of asked objects by configuration:
// got holds those read, refused those a broker refused, lost is the error of
// what did not come at all (a broker that did not answer within the delay). A
// right that is missing comes first, as in partly. Objects that did not answer,
// with others read, are said and are no failure: the broker may be down, which
// is no right missing, and the collection goes on with the rest. Nothing read is
// a failure of the step.
func reading(asked int, got Configs, refused map[string]error, lost error, what string) (string, string, error) {
	if lost == nil || len(refused) > 0 {
		return partly(len(got), refused, what)
	}
	if len(got) == 0 {
		return "", "", lost
	}
	first, _, _ := strings.Cut(lost.Error(), "\n")
	return fmt.Sprintf("%d of %d %s did not answer (%s)", max(asked-len(got), 1), asked, what, first), CheckOK, nil
}

// partly words what came back of a list of objects: refused for some is a
// right missing, and the line says how many.
func partly(read int, errs map[string]error, what string) (string, string, error) {
	if len(errs) == 0 {
		return fmt.Sprintf("%d %s", read, what), CheckOK, nil
	}
	names := slices.Sorted(maps.Keys(errs))
	first := errs[names[0]]
	if !refused(first) {
		return "", "", first
	}
	return fmt.Sprintf("%d of %d %s refused, first %s", len(errs), read+len(errs), what, strings.TrimSpace(names[0])), CheckDenied, nil
}

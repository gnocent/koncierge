package assistant

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"

	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"koncierge/internal/config"
	"slices"

	"koncierge/internal/auth"
)

// clusterTools are the check and the add of a cluster that is not saved yet: the routes of the assistant "Add a cluster" of the
// interface, with their own checks and codes, run for a super administrator. The tools never take a password.
func clusterTools() []*Tool {
	cluster := prop("object", "The cluster in the JSON keys of the configuration (id or name, bootstrap, sasl, tls, ...); files are named by path, a secret is never written in it.")
	return []*Tool{{
		Name: "check_cluster",
		Description: "Checks a cluster that is not saved yet, one step at a time, as the assistant \"Add a cluster\" does; nothing is written. Steps: addresses (are the bootstrap addresses reachable), " +
			"security (does the connection and the identity hold), rights (what the account may do, whether it may read the messages included: no message is read; a command on every topic or every group, '*', closes them to the other accounts where the brokers let everyone use what has no ACL, allow.everyone.if.no.acl.found: say it with the command), metrics (what the brokers give), " +
			"commands (the lines of the tools of Kafka to make the SCRAM account and to try the connection without Koncierge, written from the cluster given alone: no file is opened, nobody is joined, no password is written). " +
			"When the check would send a secret to an address that is new, it needs the current password, which a tool never takes: the answer is then the error current_password_required, and the person goes through the assistant of the interface. Reserved to a super administrator.",
		Params: object([]string{"step", "cluster"}, map[string]any{
			"step":    enum("The step to run.", "addresses", "security", "rights", "metrics", "commands"),
			"cluster": cluster,
		}),
		run: checkCluster,
	}}
}

// clusterWriteTools is the add of a cluster: it writes (and restarts Koncierge), so it is out of the tools that only read.
func clusterWriteTools() []*Tool {
	cluster := prop("object", "The cluster in the JSON keys of the configuration (id or name, bootstrap, sasl, tls, ...); files are named by path, a secret is never written in it.")
	return []*Tool{{
		Name: "add_cluster",
		Description: "Adds a cluster to Koncierge as the assistant \"Add a cluster\" does. Without confirm true it only tries the add (dry run): nothing is written, and the answer is the summary (the id drawn, the weakenings in weaker) and the announcement that Koncierge restarts to put the cluster in force (restart_announced): " +
			"tell the person, and call again with confirm true only once they agree. With confirm true, when the add needs no password and weakens nothing, it is made, and Koncierge restarts (added true). " +
			"When the add needs the current password or weakens something, nothing is written whatever confirm says: the answer gives the id drawn, the weakenings to confirm (weaker) and a link (link) to the summary of the assistant, filled in, where the person confirms and types their password: say so. " +
			"No secret passes through this tool: a secret written in the cluster (password, truststore_password...) is refused, name a file under the folder of the secrets instead. Reserved to a super administrator: for any other caller nothing is written and the answer is only the link, that a super administrator opens to finish the add.",
		Params: object([]string{"cluster"}, map[string]any{"cluster": cluster,
			"confirm":       prop("boolean", "True once the person has been told that the add restarts Koncierge and agrees; without it the add is only tried."),
			"confirm_token": prop("string", "The confirm_token that the dry run of this very cluster gave; required with confirm true.")}),
		writes: true,
		run:    addCluster,
	}}
}

// clusterCall runs a route of the check or the add of a cluster, for a super administrator.
func (x *exec) clusterCall(path string, body, v any) error {
	sc, ok := x.c.api.(interface {
		CallClusterAdd(ctx context.Context, u auth.User, method, target string, body any) (int, []byte, error)
	})
	if !ok || !x.env.User.Super {
		return errors.New("reserved to a super administrator")
	}
	return x.send(sc.CallClusterAdd, "POST", path, nil, body, v)
}

func candidate(a args) (map[string]any, error) {
	c, _ := a["cluster"].(map[string]any)
	if len(c) == 0 {
		return nil, errors.New("cluster is required: an object in the keys of the configuration")
	}
	return c, nil
}

func checkCluster(x *exec, a args) (any, error) {
	c, err := candidate(a)
	if err != nil {
		return nil, err
	}
	var out any
	err = x.clusterCall("/clusters/check", map[string]any{"step": a.str("step"), "cluster": c}, &out)
	var f *apiFailure
	if errors.As(err, &f) && f.code == "current_password_required" {
		return map[string]any{"error": f.code, "message": "This cluster would send a secret to an address the configuration does not send it to yet: that needs the current password of the person, which a tool never takes. Ask the person to run the check in the assistant \"Add a cluster\" of the interface."}, nil
	}
	return out, err
}

func addCluster(x *exec, a args) (any, error) {
	c, err := candidate(a)
	if err != nil {
		return nil, err
	}
	if err := refuseInlineSecrets(c); err != nil {
		return nil, err
	}
	if a.flag("confirm") && x.env.User.Super && !validConfirmToken(x.env.User.Name, c, a.str("confirm_token")) {
		return nil, errors.New("confirm_token is missing or is not the one of this cluster: make the dry run again (without confirm) on the cluster to add, tell the person, and call again with confirm true and the confirm_token it gives")
	}
	if !x.env.User.Super {
		return x.clusterLink(c, "", nil, false)
	}
	var plan struct {
		ID            string           `json:"id"`
		Weaker        []map[string]any `json:"weaker"`
		NeedsPassword bool             `json:"needs_password"`
	}
	if err := x.clusterCall("/clusters", map[string]any{"cluster": c, "dry_run": true}, &plan); err != nil {
		return nil, err
	}
	if !plan.NeedsPassword && len(plan.Weaker) == 0 {
		if !a.flag("confirm") {
			return map[string]any{"added": false, "id": plan.ID, "weaker": []any{}, "needs_password": false, "restart_announced": true, "confirm_token": confirmToken(x.env.User.Name, c),
				"note": "Nothing is written yet. Adding this cluster restarts Koncierge (a few seconds without service) to put it in force. Tell the person, and call add_cluster again with confirm true and this confirm_token once they agree."}, nil
		}
		var done struct {
			ID      string `json:"id"`
			Restart bool   `json:"restart"`
		}
		if err := x.clusterCall("/clusters", map[string]any{"cluster": c}, &done); err != nil {
			return nil, err
		}
		return map[string]any{"added": true, "id": done.ID, "restart": done.Restart}, nil
	}
	return x.clusterLink(c, plan.ID, plan.Weaker, plan.NeedsPassword)
}

// clusterLink answers with the link of the assistant "Add a cluster", filled in: nothing is written. For a caller that
// is not a super administrator the link is the whole answer: a super administrator opens it to finish the add.
func (x *exec) clusterLink(c map[string]any, id string, weaker []map[string]any, needsPassword bool) (any, error) {
	raw, err := json.Marshal(c)
	if err != nil {
		return nil, err
	}
	note := "Nothing is written. The person opens the link, reads the summary and types their password on that page: no password goes through this tool."
	if !x.env.User.Super {
		note = "Nothing is written: adding a cluster is reserved to a super administrator. A super administrator must open this link to finish the add."
	}
	return map[string]any{
		"added": false, "id": id, "weaker": slices.Clone(weaker), "needs_password": needsPassword,
		"link": x.link("/clusters/new#c="+base64.RawURLEncoding.EncodeToString(raw), nil),
		"note": note,
	}, nil
}

// refuseInlineSecrets refuses a cluster that writes a secret in its definition: such a secret would go in the link
// of the assistant, so in the conversation and the history of the browser.
func refuseInlineSecrets(c map[string]any) error {
	raw, err := json.Marshal(c)
	if err != nil {
		return err
	}
	// The raw form is read first: a shape that does not decode must not let a secret through.
	if paths := config.SecretPaths(c); len(paths) > 0 {
		return fmt.Errorf("the cluster writes a secret in its definition (%s): never write a secret here, put it in a file under the folder of the secrets (server.secrets_dir) and name the file (password_file...)", strings.Join(paths, ", "))
	}
	var cfg config.Cluster
	if err := yaml.Unmarshal(raw, &cfg); err != nil {
		return errors.New("the cluster is not in the shape of the configuration (bootstrap is a list of addresses, sasl and tls are objects...): nothing is written, no link is made; correct it and try again")
	}
	if _, inline := config.ClusterReferences(cfg); len(inline) > 0 {
		return fmt.Errorf("the cluster writes a secret in its definition (%s): never write a secret here, put it in a file under the folder of the secrets (server.secrets_dir) and name the file (password_file...)", strings.Join(inline, ", "))
	}
	return nil
}

// confirmKey is the secret of the process that signs the confirm tokens: a token does not outlive a restart.
var confirmKey = func() []byte {
	k := make([]byte, 32)
	rand.Read(k)
	return k
}()

// confirmToken ties a dry run to the exact cluster (its JSON, keys sorted) and to the person who made it.
func confirmToken(user string, c map[string]any) string {
	raw, _ := json.Marshal(c)
	m := hmac.New(sha256.New, confirmKey)
	m.Write([]byte(user + "\x00"))
	m.Write(raw)
	return hex.EncodeToString(m.Sum(nil))
}

func validConfirmToken(user string, c map[string]any, got string) bool {
	return got != "" && hmac.Equal([]byte(got), []byte(confirmToken(user, c)))
}

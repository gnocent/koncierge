package connect

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"slices"
	"sort"
	"strings"
	"sync"

	"koncierge/internal/restclient"
)

// What changes a connector: its creation, its configuration, its removal; and what a change
// is weighed with: the plugins that can be created, the validation of a configuration by
// the plugin, the configuration that a new one makes with the current one.
//
// Nothing here gives a secret back. The configuration in place is read raw, in this file
// only (to be merged with what is sent, and to be digested), and what leaves is masked; what
// Connect answers to a write or to a validation is cleaned of the secrets that were sent.

// PasswordType is the type that a plugin gives to a setting that holds a secret, whatever
// its name.
const PasswordType = "PASSWORD"

// Plugin is a connector that Connect can create.
type Plugin struct {
	// Class is the name of the Java class, which is connector.class.
	Class string `json:"class"`
	// Type is Source or Sink.
	Type    string `json:"type"`
	Version string `json:"version,omitempty"`
}

// Plugins lists the plugins of Connect that are connectors (not its converters or its
// transformations), by class.
func (c *Client) Plugins(ctx context.Context) ([]Plugin, error) {
	var all []Plugin
	if err := c.get(ctx, "/connector-plugins?connectorsOnly=true", &all); err != nil {
		return nil, err
	}
	out := all[:0]
	for _, p := range all {
		// A Connect older than the parameter lists the converters and the transformations too.
		if p.Type == Source || p.Type == Sink {
			out = append(out, p)
		}
	}
	slices.SortFunc(out, func(a, b Plugin) int { return strings.Compare(a.Class, b.Class) })
	return out, nil
}

// Field is a setting of a plugin as its validation says it, reduced to what is shown: its
// type, whether it is required, its value and its default (masked), the errors found.
type Field struct {
	Name string `json:"name"`
	// Type is the one of Connect: STRING, INT, BOOLEAN, LIST, CLASS, PASSWORD...
	Type     string `json:"type"`
	Required bool   `json:"required"`
	Default  string `json:"default,omitempty"`
	Value    string `json:"value,omitempty"`
	// Doc is the short documentation of the plugin for the setting, Group the group it belongs to.
	Doc   string `json:"doc,omitempty"`
	Group string `json:"group,omitempty"`
	// Errors are the reasons of Connect, without the secrets that were sent.
	Errors []string `json:"errors"`
}

// Secret says that the value of the setting is one: its type is PASSWORD, or its name says so.
func (f Field) Secret() bool { return f.Type == PasswordType || Sensitive(f.Name) }

// IsSecret says it by the same test as the masking: Secret, or the cluster names the setting
// (secret_settings). It is what the screen reads to hide a value, so that it does not decide alone.
func (c *Client) IsSecret(f Field) bool { return f.Secret() || c.secret[strings.ToLower(f.Name)] }

// Validation is what the plugin finds to say of a configuration.
type Validation struct {
	// Errors counts the errors of all the fields.
	Errors int     `json:"errors"`
	Fields []Field `json:"fields"`
}

// Secrets gives the names of the settings whose type is PASSWORD, those whose name does not say it
// included.
func (v Validation) Secrets() []string {
	var out []string
	for _, f := range v.Fields {
		if f.Type == PasswordType {
			out = append(out, f.Name)
		}
	}
	return out
}

// Invalid lists the fields that have errors.
func (v Validation) Invalid() []Field {
	var out []Field
	for _, f := range v.Fields {
		if len(f.Errors) > 0 {
			out = append(out, f)
		}
	}
	return out
}

// validationJSON is the answer of Connect to the validation of a configuration, which holds
// the values as they were sent (only a PASSWORD is hidden by Connect).
type validationJSON struct {
	Configs []struct {
		Definition struct {
			Name     string  `json:"name"`
			Type     string  `json:"type"`
			Required bool    `json:"required"`
			Default  *string `json:"default_value"`
			Doc      string  `json:"documentation"`
			Group    string  `json:"group"`
		} `json:"definition"`
		Value struct {
			Value  *string  `json:"value"`
			Errors []string `json:"errors"`
		} `json:"value"`
	} `json:"configs"`
}

// classOf is the plugin that a configuration is for.
func classOf(cfg map[string]string) (string, error) {
	class := cfg[classKey]
	if class == "" {
		return "", &Error{Status: http.StatusBadRequest, Message: classKey + " is required"}
	}
	return class, nil
}

// Validate has the plugin named by connector.class of cfg validate it, as for the connector
// name (which is added when cfg does not name it: the plugin requires it). The answer holds
// the errors of each field, its type and its value, the secrets masked.
func (c *Client) Validate(ctx context.Context, name string, cfg map[string]string) (Validation, error) {
	return c.validate(ctx, name, cfg, nil)
}

// validate is Validate for a configuration whose secrets are known by name too.
func (c *Client) validate(ctx context.Context, name string, cfg map[string]string, secretNames []string) (Validation, error) {
	class, err := classOf(cfg)
	if err != nil {
		return Validation{}, err
	}
	sent := cfg
	if name != "" && cfg["name"] == "" {
		sent = make(map[string]string, len(cfg)+1)
		for k, v := range cfg {
			sent[k] = v
		}
		sent["name"] = name
	}
	body, err := json.Marshal(sent)
	if err != nil {
		return Validation{}, err
	}
	secretNames = append(slices.Clone(secretNames), c.named(cfg)...)
	_, secrets := maskWith(sent, secretNames)
	// The validation changes nothing: asked twice, it does no harm.
	var raw validationJSON
	status, data, err := c.rest.Do(ctx, http.MethodPut, "/connector-plugins/"+segment(class)+"/config/validate", body)
	var down *restclient.Down
	switch {
	case errors.As(err, &down):
		return Validation{}, &Error{Message: hideIn(down.Message, secrets)}
	case err != nil:
		return Validation{}, err
	}
	if err := answer(status, data, &raw, secrets...); err != nil {
		return Validation{}, err
	}
	// What Connect says of a value is what was sent, but for a PASSWORD: it is masked here.
	values := make(map[string]string, len(raw.Configs))
	types := make(map[string]string, len(raw.Configs))
	for _, f := range raw.Configs {
		if f.Value.Value != nil {
			values[f.Definition.Name] = *f.Value.Value
		}
		types[f.Definition.Name] = f.Definition.Type
	}
	var typed []string
	for name, typ := range types {
		if typ == PasswordType {
			typed = append(typed, name)
		}
	}
	masked, found := maskWith(values, append(append(typed, secretNames...), c.named(values)...))
	secrets = append(secrets, found...)
	var out Validation
	for _, f := range raw.Configs {
		// A secret that is the value of another setting too is hidden there as well.
		field := Field{Name: f.Definition.Name, Type: f.Definition.Type, Required: f.Definition.Required, Value: hideIn(masked[f.Definition.Name], secrets), Errors: []string{},
			Doc: shortDoc(f.Definition.Doc), Group: f.Definition.Group}
		if d := f.Definition.Default; d != nil && *d != "" {
			field.Default = *d
			if f.Definition.Type == PasswordType || Sensitive(f.Definition.Name) || c.secret[strings.ToLower(f.Definition.Name)] {
				field.Default = Masked
			}
		}
		for _, e := range f.Value.Errors {
			field.Errors = append(field.Errors, hideIn(e, secrets))
		}
		out.Errors += len(field.Errors)
		out.Fields = append(out.Fields, field)
	}
	return out, nil
}

// docRunes bounds the documentation of a setting that is kept: the start of what a plugin says
// is what a form shows.
const docRunes = 240

// shortDoc keeps the start of a documentation, on one line.
func shortDoc(doc string) string {
	doc = strings.Join(strings.Fields(doc), " ")
	if r := []rune(doc); len(r) > docRunes {
		return string(r[:docRunes-1]) + "…"
	}
	return doc
}

// Fields gives the settings of a plugin as its validation defines them, for a configuration
// that holds the class only: name, type, whether required, default (masked for a secret),
// documentation and group, in the order of Connect. The errors of that validation (a
// configuration that is not one yet) and the values are not kept.
func (c *Client) Fields(ctx context.Context, class string) ([]Field, error) {
	val, err := c.Validate(ctx, "", map[string]string{classKey: class})
	if err != nil {
		return nil, err
	}
	for i := range val.Fields {
		val.Fields[i].Value, val.Fields[i].Errors = "", nil
	}
	return val.Fields, nil
}

// --- the secrets of a configuration ----------------------------------------------

// MaskSettings gives a configuration with its secrets hidden: those that MaskConfig finds, and
// the settings named by secret (see SecretNames), whole unless MaskConfig found the secret inside.
func MaskSettings(cfg map[string]string, secret []string) map[string]string {
	out, _ := MaskConfig(cfg)
	for _, k := range secret {
		if v := cfg[k]; v != "" && out[k] == v && !reference.MatchString(v) {
			out[k] = Masked
		}
	}
	return out
}

// MaskedError is the refusal of a configuration that gives back part of a masked value: a
// secret is entered whole again, or not changed.
type MaskedError struct{ Key string }

func (e *MaskedError) Error() string {
	return "setting " + e.Key + " holds " + Masked + " in place of part of its value: enter the whole secret again, or send the masked value as it was read to keep it"
}

// Merge gives the configuration that a client sends for a connector whose configuration is
// actual (the raw one) and that it read masked: a value equal to the masked form of the actual
// one keeps the actual one; any other value that holds the mask is refused (a MaskedError),
// the secret being entered whole; a setting that is not sent is removed. secret names the
// settings that are secrets by the type that their plugin gives them (see Client.passwordNames),
// which are masked, and so given back masked, as the others.
func Merge(actual, sent map[string]string, secret ...string) (map[string]string, error) {
	masked, _ := maskWith(actual, secret)
	keys := make([]string, 0, len(sent))
	for k := range sent {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make(map[string]string, len(sent))
	for _, k := range keys {
		v := sent[k]
		if cur, ok := actual[k]; ok && v == masked[k] {
			out[k] = cur
			continue
		}
		if strings.Contains(v, Masked) {
			return nil, &MaskedError{Key: k}
		}
		out[k] = v
	}
	return out, nil
}

// --- the digest of a configuration -----------------------------------------------

var digestKey = sync.OnceValue(func() []byte {
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		panic("connect: no random key: " + err.Error())
	}
	return key
})

// digest is the HMAC-SHA256 of a configuration under a key that this process drew when it
// first needed it: it says that a configuration moved without giving anything of it, and it
// means nothing to another process.
func digest(cfg map[string]string) string {
	b, _ := json.Marshal(cfg) // the keys come out sorted
	m := hmac.New(sha256.New, digestKey())
	m.Write(b)
	return hex.EncodeToString(m.Sum(nil))
}

// rawConfig reads the configuration of a connector as Connect holds it, secrets included. It
// stays in this package.
func (c *Client) rawConfig(ctx context.Context, name string) (map[string]string, error) {
	var cfg map[string]string
	if err := c.get(ctx, "/connectors/"+segment(name)+"/config", &cfg, c.hiddenOf(name)...); err != nil {
		return nil, err
	}
	return cfg, nil
}

// ConfigDigest is the digest of the configuration in place at Connect, secrets included: what a
// plan holds in place of it, to know that it moved.
func (c *Client) ConfigDigest(ctx context.Context, name string) (string, error) {
	cfg, err := c.rawConfig(ctx, name)
	if err != nil {
		return "", err
	}
	return digest(cfg), nil
}

// --- a new configuration for a connector -----------------------------------------

// Change is a setting that a new configuration changes, shown masked.
type Change struct {
	Key string `json:"key"`
	// Kind is added, changed or removed.
	Kind   string `json:"kind"`
	Before string `json:"before,omitempty"`
	After  string `json:"after,omitempty"`
	// Secret says that the value is one: a changed secret shows Masked on both sides.
	Secret bool `json:"secret,omitempty"`
}

// Revision is what a configuration sent for a connector would make of it.
type Revision struct {
	// Current and Merged are the configuration in place and the one that would be, masked.
	Current map[string]string `json:"current"`
	Merged  map[string]string `json:"merged"`
	// Changes are the settings that differ, by key: a secret kept is not one, a secret
	// entered again is.
	Changes []Change `json:"changes"`
	// Secrets are the names of the settings of the new configuration that hold a secret.
	Secrets    []string   `json:"secrets"`
	Validation Validation `json:"validation"`
	// Digest is the one of the configuration in place (see ConfigDigest).
	Digest string `json:"digest"`
}

// Revise reads the configuration in place of a connector, merges what is sent with it (see
// Merge), has the plugin validate the result and says what changes. A MaskedError is the
// refusal of a value that gives back part of a secret. Nothing is written.
func (c *Client) Revise(ctx context.Context, name string, sent map[string]string) (Revision, error) {
	cur, err := c.rawConfig(ctx, name)
	if err != nil {
		return Revision{}, err
	}
	typed := c.passwordNames(ctx, cur)
	merged, err := Merge(cur, sent, typed...)
	if err != nil {
		return Revision{}, err
	}
	val, err := c.validate(ctx, name, merged, typed)
	if err != nil {
		return Revision{}, err
	}
	secrets := c.SecretNames(merged, val)
	rev := Revision{Digest: digest(cur), Validation: val, Secrets: secrets, Changes: []Change{}}
	// The configuration in place is masked with the types of its own plugin too, which the new
	// one may have changed.
	masking := append(slices.Clone(secrets), typed...)
	whole := slices.Concat(val.Secrets(), typed, c.named(merged))
	rev.Current, _ = maskWith(cur, whole)
	rev.Merged, _ = maskWith(merged, whole)
	keys := map[string]bool{}
	for k := range cur {
		keys[k] = true
	}
	for k := range merged {
		keys[k] = true
	}
	for k := range keys {
		was, had := cur[k]
		now, has := merged[k]
		ch := Change{Key: k, Before: rev.Current[k], After: rev.Merged[k], Secret: slices.Contains(masking, k)}
		switch {
		case had && has && was == now:
			continue
		case !had:
			ch.Kind = "added"
		case !has:
			ch.Kind = "removed"
		default:
			ch.Kind = "changed"
		}
		rev.Changes = append(rev.Changes, ch)
	}
	slices.SortFunc(rev.Changes, func(a, b Change) int { return strings.Compare(a.Key, b.Key) })
	return rev, nil
}

// SecretNames are the settings of a configuration whose value is a secret: the name says so,
// the cluster names them (secret_settings), the plugin types them PASSWORD (val), or MaskConfig
// finds a secret inside the value.
func (c *Client) SecretNames(cfg map[string]string, val Validation) []string {
	masked, _ := MaskConfig(cfg)
	typed := append(val.Secrets(), c.named(cfg)...)
	var out []string
	for k, v := range cfg {
		if v == "" || reference.MatchString(v) {
			continue
		}
		if masked[k] != v || slices.Contains(typed, k) {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

// --- the writes ------------------------------------------------------------------

// write sends a request that changes Connect (a creation, a configuration, a removal, a pause, a
// resume, a restart) to one address only, and not to the next one when the first does not answer
// or fails: a connector created twice, a configuration put twice after a delete, or a restart
// repeated, is not what was asked. When there are several addresses the one is the first that
// answers a read, from the one that answered last (a read that passes the dead ones over, then
// restclient.DoWrite sends to the address that answered last); with one address there is
// nothing to choose. A write that was sent and whose outcome was not heard (a delay that ran out,
// a connection dropped, a 502, a 503 or a 504) is an Error with Unknown: Connect may have done it,
// the state is read again. The reason of a refusal is cleaned of the secrets that were sent, and
// of the credentials of an address.
func (c *Client) write(ctx context.Context, method, path string, body []byte, secrets []string) error {
	_, err := c.writeRead(ctx, method, path, body, secrets)
	return err
}

// writeRead is write, giving the body of a successful answer too.
func (c *Client) writeRead(ctx context.Context, method, path string, body []byte, secrets []string) ([]byte, error) {
	if c.addresses > 1 {
		_, _, err := c.rest.Do(ctx, http.MethodGet, "/", nil)
		var down *restclient.Down
		switch {
		case errors.As(err, &down):
			return nil, &Error{Message: hideIn(down.Message, secrets)}
		case err != nil:
			return nil, err
		}
	}
	status, data, err := c.rest.DoWrite(ctx, method, path, body)
	var dial *net.OpError
	if errors.As(err, &dial) && dial.Op == "dial" {
		// The connection was never made (the address is down): nothing was sent, which is not an
		// unknown state, as it is not for a read.
		return nil, &Error{Message: "Kafka Connect: no address answers (" + hideIn(err.Error(), secrets) + ")"}
	}
	if err != nil {
		return nil, &Error{Unknown: true, Message: "Kafka Connect: the request was sent and no answer came (" + hideIn(err.Error(), secrets) + "): the state of the connector is unknown, read it again before asking again"}
	}
	return data, answer(status, data, nil, secrets...)
}

// secretValues are the values to keep out of what Connect says: those of the settings that are
// secrets by their name or by what is found inside them, and of those that are named.
func secretValues(cfg map[string]string, names []string) []string {
	_, secrets := maskWith(cfg, names)
	return secrets
}

// Create asks Connect to create the connector name with the configuration cfg (which holds
// connector.class). Connect refuses (409) a name that it has. secret names the settings that
// are secrets besides those whose name says so.
func (c *Client) Create(ctx context.Context, name string, cfg map[string]string, secret ...string) error {
	body, err := json.Marshal(struct {
		Name   string            `json:"name"`
		Config map[string]string `json:"config"`
	}{name, cfg})
	if err != nil {
		return err
	}
	secrets := secretValues(cfg, slices.Concat(secret, c.named(cfg)))
	if err = c.write(ctx, http.MethodPost, "/connectors", body, append(c.hiddenOf(name), secrets...)); err == nil || StateUnknown(err) {
		// A setting that is masked for its name alone may hold a word (credentials.source=USER_INFO): it is not looked for.
		kept := slices.DeleteFunc(slices.Clone(secret), func(k string) bool { return Sensitive(k) && !secretName(k) })
		c.hide(name, secretValues(cfg, append(kept, c.named(cfg)...)))
	}
	return err
}

// PutConfig replaces the configuration of a connector by the one that sent makes with the one in
// place (see Merge): what is read masked and sent back as it was keeps its value, a secret is
// changed by entering it again. A MaskedError is the refusal of a value that gives back part of
// one. Connect creates the connector if it does not have it.
func (c *Client) PutConfig(ctx context.Context, name string, sent map[string]string, secret ...string) error {
	cur, err := c.rawConfig(ctx, name)
	if err != nil {
		return err
	}
	typed := c.passwordNames(ctx, cur)
	merged, err := Merge(cur, sent, typed...)
	if err != nil {
		return err
	}
	body, err := json.Marshal(merged)
	if err != nil {
		return err
	}
	// Connect may speak of the configuration in place as well as of the one sent.
	names := slices.Concat(secret, typed, c.named(merged))
	secrets := append(secretValues(cur, names), secretValues(merged, names)...)
	// What is kept is what a reading finds, by the same names: another list would be read as one more change, and the
	// secret that was replaced forgotten.
	c.hide(name, secretValues(cur, typed))
	undo := c.hide(name, secretValues(merged, c.passwordNames(ctx, merged)))
	err = c.write(ctx, http.MethodPut, "/connectors/"+segment(name)+"/config", body, append(c.hiddenOf(name), secrets...))
	// Refused, or never sent. After a 500 (Request timed out) Connect may still do it.
	if e := new(Error); err != nil && (!errors.As(err, &e) || !e.Unknown && e.Status < http.StatusInternalServerError) {
		undo()
	}
	return err
}

// Delete asks Connect to delete a connector and its tasks.
func (c *Client) Delete(ctx context.Context, name string) error {
	return c.write(ctx, http.MethodDelete, "/connectors/"+segment(name), nil, c.hiddenOf(name))
}

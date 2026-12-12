// Package registry is the client of a Schema Registry, joined by its REST API
// (the one of Confluent): the subjects, their versions, a schema by its
// identifier and the compatibility levels, in the default context; a schema can
// be tested against a subject without being registered, and the levels can be set.
// Several addresses can be given and are tried in turn.
package registry

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"koncierge/internal/config"
	"koncierge/internal/jsonindent"
	"koncierge/internal/restclient"
)

// The types of schema, as the registry names them.
const (
	Avro       = "AVRO"
	Protobuf   = "PROTOBUF"
	JSONSchema = "JSON"
)

// Latest names the last version of a subject.
const Latest = -1

// Reference is a schema that another one imports.
type Reference struct {
	Name    string `json:"name"`
	Subject string `json:"subject"`
	Version int    `json:"version"`
}

// Schema is a schema as the registry holds it. Subject and Version are empty
// when it is read by its identifier.
type Schema struct {
	Subject string `json:"subject,omitempty"`
	ID      int    `json:"id"`
	Version int    `json:"version,omitempty"`
	// Type is AVRO, PROTOBUF or JSON: the registry leaves it out for Avro, and so does the wire.
	Type       string      `json:"schemaType,omitempty"`
	Schema     string      `json:"schema"`
	References []Reference `json:"references,omitempty"`
}

// Error is what the registry answered, or why no address did (Status 0).
type Error struct {
	Status int
	// Code is the error_code of the registry (40401 for a subject that does not exist...).
	Code    int
	Message string
	// Unknown is set for a write that went unanswered (Status 0): it may have been applied.
	Unknown bool
}

func (e *Error) Error() string {
	if e.Status == 0 {
		return e.Message
	}
	s := fmt.Sprintf("Schema Registry: HTTP %d", e.Status)
	if e.Message != "" {
		s += ": " + e.Message
	}
	return s
}

// NotFound says that the registry has no such subject, version, schema or setting.
func NotFound(err error) bool {
	var e *Error
	return errors.As(err, &e) && e.Status == http.StatusNotFound
}

// codeSubjectNotFound is the error_code of the registry for a subject it does not have,
// as opposed to a version (40402) or a setting (40408) it does not have.
const (
	codeSubjectNotFound = 40401
	codeVersionNotFound = 40402
)

// SubjectNotFound says that the registry has no such subject.
func SubjectNotFound(err error) bool {
	var e *Error
	return errors.As(err, &e) && e.Status == http.StatusNotFound && e.Code == codeSubjectNotFound
}

// Refused says that the registry did not take what it was sent (HTTP 422): a
// schema that is not one, a level it does not know.
func Refused(err error) bool {
	var e *Error
	return errors.As(err, &e) && e.Status == http.StatusUnprocessableEntity
}

// Unreachable says that no address answered: the registry was not asked, or
// not heard.
func Unreachable(err error) bool {
	var e *Error
	return errors.As(err, &e) && e.Status == 0
}

// StateUnknown says that a write was sent and not answered: the registry may have
// applied it, and only a new reading tells.
func StateUnknown(err error) bool {
	var e *Error
	return errors.As(err, &e) && e.Status == 0 && e.Unknown
}

// Conflict says that the registry took the request for one that it cannot follow with
// what it holds (HTTP 409): a schema that is incompatible with an earlier one.
func Conflict(err error) bool {
	var e *Error
	return errors.As(err, &e) && e.Status == http.StatusConflict
}

// Client talks to one registry. It is safe for concurrent use.
type Client struct {
	rest *restclient.Client
}

// New builds the client of a registry. A nil transport is the network, with the
// TLS settings of the configuration; a simulated registry gives its own, which
// serves without any network.
func New(cfg config.SchemaRegistry, rt http.RoundTripper) (*Client, error) {
	rest, err := restclient.New(restclient.Options{
		Label: "Schema Registry", Where: "schema_registry", URLs: cfg.URLs,
		Username: cfg.Username, Password: cfg.Password, Token: cfg.Token, TLS: cfg.TLS,
		Accept: "application/vnd.schemaregistry.v1+json, application/json", ContentType: "application/vnd.schemaregistry.v1+json",
	}, rt)
	if err != nil {
		return nil, err
	}
	return &Client{rest}, nil
}

// OnCert has f told of the chain that the https answers of the registry showed (see restclient.Client.OnCert).
func (c *Client) OnCert(f restclient.CertSeen) { c.rest.OnCert(f) }

// get reads path from the first address that answers.
func (c *Client) get(ctx context.Context, path string, out any) error {
	return c.do(ctx, http.MethodGet, path, nil, out)
}

// do sends a request to the first address that answers. A body is JSON. What is
// sent here is a read, a test of compatibility or the setting of a level, which gives
// the same state sent twice: asking the next address after a failure of the first does
// no harm.
func (c *Client) do(ctx context.Context, method, path string, body []byte, out any) error {
	status, data, err := c.rest.Do(ctx, method, path, body)
	return finish(status, data, err, out)
}

// write sends a change (a registration, a deletion, a level) to one address, and is not sent
// again to another: a failure to be answered is an error that says the state is unknown.
func (c *Client) write(ctx context.Context, method, path string, body []byte, out any) error {
	status, data, err := c.rest.DoWrite(ctx, method, path, body)
	return finish(status, data, err, out)
}

func finish(status int, data []byte, err error, out any) error {
	var down *restclient.Down
	switch {
	case errors.As(err, &down):
		return &Error{Message: down.Message, Unknown: down.Unknown}
	case err != nil:
		return err
	}
	return answer(status, data, out)
}

// answer decodes a successful answer into out, or turns the error of the
// registry ({"error_code": 40401, "message": "..."}) into an Error. A nil out
// leaves the answer unread.
func answer(status int, data []byte, out any) error {
	if status >= 200 && status < 300 {
		if out == nil {
			return nil
		}
		if err := json.Unmarshal(data, out); err != nil {
			return &Error{Status: status, Message: "the answer is not what the API says (" + err.Error() + ")"}
		}
		return nil
	}
	e := &Error{Status: status}
	var body struct {
		Code    int    `json:"error_code"`
		Message string `json:"message"`
	}
	if json.Unmarshal(data, &body) == nil && body.Message != "" {
		e.Code, e.Message = body.Code, body.Message
	} else if text := strings.Join(strings.Fields(string(data)), " "); text != "" {
		e.Message = text
	}
	if len(e.Message) > 300 {
		e.Message = e.Message[:300] + "…"
	}
	return e
}

var segment = url.PathEscape

// Subjects lists the subjects, in no order.
func (c *Client) Subjects(ctx context.Context) ([]string, error) {
	var out []string
	err := c.get(ctx, "/subjects", &out)
	return out, err
}

// Versions lists the versions of a subject, the oldest first.
func (c *Client) Versions(ctx context.Context, subject string) ([]int, error) {
	var out []int
	err := c.get(ctx, "/subjects/"+segment(subject)+"/versions", &out)
	return out, err
}

// Version reads one version of a subject, Latest for the last one.
func (c *Client) Version(ctx context.Context, subject string, version int) (Schema, error) {
	v := "latest"
	if version != Latest {
		v = strconv.Itoa(version)
	}
	var s Schema
	if err := c.get(ctx, "/subjects/"+segment(subject)+"/versions/"+v, &s); err != nil {
		return Schema{}, err
	}
	s.normalize()
	return s, nil
}

// SchemaByID reads a schema by its global identifier, the one that a message
// carries.
func (c *Client) SchemaByID(ctx context.Context, id int) (Schema, error) {
	var s Schema
	if err := c.get(ctx, "/schemas/ids/"+strconv.Itoa(id), &s); err != nil {
		return Schema{}, err
	}
	s.ID = id
	s.normalize()
	return s, nil
}

// DefaultContext is the context of a registry that does not use any (Confluent names it ".").
const DefaultContext = "."

// Contexts lists the contexts of the registry (/contexts, Confluent), the default one included. A registry that has no such route (Karapace)
// has no context: the list is empty, without an error.
func (c *Client) Contexts(ctx context.Context) ([]string, error) {
	var out []string
	err := c.get(ctx, "/contexts", &out)
	if NotFound(err) {
		return nil, nil
	}
	return out, err
}

// SchemaByIDIn reads a schema by its identifier within a context: the same identifier can designate another schema in each context. The
// context is told as a subject qualified by it only (":.ctx:", the way the registry reads it). The default context, or none, is SchemaByID.
func (c *Client) SchemaByIDIn(ctx context.Context, id int, schemaContext string) (Schema, error) {
	if schemaContext == "" || schemaContext == DefaultContext {
		return c.SchemaByID(ctx, id)
	}
	var s Schema
	if err := c.get(ctx, "/schemas/ids/"+strconv.Itoa(id)+"?subject="+url.QueryEscape(":"+schemaContext+":"), &s); err != nil {
		return Schema{}, err
	}
	s.ID = id
	s.normalize()
	return s, nil
}

// SubjectVersion is a place of a schema in the registry.
type SubjectVersion struct {
	Subject string `json:"subject"`
	Version int    `json:"version"`
}

// ServerVersion reads the version of the registry (the route of Confluent, /v1/metadata/version).
// A registry that does not have the route gives none, without an error.
func (c *Client) ServerVersion(ctx context.Context) (string, error) {
	var out struct {
		Version string `json:"version"`
	}
	err := c.get(ctx, "/v1/metadata/version", &out)
	if NotFound(err) {
		return "", nil
	}
	return out.Version, err
}

// SubjectsOfID lists the subjects and versions that a schema is registered
// under: the same schema, and so the same identifier, can be under several.
// Registries that are older than the route answer 404.
func (c *Client) SubjectsOfID(ctx context.Context, id int) ([]SubjectVersion, error) {
	return c.SubjectsOfIDIn(ctx, id, "")
}

// SubjectsOfIDIn is SubjectsOfID within a context of the registry ("" or the default context: the default one), where the same
// identifier is another schema.
func (c *Client) SubjectsOfIDIn(ctx context.Context, id int, schemaContext string) ([]SubjectVersion, error) {
	path := "/schemas/ids/" + strconv.Itoa(id) + "/versions"
	if schemaContext != "" && schemaContext != DefaultContext {
		path += "?subject=" + url.QueryEscape(":"+schemaContext+":")
	}
	var out []SubjectVersion
	err := c.get(ctx, path, &out)
	return out, err
}

func (s *Schema) normalize() {
	if s.Type == "" {
		s.Type = Avro
	}
}

// Level gives the compatibility level that applies to a subject: its own, or
// the global one when it has none. The empty subject is the global level.
func (c *Client) Level(ctx context.Context, subject string) (string, error) {
	path := "/config"
	if subject != "" {
		path = "/config/" + segment(subject) + "?defaultToGlobal=true"
	}
	var out struct {
		Level string `json:"compatibilityLevel"`
	}
	err := c.get(ctx, path, &out)
	if subject != "" && SubjectNotFound(err) {
		// Karapace answers 404 (40401) for a subject that it does not have, with defaultToGlobal as
		// without it, where the registry of Confluent gives the global level: a subject that is not
		// registered yet follows the global level either way (a registration plan reads it).
		return c.Level(ctx, "")
	}
	return out.Level, err
}

// OwnLevel gives the level set on the subject itself, empty when it follows the
// global one.
func (c *Client) OwnLevel(ctx context.Context, subject string) (string, error) {
	var out struct {
		Level string `json:"compatibilityLevel"`
	}
	err := c.get(ctx, "/config/"+segment(subject), &out)
	if NotFound(err) {
		return "", nil
	}
	return out.Level, err
}

// Mode gives the mode of the registry (READWRITE, READONLY, IMPORT).
func (c *Client) Mode(ctx context.Context) (string, error) {
	var out struct {
		Mode string `json:"mode"`
	}
	err := c.get(ctx, "/mode", &out)
	return out.Mode, err
}

// SubjectMode gives the mode that applies to a subject: its own, which wins, or the
// global one when it has none.
func (c *Client) SubjectMode(ctx context.Context, subject string) (string, error) {
	var out struct {
		Mode string `json:"mode"`
	}
	err := c.get(ctx, "/mode/"+segment(subject)+"?defaultToGlobal=true", &out)
	if NotFound(err) {
		// A registry that does not give the mode of a subject: the global one.
		return c.Mode(ctx)
	}
	return out.Mode, err
}

// ReadOnly says that a mode refuses the writes of schemas.
func ReadOnly(mode string) bool { return strings.HasPrefix(mode, "READONLY") }

// Compat is what the registry says of a schema tested against a subject.
type Compat struct {
	Compatible bool
	// Messages are the reasons of the registry when it is not compatible (it gives
	// them when asked, and older ones do not).
	Messages []string
}

// Compatibility tests a schema against a version of a subject, Latest for the
// last one, at the level that applies to the subject. Nothing is registered. A
// subject that the registry does not have is SubjectNotFound.
func (c *Client) Compatibility(ctx context.Context, subject string, version int, candidate Schema) (Compat, error) {
	v := "latest"
	if version != Latest {
		v = strconv.Itoa(version)
	}
	body, err := schemaBody(candidate)
	if err != nil {
		return Compat{}, err
	}
	var out struct {
		Compatible bool     `json:"is_compatible"`
		Messages   []string `json:"messages"`
	}
	if err := c.do(ctx, http.MethodPost, "/compatibility/subjects/"+segment(subject)+"/versions/"+v+"?verbose=true", body, &out); err != nil {
		// Karapace says "version -1 not found" (40402) of the last version of a subject that it does not
		// have, where the registry of Confluent says that the subject is not found (40401): with nothing
		// to be compared to, it is the same answer.
		var e *Error
		if version == Latest && errors.As(err, &e) && e.Status == http.StatusNotFound && e.Code == codeVersionNotFound {
			e.Code = codeSubjectNotFound
		}
		return Compat{}, err
	}
	return Compat{Compatible: out.Compatible, Messages: out.Messages}, nil
}

// Register registers a schema under a subject and gives its identifier. A schema that the
// subject already holds is not registered again: the registry gives its identifier. An
// incompatible schema is a Conflict (409), one that is not a schema or a subject in READONLY
// is Refused (422).
func (c *Client) Register(ctx context.Context, subject string, candidate Schema) (int, error) {
	body, err := schemaBody(candidate)
	if err != nil {
		return 0, err
	}
	var out struct {
		ID int `json:"id"`
	}
	if err := c.write(ctx, http.MethodPost, "/subjects/"+segment(subject)+"/versions", body, &out); err != nil {
		return 0, err
	}
	return out.ID, nil
}

// Lookup finds the version of a subject that holds exactly this schema, with its identifier.
// The registry has none (a NotFound error) when the schema is not under the subject, or
// the subject does not exist.
func (c *Client) Lookup(ctx context.Context, subject string, candidate Schema) (Schema, error) {
	body, err := schemaBody(candidate)
	if err != nil {
		return Schema{}, err
	}
	var s Schema
	if err := c.do(ctx, http.MethodPost, "/subjects/"+segment(subject), body, &s); err != nil {
		return Schema{}, err
	}
	s.normalize()
	return s, nil
}

// schemaBody is the body that a registration, a lookup and a test of compatibility carry.
func schemaBody(s Schema) ([]byte, error) {
	req := struct {
		Schema     string      `json:"schema"`
		Type       string      `json:"schemaType,omitempty"`
		References []Reference `json:"references,omitempty"`
	}{Schema: s.Schema, References: s.References}
	if s.Type != "" && s.Type != Avro {
		req.Type = s.Type
	}
	return json.Marshal(req)
}

// AllSubjects lists the subjects, those that were deleted without being removed (a soft
// deletion) included, in no order.
func (c *Client) AllSubjects(ctx context.Context) ([]string, error) {
	var out []string
	err := c.get(ctx, "/subjects?deleted=true", &out)
	return out, err
}

// AllVersions lists the versions of a subject, those that were deleted without being removed
// included, the oldest first. A subject whose versions all were deleted is still told.
func (c *Client) AllVersions(ctx context.Context, subject string) ([]int, error) {
	var out []int
	err := c.get(ctx, "/subjects/"+segment(subject)+"/versions?deleted=true", &out)
	return out, err
}

// AnyVersion reads one version of a subject, Latest for the last one, a version that was
// deleted without being removed included.
func (c *Client) AnyVersion(ctx context.Context, subject string, version int) (Schema, error) {
	if version == Latest {
		// The registry answers 404 to latest with deleted=true once every version was deleted
		// softly (7.9.1 on the bench): the last number is read from the list instead.
		all, err := c.AllVersions(ctx, subject)
		if err != nil {
			return Schema{}, err
		}
		if len(all) == 0 {
			return Schema{}, &Error{Status: http.StatusNotFound, Code: 40401, Message: "subject " + subject + " has no version"}
		}
		version = slices.Max(all)
	}
	var s Schema
	if err := c.get(ctx, "/subjects/"+segment(subject)+"/versions/"+strconv.Itoa(version)+"?deleted=true", &s); err != nil {
		return Schema{}, err
	}
	s.normalize()
	return s, nil
}

// ReferencedBy gives the identifiers of the schemas that refer to a version of a subject; SubjectsOfID
// says where they are.
func (c *Client) ReferencedBy(ctx context.Context, subject string, version int) ([]int, error) {
	var out []int
	err := c.get(ctx, "/subjects/"+segment(subject)+"/versions/"+strconv.Itoa(version)+"/referencedby", &out)
	return out, err
}

// DeleteVersion deletes a version of a subject: without permanent, the registry keeps it out of
// sight (a soft deletion, which AllVersions and AnyVersion still read); with permanent, it removes
// a version that was deleted first, which the registry refuses for one that was not. It gives the
// version deleted. A version that another schema refers to is refused (422).
func (c *Client) DeleteVersion(ctx context.Context, subject string, version int, permanent bool) (int, error) {
	var out int
	err := c.write(ctx, http.MethodDelete, "/subjects/"+segment(subject)+"/versions/"+strconv.Itoa(version)+permanentQuery(permanent), nil, &out)
	return out, err
}

// DeleteSubject deletes every version of a subject, in two times as DeleteVersion does. It gives the
// versions deleted.
func (c *Client) DeleteSubject(ctx context.Context, subject string, permanent bool) ([]int, error) {
	var out []int
	err := c.write(ctx, http.MethodDelete, "/subjects/"+segment(subject)+permanentQuery(permanent), nil, &out)
	return out, err
}

func permanentQuery(permanent bool) string {
	if permanent {
		return "?permanent=true"
	}
	return ""
}

// SetLevel sets the compatibility level of a subject, the global one when the
// subject is empty.
func (c *Client) SetLevel(ctx context.Context, subject, level string) error {
	path := "/config"
	if subject != "" {
		path += "/" + segment(subject)
	}
	body, err := json.Marshal(map[string]string{"compatibility": level})
	if err != nil {
		return err
	}
	return c.do(ctx, http.MethodPut, path, body, nil)
}

// DeleteLevel removes the level set on a subject, which follows the global one
// again.
func (c *Client) DeleteLevel(ctx context.Context, subject string) error {
	return c.do(ctx, http.MethodDelete, "/config/"+segment(subject), nil, nil)
}

// Pretty lays a schema out for reading: Avro and JSON Schema are JSON, indented
// by two spaces with their order kept; a Protobuf definition stays as written.
func Pretty(schemaType, schema string) string {
	if schemaType == Protobuf {
		return schema
	}
	// Written by whoever may write to the registry: nested deeper than jsonindent.MaxDepth, compact.
	text, _, ok := jsonindent.Indent([]byte(schema))
	if !ok {
		return schema
	}
	return text
}

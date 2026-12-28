package config

import (
	"errors"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"
	"time"
)

// Export pushes the figures of the clusters, down to the partition, and their
// journal to the observability stack of the organization: OTLP, Elastic, or both.
// Off by default: without the section nothing is started and nothing connects.
type Export struct {
	// Interval is the period of the figures, 1m by default, 15s at least.
	Interval time.Duration `yaml:"interval"`
	// MaxSeries bounds the series of one cluster in one period, 500000 by
	// default: the levels are taken from the cluster down to the group on a
	// partition, and what does not fit is dropped and counted.
	MaxSeries int            `yaml:"max_series"`
	OTLP      *ExportOTLP    `yaml:"otlp"`
	Elastic   *ExportElastic `yaml:"elastic"`
}

// ExportOTLP sends metrics and logs as OTLP/HTTP in protobuf.
type ExportOTLP struct {
	// URL is the base of the endpoint, such as http://collector:4318; the paths
	// /v1/metrics and /v1/logs are added.
	URL string `yaml:"url"`
	// Headers are sent with every request; HeaderFiles gives the value of a
	// header as the content of a file, for those that are secrets.
	Headers     map[string]string `yaml:"headers"`
	HeaderFiles map[string]string `yaml:"header_files"`
	// CAFile verifies the server instead of the system roots.
	CAFile string `yaml:"ca_file"`
}

// ExportElastic writes straight into Elasticsearch with _bulk, to the data
// streams <prefix>-metrics, <prefix>-lag and <prefix>-events.
type ExportElastic struct {
	// URLs are the nodes tried in turn, such as https://es1:9200.
	URLs []string `yaml:"urls"`
	// Username and Password, or APIKey: one kind of authentication, or none.
	Username     string `yaml:"username"`
	Password     string `yaml:"password"`
	PasswordFile string `yaml:"password_file"`
	APIKey       string `yaml:"api_key"`
	APIKeyFile   string `yaml:"api_key_file"`
	CAFile       string `yaml:"ca_file"`
	// Prefix names the data streams, koncierge by default.
	Prefix string `yaml:"prefix"`
	// Setup puts the templates, mappings and lifecycle policies in place at the
	// start, true by default; an existing policy is never changed.
	Setup *bool `yaml:"setup"`
	// BulkMaxDocs is the most documents of a _bulk request, 2000 by default.
	BulkMaxDocs int `yaml:"bulk_max_docs"`
}

// SetupEnabled says whether the templates and policies are put in place.
func (e ExportElastic) SetupEnabled() bool { return e.Setup == nil || *e.Setup }

// Assistant is the optional assistant, off by default: a chat panel on an
// OpenAI-compatible endpoint and an MCP server, both on the catalogue of
// question tools. Neither ever executes an action: they prepare plans that
// the person confirms in Koncierge.
type Assistant struct {
	// MCP serves the catalogue on /mcp to the assistants of the users, who
	// authenticate with a personal token.
	MCP bool `yaml:"mcp"`
	// URL is the base of the OpenAI-compatible endpoint, such as
	// https://openrouter.ai/api/v1 (/chat/completions is added); empty
	// disables the panel.
	URL string `yaml:"url"`
	// Model is the model asked for by default, required with url; Label is
	// how the panel shows it, Model when empty.
	Model      string `yaml:"model"`
	Label      string `yaml:"label"`
	APIKey     string `yaml:"api_key"`
	APIKeyFile string `yaml:"api_key_file"`
	// Timeout bounds a whole answer of the default model, its rounds of tools
	// included, 2m by default; the other models inherit it.
	Timeout time.Duration `yaml:"timeout"`
	// Models are the other models the person may choose in the panel, to
	// compare their answers.
	Models []AssistantModel `yaml:"models"`
	// AlertComments is the most comments the assistant writes on alerts in an
	// hour, 20 by default, 0 for none; they need the panel's endpoint.
	AlertComments *int `yaml:"alert_comments"`
	// Language is the language of those comments and of the diagnosis of the
	// alerts, which needs no model, en (the default) or fr: the
	// server has no language of the interface, which each person chooses.
	Language string `yaml:"language"`
	// Transcription is the speech-to-text model of the dictation in the panel.
	Transcription AssistantTranscription `yaml:"transcription"`
	// Speech is the text-to-speech voice of the server, an option of the
	// read-aloud of the explanations and the answers.
	Speech AssistantSpeech `yaml:"speech"`
}

// AssistantSpeech is the OpenAI-compatible text-to-speech endpoint
// (/audio/speech is added to URL) behind the voice of the server; empty URL
// leaves the voice to the browser.
type AssistantSpeech struct {
	URL   string `yaml:"url"`
	Model string `yaml:"model"`
	Voice string `yaml:"voice"`
	// Voices gives a voice to a language of the interface (en or fr); Voice
	// reads the others.
	Voices     map[string]string `yaml:"voices"`
	APIKeyFile string            `yaml:"api_key_file"`
	// APIKey is read from APIKeyFile at loading, never exported.
	APIKey string `yaml:"-" json:"-"`
}

// AssistantTranscription is the OpenAI-compatible speech-to-text endpoint
// (/audio/transcriptions is added to URL) behind the dictation; empty URL
// disables the dictation.
type AssistantTranscription struct {
	URL        string `yaml:"url"`
	Model      string `yaml:"model"`
	APIKeyFile string `yaml:"api_key_file"`
	// APIKey is read from APIKeyFile at loading, never exported.
	APIKey string `yaml:"-" json:"-"`
	// Language hints the spoken language, en or fr; empty lets the model guess.
	Language string `yaml:"language"`
}

// Dictation says whether the dictation is on: it needs the panel.
func (a Assistant) Dictation() bool { return a.Panel() && a.Transcription.URL != "" }

// SpeechOn says whether the voice of the server is on: it needs the panel.
func (a Assistant) SpeechOn() bool { return a.Panel() && a.Speech.URL != "" }

// MaxAlertComments is the most comments on alerts in an hour.
func (a Assistant) MaxAlertComments() int {
	if a.AlertComments == nil {
		return DefaultAlertComments
	}
	return *a.AlertComments
}

// Limits of the comments on alerts.
const (
	DefaultAlertComments = 20
	MaxAlertCommentsSet  = 1000
)

// AssistantModel is a model the person may choose in the panel.
type AssistantModel struct {
	// Name is the model as its endpoint knows it.
	Name string `yaml:"name"`
	// Label is how the panel shows it; Name when empty.
	Label string `yaml:"label"`
	// URL is its own endpoint, that of the assistant when empty; its key
	// comes from APIKey or APIKeyFile, or with the endpoint it shares, never
	// from another endpoint.
	URL        string `yaml:"url"`
	APIKey     string `yaml:"api_key"`
	APIKeyFile string `yaml:"api_key_file"`
	// Timeout bounds a whole answer, that of the assistant when zero: a model
	// that reasons before it answers, or a slower endpoint, needs more.
	Timeout time.Duration `yaml:"timeout"`
}

// MaxAnswer bounds the timeout of an answer: the server writes a response
// within 10 minutes.
const MaxAnswer = 9 * time.Minute

// Panel says whether the chat panel is on.
func (a Assistant) Panel() bool { return a.URL != "" }

// Choices lists the models of the panel, the default first, each with its
// endpoint and key resolved.
func (a Assistant) Choices() []AssistantModel {
	if !a.Panel() {
		return nil
	}
	out := []AssistantModel{{Name: a.Model, Label: a.Label, URL: a.URL, APIKey: a.APIKey, Timeout: a.Timeout}}
	for _, m := range a.Models {
		if m.URL == "" {
			m.URL = a.URL
			if m.APIKey == "" {
				m.APIKey = a.APIKey
			}
		}
		if m.Timeout == 0 {
			m.Timeout = a.Timeout
		}
		out = append(out, m)
	}
	for i := range out {
		if out[i].Label == "" {
			out[i].Label = out[i].Name
		}
	}
	return out
}

// exportURL checks a base URL of the export and says whether it is https. It
// carries no credentials: they have their own fields, and a URL ends up in
// errors and logs. An error says where the URL is and never what it holds: a URL
// that is wrong may still have a token in its query or a password in its user.
func exportURL(where, raw string) (bool, error) {
	u, err := url.Parse(raw)
	switch {
	case err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "":
		return false, fmt.Errorf("%s: expected http:// or https:// and a host", where)
	case u.User != nil:
		return false, fmt.Errorf("%s: no credentials in the URL, they have their own settings", where)
	}
	return u.Scheme == "https", nil
}

// validateExport checks the export section, when there is one.
func (c *Config) validateExport() error {
	e := c.Export
	if e == nil {
		return nil
	}
	if e.Interval < MinExportInterval {
		return fmt.Errorf("export.interval %s: expected at least %s", e.Interval, MinExportInterval)
	}
	if e.MaxSeries < 1 {
		return fmt.Errorf("export.max_series %d: expected a positive number", e.MaxSeries)
	}
	if e.OTLP == nil && e.Elastic == nil {
		return errors.New("export: otlp or elastic is required")
	}
	if o := e.OTLP; o != nil {
		secure, err := exportURL("export.otlp.url", o.URL)
		if err != nil {
			return err
		}
		if o.CAFile != "" && !secure {
			return errors.New("export.otlp.ca_file: the url is not https://, the CA would not be used")
		}
		seen := map[string]bool{}
		check := func(what, name string) error {
			switch lower := strings.ToLower(name); {
			case !headerNamePattern.MatchString(name):
				return fmt.Errorf("export.otlp.%s: %q is not a header name", what, name)
			case seen[lower]:
				return fmt.Errorf("export.otlp: header %q set twice (headers and header_files)", name)
			default:
				seen[lower] = true
			}
			return nil
		}
		for _, name := range slices.Sorted(maps.Keys(o.Headers)) {
			if err := check("headers", name); err != nil {
				return err
			}
			if strings.ContainsAny(o.Headers[name], "\r\n") {
				return fmt.Errorf("export.otlp.headers[%s]: no line break in a value", name)
			}
		}
		for _, name := range slices.Sorted(maps.Keys(o.HeaderFiles)) {
			if err := check("header_files", name); err != nil {
				return err
			}
			if o.HeaderFiles[name] == "" {
				return fmt.Errorf("export.otlp.header_files[%s]: the file is required", name)
			}
		}
	}
	if el := e.Elastic; el != nil {
		if len(el.URLs) == 0 {
			return errors.New("export.elastic.urls is required")
		}
		secure := false
		for i, raw := range el.URLs {
			https, err := exportURL(fmt.Sprintf("export.elastic.urls[%d]", i), raw)
			if err != nil {
				return err
			}
			secure = secure || https
		}
		if el.CAFile != "" && !secure {
			return errors.New("export.elastic.ca_file: no url is https://, the CA would not be used")
		}
		password := el.Password != "" || el.PasswordFile != ""
		key := el.APIKey != "" || el.APIKeyFile != ""
		switch {
		case el.Username != "" && key:
			return errors.New("export.elastic: username with password, or api_key, not both")
		case el.Username != "" && !password:
			return errors.New("export.elastic.password (or password_file) is required with username")
		case el.Username == "" && password:
			return errors.New("export.elastic.username is required with password")
		}
		if !prefixPattern.MatchString(el.Prefix) {
			return fmt.Errorf("export.elastic.prefix %q: expected lower case letters, digits, dots, dashes and underscores, starting with a letter or a digit", el.Prefix)
		}
		if el.BulkMaxDocs < 1 || el.BulkMaxDocs > 10_000 {
			return fmt.Errorf("export.elastic.bulk_max_docs %d: expected between 1 and 10000", el.BulkMaxDocs)
		}
	}
	return nil
}

// readExportSecrets loads the secrets of the export that come from files.
func (c *Config) readExportSecrets(read func(what, file string, into *string) error) error {
	e := c.Export
	if e == nil {
		return nil
	}
	if o := e.OTLP; o != nil {
		for _, name := range slices.Sorted(maps.Keys(o.HeaderFiles)) {
			what := fmt.Sprintf("export.otlp.header_files[%s]", name)
			var value string
			if err := read(what, o.HeaderFiles[name], &value); err != nil {
				return err
			}
			if value == "" || strings.ContainsAny(value, "\r\n") {
				return fmt.Errorf("%s: expected one line", what)
			}
			if o.Headers == nil {
				o.Headers = map[string]string{}
			}
			o.Headers[name] = value
		}
	}
	if el := e.Elastic; el != nil {
		if err := read("export.elastic.password_file", el.PasswordFile, &el.Password); err != nil {
			return err
		}
		if err := read("export.elastic.api_key_file", el.APIKeyFile, &el.APIKey); err != nil {
			return err
		}
	}
	return nil
}

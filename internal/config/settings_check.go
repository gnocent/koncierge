package config

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"

	"gopkg.in/yaml.v3"
)

// Options tell what Compose reads and checks.
type Options struct {
	// ReadSecrets reads the files of the secrets into their fields, as Load does; false checks the
	// document without opening any file.
	ReadSecrets bool
	// SecretsOf, with ReadSecrets, limits the reading to the files of those sections (keys of
	// SettingsKeys, auth.ldap for the directory); none: every section. What a check or an application
	// does not use is not read: a file that is gone from another section is not its error.
	SecretsOf []string
	// CheckFiles applies the rule of the files to the sections of the database: a pair (key, path)
	// that Previous does not have, or has with another path, must be under server.secrets_dir, and
	// none is accepted while server.secrets_dir is not set. Left off for the first version of the
	// database, the migration of a file whose paths were written by whoever runs the server.
	CheckFiles bool
	// Previous is the document of settings of the version that this one follows.
	Previous string
}

// Compose reads the configuration made of the sections of the file that stay in force (Merge) and
// of the document of settings, and checks it as a whole with the analysis of the file: the sections
// of the database are not valid on their own, they are valid together with the file (the roles of
// the clusters follow auth.mode, the rules name the clusters). No section of the database may write
// a secret, and, with CheckFiles, no new file is accepted out of server.secrets_dir; this is
// checked before any file is read. An error comes with its place, as a *Located.
func Compose(file, settings string, o Options) (*Config, Merged, error) {
	m, err := Merge(file, settings)
	if err != nil {
		return nil, m, err
	}
	cfg, err := parse([]byte(m.Text), false)
	if err != nil {
		return nil, m, m.locate(err)
	}
	if strings.TrimSpace(file) == "" && cfg.secretsDefault {
		// No file, no server to agree with on a folder: no default.
		cfg.Server.SecretsDir, cfg.secretsDefault = "", false
	}
	parts, err := SplitSettings(settings)
	if err != nil {
		return nil, m, err
	}
	var keys []string
	for _, p := range parts {
		keys = append(keys, p.Key)
	}
	var prev *Config
	if o.CheckFiles && strings.TrimSpace(o.Previous) != "" {
		prev, _ = decodeConfig(o.Previous)
	}
	if err := cfg.checkSettings(keys, prev, o.CheckFiles); err != nil {
		return nil, m, m.locate(err)
	}
	if o.ReadSecrets {
		if err := cfg.readSecrets(o.SecretsOf...); err != nil {
			return nil, m, m.locate(err)
		}
	}
	return cfg, m, nil
}

// Validate is Compose that opens no file and keeps nothing: what a save of the settings is
// checked with. previous is the document of the version that the save follows.
func Validate(file, settings, previous string) error {
	if _, _, err := Compose(file, settings, Options{CheckFiles: true, Previous: previous}); err != nil {
		return err
	}
	if err := checkRetentionFloor(settings, previous); err != nil {
		return err
	}
	parts, _ := SplitSettings(settings) // it reads: Compose split it
	for _, p := range parts {
		if lines := commentSecretLines(p.Text); len(lines) > 0 {
			return &Located{Section: p.Key, Line: lines[0], Msg: fmt.Sprintf(
				"line %d: a secret is written in a comment: the text of a section is kept as it is written, comments included, in the versions, the exports and the backups; remove it, and name a file with the _file key", lines[0])}
		}
	}
	return nil
}

// Located is an error of the analysis with its place: the section of the text that holds the
// line, and the line in that text, from 1 (0 when the error has no line).
type Located struct {
	Msg     string
	Section string // server, auth, alerts, ... or auth.ldap
	// FromFile says that the line is in the configuration file: nobody can change it from the
	// settings.
	FromFile bool
	Line     int
	// Err is the error that was located, when there is one to look into (errors.As).
	Err error
}

func (e *Located) Error() string { return e.Msg }

func (e *Located) Unwrap() error { return e.Err }

var (
	lineRe = regexp.MustCompile(`\bline (\d+)\b`)
	pathRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_-]*(?:\.[A-Za-z0-9_-]+|\[\d+\])*`)
)

// locate gives an error its section and its line: the line that the error names (a YAML error), or
// the line of the node of the path that it starts with (the analysis says clusters[1].sasl.username),
// or the deepest node of that path that exists. One error at a time, as the analysis gives it.
func (m Merged) locate(err error) error {
	var already *Located
	if errors.As(err, &already) {
		return err
	}
	msg := err.Error()
	line := 0
	if sub := lineRe.FindStringSubmatch(msg); sub != nil && (strings.HasPrefix(msg, "yaml:") || strings.Contains(msg, "yaml: ")) {
		line, _ = strconv.Atoi(sub[1])
	} else if path := pathRe.FindString(msg); path != "" {
		line = nodeLine(m.Text, path)
	}
	loc := &Located{Msg: msg, Err: err}
	if line <= 0 {
		return loc
	}
	best := -1
	for i, s := range m.Spans {
		if line >= s.Start && line <= s.End && (best < 0 || s.End-s.Start < m.Spans[best].End-m.Spans[best].Start) {
			best = i
		}
	}
	if best >= 0 {
		s := m.Spans[best]
		loc.Section, loc.FromFile, loc.Line = s.Key, s.FromFile, line-s.Start+s.Offset+1
	}
	return loc
}

// nodeLine finds the line, in a document, of the node that a path such as clusters[1].sasl.username
// names, or of the deepest of its nodes that is there.
func nodeLine(text, path string) int {
	var root yaml.Node
	if yaml.Unmarshal([]byte(text), &root) != nil || len(root.Content) == 0 {
		return 0
	}
	n, line := root.Content[0], 0
	for _, step := range strings.Split(strings.ReplaceAll(strings.ReplaceAll(path, "[", ".["), "]", ""), ".") {
		if step == "" {
			continue
		}
		var next *yaml.Node
		switch {
		case strings.HasPrefix(step, "[") && n.Kind == yaml.SequenceNode:
			if i, err := strconv.Atoi(step[1:]); err == nil && i < len(n.Content) {
				next, line = n.Content[i], n.Content[i].Line
			}
		case n.Kind == yaml.MappingNode:
			for i := 0; i+1 < len(n.Content); i += 2 {
				if n.Content[i].Value == step {
					next, line = n.Content[i+1], n.Content[i].Line
					break
				}
			}
		}
		if next == nil {
			break
		}
		n = next
	}
	return line
}

// decodeConfig reads a document as the types of the configuration, with no default and no check:
// enough to find the fields of the sections in it.
func decodeConfig(text string) (*Config, error) {
	var cfg Config
	dec := yaml.NewDecoder(bytes.NewReader([]byte(text)))
	dec.KnownFields(true)
	if err := dec.Decode(&cfg); err != nil && err.Error() != "EOF" {
		return nil, err
	}
	return &cfg, nil
}

// Readable says whether a document of settings reads, as sections and as the types of the
// configuration: what the comparison of a document with another one needs of the second.
func Readable(text string) bool {
	if _, err := SplitSettings(text); err != nil {
		return false
	}
	_, err := decodeConfig(text)
	return err == nil
}

// What a field of the configuration holds, as far as the settings are concerned.
type fieldKind int

const (
	plainField  fieldKind = iota
	fileField             // the path of a file: a string named *_file
	filesField            // paths of files: a map or a list of strings named *_files
	secretField           // a secret written in the document: password beside password_file, headers beside header_files
)

// structTags lists the yaml names of the fields of a structure.
func structTags(t reflect.Type) map[string]bool {
	tags := map[string]bool{}
	for i := 0; i < t.NumField(); i++ {
		if n, _, _ := strings.Cut(t.Field(i).Tag.Get("yaml"), ","); n != "" {
			tags[n] = true
		}
	}
	return tags
}

// classify says what a field is. The fields are found by the shape of the structures, so that a
// secret or a file that a later version adds is caught without a list to keep: a field that has a
// sibling of the same name and _file is a secret, one that ends with _file is a file.
func classify(f reflect.StructField, tags map[string]bool) fieldKind {
	name, _, _ := strings.Cut(f.Tag.Get("yaml"), ",")
	str := f.Type.Kind() == reflect.String
	switch {
	case name == "" || name == "-":
		return plainField
	case str && strings.HasSuffix(name, "_file"):
		return fileField
	case strings.HasSuffix(name, "_files") && (f.Type.Kind() == reflect.Slice || f.Type.Kind() == reflect.Map) && f.Type.Elem().Kind() == reflect.String:
		return filesField
	case str && tags[name+"_file"]:
		return secretField
	case name == "headers" && f.Type.Kind() == reflect.Map && tags["header_files"]:
		return secretField
	}
	return plainField
}

// finding is a field of a section of the database that holds a path or a secret.
type finding struct {
	// path is where it is, by position (clusters[1].sasl.password_file): for the messages.
	path string
	// key is the same by name (clusters[b].sasl.password_file), which does not change when another
	// cluster is added before: the key of a pair (key, path).
	key   string
	value string
	file  bool // the path of a file; else a secret written in the document
}

// sectionValues are the parts of a configuration that each key of SettingsKeys holds.
func (c *Config) sectionValues() []struct {
	key string
	v   reflect.Value
} {
	return []struct {
		key string
		v   reflect.Value
	}{
		{"alerts", reflect.ValueOf(c.Alerts)}, {"assistant", reflect.ValueOf(c.Assistant)}, {"teams", reflect.ValueOf(c.Teams)},
		{"export", reflect.ValueOf(c.Export)}, {"masking", reflect.ValueOf(c.Masking)}, {"clusters", reflect.ValueOf(c.Clusters)},
		{ldapKey, reflect.ValueOf(c.Auth.LDAP)},
	}
}

// findings lists the files and the secrets written inline of the given sections (all of them when
// keys is empty).
func (c *Config) findings(keys ...string) []finding {
	var out []finding
	for _, s := range c.sectionValues() {
		if len(keys) > 0 && !isKey(keys, s.key) {
			continue
		}
		path := s.key
		walkFindings(s.v, path, path, &out)
	}
	return out
}

func sortedKeys(v reflect.Value) []reflect.Value {
	keys := v.MapKeys()
	sort.Slice(keys, func(i, j int) bool { return keys[i].String() < keys[j].String() })
	return keys
}

// label names a list element by its id or its name when it has one, else by its position.
func label(v reflect.Value, i int) string {
	for v.Kind() == reflect.Pointer || v.Kind() == reflect.Interface {
		if v.IsNil() {
			return strconv.Itoa(i)
		}
		v = v.Elem()
	}
	if v.Kind() == reflect.Struct {
		for _, tag := range []string{"id", "name"} {
			for j := 0; j < v.NumField(); j++ {
				if n, _, _ := strings.Cut(v.Type().Field(j).Tag.Get("yaml"), ","); n == tag && v.Field(j).Kind() == reflect.String && v.Field(j).String() != "" {
					return v.Field(j).String()
				}
			}
		}
	}
	return strconv.Itoa(i)
}

func walkFindings(v reflect.Value, path, key string, out *[]finding) {
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface:
		if !v.IsNil() {
			walkFindings(v.Elem(), path, key, out)
		}
	case reflect.Slice:
		for i := 0; i < v.Len(); i++ {
			walkFindings(v.Index(i), fmt.Sprintf("%s[%d]", path, i), fmt.Sprintf("%s[%s]", key, label(v.Index(i), i)), out)
		}
	case reflect.Map:
		for _, k := range sortedKeys(v) {
			walkFindings(v.MapIndex(k), path+"."+k.String(), key+"."+k.String(), out)
		}
	case reflect.Struct:
		t := v.Type()
		tags := structTags(t)
		for i := 0; i < t.NumField(); i++ {
			f := t.Field(i)
			if !f.IsExported() {
				continue
			}
			name, opts, _ := strings.Cut(f.Tag.Get("yaml"), ",")
			if name == "-" {
				continue
			}
			fv := v.Field(i)
			at, kat := path+"."+name, key+"."+name
			if strings.Contains(opts, "inline") {
				walkFindings(fv, path, key, out)
				continue
			}
			switch classify(f, tags) {
			case fileField:
				if fv.String() != "" {
					*out = append(*out, finding{at, kat, fv.String(), true})
				}
			case secretField:
				if (fv.Kind() == reflect.String && fv.String() != "") || (fv.Kind() == reflect.Map && fv.Len() > 0) {
					*out = append(*out, finding{path: at, key: kat})
				}
			case filesField:
				if fv.Kind() == reflect.Map {
					for _, k := range sortedKeys(fv) {
						*out = append(*out, finding{at + "." + k.String(), kat + "." + k.String(), fv.MapIndex(k).String(), true})
					}
				} else {
					for j := 0; j < fv.Len(); j++ {
						*out = append(*out, finding{fmt.Sprintf("%s[%d]", at, j), fmt.Sprintf("%s[%d]", kat, j), fv.Index(j).String(), true})
					}
				}
			default:
				walkFindings(fv, at, kat, out)
			}
		}
	}
}

// inlineSecrets decodes the text of a section, on its own and with no check, and lists where it
// writes a secret: the paths, never the values. It says nothing of a text that does not decode
// (the analysis of the whole reports that).
func inlineSecrets(key, text string) []string {
	cfg, err := decodeConfig(text)
	if err != nil {
		return nil
	}
	var out []string
	for _, f := range cfg.findings(key) {
		if !f.file {
			out = append(out, f.path)
		}
	}
	return out
}

// secretKeyNames are the names of the fields that hold a secret in the document, found by the shape of
// the structures like the fields themselves are (a field that has a sibling of the same name and
// _file, headers beside header_files): password, bind_password, api_key, token...
var secretKeyNames = sync.OnceValue(func() []string {
	seen := map[reflect.Type]bool{}
	names := map[string]bool{}
	var walk func(t reflect.Type)
	walk = func(t reflect.Type) {
		for t.Kind() == reflect.Pointer || t.Kind() == reflect.Slice || t.Kind() == reflect.Map {
			t = t.Elem()
		}
		if t.Kind() != reflect.Struct || seen[t] {
			return
		}
		seen[t] = true
		tags := structTags(t)
		for i := 0; i < t.NumField(); i++ {
			f := t.Field(i)
			if classify(f, tags) == secretField {
				name, _, _ := strings.Cut(f.Tag.Get("yaml"), ",")
				names[name] = true
			}
			walk(f.Type)
		}
	}
	walk(reflect.TypeOf(Config{}))
	return slices.Sorted(maps.Keys(names))
})

// commentKeyRe finds, in the text of a comment, a key of a secret followed by something.
var commentKeyRe = sync.OnceValue(func() *regexp.Regexp {
	names := secretKeyNames()
	for i, n := range names {
		names[i] = regexp.QuoteMeta(n)
	}
	return regexp.MustCompile(`(?i)(?:^|[^A-Za-z0-9_])["']?(?:` + strings.Join(names, "|") + `)["']?[ \t]*:[ \t]*(.*)$`)
})

// liveKeyRe finds a line of code that holds a key of a secret (or a list item that opens with it): the key,
// the colon, and what follows it up to the end of the line, comment excluded by the caller.
var liveKeyRe = sync.OnceValue(func() *regexp.Regexp {
	names := secretKeyNames()
	for i, n := range names {
		names[i] = regexp.QuoteMeta(n)
	}
	return regexp.MustCompile(`(?i)^[ \t]*(?:-[ \t]+)*["']?(?:` + strings.Join(names, "|") + `)["']?[ \t]*:(.*)$`)
})

// emptyValue says whether what follows the colon of a key is no value: nothing, an empty string, null, or
// a flow that opens or is empty.
func emptyValue(s string) bool {
	v := strings.Trim(s, "{}[], \t\"'")
	return v == "" || v == "~" || strings.EqualFold(v, "null")
}

// commentSecretLines lists the lines (from 1) of a text whose comment holds a key of a secret followed
// by a value: a password that was commented out and not removed. The text of a section goes to the
// database as it is written, comments included, so what is in them is kept, shown and exported like a
// field. A key alone, an empty value and the _file keys are not secrets. A # that opens a comment
// follows a space or starts the line; a # in a quoted string is taken for one too (a false alarm is
// refused, a leak is not).
//
// A block commented out over several lines counts too: a key of a secret with no value on its line (or
// that only opens a flow, "{" or "["), under which commented lines that are more indented hold a value
// (headers: then, below, X-Key: abc). The line named is the one of the key. The block ends at a line that is
// not a comment, at an empty line, and at a comment that is not more indented than the key; a note under the
// key is taken for a value, which is the safe side.
//
// A key of a secret that is alive and has no value of its own counts too when what would be its value is
// in a comment: any text in the comment at the end of its line (password: # hunter2), or, under it, commented
// lines that are more indented than the key and hold a value (headers: then, below, #   X-Key: abc). The
// rule is that of the key commented out; a note is taken for a value, which is the safe side. A key of a
// file (password_file) is not a key of a secret: its comment may say what it likes.
func commentSecretLines(text string) []int {
	var out []int
	re := commentKeyRe()
	live := liveKeyRe()
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		at := commentStart(line)
		code, comment := line, ""
		if at >= 0 {
			code, comment = line[:at], line[at+1:]
		}
		if m := live.FindStringSubmatch(code); m != nil && emptyValue(m[1]) &&
			(strings.TrimSpace(comment) != "" || blockHoldsValue(lines[i+1:], leadingSpace(line))) {
			out = append(out, i+1)
			continue
		}
		if at < 0 {
			continue
		}
		m := re.FindStringSubmatch(line[at+1:])
		if m == nil {
			continue
		}
		v := strings.Trim(m[1], "{}[], \t\"'")
		if v != "" && v != "~" && !strings.EqualFold(v, "null") {
			out = append(out, i+1)
			continue
		}
		if opens := strings.TrimSpace(m[1]); opens != "" && opens != "{" && opens != "[" {
			continue
		}
		// The column that what is under the key must be past: the text of the comment when the line is
		// a comment, the line itself when the comment follows a field.
		col := leadingSpace(line)
		if strings.TrimSpace(line[:at]) == "" {
			col = at + 1 + leadingSpace(line[at+1:])
		}
		if blockHoldsValue(lines[i+1:], col) {
			out = append(out, i+1)
		}
	}
	return out
}

// commentStart is where the comment of a line starts (its #), -1 when it has none.
func commentStart(line string) int {
	for j := 0; j < len(line); j++ {
		if line[j] == '#' && (j == 0 || line[j-1] == ' ' || line[j-1] == '\t') {
			return j
		}
	}
	return -1
}

func leadingSpace(s string) int { return len(s) - len(strings.TrimLeft(s, " \t")) }

// blockHoldsValue reads the commented lines that follow a key, while they are more indented than col, and
// says whether one of them holds a value.
func blockHoldsValue(rest []string, col int) bool {
	for _, line := range rest {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "#") {
			return false // a line of code, or an empty line: the block is over
		}
		body := trimmed[1:]
		if strings.TrimSpace(body) == "" {
			continue
		}
		if leadingSpace(line)+1+leadingSpace(body) <= col {
			return false
		}
		if commentedValue(strings.TrimSpace(body)) {
			return true
		}
	}
	return false
}

// commentedValue says whether a commented line of a block holds a value: not a key with nothing after
// it, not an empty flow, not a closing bracket, and a list item or a scalar is one.
func commentedValue(c string) bool {
	for c == "-" || strings.HasPrefix(c, "- ") {
		c = strings.TrimSpace(strings.TrimPrefix(c, "-"))
	}
	if strings.Trim(c, "{}[], \t\"'") == "" || strings.EqualFold(c, "null") || c == "~" {
		return false
	}
	if strings.HasSuffix(c, ":") {
		return false // a key that opens the next level
	}
	if _, v, ok := strings.Cut(c, ": "); ok {
		v = strings.Trim(v, "{}[], \t\"'")
		return v != "" && v != "~" && !strings.EqualFold(v, "null")
	}
	return true
}

// commentSecrets names, for the messages, where the comments of a text hold a secret: the lines, never
// the values. base is added to the lines, to give those of the document that the text was cut from.
func commentSecrets(text string, base int) []string {
	var out []string
	for _, l := range commentSecretLines(text) {
		out = append(out, fmt.Sprintf("comment, line %d", base+l))
	}
	return out
}

// checkSettings checks the sections that come from the database: no secret written in them, and,
// with files, no file that is new out of server.secrets_dir. prev is the version that this one
// follows: its pairs of a key and a path are accepted as they are.
func (c *Config) checkSettings(keys []string, prev *Config, files bool) error {
	if len(keys) == 0 {
		return nil
	}
	had := map[[2]string]bool{}
	if prev != nil {
		for _, f := range prev.findings(keys...) {
			if f.file {
				had[[2]string{f.key, f.value}] = true
			}
		}
	}
	var root string
	for _, f := range c.findings(keys...) {
		if !f.file {
			return fmt.Errorf("%s: a secret cannot be written in the settings kept in the database: put it in a file under server.secrets_dir and name that file with %s_file",
				f.path, f.path[strings.LastIndex(f.path, ".")+1:])
		}
		if !files || had[[2]string{f.key, f.value}] {
			continue
		}
		if c.Server.SecretsDir == "" {
			return fmt.Errorf("%s %q: a new file cannot be named in the settings kept in the database while server.secrets_dir is not set in the configuration file", f.path, f.value)
		}
		if root == "" {
			r, err := resolveExisting(filepath.Clean(c.Server.SecretsDir))
			if err != nil {
				return fmt.Errorf("server.secrets_dir %q: %w", c.Server.SecretsDir, err)
			}
			root = r
		}
		if err := fileUnder(root, f.value); err != nil {
			return fmt.Errorf("%s %q: %w (a new file of the settings kept in the database is under server.secrets_dir %s)", f.path, f.value, err, c.Server.SecretsDir)
		}
	}
	return nil
}

// fileUnder says whether the path, once cleaned and with every link followed, is inside root (itself
// resolved) and, when it exists, is a regular file. The file need not exist, but no link may lead out
// of root on the way to where it would be. Nothing is opened.
func fileUnder(root, path string) error {
	if !filepath.IsAbs(path) {
		return errors.New("expected an absolute path")
	}
	real, err := resolveExisting(filepath.Clean(path))
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(root, real)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return errors.New("out of the folder of secrets")
	}
	if fi, err := os.Stat(real); err == nil && !fi.Mode().IsRegular() {
		return errors.New("not a regular file")
	}
	return nil
}

// resolveExisting follows every link of a path, up to the part of it that exists; the rest is
// appended as it is (it has no link, nothing being there). A link that leads nowhere is refused.
func resolveExisting(p string) (string, error) {
	r, err := filepath.EvalSymlinks(p)
	if err == nil {
		return r, nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	if _, lerr := os.Lstat(p); lerr == nil {
		return "", errors.New("a link that leads nowhere")
	}
	dir, base := filepath.Split(p)
	if dir == "" || filepath.Clean(dir) == p {
		return "", err
	}
	r, err = resolveExisting(filepath.Clean(dir))
	if err != nil {
		return "", err
	}
	return filepath.Join(r, base), nil
}

// FileUnderSecretsDir says whether the file is inside secretsDir, both resolved with their links
// followed, by the rule of server.secrets_dir. It returns an error when it is not, or when secretsDir
// is empty or cannot be resolved.
func FileUnderSecretsDir(secretsDir, path string) error {
	if secretsDir == "" {
		return errors.New("server.secrets_dir is not set")
	}
	root, err := resolveExisting(filepath.Clean(secretsDir))
	if err != nil {
		return fmt.Errorf("server.secrets_dir %q: %w", secretsDir, err)
	}
	return fileUnder(root, path)
}

// ClusterFile is a file that a cluster names: Field is its key in the cluster (sasl.password_file),
// Path what it holds.
type ClusterFile struct{ Field, Path string }

// ClusterReferences lists, for one cluster that is not saved yet, every file it names (the keys of its
// tls, truststore and keystore with their password files, sasl, metrics, and the others) and where it
// writes a secret inline: the fields, never the values.
func ClusterReferences(c Cluster) (files []ClusterFile, inline []string) {
	cfg := &Config{Clusters: []Cluster{c}}
	for _, f := range cfg.findings("clusters") {
		field := strings.TrimPrefix(f.path, "clusters[0].")
		if f.file {
			files = append(files, ClusterFile{Field: field, Path: f.value})
		} else {
			inline = append(inline, field)
		}
	}
	return files, inline
}

// isSecretKeyName says whether a key of a document holds a secret (the same names the checks of the text use), whatever its case.
func isSecretKeyName(k string) bool {
	return slices.ContainsFunc(secretKeyNames(), func(n string) bool { return strings.EqualFold(n, k) })
}

// SecretPaths lists, in a value decoded from JSON, the paths of the keys of a secret that hold something, at any
// depth: the paths, never the values. It reads the shape as it came, so it holds for what does not decode as a cluster.
func SecretPaths(v any) []string {
	var out []string
	var walk func(v any, path string)
	walk = func(v any, path string) {
		switch t := v.(type) {
		case map[string]any:
			for _, k := range slices.Sorted(maps.Keys(t)) {
				p := k
				if path != "" {
					p = path + "." + k
				}
				if isSecretKeyName(k) && !emptyJSON(t[k]) {
					out = append(out, p)
					continue
				}
				walk(t[k], p)
			}
		case []any:
			for i, e := range t {
				walk(e, fmt.Sprintf("%s[%d]", path, i))
			}
		}
	}
	walk(v, "")
	return out
}

func emptyJSON(v any) bool {
	switch t := v.(type) {
	case nil:
		return true
	case string:
		return t == ""
	case map[string]any:
		return len(t) == 0
	case []any:
		return len(t) == 0
	}
	return false
}

// MaskSecrets gives a copy of a value decoded from JSON where whatever a key of a secret holds is replaced by "***".
func MaskSecrets(v any) any {
	switch t := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, e := range t {
			if isSecretKeyName(k) && !emptyJSON(e) {
				out[k] = "***"
			} else {
				out[k] = MaskSecrets(e)
			}
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, e := range t {
			out[i] = MaskSecrets(e)
		}
		return out
	}
	return v
}

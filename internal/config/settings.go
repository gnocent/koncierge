package config

import (
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"gopkg.in/yaml.v3"
)

// The settings are shared between two homes. The file holds what the server needs to start and to
// let someone in: server, and auth without its directory. The database holds the rest, as the text
// of a YAML document written by whoever saved it: alerts, assistant, teams, export, masking,
// clusters and auth.ldap. Nothing here writes a document back from a Config, whose fields hold the
// secrets that were read from their files: the sections are cut and joined as text.

// MaxSettingsBytes bounds a document of settings.
const MaxSettingsBytes = 1 << 20

// BootstrapKeys are the keys of the file that the database never holds. The directory,
// auth.ldap, is not among what stays in the file: see SettingsKeys.
var BootstrapKeys = []string{"server", "auth"}

// SettingsKeys are the sections of the document kept in the database. auth.ldap is the one
// directory of the section auth; the rest of auth (mode, session, super_admins, the unauthenticated
// network) is in the file.
var SettingsKeys = []string{"alerts", "assistant", "teams", "export", "masking", "clusters", "auth.ldap"}

// ldapKey is the key of the directory in SettingsKeys; its text is `auth:` and the `ldap:` under it.
const ldapKey = "auth.ldap"

// Section is one part of a document: the lines from its key, the comments just above it included,
// to the next section, as they are written.
type Section struct {
	// Key is a top-level key, or auth.ldap.
	Key string
	// Text is a document on its own, ending with a line break: for auth.ldap, `auth:` and what is
	// under `ldap:`.
	Text string
	// Line is the first line of the section in the text it was cut from, from 1.
	Line int
}

// topKey is a key of the top level of a document, with the lines it covers.
type topKey struct {
	name       string
	start, end int // lines [start, end), from 0, comments above the key included
	key, val   *yaml.Node
}

// doc is a YAML text cut at the keys of its top level.
type doc struct {
	lines []string
	keys  []topKey
}

// parseDoc reads the text as one YAML document made of a block mapping, and finds the lines of each
// key of its top level.
func parseDoc(text string) (*doc, error) {
	if !utf8.ValidString(text) {
		return nil, errors.New("the document is not valid UTF-8 text")
	}
	dec := yaml.NewDecoder(strings.NewReader(text))
	var root yaml.Node
	if err := dec.Decode(&root); err != nil {
		if errors.Is(err, io.EOF) {
			return &doc{}, nil
		}
		return nil, err
	}
	var more yaml.Node
	if err := dec.Decode(&more); !errors.Is(err, io.EOF) {
		if err != nil {
			return nil, err
		}
		return nil, errors.New("the document has more than one YAML document: only one is read")
	}
	if root.Kind != yaml.DocumentNode || len(root.Content) != 1 {
		return nil, errors.New("not a YAML document")
	}
	m := root.Content[0]
	if m.Kind == yaml.ScalarNode && m.Tag == "!!null" {
		return &doc{}, nil
	}
	if m.Kind != yaml.MappingNode {
		return nil, fmt.Errorf("line %d: the document must be a mapping of sections", m.Line)
	}
	if m.Style&yaml.FlowStyle != 0 {
		return nil, fmt.Errorf("line %d: write the sections as a block (one key per line), not as {...}", m.Line)
	}
	lines := strings.Split(text, "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	// A line that ends the document would drop what follows when the sections are joined.
	for len(lines) > 0 && strings.TrimRight(lines[len(lines)-1], " \t\r") == "..." {
		lines = lines[:len(lines)-1]
	}
	d := &doc{lines: lines}
	seen := map[string]bool{}
	for i := 0; i+1 < len(m.Content); i += 2 {
		k, v := m.Content[i], m.Content[i+1]
		if k.Kind != yaml.ScalarNode {
			return nil, fmt.Errorf("line %d: a section is named by a plain key", k.Line)
		}
		if seen[k.Value] {
			return nil, fmt.Errorf("line %d: %s is written twice", k.Line, k.Value)
		}
		seen[k.Value] = true
		d.keys = append(d.keys, topKey{name: k.Value, key: k, val: v, start: d.headStart(k.Line-1, 0, true)})
	}
	for i := range d.keys {
		d.keys[i].end = len(lines)
		if i+1 < len(d.keys) {
			d.keys[i].end = d.keys[i+1].start
		}
	}
	return d, nil
}

// headStart is where the comments just above the line (from 0) begin: no blank line between them
// and the key. They are kept with it. topLevel keeps to the comments at the left margin; floor is
// the line they cannot go above.
func (d *doc) headStart(line, floor int, topLevel bool) int {
	start := line
	for start-1 >= floor && start-1 < len(d.lines) {
		l := d.lines[start-1]
		if !strings.HasPrefix(strings.TrimLeft(l, " \t"), "#") || (topLevel && !strings.HasPrefix(l, "#")) {
			break
		}
		start--
	}
	return start
}

func (d *doc) text(start, end int) string {
	if start >= end {
		return ""
	}
	return strings.Join(d.lines[start:end], "\n") + "\n"
}

func (d *doc) find(name string) (topKey, bool) {
	for _, k := range d.keys {
		if k.name == name {
			return k, true
		}
	}
	return topKey{}, false
}

// hasAnchor says whether a node, or one under it, is an anchor or an alias: they cannot be followed
// from one section to another, and an alias is how a small text becomes a huge value.
func hasAnchor(n *yaml.Node) (line int, found bool) {
	if n == nil {
		return 0, false
	}
	if n.Anchor != "" || n.Kind == yaml.AliasNode {
		return n.Line, true
	}
	for _, c := range n.Content {
		if l, ok := hasAnchor(c); ok {
			return l, true
		}
	}
	return 0, false
}

// writesSecret says whether the text of a section holds a secret that the database must not keep: in a
// field, or in a comment.
func writesSecret(key, text string) bool {
	return len(inlineSecrets(key, text)) > 0 || len(commentSecretLines(text)) > 0
}

// authParts cuts the section auth around its ldap key. rest is the lines of auth without the
// directory; ldap is the lines of the directory; restIndent and ldapIndent are the margins of the
// keys of each (-1 when there are none).
type authParts struct {
	rest, ldap             []string
	restIndent, ldapIndent int
	// ldapStart is the line of the directory (its comments included) in the lines of the document,
	// from 0.
	ldapStart int
	hasLDAP   bool
}

func (d *doc) authParts(k topKey) (authParts, error) {
	p := authParts{restIndent: -1, ldapIndent: -1}
	whole := d.lines[k.start:k.end]
	if k.val.Kind != yaml.MappingNode || len(k.val.Content) == 0 {
		// Empty, or something that holds no ldap key.
		p.rest = whole
		return p, nil
	}
	if k.val.Style&yaml.FlowStyle != 0 {
		for i := 0; i < len(k.val.Content); i += 2 {
			if k.val.Content[i].Value == "ldap" {
				return p, fmt.Errorf("line %d: write auth as a block (one key per line), not as {...}: auth.ldap is cut from it", k.key.Line)
			}
		}
		p.rest = whole
		return p, nil
	}
	type child struct {
		name       string
		start, end int
		node       *yaml.Node
	}
	var kids []child
	for i := 0; i+1 < len(k.val.Content); i += 2 {
		c := k.val.Content[i]
		if c.Line-1 <= k.key.Line-1 {
			return p, fmt.Errorf("line %d: write auth as a block (one key per line)", c.Line)
		}
		kids = append(kids, child{name: c.Value, node: c, start: d.headStart(c.Line-1, k.key.Line, false)})
	}
	for i := range kids {
		kids[i].end = k.end
		if i+1 < len(kids) {
			kids[i].end = kids[i+1].start
		}
	}
	cut := -1
	for i, c := range kids {
		if c.name == "ldap" {
			cut = i
			continue
		}
		if p.restIndent < 0 {
			p.restIndent = c.node.Column - 1
		}
	}
	if cut < 0 {
		p.rest = whole
		return p, nil
	}
	l := kids[cut]
	p.hasLDAP, p.ldapIndent, p.ldapStart = true, l.node.Column-1, l.start
	if line, bad := hasAnchor(k.val.Content[2*cut+1]); bad {
		return p, fmt.Errorf("line %d: anchors and aliases are not accepted in the settings", line)
	}
	p.ldap = d.lines[l.start:l.end]
	p.rest = append(slices.Clone(d.lines[k.start:l.start]), d.lines[l.end:k.end]...)
	return p, nil
}

// reindent moves the lines by delta columns: spaces are added, or taken from the left. A blank line
// is left as it is.
func reindent(lines []string, delta int) []string {
	out := make([]string, len(lines))
	for i, l := range lines {
		switch {
		case delta == 0 || strings.TrimSpace(l) == "":
			out[i] = l
		case delta > 0:
			out[i] = strings.Repeat(" ", delta) + l
		default:
			n := 0
			for n < -delta && n < len(l) && l[n] == ' ' {
				n++
			}
			out[i] = l[n:]
		}
	}
	return out
}

func splitLines(s string) []string { return strings.Split(strings.TrimSuffix(s, "\n"), "\n") }

func isKey(list []string, k string) bool { return slices.Contains(list, k) }

// SplitSettings cuts a document of settings into its sections and checks that it holds nothing but
// sections of the database: not server, nor the rest of auth, nor anchors and aliases, in at most
// MaxSettingsBytes. An empty document has no section.
func SplitSettings(text string) ([]Section, error) {
	if len(text) > MaxSettingsBytes {
		return nil, fmt.Errorf("the settings are %d bytes, %d at most", len(text), MaxSettingsBytes)
	}
	d, err := parseDoc(text)
	if err != nil {
		return nil, err
	}
	var out []Section
	for _, k := range d.keys {
		switch {
		case k.name == "auth":
			if k.val.Kind != yaml.MappingNode || len(k.val.Content) != 2 || k.val.Content[0].Value != "ldap" {
				return nil, fmt.Errorf("line %d: auth: only ldap is kept in the settings; mode, session, super_admins and the rest are in the configuration file", k.key.Line)
			}
			if line, bad := hasAnchor(k.val); bad {
				return nil, fmt.Errorf("line %d: anchors and aliases are not accepted in the settings", line)
			}
			p, err := d.authParts(k)
			if err != nil {
				return nil, err
			}
			if !p.hasLDAP {
				return nil, fmt.Errorf("line %d: auth: only ldap is kept in the settings", k.key.Line)
			}
			out = append(out, Section{Key: ldapKey, Text: d.text(k.start, k.end), Line: k.start + 1})
		case isKey(BootstrapKeys, k.name):
			return nil, fmt.Errorf("line %d: %s is in the configuration file, not in the settings", k.key.Line, k.name)
		case isKey(SettingsKeys, k.name):
			if line, bad := hasAnchor(k.val); bad {
				return nil, fmt.Errorf("line %d: anchors and aliases are not accepted in the settings", line)
			}
			out = append(out, Section{Key: k.name, Text: d.text(k.start, k.end), Line: k.start + 1})
		default:
			return nil, fmt.Errorf("line %d: %q is not a section of the settings (expected %s)", k.key.Line, k.name, strings.Join(SettingsKeys, ", "))
		}
	}
	return out, nil
}

// ReplaceSection puts the text of one section in the document of settings, in the place of the one
// it has, or at the end when it has none: the other sections are not touched. The text is checked
// as a document of settings with only that section. An empty text removes the section.
func ReplaceSection(settings, key, text string) (string, error) {
	if !isKey(SettingsKeys, key) {
		return "", fmt.Errorf("%q is not a section of the settings (expected %s)", key, strings.Join(SettingsKeys, ", "))
	}
	if strings.TrimSpace(text) != "" {
		parts, err := SplitSettings(text)
		if err != nil {
			return "", err
		}
		if len(parts) != 1 || parts[0].Key != key {
			return "", fmt.Errorf("the text of %s must hold %s and nothing else", key, key)
		}
		text = strings.TrimSuffix(text, "\n") + "\n"
	} else {
		text = ""
	}
	parts, err := SplitSettings(settings)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	done := false
	for _, s := range parts {
		if s.Key != key {
			b.WriteString(s.Text)
			continue
		}
		b.WriteString(text)
		done = true
	}
	if !done {
		b.WriteString(text)
	}
	out := b.String()
	if len(out) > MaxSettingsBytes {
		return "", fmt.Errorf("the settings would be %d bytes, %d at most", len(out), MaxSettingsBytes)
	}
	return out, nil
}

// fileDoc reads the configuration file as a document whose keys are all known.
func fileDoc(file string) (*doc, error) {
	d, err := parseDoc(file)
	if err != nil {
		return nil, err
	}
	for _, k := range d.keys {
		if !isKey(BootstrapKeys, k.name) && !isKey(SettingsKeys, k.name) {
			return nil, fmt.Errorf("line %d: field %s not found in type config.Config", k.key.Line, k.name)
		}
	}
	return d, nil
}

// HeldBack is a section that a document has but that cannot go to the database, because it writes
// a secret in the document itself: in a field, or in a comment (a password commented out and not
// removed is in the text that the database keeps).
type HeldBack struct {
	Section string
	// Fields are the paths of the secrets (clusters[0].sasl.password), never their values.
	Fields []string
}

// Extraction is what a document holds of the sections of the database.
type Extraction struct {
	// Text is the sections that can be kept, as they are written (a valid document of settings);
	// Sections are their names, in the order of the document.
	Text     string
	Sections []string
	// HeldBack are the sections that write a secret inline: not in Text.
	HeldBack []HeldBack
	// Ignored are the keys of the document that are not for the database: server, and auth for what
	// it holds besides the directory.
	Ignored []string
}

// ExtractSettings takes from a document, the configuration file or an export of the settings, the
// sections that belong in the database, as they are written. The bootstrap keys are left and named
// in Ignored (an export of the whole configuration is read again as it was written); a section that
// writes a secret inline is named in HeldBack and not taken. Nothing is written back from a Config:
// only the text of the sections is cut.
func ExtractSettings(document string) (Extraction, error) {
	var e Extraction
	d, err := fileDoc(document)
	if err != nil {
		return e, err
	}
	var b strings.Builder
	// base is the number of lines of the document before the text, to give a comment its line there.
	take := func(key, text string, base int) {
		if f := append(inlineSecrets(key, text), commentSecrets(text, base)...); len(f) > 0 {
			e.HeldBack = append(e.HeldBack, HeldBack{Section: key, Fields: f})
			return
		}
		b.WriteString(text)
		e.Sections = append(e.Sections, key)
	}
	for _, k := range d.keys {
		switch {
		case k.name == "server":
			e.Ignored = append(e.Ignored, "server")
		case k.name == "auth":
			p, err := d.authParts(k)
			if err != nil {
				return e, err
			}
			if p.restIndent >= 0 || (k.val.Kind == yaml.MappingNode && len(k.val.Content) > 2*btoi(p.hasLDAP)) {
				e.Ignored = append(e.Ignored, "auth")
			}
			if p.hasLDAP {
				take(ldapKey, "auth:\n"+strings.Join(p.ldap, "\n")+"\n", p.ldapStart-1)
			}
		default:
			take(k.name, d.text(k.start, k.end), k.start)
		}
	}
	e.Text = b.String()
	if _, err := SplitSettings(e.Text); err != nil {
		return Extraction{}, fmt.Errorf("the sections of the document cannot be kept in the database: %w", err)
	}
	return e, nil
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

// ChangedSections names the sections whose text is not the same in two documents of settings, in
// the order of SettingsKeys: what a save changed, what a fall back to an older version loses.
func ChangedSections(a, b string) ([]string, error) {
	text := func(doc string) (map[string]string, error) {
		parts, err := SplitSettings(doc)
		m := map[string]string{}
		for _, p := range parts {
			m[p.Key] = p.Text
		}
		return m, err
	}
	ta, err := text(a)
	if err != nil {
		return nil, err
	}
	tb, err := text(b)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, k := range SettingsKeys {
		if ta[k] != tb[k] {
			out = append(out, k)
		}
	}
	return out, nil
}

// DataDir reads where the file puts the data directory, "data" when it does not say: the one key
// that is needed before the database can be opened and the rest of the configuration be read.
func DataDir(file string) (string, error) {
	var s struct {
		Server struct {
			DataDir string `yaml:"data_dir"`
		} `yaml:"server"`
	}
	if err := yaml.Unmarshal([]byte(file), &s); err != nil {
		return "", err
	}
	if s.Server.DataDir == "" {
		return "data", nil
	}
	return s.Server.DataDir, nil
}

// MergedSpan says which lines of a merged document come from which section.
type MergedSpan struct {
	// Key is server, auth, or a key of SettingsKeys; auth.ldap, when the directory is a part of
	// auth, is a span inside the one of auth.
	Key string
	// Start and End are lines of the merged document, from 1, End included.
	Start, End int
	// Offset is the number of lines of the text of the section that come before Start's line, so
	// that the line L of the document is the line L-Start+Offset+1 of the text of the section.
	Offset int
	// FromFile says that the lines are the file's: the bootstrap sections, and the sections that
	// the file keeps because they write a secret inline.
	FromFile bool
}

// Merged is the document that the configuration is read from: the sections of the file that
// stay in force, then those of the database.
type Merged struct {
	Text  string
	Spans []MergedSpan
	// KeptInFile are the sections of the database's kind that the file keeps because they write a
	// secret inline and the database has none of that name: shown as read-only, they cannot be
	// saved. Ignored are those of the file that the database overrides, or that no secret keeps.
	KeptInFile, Ignored []string
}

// Merge joins the bootstrap sections of the file and the document of settings into one text, cut
// and joined as text. For each section that the database can hold: the database's text is used
// when it has one; otherwise the file's text stays in force when it writes a secret inline (it
// cannot be in the database); the file's text is ignored in the other cases (the database is the
// authority). The directory, auth.ldap, is put inside the auth of the file.
func Merge(file, settings string) (Merged, error) { return merge(file, settings, nil) }

// merge is Merge for a database that owns the sections in owned without giving their text: they are
// ignored in the file, and never kept from it, like the sections of the document.
func merge(file, settings string, owned []string) (Merged, error) {
	fd, err := fileDoc(file)
	if err != nil {
		return Merged{}, err
	}
	parts, err := SplitSettings(settings)
	if err != nil {
		return Merged{}, err
	}
	inBase := map[string]bool{}
	for _, s := range parts {
		inBase[s.Key] = true
	}
	for _, k := range owned {
		inBase[k] = true
	}
	var m Merged
	var b strings.Builder
	n := 0
	add := func(key string, ls []string, offset int, fromFile bool) {
		if len(ls) == 0 {
			return
		}
		b.WriteString(strings.Join(ls, "\n") + "\n")
		m.Spans = append(m.Spans, MergedSpan{Key: key, Start: n + 1, End: n + len(ls), Offset: offset, FromFile: fromFile})
		n += len(ls)
	}
	// What the file keeps, and what it ignores.
	kept := map[string]bool{}
	for _, k := range fd.keys {
		switch {
		case k.name == "auth":
			p, err := fd.authParts(k)
			if err != nil {
				return Merged{}, err
			}
			if !p.hasLDAP {
				continue
			}
			if !inBase[ldapKey] && writesSecret(ldapKey, "auth:\n"+strings.Join(p.ldap, "\n")+"\n") {
				kept[ldapKey] = true
				m.KeptInFile = append(m.KeptInFile, ldapKey)
			} else {
				m.Ignored = append(m.Ignored, ldapKey)
			}
		case isKey(SettingsKeys, k.name):
			if !inBase[k.name] && writesSecret(k.name, fd.text(k.start, k.end)) {
				kept[k.name] = true
				m.KeptInFile = append(m.KeptInFile, k.name)
			} else {
				m.Ignored = append(m.Ignored, k.name)
			}
		}
	}
	var ldap []string // as written in the settings, under `auth:`
	var ldapIndent, ldapOffset int
	for _, s := range parts {
		if s.Key != ldapKey {
			continue
		}
		sd, err := parseDoc(s.Text)
		if err != nil {
			return Merged{}, err
		}
		ap, err := sd.authParts(sd.keys[0])
		if err != nil {
			return Merged{}, err
		}
		ldap, ldapIndent, ldapOffset = ap.ldap, ap.ldapIndent, ap.ldapStart-sd.keys[0].start
	}
	if k, ok := fd.find("server"); ok {
		add("server", fd.lines[k.start:k.end], 0, true)
	}
	ak, hasAuth := fd.find("auth")
	switch {
	case hasAuth && kept[ldapKey]:
		add("auth", fd.lines[ak.start:ak.end], 0, true)
	case hasAuth:
		p, err := fd.authParts(ak)
		if err != nil {
			return Merged{}, err
		}
		rest := p.rest
		if ldap != nil {
			if k := ak.val; !(k.Kind == yaml.MappingNode && k.Style&yaml.FlowStyle == 0 && len(k.Content) > 0) &&
				!(k.Kind == yaml.ScalarNode && k.Tag == "!!null" && k.Value == "") {
				return Merged{}, fmt.Errorf("line %d: write auth as a block (one key per line): auth.ldap is joined to it", ak.key.Line)
			}
			indent := p.restIndent
			if indent < 0 {
				indent = ldapIndent
			}
			start := n + len(rest)
			rest = append(slices.Clone(rest), reindent(ldap, indent-ldapIndent)...)
			add("auth", rest, 0, true)
			m.Spans = append(m.Spans, MergedSpan{Key: ldapKey, Start: start + 1, End: start + len(ldap), Offset: ldapOffset})
			break
		}
		add("auth", rest, 0, true)
	case ldap != nil:
		add("auth", append([]string{"auth:"}, ldap...), 0, false)
		m.Spans = append(m.Spans, MergedSpan{Key: ldapKey, Start: n - len(ldap) + 1, End: n, Offset: ldapOffset})
	}
	for _, k := range fd.keys {
		if k.name != "auth" && kept[k.name] {
			add(k.name, fd.lines[k.start:k.end], 0, true)
		}
	}
	for _, s := range parts {
		if s.Key != ldapKey {
			add(s.Key, splitLines(s.Text), 0, false)
		}
	}
	m.Text = b.String()
	return m, nil
}

// HeldSections names the sections of the database that a document holds, one that does not split
// included (a version that the start refused may be one): the keys at the left margin are read as
// they are written, auth standing for auth.ldap. It is what says that the database owns a section.
func HeldSections(text string) []string {
	if parts, err := SplitSettings(text); err == nil {
		var out []string
		for _, p := range parts {
			out = append(out, p.Key)
		}
		return out
	}
	var out []string
	for _, k := range SettingsKeys {
		name := k
		if k == ldapKey {
			name = "auth"
		}
		if regexp.MustCompile(`(?m)^["']?` + regexp.QuoteMeta(name) + `["']?[ \t]*:`).MatchString(text) {
			out = append(out, k)
		}
	}
	return out
}

// ComposeFileOnly reads the configuration that the file gives by itself when the settings of the
// database cannot be used: its bootstrap sections and the sections it keeps because they write a
// secret inline, except those that the database owns (owned: they are never taken from the file,
// whatever the file still says of them, since it is the text of before the migration). The secrets
// are read. noDirectory is ParseWithoutDirectory.
func ComposeFileOnly(file string, owned []string, noDirectory bool) (*Config, Merged, error) {
	m, err := merge(file, "", owned)
	if err != nil {
		return nil, m, err
	}
	cfg, err := parseWith([]byte(m.Text), true, noDirectory)
	if err != nil {
		return nil, m, m.locate(err)
	}
	return cfg, m, nil
}

// SettingsOrigin is what a start made its configuration of, kept for the routes of the settings:
// they validate a save against the same file, and tell which version is in force.
type SettingsOrigin struct {
	// Path is the configuration file as it was named at the start, made absolute (empty when the
	// configuration was not read from a file). Only the routes of the settings show it.
	Path string
	// File is the text of the configuration file, as it was read. It may write secrets inline
	// (the sections that it keeps for that reason): nothing writes it out as it is.
	File string
	// Applied is the version of the settings that the configuration was made from, 0 for none (the
	// file alone).
	Applied int64
	// FromYAML is the flag -settings-from-yaml: the database was not read.
	FromYAML bool
	// Fallback is set when the start did not apply the current version of the settings: nil when it
	// did.
	Fallback *SettingsFallback
	// MaskingClosed: the database owns the section masking and the start did not load it (the repair
	// mode, or -settings-from-yaml over a database): no message is read, tailed, exported or written,
	// and no action runs, until the settings are repaired and the server restarted.
	MaskingClosed bool
}

// SettingsFallback says what a start did when the current version of the settings did not give a
// valid configuration: which versions it refused and why, and what it applied instead. It is served
// as it is by GET /api/v1/settings (see openapi.yaml).
type SettingsFallback struct {
	// Refused are the versions the start tried and did not take, newest first: the current one, then
	// each earlier confirmed one that did not hold either.
	Refused []RefusedSetting `json:"refused"`
	// Applied is the version in force instead (the latest confirmed one that holds); 0 in the repair
	// mode, where no version of the database is in force.
	Applied int64 `json:"applied"`
	// Degraded is the repair mode: no version holds, and the server runs on the configuration file
	// alone (its bootstrap and the sections it keeps for a secret, nothing that the database owns),
	// without the sections of the database.
	Degraded bool `json:"degraded"`
	// RescueOnly (repair mode): auth.mode is ldap and nothing in the file gives a directory, so that
	// only the rescue account signs in.
	RescueOnly bool `json:"rescue_only"`
}

// RefusedSetting is a version of the settings that a start refused.
type RefusedSetting struct {
	Version int64  `json:"version"`
	Actor   string `json:"actor"`
	Ts      int64  `json:"ts"`
	// Reason is what the analysis said, bounded: a message about a field or a file, never a secret.
	Reason string `json:"reason"`
	// Section and Line place the error in the text of the version, when the analysis could.
	Section string `json:"section,omitempty"`
	Line    int    `json:"line,omitempty"`
}

// SettingsCounts counts what some sections of a document of settings hold: clusters, teams, masking
// (its rules) and alerts (its rules, those on events included). A text that does not decode counts
// nothing.
func SettingsCounts(text string) map[string]int {
	out := map[string]int{}
	cfg, err := decodeConfig(text)
	if err != nil {
		return out
	}
	out["clusters"], out["teams"], out["masking"] = len(cfg.Clusters), len(cfg.Teams), len(cfg.Masking.Rules)
	out["alerts"] = len(cfg.Alerts.Rules) + len(cfg.Alerts.Events)
	return out
}

// ExportDocument is the document of the configuration that a file starts from: the bootstrap
// sections of the file (server, and auth without its directory) and the document of settings, joined
// as text like Merge does. What the file keeps because it writes a secret inline is left out, and
// named in omitted: the text of the file is never written out as it is. Nothing is written back from
// a Config.
func ExportDocument(file, settings string) (text string, omitted []string, err error) {
	fd, err := fileDoc(file)
	if err != nil {
		return "", nil, err
	}
	whole, err := Merge(file, settings)
	if err != nil {
		return "", nil, err
	}
	var b strings.Builder
	if k, ok := fd.find("server"); ok {
		b.WriteString(fd.text(k.start, k.end))
	}
	if k, ok := fd.find("auth"); ok {
		p, err := fd.authParts(k)
		if err != nil {
			return "", nil, err
		}
		if len(p.rest) > 0 {
			b.WriteString(strings.Join(p.rest, "\n") + "\n")
		}
	}
	m, err := Merge(b.String(), settings)
	if err != nil {
		return "", nil, err
	}
	return m.Text, whole.KeptInFile, nil
}

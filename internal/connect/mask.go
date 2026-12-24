package connect

import (
	"cmp"
	"encoding/base64"
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// --- the secrets -----------------------------------------------------------------
//
// Two barriers keep them out of what is shown. By the value: the secrets of a configuration that was read are looked
// for in every text of its connector, whatever their form there (knownSpans). By the form: what a text shows as a
// secret is one, known or not (writtenSpans). Each barrier gives places in the text as it was written, and what any of
// them finds is hidden (cover), so that none hides from another what it looks for. In doubt the mask takes more.

// Masked is what takes the place of a value that is not shown.
const Masked = "********"

// sensitiveWords are the words that make the name of a setting one of a secret.
var sensitiveWords = []string{"password", "pwd", "passwd", "passphrase", "secret", "token", "credential", "jaas"}

// sensitivePairs are those of two words, whatever parts them: user.info, private_key, apiKey.
var sensitivePairs = []string{"userinfo", "privatekey", "apikey", "accountkey", "keystorekey", "sharedaccesskey"}

var parts = strings.NewReplacer(".", "", "_", "", "-", "", " ", "")

// Sensitive says whether the value of a setting of that name is a secret: the
// name holds one of the sensitive words or pairs of words, whatever the case, or ends as the header
// of an account does (http.headers.authorization, when http.authorization.type stays) or as the parameter that signs
// an address (sig, X-Amz-Signature).
func Sensitive(name string) bool {
	name = strings.ToLower(name)
	if strings.HasSuffix(name, "authorization") || strings.HasSuffix(name, "signature") || name == "sig" {
		return true
	}
	holds := func(in string) func(string) bool { return func(w string) bool { return strings.Contains(in, w) } }
	return slices.ContainsFunc(sensitiveWords, holds(name)) || slices.ContainsFunc(sensitivePairs, holds(parts.Replace(name)))
}

// harmless are the ends of a name that holds a sensitive word and is not, in a text, the one of a secret:
// token.endpoint, private_key_id, SharedAccessKeyName, credentials.provider, TokenExpiredException, TokenFilter.java:42.
var harmless = []string{"endpoint", "url", "uri", "type", "class", "provider", "keyid", "keyname", "max", "rotated", "tokenizer", "exception", "error", "java", "jar", "credentialssource"}

// secretName says whether what a text writes after a name is a secret.
func secretName(name string) bool {
	if !Sensitive(name) {
		return false
	}
	flat := parts.Replace(strings.ToLower(name))
	return !slices.ContainsFunc(harmless, func(end string) bool { return strings.HasSuffix(flat, end) })
}

// reference is a value that points at a secret and is not one: ${file:...},
// the reference to a config provider.
var reference = regexp.MustCompile(`^\$\{[^}]*\}$`)

// minSecret is the shortest secret that is looked for in the traces: a shorter
// one would mask words.
const minSecret = 4

// span is the place of a secret in a text.
type span struct{ from, to int }

// cover replaces by the mask the secrets that spans place in text, those that overlap by one, and tells found of each.
// What is empty, already masked or a ${...} reference stays.
func cover(text string, found func(string), spans []span) string {
	spans = slices.DeleteFunc(spans, func(s span) bool {
		return s.from >= s.to || text[s.from:s.to] == Masked || reference.MatchString(text[s.from:s.to])
	})
	if len(spans) == 0 {
		return text
	}
	slices.SortFunc(spans, func(a, b span) int { return cmp.Or(a.from-b.from, b.to-a.to) })
	var out strings.Builder
	done, end := 0, -1
	for _, s := range spans {
		if found != nil {
			found(text[s.from:s.to])
		}
		if s.from > end {
			out.WriteString(text[done:s.from])
			out.WriteString(Masked)
			end = s.to
		}
		end = max(end, s.to)
		done = end
	}
	out.WriteString(text[done:])
	return out.String()
}

// --- by the form -----------------------------------------------------------------

// writtenSpans places the secrets that a text shows by its form, in it and in what it encodes (see unescape).
func writtenSpans(text string) []span {
	spans := formSpans(text)
	if plain, at := unescape(text); plain != "" {
		for _, s := range formSpans(plain) {
			spans = append(spans, span{at[s.from], at[s.to]})
		}
	}
	return spans
}

func formSpans(text string) []span {
	var out []span
	if strings.Contains(text, "PRIVATE KEY") {
		for _, m := range pem.FindAllStringSubmatchIndex(text, -1) {
			out = append(out, span{m[2], m[3]})
		}
	}
	if strings.Contains(text, `/"`) || strings.Contains(text, `/\`) {
		for _, m := range oracleQuoted.FindAllStringIndex(text, -1) {
			n := 0
			for text[m[1]-2-n] == '\\' {
				n++
			}
			if to := closing(text, m[1], '"', n); (to == len(text) || text[to] == '\n') && !strings.Contains(text[m[1]:to], Masked) || strings.HasPrefix(text[to:], text[m[1]-1-n:m[1]]+"@") {
				out = append(out, span{m[1], to})
			}
		}
	}
	out, reasons := refusedSpans(out, text)
	return assignedSpans(accountSpans(out, text), text, reasons)
}

// unescape decodes the %xx of a text, and the \u00xx that some JSON writers put for = and &, and says where each byte
// stood; it gives nothing when there is none.
func unescape(text string) (string, []int) {
	hex := func(c byte) int { return strings.IndexByte("0123456789abcdef", c|0x20) }
	var out []byte
	var at []int
	done := 0
	for i := strings.IndexAny(text, `%\`); i >= 0 && i+2 < len(text); i++ {
		n := i + 1
		if text[i] == '\\' && strings.HasPrefix(text[n:], "u00") {
			n += 3
		} else if text[i] != '%' {
			continue
		}
		if n+1 >= len(text) || hex(text[n]) < 0 || hex(text[n+1]) < 0 {
			continue
		}
		for ; done < i; done++ {
			out, at = append(out, text[done]), append(at, done)
		}
		out, at = append(out, byte(hex(text[n])<<4|hex(text[n+1]))), append(at, i)
		done = n + 2
		i = n + 1
	}
	if done == 0 {
		return "", nil
	}
	for ; done < len(text); done++ {
		out, at = append(out, text[done]), append(at, done)
	}
	return string(out), append(at, len(text))
}

// pem is a private key written whole, up to its end or to that of the text.
var pem = regexp.MustCompile(`(?s)-----BEGIN [A-Z0-9 ]*PRIVATE KEY[A-Z ]*-----(.*?)(?:-----END|$)`)

// runEnd gives the end of the run that starts at from: an address holds no blank, and a quote only between two
// characters of its password.
func runEnd(text string, from int) int {
	for i := from; i < len(text); i++ {
		n := strings.IndexAny(text[i:], " \t\r\n\"'`<>")
		if n < 0 {
			break
		}
		i += n
		inside := !isBlank(text[i]) && i > from && isAlnum(text[i-1]) && i+1 < len(text) &&
			(isAlnum(text[i+1]) || text[i+1] == '@' && host(text[i+2:min(len(text), i+66)]))
		if !inside || text[i] == '\r' || text[i] == '\n' {
			return i
		}
	}
	return len(text)
}

// accountSpans adds to out the passwords of the addresses of a text, read by runs (see runEnd), a run being cut where
// each scheme starts.
func accountSpans(out []span, text string) []span {
	for from := 0; from < len(text); from++ {
		from += tag(text, from)
		to := runEnd(text, from)
		at, scheme := strings.Contains(text[from:to], "@"), false
		for from < to {
			n, end := strings.Index(text[from:to], "://"), to
			for skip := 0; n >= 0; {
				for end = from + n; end > from && isScheme(text[end-1]); end-- {
				}
				if !scheme || end > from {
					break
				}
				// https://admin://... is an account whose password starts with //.
				skip, end = n+3, to
				if n = strings.Index(text[from+skip:to], "://"); n >= 0 {
					n += skip
				}
			}
			switch {
			case scheme:
				out = addressSpans(out, text, from, end)
			default:
				if at {
					out = bareSpans(out, text, from, end)
				}
				if end == to {
					out = quotedSpan(out, text, from, end)
				}
			}
			if n < 0 {
				break
			}
			from, scheme = from+n+3, true
		}
		from = to
	}
	return out
}

// tag gives the length of the name of a tag, its prefix and its end included, that starts at from: <ns:mail>, which is no
// account when </ns:mail> closes it.
func tag(text string, from int) int {
	if from == 0 || text[from-1] != '<' {
		return 0
	}
	n := from
	for n < len(text) && (isName(text[n]) || text[n] == ':') {
		n++
	}
	if n == len(text) || text[n] != '>' || !strings.Contains(text[n:min(len(text), n+1024)], "</"+text[from:n+1]) {
		return 0
	}
	return n + 1 - from
}

func isScheme(c byte) bool { return isAlnum(c) || c == '+' || c == '.' || c == '-' }

func isAlnum(c byte) bool { return '0' <= c && c <= '9' || 'a' <= c|0x20 && c|0x20 <= 'z' }

// hosts is what stands before the path of an address without an account: a host and its port, or a list of them.
var hosts = regexp.MustCompile(`^(?:(?:[\w.*-]*|\$\{[^}]*\}|\[[0-9A-Fa-f:.%]+\])(?::[1-9]\d{1,4})?(?:[,;|)\]&]+|$))*$`)

// withPort is an @ followed by a host and its port: it ends an account, even after what may be a port and a path.
var withPort = regexp.MustCompile(`@(?:[\w.-]+|\[[0-9A-Fa-f:.%]+\]):\d+(?:[/?#,;|)]|$)`)

// addressSpans places the password of the address whose account or host starts at from. What ends an account is the
// last @, a password holding any sign; an @ is of the path when hosts alone stand before the first /.
func addressSpans(out []span, text string, from, to int) []span {
	run := text[from:to]
	head := run
	if i := strings.IndexAny(run, "/?#"); i >= 0 {
		head = run[:i]
	}
	last, colon := strings.LastIndexByte(run, '@'), strings.IndexByte(head, ':')
	if colon >= 0 && run[0] != '[' && !strings.Contains(run, Masked) {
		read := strings.TrimRight(run[colon+1:], ":.!\\")
		if n := port(read); n > 0 && n < len(read) { // a port and a path
		} else if end := beyond(text, to, n > 0, strings.Contains(read, "@")); end > 0 {
			if first := strings.IndexByte(run, '@'); first >= 0 && first < colon { // the account holds an @: it goes with its password
				colon = -1
			}
			return append(out, span{from + colon + 1, end})
		}
	}
	switch {
	case last < 0:
		return out
	case !strings.Contains(head, "@") && (colon < 0 || hosts.MatchString(head) && !withPort.MatchString(run[last:])):
		return bareSpans(out, text, from+len(head), to)
	}
	// An account alone, or with an empty password, is a token (https://<token>@host).
	if colon < 0 || colon > strings.IndexByte(run, '@') || colon+1 == last {
		colon = -1
	}
	return append(out, span{from + colon + 1, from + last})
}

// structure is what stands between two values, and not inside a password: "https://es1","mail":"a@b".
var structure = regexp.MustCompile(`[,:]\s*\\*["'{\[]|["'][}\])]+(?:[\s,;"']|$)|</\w+>`)

// beyond gives the end of a password that goes on after to, where a blank or a quote stopped the reading of an address:
// up to the @ of a host that follows a quote without a blank, or, unless what was read may be whole (a port, an account
// and its host), up to the first @ of the line, or to the end of the text that was cut there.
func beyond(text string, to int, isPort, whole bool) int {
	rest := text[to:min(len(text), to+256)]
	if i := strings.IndexByte(rest, '\n'); i >= 0 {
		rest = rest[:i]
	}
	if i := strings.Index(rest, "://"); i >= 0 {
		rest = rest[:i]
	}
	word := rest
	if i := strings.IndexAny(rest, " \t"); i >= 0 {
		word = rest[:i]
	}
	if i := strings.IndexByte(word, '@'); i > 0 && host(word[i+1:]) && !structure.MatchString(word[:i]) && !strings.Contains(word[:i], Masked) && !(isPort && strings.IndexByte(",;:.)]}>/", word[1]) >= 0) {
		return to + i
	}
	if isPort || whole {
		return 0
	}
	if to == len(text) {
		return to
	}
	if i := strings.IndexByte(rest, '@'); i >= 0 && !structure.MatchString(rest[:i]) {
		return to + i
	}
	return 0
}

// port gives the length of the port that s starts with: two to five digits that end there.
func port(s string) int {
	n := 0
	for n < len(s) && '0' <= s[n] && s[n] <= '9' {
		n++
	}
	if n < 2 || n > 5 || n < len(s) && (isAlnum(s[n]) || strings.IndexByte("@:_%+=$!~*", s[n]) >= 0) {
		return 0
	}
	return n
}

// oracle is an address of the Oracle driver up to its password: jdbc:oracle:thin:user/password@host.
var oracle = regexp.MustCompile(`(?i)jdbc:oracle:[a-z0-9]+:[^/@:]*/`)

// oracleQuoted is the same up to a password between quotes, which holds any sign: scott/"p@ss"@host.
var oracleQuoted = regexp.MustCompile(`(?i)jdbc:oracle:[a-z0-9]+:(?:\\*"[^"\n]*"|[^/@:\s"]*)/\\*"`)

// next is what follows the @ of an account when it is not the last of a list: a host, and another item.
var next = regexp.MustCompile(`^[\w.:\[\]${}*-]*(?:[/?#][^,;|@]*)?` + another)

// another is the start of another item of a list, after what parts them; 2@host is a voter.
const another = `[,;|]+(?://)?(?:[\w.%+-]*(?:@[\w.-]+)?:|\[|\d+@|[\w.-]+(?:[,;|/]|$))`

// item is a text that starts with another item.
var item = regexp.MustCompile("^" + another)

// inBrackets is an IPv6 address after its bracket.
var inBrackets = regexp.MustCompile(`^[0-9A-Fa-f:.]*:[0-9A-Fa-f:.]*\]`)

// bareSpans places the passwords of the accounts written without a scheme, one or a list: user:password@host.
func bareSpans(out []span, text string, from, to int) []span {
	run := text[from:to]
	if m := oracle.FindStringIndex(run); m != nil {
		if last := strings.LastIndexByte(run, '@'); last > m[1] {
			return append(out, span{from + m[1], from + last})
		}
	}
	last := strings.LastIndexByte(run, '@')
	for last >= 0 && !host(run[last+1:]) {
		last = strings.LastIndexByte(run[:last], '@')
	}
	for p := 0; p < last; {
		c := strings.IndexByte(run[p:last], ':')
		if c < 0 {
			return out
		}
		user, start := run[p:p+c], p+c+1
		if m := inBrackets.FindStringIndex(run[p+strings.LastIndexByte(user, '[')+1:]); m != nil && strings.Contains(user, "[") {
			p += strings.LastIndexByte(user, '[') + 1 + m[1]
			continue
		}
		if n := port(run[start:]); n > 0 && isPort(run[start+n:]) {
			p = start + n
			continue
		}
		user = user[strings.LastIndexAny(user, "=([,;|&?")+1:]
		path := strings.Contains(strings.TrimPrefix(user, "//"), "/") && run[start] == '/'
		if path || noAccount(user) { // /opt/plugins:/data/a@b and file:/srv/a@b name no account
			n := strings.IndexAny(run[start:last], ",;|")
			if n < 0 {
				return out
			}
			p = start + n + 1
			continue
		}
		end := last
		for i := start; i < last; i++ {
			if run[i] == '@' && next.MatchString(run[i+1:]) {
				end = i
				break
			}
		}
		out = append(out, span{from + start, from + end})
		p = end + 1
	}
	return out
}

// quotedSpan places the password of an account without a scheme whose reading a quote stopped before its @, after the
// hosts of a list: es1:9200,admin:p"!ss@host.
func quotedSpan(out []span, text string, from, to int) []span {
	for {
		c := strings.IndexByte(text[from:to], ':')
		if c < 0 {
			return out
		}
		start := from + c + 1
		n := port(text[start:to])
		if n > 0 && start+n < to && strings.IndexByte(",;|", text[start+n]) >= 0 {
			from = start + n + 1
			continue
		}
		if n == 0 && !strings.Contains(text[start:to], Masked) && strings.Trim(text[start:to], `\`) != "" && !noAccount(text[from:start-1]) {
			if end := beyond(text, to, false, true); end > 0 {
				out = append(out, span{start, end})
			}
		}
		return out
	}
}

// noAccount says whether what stands before a colon is a scheme that is written without // and names no account.
func noAccount(user string) bool {
	return slices.Contains([]string{"jdbc", "mailto", "sip", "file"}, strings.ToLower(user[strings.LastIndexAny(user, "=([,;|&?")+1:]))
}

// isPort says whether what follows the digits after a host makes a port of them, in a run that holds an @ further: a
// path without any, or another item of a list.
func isPort(rest string) bool {
	if n := strings.IndexAny(rest, ",;|"); n > 0 && strings.IndexByte("/?#", rest[0]) >= 0 && !strings.Contains(rest[:n], "@") {
		return true
	}
	return item.MatchString(rest)
}

// host says whether s starts as the name of a host does: 9093 alone is none (1@localhost:9093 is a voter).
func host(s string) bool {
	s = strings.TrimLeft(s, "0123456789-_")
	return s != "" && (isAlnum(s[0]) || strings.IndexByte(".[({$/", s[0]) >= 0)
}

// refuser and refusedName stand around the value of a setting that Kafka refuses: Invalid value x for configuration y: why.
var refuser = regexp.MustCompile(`(?i)\b(?:invalid|illegal|bad|wrong|incorrect|unexpected|unsupported) value `)
var refusedName = regexp.MustCompile("(?i) for (?:the )?(?:config|configuration|property|setting|option|parameter|field|key) [\"'`\\\\]*([\\w.-]+)[\"'`\\\\]*")

// reason starts what Kafka says of why, after the colon that follows the name. What starts in another way may be the
// value, and is read as one.
var reason = regexp.MustCompile(`(?i)^[ \t]+(?:(?:value|string|entry|it) )?(?:must|may|should|cannot|expected|unknown|unable|invalid|unsupported|not an?|is not|is missing|is required) `)

// stackLine starts a line of a stack, or the cause after it.
var stackLine = regexp.MustCompile(`\n[ \t]*(?:at |\.\.\. |Caused by: )`)

// standIns are the words that a sentence has in place of the value: Invalid value specified for property password.
var standIns = []string{"specified", "provided", "found", "given", "supplied", "configured", "passed", "received", "[hidden]", Masked}

// refusedSpans adds to out the values that stand before the name of a secret, wherever the text repeats them, and gives
// the colons that a reason follows, and not the value.
func refusedSpans(out []span, text string) ([]span, map[int]bool) {
	reasons, looked, from := map[int]bool{}, map[string]bool{}, 0
	for _, m := range refusedName.FindAllStringSubmatchIndex(text, -1) {
		start := from
		from = m[1]
		if !secretName(text[m[2]:m[3]]) {
			continue
		}
		// The value goes from the first refusal of its sentence to the name. A stack ends a sentence: what one of before
		// refuses is hidden too, up to its stack, since the name may be that of its cause.
		for last := false; !last; {
			end, next := m[0], stackLine.FindStringIndex(text[start:m[0]])
			if last = next == nil; !last {
				end = start + next[0]
			}
			r := refuser.FindStringIndex(text[start:end])
			at := start
			start = end + 1
			if r == nil {
				continue
			}
			at += r[1]
			if last && m[1] < len(text) && text[m[1]] == ':' && reason.MatchString(text[m[1]+1:min(len(text), m[1]+64)]) {
				reasons[m[1]] = true
			}
			if v := text[at:end]; v == "[hidden]" || slices.Contains(common, strings.ToLower(v)) {
				continue
			}
			out = append(out, span{at, end})
			parts := refuser.Split(text[at:end], -1)
			for _, v := range parts {
				v = strings.Trim(v, "\"'`\\")
				bare := strings.Trim(v, " \t\r\n:;,.()")
				words := !last && strings.ContainsAny(bare, " \t") || len(parts) > 1 && strings.Trim(bare, "abcdefghijklmnopqrstuvwxyz ") == ""
				// A trace tells of a few settings: the limit is for a text made to be long.
				if words || looked[v] || len(looked) == 64 || slices.Contains(standIns, strings.ToLower(bare)) {
					continue
				}
				looked[v] = true
				out = append(out, knownSpans(text, []string{v, bare})...)
			}
		}
	}
	return out, reasons
}

// assignedSpans adds to out the values that follow the name of a secret: name=value, name: value, "name":"value" even
// escaped, "name":"...","value":"...", <name>value</name>, a header. What follows the separators of reasons is none.
func assignedSpans(out []span, text string, reasons map[int]bool) []span {
	for i := 0; i < len(text); i++ {
		if !isSeparator(text[i]) || reasons[i] {
			continue
		}
		name := nameBefore(text, i)
		for i+1 < len(text) && isSeparator(text[i+1]) {
			i++
		}
		if !secretName(name) {
			if !headerPhrase(name, text, i+1) {
				continue
			}
			name = "authorization"
		}
		s := valueAt(text, i+1, strings.ToLower(name))
		if s.from < s.to {
			// MySQL says so whether a password was sent, and not which one.
			if v := text[s.from:s.to]; (v == "YES" || v == "NO") && strings.HasSuffix(text[:s.from], "(using password: ") {
				continue
			}
			out = append(out, s)
			i = s.to - 1
		}
	}
	return out
}

// headerPhrase says whether a name in words announces the header of an account, as the clients of HTTP do of one that
// they refuse: Authorization header: x, or message header value: Basic x, where the word of a scheme tells it.
func headerPhrase(name, text string, i int) bool {
	name = strings.ToLower(name)
	if !strings.HasSuffix(name, "header") && !strings.HasSuffix(name, "value") {
		return false
	}
	for i < len(text) && (isBlank(text[i]) || isQuote(text[i]) || strings.IndexByte(`\[({<`, text[i]) >= 0) {
		i++
	}
	if strings.Contains(name, "authorization") {
		return true
	}
	head := text[i:min(len(text), i+64)]
	scheme := schemes.FindString(head)
	return strings.Contains(name, "header") && scheme != "" && !(isWord(scheme) && outcome.MatchString(head[len(scheme):]))
}

// isWord says whether what schemes found is a word of a sentence too: token is expired, key is missing.
func isWord(scheme string) bool {
	scheme = strings.ToLower(strings.TrimRight(scheme, " \t"))
	return scheme == "token" || scheme == "key"
}

func isSeparator(c byte) bool { return c == '=' || c == ':' || c == '>' }

func isName(c byte) bool { return isAlnum(c) || c == '_' || c == '.' || c == '-' }

func isBlank(c byte) bool { return c == ' ' || c == '\t' }

func isQuote(c byte) bool { return c == '"' || c == '\'' || c == '`' }

// nameBefore gives the name that ends before the separator at i, its quotes left out. A name in words is read
// whole (secret access key: x), and that of a "value" is the one given before it.
func nameBefore(text string, i int) string {
	word := func(to int) (int, int) {
		for to > 0 && isBlank(text[to-1]) {
			to--
		}
		if to > 0 && (isQuote(text[to-1]) || text[to-1] == ']' || text[to-1] == ')') {
			to--
		}
		for to > 0 && text[to-1] == '\\' {
			to--
		}
		from := to
		for from > 0 && isName(text[from-1]) {
			from--
		}
		return from, to
	}
	if text[i] == '>' && i > 0 && text[i-1] == '-' {
		i-- // name -> value
	}
	from, to := word(i)
	name := text[from:to]
	if from == to || secretName(name) {
		return name
	}
	switch last := strings.ToLower(name); last {
	case "key", "info", "value", "phrase", "header":
		if last == "value" {
			b := from
			for b > 0 && (isQuote(text[b-1]) || text[b-1] == '\\' || isBlank(text[b-1])) {
				b--
			}
			if b > 0 && text[b-1] == ',' {
				return nameBefore(text, b-1)
			}
			if quoted := strings.IndexAny(text[b:from], "\"'") >= 0; quoted { // name="password" value="..."
				return nameBefore(text, b)
			}
		}
		for range 2 {
			if from == 0 || !isBlank(text[from-1]) {
				break
			}
			f, t := word(from)
			if f == t || t != from-1 {
				break
			}
			from = f
		}
	}
	return text[from:to]
}

// schemes say how the secret of a header is written: true for those that write it among other parameters.
var schemes = regexp.MustCompile(`(?i)^(?:(bearer|basic)|token|key|splunk|negotiate|ntlm|(?:x[_-]?)?(?:api|genie|sso)[_-]?key|x[_-]?token|digest|oauth|hawk|shared[a-z]+|aws4-[a-z0-9-]+)[ \t]+`)

// codedLine gives the length of the line that starts a text, its break included, when it goes on a Base64 or a token
// that the line before started: their signs alone, up to its end. The name of a class is none.
func codedLine(text string) int {
	line := strings.TrimPrefix(text, "\r")
	if !strings.HasPrefix(line, "\n") {
		return 0
	}
	line = strings.TrimSuffix(line[1:lineEnd(line, 1)], "\r")
	signs := strings.TrimRight(line, "=")
	if len(signs) < 4 || strings.ContainsFunc(signs, func(r rune) bool { return r >= utf8.RuneSelf || !isName(byte(r)) && r != '+' && r != '/' && r != '~' }) || className.MatchString(signs) {
		return 0
	}
	return strings.IndexByte(text, '\n') + 1 + len(line)
}

// className is that of an exception, alone on its line: another name may be the end of a token.
var className = regexp.MustCompile(`^(?:\w+\.)+\w*(?:Exception|Error|Throwable)$`)

// house is a word before a secret that is a scheme, though not a known one.
var house = regexp.MustCompile(`^[A-Z][a-z]{2,7}[ \t]+[^ \t\r\n]`)

// outcome starts the sentences that follow « authorization: » and hold no secret (denied on topic x).
var outcome = regexp.MustCompile(`(?i)^(?:allowed|cannot|could|denied|disabled|enabled|error|expired|failed|failure|false|forbidden|granted|has|invalid|is|missing|no|none|not|null|refused|rejected|required|true|unable|unauthorized|unknown|was)(?:[.,;:!)]*(?:\s|$)|,[\w.-]+=)`)

// valueAt gives the value written at i, after the separator of the name.
func valueAt(text string, i int, name string) span {
	header := strings.HasSuffix(name, "authorization")
	at, line := i, false
	for at < len(text) && (isBlank(text[at]) || text[at] == '\n' || text[at] == '\r') {
		line = line || text[at] == '\n'
		at++
	}
	if open := quoteAt(text, at); open < len(text) && isQuote(text[open]) {
		return span{open + 1, closing(text, open+1, text[open], open-at)}
	}
	if at == len(text) || header && line {
		return span{at, at}
	}
	if text[at] == '[' || text[at] == '{' || header && text[at] == '(' {
		return span{at, valueEnd(text, bracket(text, at), text[at] == '(', header)}
	}
	// What is masked already stays, unless an older mask left something behind it.
	if done := at + len(Masked); strings.HasPrefix(text[at:], Masked) && (done == len(text) || !isBlank(text[done])) && valueEnd(text, done, false, false) == done {
		return span{at, at}
	}
	// The word of a scheme stays; where the name is not that of a header it may be the secret, and only two do.
	from, params, phrase := at, false, strings.Contains(name, "jaas")
	known, coded, word := false, false, false
	for {
		m := schemes.FindStringSubmatchIndex(text[at:min(len(text), at+64)])
		if m == nil || at+m[1] == len(text) || text[at+m[1]] == '\n' || text[at+m[1]] == '\r' {
			break
		}
		simple := m[2] >= 0
		if !simple && (strings.Contains(name, "pass") || strings.Contains(name, "pwd")) {
			break // password=token retry=3
		}
		if (header || simple) && from == at {
			from += m[1]
		}
		word = isWord(text[at : at+m[1]])
		at += m[1]
		known, params, coded = true, params || !simple, header && simple
	}
	if header && (!known || word) && outcome.MatchString(text[at:min(len(text), at+64)]) {
		return span{at, at}
	}
	if header && !known {
		if house.MatchString(text[at:min(len(text), at+64)]) {
			at += strings.IndexAny(text[at:], " \t")
			for isBlank(text[at]) {
				at++
			}
			from = at
		}
		params, phrase = true, true
	}
	if strings.HasPrefix(text[at:], "${") {
		if n := strings.IndexByte(text[at:], '}'); n >= 0 {
			at += n + 1
		}
	}
	to := valueEnd(text, at, params || phrase, phrase)
	if coded { // a Base64 on several lines
		for n := codedLine(text[to:]); n > 0; n = codedLine(text[to:]) {
			to += n
		}
	}
	return span{from, to}
}

// valueEnd gives the end of a value written without quotes from at: a blank, or a sign that closes it, which is
// followed by a blank, by another parameter (&ssl=true) or by nothing; any other sign is of the value. With params the
// value goes on over the parameters that follow, and with phrase over the words.
func valueEnd(text string, at int, params, phrase bool) int {
	for i := at; i < len(text); {
		c := text[i]
		switch {
		case c == '\n' || c == '\r':
			return i
		case isBlank(c):
			j := i
			for j < len(text) && isBlank(text[j]) {
				j++
			}
			if !phrase && !(params && parameter(text, j, false, true)) {
				return i
			}
			i = j
		case params && i > at && (text[i-1] == '=' || text[i-1] == ':') && isQuote(text[quoteAt(text, i)]):
			q := quoteAt(text, i)
			i = min(len(text), closing(text, q+1, text[q], q-i)+q-i+1)
		case c == '<' && i+1 < len(text) && text[i+1] == '/':
			return i
		case isCloser(c):
			j, quoted, parted := i, false, false
			for j < len(text) && isCloser(text[j]) {
				quoted, parted = quoted || isQuote(text[j]), parted || strings.IndexByte(",;&|", text[j]) >= 0
				j++
			}
			if j == len(text) || text[j] == '\n' || text[j] == '\r' || quoted && isSeparator(text[j]) {
				return i
			}
			k := j
			for k < len(text) && isBlank(text[k]) {
				k++
			}
			if more := parameter(text, k, quoted, params); k > j && !(params && more) || k == j && more && parted && !params {
				return i
			}
			i = k
		default:
			i++
		}
	}
	return len(text)
}

func isCloser(c byte) bool { return strings.IndexByte("\"'`,;&|)]}\\<", c) >= 0 }

// quoteAt gives the place of the quote that starts at i, its backslashes passed, or that of what stands there.
func quoteAt(text string, i int) int {
	for i+1 < len(text) && text[i] == '\\' {
		i++
	}
	return i
}

// parameter says whether a name and its value start at i: ssl=true, or "ssl": when quoted. A Base64 ends by = too:
// the value is there, unless any will do.
func parameter(text string, i int, quoted, any bool) bool {
	j := i
	for j < len(text) && isName(text[j]) {
		j++
	}
	if j == i || '0' <= text[i] && text[i] <= '9' {
		return false
	}
	if quoted {
		k := j
		for k < len(text) && (text[k] == '\\' || isQuote(text[k])) {
			k++
		}
		if k > j && k < len(text) && text[k] == ':' {
			return true
		}
	}
	return j+1 < len(text) && text[j] == '=' && (any || strings.IndexByte("= \t\r\n,;&)", text[j+1]) < 0)
}

// closing gives the end of a value opened at from by quote, itself escaped by n backslashes: the
// next such quote, line breaks included; without one, the end of the line.
func closing(text string, from int, quote byte, n int) int {
	slashes := 0
	for i := from; i < len(text); i++ {
		if text[i] == quote && slashes%(2*n+2) == n {
			return i - n
		}
		if text[i] == '\\' {
			slashes++
		} else {
			slashes = 0
		}
	}
	return lineEnd(text, from)
}

func lineEnd(text string, from int) int {
	if i := strings.IndexByte(text[from:], '\n'); i >= 0 {
		return from + i
	}
	return len(text)
}

// bracket gives the end of the list or of the object that opens at from, or that of the line. One that is longer than
// what is kept of a trace is not read further.
func bracket(text string, from int) int {
	depth, opens, closes := 0, "[{", "]}"
	if text[from] == '(' {
		opens, closes = "(", ")"
	}
	for i := from; i < len(text); i++ {
		if i-from == maxTrace {
			return i
		}
		switch {
		case strings.IndexByte(opens, text[i]) >= 0:
			depth++
		case strings.IndexByte(closes, text[i]) >= 0:
			if depth--; depth == 0 {
				return i + 1
			}
		}
	}
	return lineEnd(text, from)
}

// --- by the value ----------------------------------------------------------------

// common are the values that a secret setting may have and that a text is full of.
var common = []string{"true", "false", "null"}

func isLetters(s string) bool {
	return !strings.ContainsFunc(s, func(r rune) bool { return r > 'z' || !isLetter(byte(r)) })
}

func isLetter(c byte) bool { return 'a' <= c|0x20 && c|0x20 <= 'z' }

// standsAlone says whether what stands from a to b is a whole word, and no part of the name of a class: a short secret
// made of letters is looked for so (kafka, and not org.apache.kafka.connect).
func standsAlone(text string, a, b int) bool {
	// The n of a \n written in full is no letter of the word that follows it.
	escaped := a > 1 && text[a-2] == '\\' && strings.IndexByte("nrt", text[a-1]) >= 0
	if a > 0 && !escaped && (isAlnum(text[a-1]) || text[a-1] == '_') || b < len(text) && (isAlnum(text[b]) || text[b] == '_') {
		return false
	}
	return !(a > 1 && text[a-1] == '.' && isLetter(text[a-2]) || b+1 < len(text) && text[b] == '.' && isLetter(text[b+1]))
}

// knownSpans places in text the secrets that are known, under each form that they take there.
func knownSpans(text string, secrets []string) []span {
	var out []span
	look := func(in string, at []int) {
		for _, s := range secrets {
			if len(s) < minSecret || s == Masked || slices.Contains(common, strings.ToLower(s)) {
				continue
			}
			word := len(s) < 8 && isLetters(s)
			for _, form := range forms(s) {
				for from := 0; ; {
					n := strings.Index(in[from:], form)
					if n < 0 {
						break
					}
					a, b := from+n, from+n+len(form)
					if at != nil {
						a, b = at[a], at[b]
					}
					if !word || form != s || standsAlone(in, from+n, from+n+len(form)) {
						out = append(out, span{a, b})
					}
					from += n + 1
				}
			}
		}
	}
	look(text, nil)
	if plain, at := unescape(text); plain != "" {
		look(plain, at) // whatever the signs that were encoded
	}
	return out
}

// forms are what a secret is written as: as it is, its %xx decoded, a blank as +, escaped in a JSON or read out of
// one, and inside any Base64 (that of compte:motdepasse too), where it starts at one of three places.
func forms(s string) []string {
	out := []string{s}
	add := func(form string) {
		if len(form) >= minSecret && !slices.Contains(out, form) {
			out = append(out, form)
		}
	}
	if plain, _ := unescape(s); plain != "" {
		add(plain)
	}
	add(strings.ReplaceAll(s, " ", "+"))
	add(jsonEscaped(s))
	var read string
	if strings.Contains(s, `\`) && json.Unmarshal([]byte(`"`+s+`"`), &read) == nil {
		add(read)
	}
	for _, plain := range slices.Clone(out) {
		for shift := range 3 {
			coded := base64.RawStdEncoding.EncodeToString(append(make([]byte, shift), plain...))
			coded = coded[(shift*8+5)/6 : (shift+len(plain))*8/6]
			add(coded)
			add(strings.NewReplacer("+", "-", "/", "_").Replace(coded))
		}
	}
	return out
}

func jsonEscaped(s string) string {
	var out strings.Builder
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s)
	return strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(out.String()), `"`), `"`)
}

// inside gives the secrets that the value of a secret setting holds: those that its form shows (a JAAS, a JSON, an
// address), what follows the word of a scheme, and the password of an account, in Base64 or not.
func inside(value string) []string {
	var out []string
	cover(value, func(s string) { out = append(out, s) }, writtenSpans(value))
	value = strings.TrimSpace(value)
	if m := schemes.FindString(value); m != "" {
		value = value[len(m):]
		out = append(out, value)
	}
	if plain, err := base64.StdEncoding.DecodeString(value); err == nil && utf8.Valid(plain) && strings.Contains(string(plain), ":") {
		value = string(plain)
		out = append(out, value)
	}
	if _, password, ok := strings.Cut(value, ":"); ok && !strings.ContainsAny(value, " \t\r\n{\"") {
		out = append(out, password)
	}
	return out
}

// --- what the package masks with --------------------------------------------------

// MaskConfig copies a configuration with its secrets hidden: the value of a setting
// whose name is sensitive (except a ${...} reference, which is shown as it is),
// and, in any other setting, the secrets written inside the value (the address
// with credentials, the parameters of a JDBC address, the Oracle form). It
// gives the secrets it hid and those that they hold, so that the traces can be cleaned of them. A secret
// found in a value may mask more than it should, such as the text after a
// "password:" in a sentence: better than a leak.
func MaskConfig(cfg map[string]string) (map[string]string, []string) { return maskWith(cfg, nil) }

// maskWith is MaskConfig with, as secrets too, the values of the settings named by names (the
// ones that a plugin types PASSWORD): a value that is not empty and does not refer to a
// provider is hidden.
func maskWith(cfg map[string]string, names []string) (map[string]string, []string) {
	if cfg == nil {
		return nil, nil
	}
	out := make(map[string]string, len(cfg))
	var secrets []string
	for k, v := range cfg {
		switch {
		case v == "" || reference.MatchString(v):
		case Sensitive(k) || slices.Contains(names, k):
			if secretName(k) || slices.Contains(names, k) {
				secrets = append(append(secrets, v), inside(v)...)
			} else { // token.endpoint.url: hidden, but looked for nowhere but for the password or the key that it may hold
				cover(v, func(s string) { secrets = append(secrets, s) }, writtenSpans(v))
				if keyed(v) {
					secrets = append(secrets, v)
				}
			}
			v = Masked
		default:
			v = cover(v, func(s string) { secrets = append(append(secrets, s), inside(s)...) }, writtenSpans(v))
		}
		out[k] = v
	}
	return out, secrets
}

// keyed says whether the path of an address holds what looks like a key, as the one of a webhook does.
func keyed(address string) bool {
	_, rest, _ := strings.Cut(address, "://")
	return slices.ContainsFunc(strings.Split(rest, "/")[1:], func(s string) bool {
		return len(s) >= 12 && strings.ContainsAny(s, "0123456789") && strings.ContainsFunc(s, func(r rune) bool { return r <= 'z' && isLetter(byte(r)) })
	})
}

// hideIn takes the secrets out of a text that Connect wrote: the values that were sent as
// secrets, and what the form of the text shows (an address with credentials, password=..., a header).
func hideIn(text string, secrets []string) string {
	return cover(text, nil, append(knownSpans(text, secrets), writtenSpans(text)...))
}

// scrub takes the secrets out of a trace, as hideIn does, then cuts it to maxTrace.
func scrub(trace string, secrets []string) string {
	if trace == "" {
		return ""
	}
	trace = hideIn(trace, secrets)
	if len(trace) > maxTrace {
		cut := maxTrace
		for cut > 0 && !utf8.RuneStart(trace[cut]) {
			cut--
		}
		trace = trace[:cut] + "…"
	}
	return trace
}

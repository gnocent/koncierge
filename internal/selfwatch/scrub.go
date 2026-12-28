package selfwatch

import (
	"net/url"
	"regexp"
	"strings"
)

// maxErrorText bounds the text of an error kept in memory.
const maxErrorText = 300

// urlRE takes a whole token from "scheme://" to the next blank: a credential may hold any of ) ] } ' " < >, so no such sign ends it.
var urlRE = regexp.MustCompile(`[A-Za-z][A-Za-z0-9+.\-]*://\S*`)

// pathRE takes an absolute path that starts a word, a quotation or a bracket; the slashes of an address left by urlRE do not.
var pathRE = regexp.MustCompile(`(^|[\s"'(=\[:])/[^/\s"'():,;\]][^\s"'():,;\]]*`)

// endSigns are the signs that may close a sentence or a quotation after an address: taken off the end of the token first.
const endSigns = ".,:;\"')]}>"

// Scrub cleans a text of error before it is kept: every URL is reduced to its scheme and its host (an IPv6 host stays in its brackets),
// without credentials, path, parameters or fragment (the token of a webhook lives in the path, a password in the credentials or the
// query), every absolute path of a file is masked, and the text is cut short. A token that does not parse is masked whole, not cut where it stops parsing. The page of the health
// is read by everybody, and the diagnostic bundle leaves the building.
func Scrub(text string) string {
	out := urlRE.ReplaceAllStringFunc(text, func(raw string) string {
		body := strings.TrimRight(raw, endSigns)
		tail := raw[len(body):]
		closing := tail
		for {
			if u, err := url.Parse(body); err == nil && u.Host != "" {
				return u.Scheme + "://" + u.Host + tail
			}
			// The closing sign may belong to the address (the bracket of an IPv6 host): put the signs back one at a time.
			if tail == "" || len(body) >= len(raw) {
				break
			}
			body, tail = raw[:len(body)+1], raw[len(body)+1:]
		}
		scheme, _, _ := strings.Cut(raw, "://")
		return scheme + "://‹illisible›" + closing
	})
	out = strings.TrimSpace(pathRE.ReplaceAllString(out, "${1}‹chemin›"))
	if len(out) > maxErrorText {
		out = strings.ToValidUTF8(out[:maxErrorText], "") + "…"
	}
	return out
}

var digitsRE = regexp.MustCompile(`\d+`)

// motifOf is what errors of one kind have in common: the scrubbed text with its numbers (broker, port, counts, durations)
// folded into one sign.
func motifOf(scrubbed string) string { return digitsRE.ReplaceAllString(scrubbed, "N") }

package assistant

import (
	"errors"
	"strings"

	"koncierge/internal/security"
)

// errPrivateKey refuses a key, without repeating what was given.
var errPrivateKey = errors.New("a private key is in the text: it was not read, and nothing of it is kept. Never ask the person for one: ask for the certificate only")

// tryCertificate gives what the route says of a certificate (PEM text) or of a name: what each listener makes of it and what
// it may do. The route takes no part of the text for the journal, and nothing here repeats it.
func tryCertificate(x *exec, id, text string) (any, error) {
	if security.HasPrivateKey(text) {
		return nil, errPrivateKey
	}
	body := map[string]string{"name": text}
	if strings.Contains(text, "-----") {
		body = map[string]string{"certificate": text}
	}
	var out map[string]any
	if err := x.call("POST", "/clusters/"+esc(id)+"/security/certificate", nil, body, &out); err != nil {
		return nil, err
	}
	out["cluster"] = id
	listeners, _ := out["listeners"].([]any)
	for _, l := range listeners {
		if l, ok := l.(map[string]any); ok {
			if access, ok := l["access"].(map[string]any); ok {
				boundHosts(access)
			}
		}
	}
	return fit(out, "listeners", listeners), nil
}

// maxHostsTold bounds each list of machines that is told.
const maxHostsTold = 20

// boundHosts cuts the lists of machines of an access, and says how many are left out.
func boundHosts(access map[string]any) {
	for _, k := range []string{"read_hosts", "read_except", "write_hosts", "write_except"} {
		if hosts, _ := access[k].([]any); len(hosts) > maxHostsTold {
			access[k], access[k+"_more"] = hosts[:maxHostsTold], len(hosts)-maxHostsTold
		}
	}
}

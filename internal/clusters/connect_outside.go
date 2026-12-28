package clusters

import (
	"regexp"
	"strings"

	"koncierge/internal/connect"
)

// outsideOut is what stands at the other end of a connector, outside Kafka: a kind of system, and where it is when the
// configuration says it.
type outsideOut struct {
	System string `json:"system"`
	Place  string `json:"place,omitempty"`
}

// The kinds of system.
const (
	outsideS3            = "s3"
	outsideElasticsearch = "elasticsearch"
	outsideDatabase      = "database"
	outsideOther         = "other"
)

// The parts of an address that may be shown. An address is shown when the whole of it reads as these and nothing else.
const (
	hostPattern  = `(?:[A-Za-z0-9._-]+|\[[0-9A-Fa-f:.]+\])(?::[0-9]+)?`
	hostsPattern = hostPattern + `(?:,` + hostPattern + `)*`
	namePattern  = `[A-Za-z0-9_.$-]*`
)

var (
	hosts = regexp.MustCompile(`^` + hostsPattern + `$`)
	// plainURL is scheme://[credentials@]hosts[/database][parameters].
	plainURL = regexp.MustCompile(`(?i)^([a-z][a-z0-9+.-]*(?::[a-z0-9]+)*://)([^?#;=\s()]*@)?(` + hostsPattern + `(?:/` + namePattern + `)?)([?;].*)?$`)
	// oracleURL is the form of the Oracle driver, oracle:thin:[user/password]@[//]host:port[:sid or /service].
	oracleURL = regexp.MustCompile(`(?i)^(oracle:(?:thin|oci):)(?:[^/@?#;=\s()]+/[^?#;=\s()]*)?@(//)?(` + hostsPattern + `(?:[:/]` + namePattern + `)?)([?;].*)?$`)
)

// outsideOf tells it from the class and the settings, which are masked already; of an address it keeps the protocol, the
// hosts, the ports and the database only, since the masking of the keys does not see what a URL holds.
func outsideOf(cn connect.Connector) *outsideOut {
	class := strings.ToLower(cn.Class)
	switch {
	case strings.Contains(class, "s3"):
		return &outsideOut{outsideS3, cn.Config["s3.bucket.name"]}
	case strings.Contains(class, "elastic"):
		var urls []string
		for _, u := range strings.Split(cn.Config["connection.url"], ",") {
			u = strings.TrimSpace(u)
			if !strings.Contains(u, "://") {
				u = "http://" + u
			}
			if _, rest, ok := strings.Cut(bareURL(u), "://"); ok {
				urls = append(urls, rest)
			}
		}
		return &outsideOut{outsideElasticsearch, strings.Join(urls, ",")}
	case strings.Contains(class, "jdbc"):
		return &outsideOut{outsideDatabase, bareURL(strings.TrimPrefix(cn.Config["connection.url"], "jdbc:"))}
	case strings.Contains(class, "debezium"):
		host := cn.Config["database.hostname"]
		if !hosts.MatchString(host) {
			host = ""
		}
		return &outsideOut{outsideDatabase, host}
	}
	return &outsideOut{outsideOther, cn.Class[strings.LastIndex(cn.Class, ".")+1:]}
}

// bareURL is an address without its credentials nor its parameters, empty when it cannot be read for sure.
func bareURL(u string) string {
	if m := oracleURL.FindStringSubmatch(u); m != nil {
		if m[2] == "" {
			return m[1] + "@" + m[3]
		}
		return m[1] + m[2] + m[3]
	}
	m := plainURL.FindStringSubmatch(u)
	// An "@" after a "?" with no credential before may be the end of a password that holds it.
	if m == nil || m[2] == "" && strings.Contains(m[4], "@") {
		return ""
	}
	return m[1] + m[3]
}

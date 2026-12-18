package netsafe

import (
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strconv"
	"testing"
)

func req(t *testing.T, u string) *http.Request {
	t.Helper()
	r, err := http.NewRequest(http.MethodGet, u, nil)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestSameOriginRules(t *testing.T) {
	for name, c := range map[string]struct {
		from, to string
		follow   bool
	}{
		"same origin":              {"http://a:80/x", "http://a:80/y", true},
		"another host":             {"http://a/x", "http://b/x", false},
		"another port":             {"http://a:80/x", "http://a:81/x", false},
		"https to http":            {"https://a/x", "http://a/x", false},
		"http to https":            {"http://a/x", "https://a/x", true},
		"http to https port":       {"http://a:80/x", "https://a:443/x", true},
		"http to https other host": {"http://a/x", "https://b/x", false},
	} {
		err := SameOrigin(req(t, c.to), []*http.Request{req(t, c.from)})
		if c.follow && err != nil || !c.follow && !errors.Is(err, http.ErrUseLastResponse) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// The chain is checked hop by hop: http -> https -> http is refused at the last hop although it goes back to the origin.
func TestSameOriginChainNeverGoesBackToHTTP(t *testing.T) {
	for name, c := range map[string]struct {
		chain  []string // the requests already made, then the redirection to follow
		follow bool
	}{
		"back to http":            {[]string{"http://a/x", "https://a/x", "http://a/x"}, false},
		"back to http, ports":     {[]string{"http://a:8080/x", "https://a:8080/x", "http://a:8080/x"}, false},
		"upgrade then same":       {[]string{"http://a/x", "https://a/x", "https://a/y"}, true},
		"upgrade to another port": {[]string{"http://a:8080/x", "https://a:9443/x"}, false},
		"default ports upgrade":   {[]string{"http://a/x", "https://a:443/x"}, true},
		"implicit 80 to 443":      {[]string{"http://a:80/x", "https://a/x"}, true},
		"same port upgrade":       {[]string{"http://a:8080/x", "https://a:8080/x"}, true},
		"80 to a odd port":        {[]string{"http://a/x", "https://a:8443/x"}, false},
	} {
		var via []*http.Request
		for _, u := range c.chain[:len(c.chain)-1] {
			via = append(via, req(t, u))
		}
		err := SameOrigin(req(t, c.chain[len(c.chain)-1]), via)
		if c.follow && err != nil || !c.follow && !errors.Is(err, http.ErrUseLastResponse) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// A client that follows only the same origin: the 5th hop is followed, the 6th refused.
func TestSixthHopRefusedAndOtherHostNotFollowed(t *testing.T) {
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }))
	defer other.Close()
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/away":
			http.Redirect(w, r, other.URL, http.StatusFound)
			return
		case "/loop":
			n, _ := strconv.Atoi(r.URL.Query().Get("n"))
			if n < 10 {
				http.Redirect(w, r, "/loop?n="+strconv.Itoa(n+1), http.StatusFound)
				return
			}
		}
		w.WriteHeader(200)
	}))
	defer srv.Close()
	c := &http.Client{CheckRedirect: SameOrigin}
	get := func(p string) int {
		resp, err := c.Get(srv.URL + p)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	if got := get("/away"); got != http.StatusFound {
		t.Errorf("another host followed: %d", got)
	}
	if got := get("/loop?n=6"); got != http.StatusOK {
		t.Errorf("4 hops: %d", got)
	}
	if got := get("/loop?n=5"); got != http.StatusOK {
		t.Errorf("5 hops: %d", got)
	}
	if got := get("/loop?n=4"); got != http.StatusFound {
		t.Errorf("6th hop followed: %d", got)
	}
}

func TestForbiddenAndControl(t *testing.T) {
	for addr, forbidden := range map[string]bool{
		"169.254.169.254": true, "::ffff:169.254.169.254": true, "fe80::1": true, "fd00:ec2::254": true,
		"10.0.0.1": false, "192.168.1.1": false, "127.0.0.1": false, "::1": false,
	} {
		if got := Forbidden(netip.MustParseAddr(addr)); got != forbidden {
			t.Errorf("Forbidden(%s) = %v", addr, got)
		}
		err := Control("tcp", net.JoinHostPort(addr, "80"), nil)
		if forbidden && !errors.Is(err, ErrForbidden) || !forbidden && err != nil {
			t.Errorf("Control(%s) = %v", addr, err)
		}
	}
}

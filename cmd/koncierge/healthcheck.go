package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"time"

	"gopkg.in/yaml.v3"

	"koncierge/internal/config"
)

// defaultListen is the product default of server.listen (internal/config applies the same).
const defaultListen = "127.0.0.1:8090"

// healthBudget bounds the whole probe, connection included.
const healthBudget = 3 * time.Second

// healthcheckCmd asks the server of this very configuration whether it is alive:
// the HEALTHCHECK of the image, which has no shell and no curl. It reads the file
// only (listen and tls are bootstrap settings), never the database, so a probe
// every few seconds does not open it. Exit 0 when /healthz answers 200 with
// status ok; otherwise one line on stderr says why, and exit 1.
func healthcheckCmd(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs, cfgPath := flags("healthcheck", stderr)
	override := fs.String("url", "", "probe this URL instead of the one deduced from the configuration")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "koncierge healthcheck: unexpected argument %q\n", fs.Arg(0))
		return 2
	}
	target := *override
	if target == "" {
		srvCfg, err := readServer(*cfgPath)
		if err != nil {
			fmt.Fprintf(stderr, "koncierge healthcheck: %v\n", err)
			return 1
		}
		if target, err = healthURL(srvCfg); err != nil {
			fmt.Fprintf(stderr, "koncierge healthcheck: %v\n", err)
			return 1
		}
	}
	if err := probeHealth(ctx, target); err != nil {
		fmt.Fprintf(stderr, "koncierge healthcheck: %v\n", err)
		return 1
	}
	return 0
}

// readServer decodes the server section only: no validation, no secret file read, so a
// file that keeps other sections in the database (or a missing *_file) does not fail the probe.
func readServer(path string) (config.Server, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return config.Server{}, fmt.Errorf("configuration: %w", err)
	}
	var doc struct {
		Server config.Server `yaml:"server"`
	}
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return config.Server{}, fmt.Errorf("configuration %s: %w", path, err)
	}
	if doc.Server.Listen == "" {
		doc.Server.Listen = defaultListen
	}
	return doc.Server, nil
}

// isLoopbackURL tells whether the probed host is localhost or a loopback address.
func isLoopbackURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	h := u.Hostname()
	if h == "localhost" {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

// healthURL builds the URL of /healthz from server.listen and server.tls: https
// when the server has a certificate, the loopback when listen is a wildcard.
func healthURL(s config.Server) (string, error) {
	host, port, err := net.SplitHostPort(s.Listen)
	if err != nil {
		return "", fmt.Errorf("server.listen %q: %w", s.Listen, err)
	}
	if ip := net.ParseIP(host); host == "" || (ip != nil && ip.IsUnspecified()) {
		host = "127.0.0.1"
	}
	scheme := "http"
	if s.TLS.CertFile != "" && s.TLS.KeyFile != "" {
		scheme = "https"
	}
	return scheme + "://" + net.JoinHostPort(host, port) + "/healthz", nil
}

// probeHealth fetches the URL and checks the answer: 200 and status ok.
func probeHealth(ctx context.Context, target string) error {
	ctx, cancel := context.WithTimeout(ctx, healthBudget)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return err
	}
	client := &http.Client{
		// A redirection is not a healthy answer.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport: &http.Transport{
			// On the loopback the certificate names a host and not 127.0.0.1: verifying it would
			// fail by design. Any other host is verified normally.
			TLSClientConfig: &tls.Config{InsecureSkipVerify: isLoopbackURL(target)},
		},
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("%s: %w", target, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s answered %d", target, resp.StatusCode)
	}
	var body struct {
		Status string `json:"status"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<16)).Decode(&body); err != nil {
		return fmt.Errorf("%s: unreadable answer: %w", target, err)
	}
	if body.Status != "ok" {
		return fmt.Errorf("%s: status %q, expected ok", target, body.Status)
	}
	return nil
}

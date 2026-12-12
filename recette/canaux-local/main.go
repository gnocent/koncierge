// Command canaux-local is the receiver of the channels of the demo of the v33 (recette/demo-v33.sh): a webhook (HTTP) and a mail relay (SMTP,
// no TLS, no password) on 127.0.0.1 only. Each notification received is written as one line of JSON in the file given by -out; nothing is sent
// further, nothing leaves the machine. It runs until it is stopped.
package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

var (
	mu  sync.Mutex
	out *os.File
)

func record(channel string, fields map[string]any) {
	fields["channel"] = channel
	fields["at"] = time.Now().UTC().Format(time.RFC3339)
	line, _ := json.Marshal(fields)
	mu.Lock()
	defer mu.Unlock()
	fmt.Fprintf(out, "%s\n", line)
}

func smtpSession(c net.Conn) {
	defer c.Close()
	r := bufio.NewReader(c)
	say := func(s string) { fmt.Fprintf(c, "%s\r\n", s) }
	say("220 canaux-local ready")
	var from string
	var to []string
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		cmd := strings.ToUpper(strings.TrimSpace(line))
		switch {
		case strings.HasPrefix(cmd, "EHLO"), strings.HasPrefix(cmd, "HELO"):
			say("250 canaux-local")
		case strings.HasPrefix(cmd, "MAIL FROM:"):
			from = strings.TrimSpace(line[len("MAIL FROM:"):])
			say("250 ok")
		case strings.HasPrefix(cmd, "RCPT TO:"):
			to = append(to, strings.TrimSpace(line[len("RCPT TO:"):]))
			say("250 ok")
		case cmd == "DATA":
			say("354 end with a line holding a dot")
			var b strings.Builder
			for {
				l, err := r.ReadString('\n')
				if err != nil {
					return
				}
				if strings.TrimRight(l, "\r\n") == "." {
					break
				}
				b.WriteString(l)
			}
			record("mail", map[string]any{"from": from, "to": to, "message": b.String()})
			from, to = "", nil
			say("250 queued")
		case cmd == "QUIT":
			say("221 bye")
			return
		default:
			say("250 ok")
		}
	}
}

func main() {
	httpAddr := flag.String("http", "127.0.0.1:18133", "the address of the webhook")
	smtpAddr := flag.String("smtp", "127.0.0.1:18134", "the address of the mail relay")
	file := flag.String("out", "", "the file where what is received is written (JSON lines)")
	flag.Parse()
	if *file == "" {
		fmt.Fprintln(os.Stderr, "-out is required")
		os.Exit(2)
	}
	for _, a := range []string{*httpAddr, *smtpAddr} {
		if !strings.HasPrefix(a, "127.0.0.1:") {
			fmt.Fprintf(os.Stderr, "%s: the receiver listens on 127.0.0.1 only\n", a)
			os.Exit(2)
		}
	}
	var err error
	if out, err = os.OpenFile(*file, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	ln, err := net.Listen("tcp", *smtpAddr)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go smtpSession(c)
		}
	}()
	http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		var parsed any
		if json.Unmarshal(body, &parsed) != nil {
			parsed = string(body)
		}
		record("webhook", map[string]any{"path": r.URL.Path, "body": parsed})
		w.WriteHeader(http.StatusOK)
	})
	srv := &http.Server{Addr: *httpAddr, ReadHeaderTimeout: 10 * time.Second}
	fmt.Fprintf(os.Stderr, "canaux-local: webhook %s, mail %s, written in %s\n", *httpAddr, *smtpAddr, *file)
	if err := srv.ListenAndServe(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

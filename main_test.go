// Tests for httpbin-local: command line, help and version output, request printing, quiet mode, body limits, server limits and terminal safety.
//
// Copyright (c) 2026 S-Tech Solutions — https://stech-sol.com
// SPDX-License-Identifier: MIT

package main

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// syncBuffer is a bytes.Buffer that is safe to share with server goroutines.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.String()
}

// startInspector runs the request inspector on a local test server and
// returns its URL and the buffer that receives everything it prints.
func startInspector(t *testing.T, quiet bool) (string, *syncBuffer) {
	t.Helper()
	out := &syncBuffer{}
	srv := httptest.NewServer(newInspector(out, quiet))
	t.Cleanup(srv.Close)
	return srv.URL, out
}

func send(t *testing.T, method, url, body string, headers map[string]string) string {
	t.Helper()
	req, err := http.NewRequest(method, url, strings.NewReader(body))
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("%s %s: status %d, want 200", method, url, resp.StatusCode)
	}
	b, _ := io.ReadAll(resp.Body)
	return string(b)
}

// runCLI runs the tool in-process with args, as the binary would.
func runCLI(t *testing.T, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code = run(args, &out, &errOut)
	return code, out.String(), errOut.String()
}

// wantBanner is the exact output of httpbin-local --version.
const wantBanner = `==> S-Tech Labs / httpbin-local v0.1.1 <==

  Description:  Local HTTP request inspector. Start it, send requests, see everything printed to stdout.
  Repo:         https://github.com/s-tech-labs/httpbin-local
  License:      MIT
  Copyright:    (c) 2026 S-Tech Solutions — https://stech-sol.com

  Part of S-Tech Labs — https://labs.stech-sol.com
`

// httpbin-local --version (or -V) prints the licence banner and exits 0.
func TestVersionFlags(t *testing.T) {
	if Version != "v0.1.1" {
		t.Fatalf("Version = %q, want v0.1.1", Version)
	}
	for _, flag := range []string{"--version", "-V"} {
		code, out, errOut := runCLI(t, flag)
		if code != 0 || errOut != "" {
			t.Fatalf("%s: exit code = %d, stderr = %q; want 0 and no stderr", flag, code, errOut)
		}
		if out != wantBanner {
			t.Errorf("%s printed:\n%s\nwant:\n%s", flag, out, wantBanner)
		}
	}
}

// httpbin-local --help (or -h) lists every option with its short form, the examples
// from the website and the exit codes, in the house layout.
func TestHelpFlags(t *testing.T) {
	for _, flag := range []string{"--help", "-h"} {
		code, out, errOut := runCLI(t, flag)
		if code != 0 || errOut != "" {
			t.Fatalf("%s: exit code = %d, stderr = %q; want 0 and no stderr", flag, code, errOut)
		}
		first := "httpbin-local v0.1.1 — Local HTTP request inspector. Start it, send requests, see everything printed to stdout.\n\n"
		if !strings.HasPrefix(out, first) {
			t.Errorf("%s: help does not start with %q:\n%s", flag, first, out)
		}
		for _, want := range []string{
			"\nUsage:\n  ",
			"\nOptions:\n",
			"\n  -V, --version ",
			"\n  -p, --port ",
			"\n  -b, --bind ",
			"\n  -q, --quiet ",
			"\n  -h, --help ",
			"\nExamples:\n",
			"\n  httpbin-local\n",
			"\n  httpbin-local --port 9090 --quiet\n",
			"\nExit status:\n",
			"\n  2  Usage error (bad option or argument)\n",
		} {
			if !strings.Contains(out, want) {
				t.Errorf("%s: help does not contain %q:\n%s", flag, want, out)
			}
		}
		last := 0
		for _, section := range []string{"\nUsage:\n", "\nOptions:\n", "\nExamples:\n", "\nExit status:\n", "\nManual: "} {
			i := strings.Index(out, section)
			if i < last {
				t.Errorf("%s: section %q is missing or out of order", flag, strings.TrimSpace(section))
			}
			last = i
		}
		if !strings.HasSuffix(out, "\n\nManual: https://labs.stech-sol.com/tools/httpbin-local\n") {
			t.Errorf("%s: help does not end with the Manual line:\n%s", flag, out)
		}
	}
}

// Mistakes on the command line print "httpbin-local: <message>" and a hint on
// stderr, nothing on stdout, and exit 2.
func TestUsageErrors(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"--nope"}, "unknown option --nope"},
		{[]string{"-x"}, "unknown option -x"},
		{[]string{"-p"}, "option -p needs a value"},
		{[]string{"--port", "http"}, `invalid value "http" for --port`},
		{[]string{"--port", "70000"}, "invalid port 70000: must be between 0 and 65535"},
		{[]string{"--port", "-1"}, "invalid port -1: must be between 0 and 65535"},
		{[]string{"--bind", ""}, "bind address must not be empty"},
		{[]string{"--quiet=loud"}, `invalid value "loud" for --quiet`},
		{[]string{"extra"}, `unexpected argument "extra"`},
	} {
		code, out, errOut := runCLI(t, tc.args...)
		if code != 2 {
			t.Errorf("%q: exit code = %d, want 2", tc.args, code)
		}
		if out != "" {
			t.Errorf("%q: unexpected stdout %q", tc.args, out)
		}
		want := "httpbin-local: " + tc.want
		if !strings.HasPrefix(errOut, want) || !strings.HasSuffix(errOut, "\nRun 'httpbin-local --help' for usage.\n") {
			t.Errorf("%q: stderr = %q, want %q and the --help hint", tc.args, errOut, want)
		}
	}
}

// flagMessage words the flag package's errors with the documented spelling.
func TestFlagMessage(t *testing.T) {
	for in, want := range map[string]string{
		"flag provided but not defined: -nope":                 "unknown option --nope",
		"flag provided but not defined: -n":                    "unknown option -n",
		"flag needs an argument: -x":                           "option -x needs a value",
		"bad flag syntax: ---x":                                "invalid option ---x",
		`invalid value "x" for flag -count: parse error`:       `invalid value "x" for --count`,
		`invalid value "9e99" for flag -n: value out of range`: `invalid value "9e99" for -n: value out of range`,
		`invalid boolean value "2" for -q: parse error`:        `invalid value "2" for -q`,
		`invalid value "a: for flag -b" for flag -c: bad`:      `invalid value "a: for flag -b" for -c: bad`,
		"something else":                                       "something else",
	} {
		if got := flagMessage(errors.New(in)); got != want {
			t.Errorf("flagMessage(%q) = %q, want %q", in, got, want)
		}
	}
}

// Example: httpbin-local (defaults: 127.0.0.1:8080, full output)
func TestDefaults(t *testing.T) {
	cfg, err := parseArgs(nil)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.bind != "127.0.0.1" || cfg.port != 8080 || cfg.quiet {
		t.Errorf("defaults = %+v, want bind 127.0.0.1, port 8080, quiet false", cfg)
	}
}

// Example: httpbin-local --port 9090 --quiet
func TestPortAndQuietFlags(t *testing.T) {
	for _, args := range [][]string{
		{"--port", "9090", "--quiet"},
		{"-p", "9090", "-q"},
	} {
		cfg, err := parseArgs(args)
		if err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		if cfg.port != 9090 || !cfg.quiet {
			t.Errorf("%v: got %+v, want port 9090 and quiet", args, cfg)
		}
	}
}

// Example: httpbin-local --bind 0.0.0.0 (accept requests from other hosts)
func TestBindFlag(t *testing.T) {
	for _, args := range [][]string{{"--bind", "0.0.0.0"}, {"-b", "0.0.0.0"}} {
		cfg, err := parseArgs(args)
		if err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		if cfg.bind != "0.0.0.0" {
			t.Errorf("%v: bind = %q, want 0.0.0.0", args, cfg.bind)
		}
	}
}

func TestDefaultListenerIsLoopbackOnly(t *testing.T) {
	cfg, _ := parseArgs([]string{"--port", "0"})
	ln, err := listen(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	addr := ln.Addr().(*net.TCPAddr)
	if !addr.IP.IsLoopback() {
		t.Errorf("default listener on %s, want a loopback address", addr)
	}
}

func TestBanner(t *testing.T) {
	var out bytes.Buffer
	printBanner(&out, "127.0.0.1", &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 8080})
	if !strings.Contains(out.String(), "listening on http://127.0.0.1:8080") ||
		!strings.Contains(out.String(), "Send requests to http://127.0.0.1:8080/...") {
		t.Errorf("loopback banner:\n%s", out.String())
	}

	out.Reset()
	printBanner(&out, "0.0.0.0", &net.TCPAddr{IP: net.IPv6unspecified, Port: 9090})
	if !strings.Contains(out.String(), "listening on http://0.0.0.0:9090 (all interfaces)") ||
		!strings.Contains(out.String(), "Send requests to http://localhost:9090/...") {
		t.Errorf("all-interfaces banner:\n%s", out.String())
	}
}

func TestServerTimeouts(t *testing.T) {
	srv := newServer(http.NotFoundHandler())
	if srv.ReadHeaderTimeout <= 0 || srv.ReadTimeout <= 0 || srv.WriteTimeout <= 0 || srv.IdleTimeout <= 0 {
		t.Errorf("server is missing timeouts: %+v", srv)
	}
	if srv.MaxHeaderBytes != maxHeaderBytes {
		t.Errorf("MaxHeaderBytes = %d, want %d", srv.MaxHeaderBytes, maxHeaderBytes)
	}
}

// End to end: start the real listener and server, then send a request.
func TestServeEndToEnd(t *testing.T) {
	cfg, _ := parseArgs([]string{"--port", "0"})
	ln, err := listen(cfg)
	if err != nil {
		t.Fatal(err)
	}
	out := &syncBuffer{}
	srv := newServer(newInspector(out, false))
	go func() { _ = srv.Serve(ln) }()
	defer srv.Close()

	reply := send(t, "POST", "http://"+ln.Addr().String()+"/webhook?event=push", `{"ok":true}`,
		map[string]string{"X-Hub-Signature": "sha256=abc"})
	if reply != "OK (request #1)\n" {
		t.Errorf("reply = %q", reply)
	}
	for _, want := range []string{"#1 POST /webhook?event=push HTTP/1.1", "Query: event=push",
		"X-Hub-Signature: sha256=abc", `{"ok":true}`} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output missing %q:\n%s", want, out.String())
		}
	}
}

// Every HTTP method is accepted and answered with 200.
func TestAllMethodsReturn200(t *testing.T) {
	url, out := startInspector(t, false)
	methods := []string{"GET", "POST", "PUT", "DELETE", "PATCH", "OPTIONS", "HEAD"}
	for i, m := range methods {
		reply := send(t, m, url+"/any/path", "", nil)
		if m != "HEAD" && reply != fmt.Sprintf("OK (request #%d)\n", i+1) {
			t.Errorf("%s reply = %q", m, reply)
		}
		if !strings.Contains(out.String(), fmt.Sprintf("#%d %s /any/path HTTP/1.1", i+1, m)) {
			t.Errorf("output missing %s request:\n%s", m, out.String())
		}
	}
}

// Paths are printed as sent: no redirects for // or dot segments.
func TestPathIsNotRewritten(t *testing.T) {
	url, out := startInspector(t, true)
	send(t, "GET", url+"//double/slash", "", nil)
	if !strings.Contains(out.String(), "GET //double/slash -> 200 OK") {
		t.Errorf("output:\n%s", out.String())
	}
}

func TestVerboseOutput(t *testing.T) {
	url, out := startInspector(t, false)
	send(t, "POST", url+"/api/test?foo=bar", "{\n  \"key\": \"value\"\n}", map[string]string{
		"Content-Type":  "application/json",
		"Authorization": "Bearer test-token",
	})
	got := out.String()
	for _, want := range []string{
		"#1 POST /api/test?foo=bar HTTP/1.1",
		"Query: foo=bar",
		"Headers:",
		"  Host: 127.0.0.1:",
		"  Content-Type: application/json",
		"  Authorization: Bearer test-token",
		"Body:\n  {\n    \"key\": \"value\"\n  }\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("output missing %q:\n%s", want, got)
		}
	}
	// Headers are printed in a stable, sorted order.
	if strings.Index(got, "Authorization:") > strings.Index(got, "Content-Type:") {
		t.Errorf("headers not sorted:\n%s", got)
	}
}

func TestQuietOutput(t *testing.T) {
	url, out := startInspector(t, true)
	send(t, "PUT", url+"/items/7?x=1", "secret body", map[string]string{"X-Token": "secret"})
	got := out.String()
	if !strings.Contains(got, "] PUT /items/7 -> 200 OK\n") {
		t.Errorf("quiet line missing:\n%s", got)
	}
	for _, unwanted := range []string{"Headers:", "Body:", "secret"} {
		if strings.Contains(got, unwanted) {
			t.Errorf("quiet output contains %q:\n%s", unwanted, got)
		}
	}
}

func TestBodyLimit(t *testing.T) {
	url, out := startInspector(t, false)

	send(t, "POST", url+"/exact", strings.Repeat("a", maxBodyPrint), nil)
	if strings.Contains(out.String(), "truncated") {
		t.Errorf("a body of exactly 10KB must not be marked truncated")
	}

	send(t, "POST", url+"/large", strings.Repeat("b", 3*maxBodyPrint), nil)
	got := out.String()
	if !strings.Contains(got, "  ... (truncated at 10KB)") {
		t.Errorf("large body not marked truncated")
	}
	if n := strings.Count(got, "b"); n != maxBodyPrint {
		t.Errorf("printed %d body bytes, want %d", n, maxBodyPrint)
	}
}

func TestRequestIDsAreUnique(t *testing.T) {
	url, _ := startInspector(t, true)
	const n = 50
	replies := make(chan string, n)
	var wg sync.WaitGroup
	for range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			resp, err := http.Get(url + "/")
			if err != nil {
				replies <- err.Error()
				return
			}
			defer resp.Body.Close()
			b, _ := io.ReadAll(resp.Body)
			replies <- string(b)
		}()
	}
	wg.Wait()
	close(replies)
	seen := map[string]bool{}
	for r := range replies {
		if seen[r] {
			t.Errorf("duplicate reply %q", r)
		}
		seen[r] = true
	}
	for i := 1; i <= n; i++ {
		if !seen[fmt.Sprintf("OK (request #%d)\n", i)] {
			t.Errorf("request #%d never answered", i)
		}
	}
}

// Untrusted request data must not reach the terminal as control sequences.
func TestTerminalEscapesAreNeutralised(t *testing.T) {
	url, out := startInspector(t, false)

	// A raw request, so the percent-encoded ESC and BEL in the path reach the
	// server unchanged and are decoded into r.URL.Path.
	conn, err := net.Dial("tcp", strings.TrimPrefix(url, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	body := "line1\r\nline2\x1b[2J\x1b]0;pwned\x07\xff"
	fmt.Fprintf(conn, "POST /%%1b%%5b31mred%%07 HTTP/1.1\r\nHost: x\r\nX-C1: a\u009bb\r\nX-Bidi: a\u202eb\r\nContent-Length: %d\r\nConnection: close\r\n\r\n%s",
		len(body), body)
	resp, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	got := out.String()
	for _, bad := range []string{"\x1b", "\x07", "\u009b", "\u202e", "\r", "\xff"} {
		if strings.Contains(got, bad) {
			t.Errorf("output contains raw %q:\n%s", bad, got)
		}
	}
	for _, want := range []string{`/\x1b[31mred\x07`, `X-C1: a\u009bb`, `X-Bidi: a\u202eb`,
		"  line1\n  line2\\x1b[2J\\x1b]0;pwned\\x07\\xff"} {
		if !strings.Contains(got, want) {
			t.Errorf("output missing %q:\n%s", want, got)
		}
	}
}

func TestQuietModeEscapesPath(t *testing.T) {
	url, out := startInspector(t, true)
	send(t, "GET", url+"/%1b%5b2J%c2%9b", "", nil)
	got := out.String()
	if strings.ContainsAny(got, "\x1b\u009b") || !strings.Contains(got, `GET /\x1b[2J\u009b -> 200 OK`) {
		t.Errorf("output: %q", got)
	}
}

func TestCleanText(t *testing.T) {
	cases := []struct {
		in         string
		keepLayout bool
		want       string
	}{
		{"plain text", false, "plain text"},
		{"tab\tnl\ncr\r", false, `tab\tnl\ncr\r`},
		{"a\r\nb\tc\rd", true, "a\nb\tc\\rd"},
		{"\x1b[0m\x7f", false, `\x1b[0m\x7f`},
		{"\u009b\u202e\u2066", false, `\u009b\u202e\u2066`},
		{"ünïcödé ✓", false, "ünïcödé ✓"},
		{"bad\xffutf8", false, `bad\xffutf8`},
	}
	for _, c := range cases {
		if got := cleanText(c.in, c.keepLayout); got != c.want {
			t.Errorf("cleanText(%q, %v) = %q, want %q", c.in, c.keepLayout, got, c.want)
		}
	}
}

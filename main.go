// httpbin-local — Local HTTP request inspector. Start it, send requests, see everything printed to stdout.
//
// Copyright (c) 2026 S-Tech Solutions — https://stech-sol.com
// SPDX-License-Identifier: MIT
// https://github.com/s-tech-labs/httpbin-local · https://labs.stech-sol.com/tools/httpbin-local

// Command httpbin-local is a local HTTP server that answers every request
// with 200 and prints its method, path, headers and body to stdout.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"
)

const (
	toolName    = "httpbin-local"
	description = "Local HTTP request inspector. Start it, send requests, see everything printed to stdout."
)

// Version is the release version; the banner and help are built from it.
var Version = "v0.1.1"

const (
	defaultBind = "127.0.0.1"
	defaultPort = 8080
	// maxBodyPrint is how much of each request body is read and printed.
	maxBodyPrint = 10 * 1024
	// maxHeaderBytes caps the request line plus headers.
	maxHeaderBytes = 64 * 1024
)

type config struct {
	bind        string
	port        int
	quiet       bool
	showVersion bool
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	cfg, err := parseArgs(args)
	if errors.Is(err, flag.ErrHelp) {
		printHelp(stdout)
		return 0
	}
	if err != nil {
		return usageError(stderr, "%v", err)
	}

	if cfg.showVersion {
		printVersion(stdout)
		return 0
	}

	ln, err := listen(cfg)
	if err != nil {
		fmt.Fprintf(stderr, "Error starting server: %v\n", err)
		return 1
	}

	srv := newServer(newInspector(stdout, cfg.quiet))
	printBanner(stdout, cfg.bind, ln.Addr())

	if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		fmt.Fprintf(stderr, "Error: %v\n", err)
		return 1
	}
	return 0
}

// parseArgs reads the command line. It returns flag.ErrHelp for -h/--help
// and a usage error, ready to print, for anything else that is wrong.
func parseArgs(args []string) (config, error) {
	var cfg config
	fs := flag.NewFlagSet(toolName, flag.ContinueOnError)
	// run prints help and errors itself, in the house format.
	fs.SetOutput(io.Discard)
	fs.BoolVar(&cfg.showVersion, "version", false, "Show version")
	fs.BoolVar(&cfg.showVersion, "V", false, "Show version (shorthand)")
	fs.IntVar(&cfg.port, "port", defaultPort, "Port to listen on (0 picks a free port)")
	fs.IntVar(&cfg.port, "p", defaultPort, "Port to listen on (shorthand)")
	fs.BoolVar(&cfg.quiet, "quiet", false, "Only show method, path, status")
	fs.BoolVar(&cfg.quiet, "q", false, "Only show method, path, status (shorthand)")
	fs.StringVar(&cfg.bind, "bind", defaultBind, "Address to listen on (use 0.0.0.0 to accept requests from other hosts)")
	fs.StringVar(&cfg.bind, "b", defaultBind, "Address to listen on (shorthand)")

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return cfg, err
		}
		return cfg, errors.New(flagMessage(err))
	}
	if fs.NArg() > 0 {
		return cfg, fmt.Errorf("unexpected argument %q", fs.Arg(0))
	}
	if cfg.port < 0 || cfg.port > 65535 {
		return cfg, fmt.Errorf("invalid port %d: must be between 0 and 65535", cfg.port)
	}
	if strings.TrimSpace(cfg.bind) == "" {
		return cfg, errors.New("bind address must not be empty")
	}
	return cfg, nil
}

func printVersion(w io.Writer) {
	fmt.Fprintf(w, "==> S-Tech Labs / %s %s <==\n\n", toolName, Version)
	fmt.Fprintf(w, "  Description:  %s\n", description)
	fmt.Fprintf(w, "  Repo:         https://github.com/s-tech-labs/%s\n", toolName)
	fmt.Fprintln(w, "  License:      MIT")
	fmt.Fprintln(w, "  Copyright:    (c) 2026 S-Tech Solutions — https://stech-sol.com")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "  Part of S-Tech Labs — https://labs.stech-sol.com")
}

// helpText is printed by --help after the "httpbin-local vX.Y.Z — ..." line.
const helpText = `
Usage:
  httpbin-local [options]

Options:
  -p, --port <PORT>      Port to listen on (default: 8080; 0 picks a free port)
  -b, --bind <ADDRESS>   Address to listen on (default: 127.0.0.1)
  -q, --quiet            Show method, path and status only
  -h, --help             Show this help and exit
  -V, --version          Show version and licence and exit

Examples:
  httpbin-local
  httpbin-local --port 9090 --quiet
  httpbin-local --bind 0.0.0.0 -p 9000
  curl -d 'hello' http://127.0.0.1:8080/webhook

Notes:
  Every request is answered with 200 and printed with its headers and up to
  10 KB of body. --bind 0.0.0.0 accepts requests from other hosts; use it
  only on a trusted network.

Exit status:
  0  Help or version shown (the server runs until stopped with Ctrl-C)
  1  The server could not start (e.g. the port is in use) or failed
  2  Usage error (bad option or argument)

Manual: https://labs.stech-sol.com/tools/httpbin-local
`

func printHelp(w io.Writer) {
	fmt.Fprintf(w, "%s %s — %s\n", toolName, Version, description)
	_, _ = io.WriteString(w, helpText)
}

// usageError reports a mistake on the command line and returns exit status 2.
func usageError(w io.Writer, format string, a ...any) int {
	fmt.Fprintf(w, "%s: %s\n", toolName, fmt.Sprintf(format, a...))
	fmt.Fprintf(w, "Run '%s --help' for usage.\n", toolName)
	return 2
}

// flagMessage restates an error from the flag package with the option
// spelt the way it is documented ("--long" or "-x").
func flagMessage(err error) string {
	msg := err.Error()
	if name, ok := strings.CutPrefix(msg, "flag provided but not defined: -"); ok {
		return "unknown option " + optionName(name)
	}
	if name, ok := strings.CutPrefix(msg, "flag needs an argument: -"); ok {
		return "option " + optionName(name) + " needs a value"
	}
	if arg, ok := strings.CutPrefix(msg, "bad flag syntax: "); ok {
		return "invalid option " + arg
	}
	// The flag package words a rejected value in one of two ways:
	//   invalid value "x" for flag -name: detail
	//   invalid boolean value "x" for -name: detail
	for _, prefix := range []string{"invalid value ", "invalid boolean value "} {
		rest, ok := strings.CutPrefix(msg, prefix)
		if !ok {
			continue
		}
		value, qerr := strconv.QuotedPrefix(rest)
		if qerr != nil {
			break
		}
		rest, ok = strings.CutPrefix(rest[len(value):], " for ")
		if !ok {
			break
		}
		rest = strings.TrimPrefix(strings.TrimPrefix(rest, "flag "), "-")
		name, detail, ok := strings.Cut(rest, ": ")
		if !ok {
			break
		}
		msg = "invalid value " + value + " for " + optionName(name)
		if detail != "parse error" {
			msg += ": " + detail
		}
		return msg
	}
	return msg
}

func optionName(name string) string {
	if len(name) == 1 {
		return "-" + name
	}
	return "--" + name
}

func listen(cfg config) (net.Listener, error) {
	return net.Listen("tcp", net.JoinHostPort(cfg.bind, strconv.Itoa(cfg.port)))
}

// newServer returns a server with timeouts and header limits, so a slow or
// misbehaving client cannot hold connections open forever.
func newServer(h http.Handler) *http.Server {
	return &http.Server{
		Handler:           h,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    maxHeaderBytes,
	}
}

// printBanner shows the configured bind host with the port actually in use
// (which differs from the requested one when --port 0 is given).
func printBanner(w io.Writer, bind string, addr net.Addr) {
	port := strconv.Itoa(defaultPort)
	if tcp, ok := addr.(*net.TCPAddr); ok {
		port = strconv.Itoa(tcp.Port)
	}
	sendHost := bind
	note := ""
	if ip := net.ParseIP(bind); ip != nil && ip.IsUnspecified() {
		sendHost = "localhost"
		note = " (all interfaces)"
	}
	fmt.Fprintf(w, "httpbin-local: listening on http://%s%s\n", net.JoinHostPort(bind, port), note)
	fmt.Fprintf(w, "Send requests to http://%s/...\n", net.JoinHostPort(sendHost, port))
}

// inspector prints every request it receives and answers 200 OK.
type inspector struct {
	out   io.Writer
	quiet bool

	mu     sync.Mutex // serialises writes so concurrent requests do not interleave
	nextID atomic.Uint64
}

func newInspector(out io.Writer, quiet bool) *inspector {
	return &inspector{out: out, quiet: quiet}
}

func (in *inspector) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	id := in.nextID.Add(1)
	ts := time.Now().Format("2006-01-02 15:04:05")

	var b strings.Builder
	if in.quiet {
		fmt.Fprintf(&b, "[%s] %s %s -> 200 OK\n", ts, cleanText(r.Method, false), cleanText(r.URL.Path, false))
	} else {
		formatRequest(&b, id, ts, r)
	}

	in.mu.Lock()
	_, _ = io.WriteString(in.out, b.String())
	in.mu.Unlock()

	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	fmt.Fprintf(w, "OK (request #%d)\n", id)
}

func formatRequest(b *strings.Builder, id uint64, ts string, r *http.Request) {
	sep := strings.Repeat("─", 60)

	target := r.URL.Path
	if r.URL.RawQuery != "" {
		target += "?" + r.URL.RawQuery
	}

	fmt.Fprintln(b, sep)
	fmt.Fprintf(b, "[%s] #%d %s %s %s\n", ts, id,
		cleanText(r.Method, false), cleanText(target, false), cleanText(r.Proto, false))

	if r.URL.RawQuery != "" {
		fmt.Fprintf(b, "Query: %s\n", cleanText(r.URL.RawQuery, false))
	}

	fmt.Fprintln(b, "Headers:")
	if r.Host != "" {
		fmt.Fprintf(b, "  Host: %s\n", cleanText(r.Host, false))
	}
	keys := make([]string, 0, len(r.Header))
	for key := range r.Header {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		for _, v := range r.Header[key] {
			fmt.Fprintf(b, "  %s: %s\n", cleanText(key, false), cleanText(v, false))
		}
	}

	if r.Body != nil {
		// Read one byte past the limit so we know whether the body was cut.
		body, _ := io.ReadAll(io.LimitReader(r.Body, maxBodyPrint+1))
		truncated := len(body) > maxBodyPrint
		if truncated {
			body = body[:maxBodyPrint]
		}
		if len(body) > 0 {
			fmt.Fprintln(b, "Body:")
			text := cleanText(string(body), true)
			for _, line := range strings.Split(text, "\n") {
				fmt.Fprintf(b, "  %s\n", line)
			}
			if truncated {
				fmt.Fprintln(b, "  ... (truncated at 10KB)")
			}
		}
	}
	fmt.Fprintln(b, sep)
}

// cleanText makes untrusted request data safe to print on a terminal.
// Control characters (C0, DEL, C1), bidirectional overrides and invalid UTF-8
// are shown as escape sequences, so a request cannot reposition output, change
// colours, set the window title or reorder text. With keepLayout, newlines,
// CRLF pairs and tabs are kept so bodies stay readable.
func cleanText(s string, keepLayout bool) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		switch {
		case r == utf8.RuneError && size == 1:
			fmt.Fprintf(&b, `\x%02x`, s[i])
		case keepLayout && (r == '\n' || r == '\t'):
			b.WriteRune(r)
		case keepLayout && r == '\r' && i+1 < len(s) && s[i+1] == '\n':
			// Drop the CR of a CRLF pair; the LF that follows ends the line.
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\r':
			b.WriteString(`\r`)
		case r == '\t':
			b.WriteString(`\t`)
		case r < 0x20 || r == 0x7f:
			fmt.Fprintf(&b, `\x%02x`, r)
		case (r >= 0x80 && r <= 0x9f) || (r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069):
			fmt.Fprintf(&b, `\u%04x`, r)
		default:
			b.WriteRune(r)
		}
		i += size
	}
	return b.String()
}

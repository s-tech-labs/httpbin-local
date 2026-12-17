httpbin-local 0.1.1
Local HTTP request inspector. Start it, send requests, see everything printed
to stdout.

A zero-dependency HTTP server that prints every incoming request to stdout:
method, path, headers, and body (up to 10KB). Handles any HTTP method. Each
request gets a unique ID and returns 200. Listens on 127.0.0.1 by default.
Useful for debugging webhooks, reverse proxy configs, API clients, and CI
pipeline callbacks. No network latency, no third-party service, no data
leaving your machine.

  Version:   0.1.1
  Language:  Go
  Platform:  Linux x86-64 (static binary)
  Licence:   MIT
  Manual:    https://labs.stech-sol.com/tools/httpbin-local
  Source:    https://github.com/s-tech-labs/httpbin-local

FEATURES
  - Handles all HTTP methods: GET, POST, PUT, DELETE, PATCH
  - Full request display: method, path, headers, body (10KB limit)
  - Unique request IDs per request
  - Quiet mode: method, path, status only
  - No network calls — everything stays local

INSTALL
  curl -LO https://labs.stech-sol.com/downloads/httpbin-local/0.1.1/httpbin-local_linux_amd64
  chmod +x httpbin-local_linux_amd64
  sudo mv httpbin-local_linux_amd64 /usr/local/bin/httpbin-local

  Check the download against the published SHA-256 checksums:
    curl -LO https://labs.stech-sol.com/downloads/httpbin-local/0.1.1/httpbin-local_0.1.1_checksums.txt
    sha256sum --check --ignore-missing httpbin-local_0.1.1_checksums.txt

USAGE
  httpbin-local v0.1.1 — Local HTTP request inspector. Start it, send requests, see everything printed to stdout.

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

REQUIREMENTS
  - None for the binary. Building needs Go 1.24.4 or newer; no third-party
    modules.
  - Dependencies: stdlib only — net/http, io, fmt

BUILD FROM SOURCE
  git clone https://github.com/s-tech-labs/httpbin-local.git
  cd httpbin-local
  CGO_ENABLED=0 go build -trimpath -o httpbin-local .
  ./httpbin-local --version

TEST
  go test ./...

LICENCE
  MIT. Copyright (c) 2026 S-Tech Solutions. See LICENSE.

---
Part of S-Tech Labs (https://labs.stech-sol.com), the open source side of
S-Tech Solutions (https://stech-sol.com). For work bigger than a small tool,
Corporate IO (https://corporate-io.com) is S-Tech's custom software house.

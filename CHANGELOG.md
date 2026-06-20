# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/).

## [0.1.5] - 2026-06-20

### Fixed

- Use Go's pure DNS resolver (`net.Resolver{PreferGo: true}`) in the HTTP
  transport's `net.Dialer`. The default resolver on Linux uses cgo's
  `getaddrinfo(3)`, which blocks the entire OS thread during DNS lookups —
  Go's goroutine scheduler and all timer/context cancellations are completely
  ineffective while a cgo call is in flight. This caused
  `context.WithTimeout(30s)`, `ResponseHeaderTimeout: 10s`, and
  `Dialer.Timeout: 15s` to silently fail when `garage.garage.svc.cluster.local`
  DNS was slow or unreachable, resulting in `GetObject` hanging for 21+ minutes.
  With `PreferGo: true`, DNS resolution runs in a goroutine, is fully
  preemptible, and the 15-second dial timeout now fires correctly.

### Added

- Startup connectivity probe: on launch the helper resolves the S3 endpoint
  hostname and dials a TCP connection using the pure Go resolver with a 10-second
  timeout, then logs the result and elapsed time for both stages. This makes it
  immediately visible in CI logs whether DNS or TCP is the failure point, and
  confirms the pre-existing connection is good before the first CRSH request
  arrives.

## [0.1.4] - 2026-06-20

### Added

- Log `HTTP_PROXY`, `HTTPS_PROXY`, and `NO_PROXY` at startup so CI logs
  immediately confirm whether Garage traffic bypasses the restricted proxy.
- Log elapsed time and result (`ok` or error string) after every S3 call
  (`GET`, `PUT`, `HEAD`, `DELETE`). Example: `GET s3://ccache/tt-metal/…: ok (47ms)`.
  On timeout the result is the full error message, making connectivity
  failures immediately visible without waiting for the 21-minute step deadline.

## [0.1.3] - 2026-06-20

### Fixed

- Add a custom HTTP transport with `ResponseHeaderTimeout: 10s` and
  `DialContext` timeout (15s) so a hung TCP connection to the S3 backend no
  longer blocks the helper process indefinitely. Without this, a single
  unresponsive `GetObject` call with `context.Background()` caused all 222 CRSH
  requests to block for the lifetime of the build step.
- Wrap every S3 API call (`GetObject`, `PutObject`, `HeadObject`, `DeleteObject`)
  in a `context.WithTimeout` (30 s) so the full round-trip — including body
  read — is bounded even when `ResponseHeaderTimeout` does not fire (e.g. slow
  streaming body after headers arrive).

## [0.1.2] - 2026-06-20

### Fixed

- Buffer the `GET` response body with `io.ReadAll` before streaming it to the
  CRSH socket. The body returned by `GetObject` is a live, unseekable HTTP
  response stream; copying it directly meant a mid-copy read error surfaced
  only after the OK + length header had been written, desyncing the protocol
  and crashing the helper after the first cache read. Mirrors the PUT-side
  buffering fix from 0.1.1.
- Recover from panics on each connection goroutine so a single bad request can
  no longer take down the whole helper process.

## [0.1.1] - 2026-06-20

### Fixed

- Buffer the `PUT` request body into a seekable reader so the AWS SDK can
  compute the SigV4 payload hash over plain HTTP (e.g. Garage/MinIO without
  TLS).

## [0.1.0] - 2026-06-19

### Added

- Initial release of the ccache S3 remote storage helper, written in Go.
- Support for the `get`/`put`/`remove`, `info`, and `exists` operations of the
  ccache remote storage helper protocol.
- Works with AWS S3 and S3-compatible backends (MinIO, Garage, Ceph RADOS
  Gateway) via the `endpoint_url`, `region`, and `prefix` attributes.
- Conditional, non-overwriting writes using `If-None-Match: *`.
- Credentials resolved through the standard AWS credential chain.
- Optional debug logging via `CRSH_LOGFILE`.
- Prebuilt binaries for linux-amd64, linux-arm64, linux-riscv64, darwin-amd64,
  darwin-arm64, windows-amd64, and windows-arm64.

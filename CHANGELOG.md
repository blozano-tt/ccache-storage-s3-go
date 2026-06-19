# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/).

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

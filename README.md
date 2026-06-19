# ccache-storage-s3-go

A [ccache remote storage helper](https://ccache.dev/storage-helpers.html) for
S3-compatible object storage, written in **Go**.

## Overview

This is a storage helper for [ccache] that enables caching compilation results
on any S3-compatible object store (AWS S3, MinIO, Garage, Ceph RADOS Gateway,
...). It implements the [ccache remote storage helper protocol].

The helper is a small, long-lived companion process that ccache starts
automatically. It speaks ccache's binary IPC protocol over a Unix socket (or a
named pipe on Windows) and translates each cache operation into an S3 request
using [`aws-sdk-go-v2`](https://github.com/aws/aws-sdk-go-v2).

This project aims to:

1. Provide a high-performance, production-ready S3 ccache storage helper.
2. Serve as an example implementation of a ccache storage helper in **Go**, in
   the same spirit as the official [ccache-storage-http-go] helper. Feel free to
   use it as a starting point for implementing helpers for other storage
   service protocols.

[ccache]: https://ccache.dev
[ccache remote storage helper protocol]: https://github.com/ccache/ccache/blob/master/doc/remote_storage_helper_spec.md
[ccache-storage-http-go]: https://github.com/ccache/ccache-storage-http-go

## Features

- Works with AWS S3 and self-hosted S3-compatible backends (MinIO, Garage, Ceph)
- High-performance concurrent request handling
- Credentials via the standard AWS credential chain
- Conditional, non-overwriting writes (`If-None-Match: *`)
- Cross-platform: Linux, macOS, Windows
- Optional key prefix for sharing a bucket between projects
- Optional debug logging

## Installation

The helper should be installed in a [location where ccache searches for helper
programs]. Install it under the name `ccache-storage-s3`, which ccache derives
from the `s3://` URL scheme.

[location where ccache searches for helper programs]: https://github.com/ccache/ccache/blob/master/doc/manual.adoc#storage-helper-process

### Using a prebuilt binary

Grab a prebuilt binary from
[Releases](https://github.com/blozano-tt/ccache-storage-s3-go/releases) and
place it in a suitable directory as described above.

### Building from source

```bash
# Clone the repository:
git clone https://github.com/blozano-tt/ccache-storage-s3-go
cd ccache-storage-s3-go

# On Windows:
go mod download
go build -ldflags="-s -w" -trimpath -o ccache-storage-s3.exe .

# On Linux/macOS and similar:
make

# Install ccache-storage-s3 in /usr/local/bin:
make install

# Install ccache-storage-s3 in /example/dir:
make install INSTALL_DIR=/example/dir
```

## Configuration

The helper is configured via ccache's [`remote_storage` configuration] using the
`crsh:` scheme. The binary is automatically invoked by ccache when needed.

```
remote_storage = crsh:/tmp/ccache-s3.sock|url=s3://my-bucket|endpoint_url=http://localhost:9000|region=us-east-1
```

The part after `crsh:` is the IPC endpoint (a Unix socket path). Everything after
the first `|` is `key=value` settings: `url` is the bucket, and the remaining
keys are custom attributes.

[`remote_storage` configuration]: https://github.com/ccache/ccache/blob/master/doc/manual.adoc#remote-storage-backends

### Configuration attributes

The helper supports the following custom attributes:

- `endpoint_url`: Base endpoint URL for a self-hosted S3 implementation, e.g.
  `http://localhost:9000`. Omit for AWS S3. When set, the helper uses path-style
  addressing (`http://host/bucket/key`), which is what self-hosted backends
  expect.
- `region`: AWS region. Defaults to `us-east-1`.
- `prefix`: Optional key prefix for objects, e.g. `ccache`, to share a single
  bucket between projects.

### Credentials

Credentials are resolved through the standard AWS credential chain, so any of
these work without extra configuration:

- Environment variables: `AWS_ACCESS_KEY_ID`, `AWS_SECRET_ACCESS_KEY`, and
  optionally `AWS_SESSION_TOKEN`.
- Shared config/credentials files (`~/.aws/credentials`, `AWS_PROFILE`).
- EC2 instance / ECS task / IRSA metadata.

## Usage examples

### AWS S3

```bash
export AWS_ACCESS_KEY_ID=...
export AWS_SECRET_ACCESS_KEY=...

ccache -o remote_storage='crsh:/tmp/ccache-s3.sock|url=s3://my-ccache-bucket|region=eu-west-1|prefix=ccache'
```

### Self-hosted (MinIO / Garage)

```bash
# MinIO
export AWS_ACCESS_KEY_ID=minioadmin
export AWS_SECRET_ACCESS_KEY=minioadmin

ccache -o remote_storage='crsh:/tmp/ccache-s3.sock|url=s3://ccache|endpoint_url=http://localhost:9000'

# Garage
export AWS_ACCESS_KEY_ID=GK...
export AWS_SECRET_ACCESS_KEY=...

ccache -o remote_storage='crsh:/tmp/ccache-s3.sock|url=s3://ccache|endpoint_url=http://garage:3900|region=garage'
```

Verify it is being used:

```bash
ccache -s   # look for the "Remote storage" hit/miss lines
```

## Optional debug logging

You can set the `CRSH_LOGFILE` environment variable to enable debug logging to a
file:

```bash
export CRSH_LOGFILE=/path/to/debug.log
```

Note: The helper process is spawned by ccache, so the environment variable must
be set before ccache is invoked.

## Contributing

Contributions are welcome! Please submit pull requests or open issues on GitHub.

// SPDX-License-Identifier: MIT
// Copyright 2026 blozano-tt

package main

import (
	"fmt"
	"os"
)

const version = "0.1.6"

const helpText = `This is a ccache S3 storage helper, usually started automatically by ccache
when needed. More information here: https://ccache.dev/storage-helpers.html

Configure it in ccache via:
  remote_storage = crsh:/path/to/socket|url=s3://my-bucket|endpoint_url=http://localhost:9000

Project: https://github.com/blozano-tt/ccache-storage-s3-go
Version: ` + version + `
`

func main() {
	if os.Getenv("CRSH_IPC_ENDPOINT") == "" || os.Getenv("CRSH_URL") == "" {
		fmt.Fprint(os.Stderr, helpText)
		os.Exit(1)
	}

	logger := newLogger(os.Getenv("CRSH_LOGFILE"))
	defer logger.close()

	logger.logf("Starting ccache-storage-s3 %s", version)

	cfg, err := parseConfig(logger)
	if err != nil {
		logger.logf("Error: %v", err)
		fmt.Fprintf(os.Stderr, "ccache-storage-s3: %v\n", err)
		os.Exit(1)
	}

	server, err := newServer(cfg, logger)
	if err != nil {
		logger.logf("Failed to create server: %v", err)
		fmt.Fprintf(os.Stderr, "ccache-storage-s3: %v\n", err)
		os.Exit(1)
	}

	if err := server.run(); err != nil {
		logger.logf("Server error: %v", err)
		fmt.Fprintf(os.Stderr, "ccache-storage-s3: %v\n", err)
		os.Exit(1)
	}
}

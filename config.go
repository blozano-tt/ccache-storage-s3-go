// SPDX-License-Identifier: MIT
// Copyright 2026 blozano-tt

package main

import (
	"fmt"
	"os"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const defaultRegion = "us-east-1"

type config struct {
	IPCEndpoint string
	Bucket      string
	EndpointURL string
	Region      string
	Prefix      string
	IdleTimeout time.Duration
	Diagnostics []string
}

// parseConfig reads the helper configuration from the CRSH_* environment
// variables that ccache sets when it spawns the helper.
func parseConfig(logger *logger) (*config, error) {
	ipcEndpoint := os.Getenv("CRSH_IPC_ENDPOINT")
	if ipcEndpoint == "" {
		return nil, fmt.Errorf("CRSH_IPC_ENDPOINT not set")
	}
	if runtime.GOOS == "windows" {
		ipcEndpoint = `\\.\pipe\` + ipcEndpoint
	}
	logger.logf("IPC endpoint: %s", ipcEndpoint)

	// Use AWS_DEFAULT_REGION as the initial region so the fallback is in place even if
	// CRSH attrs are not delivered (observed: CRSH_NUM_ATTR=0 when ccache sends no attrs).
	// CRSH attr |region=...| will override this if attrs are received.
	initialRegion := defaultRegion
	if v := os.Getenv("AWS_DEFAULT_REGION"); v != "" {
		initialRegion = v
	} else if v := os.Getenv("AWS_REGION"); v != "" {
		initialRegion = v
	}
	cfg := &config{
		IPCEndpoint: ipcEndpoint,
		Region:      initialRegion,
	}

	urlStr := os.Getenv("CRSH_URL")
	if urlStr == "" {
		return nil, fmt.Errorf("CRSH_URL not set")
	}
	bucket, ok := strings.CutPrefix(urlStr, "s3://")
	if !ok {
		return nil, fmt.Errorf("CRSH_URL must be of the form s3://<bucket>, got %q", urlStr)
	}
	bucket = strings.Trim(bucket, "/")
	if bucket == "" {
		return nil, fmt.Errorf("CRSH_URL must contain a bucket name, got %q", urlStr)
	}
	cfg.Bucket = bucket
	logger.logf("Bucket: %s", cfg.Bucket)

	idleTimeout := os.Getenv("CRSH_IDLE_TIMEOUT")
	if idleTimeout == "" {
		idleTimeout = "0"
	}
	timeoutSecs, err := strconv.Atoi(idleTimeout)
	if err != nil {
		return nil, fmt.Errorf("invalid CRSH_IDLE_TIMEOUT: %w", err)
	}
	cfg.IdleTimeout = time.Duration(timeoutSecs) * time.Second
	logger.logf("Idle timeout: %s", cfg.IdleTimeout)

	numAttr := os.Getenv("CRSH_NUM_ATTR")
	if numAttr == "" {
		numAttr = "0"
	}
	n, err := strconv.Atoi(numAttr)
	if err != nil {
		return nil, fmt.Errorf("invalid CRSH_NUM_ATTR: %w", err)
	}
	logger.logf("CRSH_NUM_ATTR=%s (parsed n=%d)", os.Getenv("CRSH_NUM_ATTR"), n)
	for i := 0; i < n; i++ {
		key := os.Getenv(fmt.Sprintf("CRSH_ATTR_KEY_%d", i))
		value := os.Getenv(fmt.Sprintf("CRSH_ATTR_VALUE_%d", i))
		logger.logf("Attribute: %s=%s", key, value)

		switch key {
		case "endpoint_url":
			cfg.EndpointURL = value
		case "region":
			if value != "" {
				cfg.Region = value
			}
		case "prefix":
			cfg.Prefix = strings.Trim(value, "/")
		default:
			cfg.Diagnostics = append(cfg.Diagnostics, fmt.Sprintf("warning: unknown attribute: %s", key))
		}
	}

	// Fallback: if endpoint_url was not delivered via CRSH attrs (observed symptom: helper
	// hits s3.amazonaws.com with HTTP 301 redirect), check standard AWS endpoint env vars.
	if cfg.EndpointURL == "" {
		if v := os.Getenv("AWS_ENDPOINT_URL_S3"); v != "" {
			cfg.EndpointURL = v
			logger.logf("WARNING: endpoint_url not received via CRSH attrs; falling back to AWS_ENDPOINT_URL_S3=%s", v)
		} else if v := os.Getenv("AWS_ENDPOINT_URL"); v != "" {
			cfg.EndpointURL = v
			logger.logf("WARNING: endpoint_url not received via CRSH attrs; falling back to AWS_ENDPOINT_URL=%s", v)
		}
	}
	// Fallback: if prefix was not delivered via CRSH attrs, check CCACHE_S3_PREFIX.
	if cfg.Prefix == "" {
		if v := os.Getenv("CCACHE_S3_PREFIX"); v != "" {
			cfg.Prefix = strings.Trim(v, "/")
			logger.logf("WARNING: prefix not received via CRSH attrs; falling back to CCACHE_S3_PREFIX=%s", cfg.Prefix)
		}
	}

	for _, diag := range cfg.Diagnostics {
		logger.logf("%s", diag)
	}

	return cfg, nil
}

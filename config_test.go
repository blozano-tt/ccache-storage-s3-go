// SPDX-License-Identifier: MIT
// Copyright 2026 blozano-tt

package main

import (
	"encoding/hex"
	"testing"
	"time"
)

func TestParseConfigMinimal(t *testing.T) {
	t.Setenv("CRSH_IPC_ENDPOINT", "/tmp/sock")
	t.Setenv("CRSH_URL", "s3://my-bucket")

	cfg, err := parseConfig(newLogger(""))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Bucket != "my-bucket" {
		t.Fatalf("bucket = %q, want my-bucket", cfg.Bucket)
	}
	if cfg.Region != defaultRegion {
		t.Fatalf("region = %q, want %q", cfg.Region, defaultRegion)
	}
	if cfg.IdleTimeout != 0 {
		t.Fatalf("idle timeout = %v, want 0", cfg.IdleTimeout)
	}
}

func TestParseConfigAttributes(t *testing.T) {
	t.Setenv("CRSH_IPC_ENDPOINT", "/tmp/sock")
	t.Setenv("CRSH_URL", "s3://bucket")
	t.Setenv("CRSH_IDLE_TIMEOUT", "42")
	t.Setenv("CRSH_NUM_ATTR", "3")
	t.Setenv("CRSH_ATTR_KEY_0", "endpoint_url")
	t.Setenv("CRSH_ATTR_VALUE_0", "http://localhost:9000")
	t.Setenv("CRSH_ATTR_KEY_1", "region")
	t.Setenv("CRSH_ATTR_VALUE_1", "eu-west-1")
	t.Setenv("CRSH_ATTR_KEY_2", "prefix")
	t.Setenv("CRSH_ATTR_VALUE_2", "/ccache/")

	cfg, err := parseConfig(newLogger(""))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.EndpointURL != "http://localhost:9000" {
		t.Fatalf("endpoint_url = %q", cfg.EndpointURL)
	}
	if cfg.Region != "eu-west-1" {
		t.Fatalf("region = %q", cfg.Region)
	}
	if cfg.Prefix != "ccache" {
		t.Fatalf("prefix = %q, want ccache (trimmed)", cfg.Prefix)
	}
	if cfg.IdleTimeout != 42*time.Second {
		t.Fatalf("idle timeout = %v, want 42s", cfg.IdleTimeout)
	}
}

func TestParseConfigRejectsNonS3URL(t *testing.T) {
	t.Setenv("CRSH_IPC_ENDPOINT", "/tmp/sock")
	t.Setenv("CRSH_URL", "http://example.com")

	if _, err := parseConfig(newLogger("")); err == nil {
		t.Fatal("expected error for non-s3 URL")
	}
}

func TestObjectKey(t *testing.T) {
	key, _ := hex.DecodeString("abcdef0123")

	c := &s3Client{}
	if got := c.objectKey(key); got != "ab/cdef0123" {
		t.Fatalf("objectKey = %q, want ab/cdef0123", got)
	}

	c.prefix = "ccache"
	if got := c.objectKey(key); got != "ccache/ab/cdef0123" {
		t.Fatalf("prefixed objectKey = %q, want ccache/ab/cdef0123", got)
	}
}

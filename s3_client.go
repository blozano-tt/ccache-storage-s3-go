// SPDX-License-Identifier: MIT
// Copyright 2026 blozano-tt

package main

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	smithy "github.com/aws/smithy-go"
)

// s3OpTimeout bounds each individual S3 API call end-to-end (headers + body).
// ResponseHeaderTimeout on the transport handles the "connected but no headers"
// case; this context timeout covers the full round-trip so a slow body read
// cannot block the CRSH connection indefinitely.
const s3OpTimeout = 30 * time.Second

// s3Client implements the storage interface on top of an S3-compatible backend.
type s3Client struct {
	client *s3.Client
	bucket string
	prefix string
	logger *logger
}

func newS3Client(cfg *config, logger *logger) (*s3Client, error) {
	ctx := context.Background()

	// Explicit transport so every operation has bounded latency. Without this,
	// the default transport has no ResponseHeaderTimeout, so a hung TCP
	// connection to the S3 backend will block GetObject/PutObject forever.
	transport := &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: (&net.Dialer{
			Timeout:   15 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		ForceAttemptHTTP2:     false,
		MaxIdleConns:          10,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 10 * time.Second,
	}

	// Default credential chain: environment variables, shared config, and
	// instance/container metadata are all picked up automatically.
	loadOpts := []func(*awsconfig.LoadOptions) error{
		awsconfig.WithRegion(cfg.Region),
		awsconfig.WithHTTPClient(&http.Client{Transport: transport}),
	}

	// Log proxy environment so CI logs confirm whether Garage traffic bypasses
	// the restricted proxy. NO_PROXY must contain garage.garage.svc.cluster.local
	// (without http:// prefix) for Go's ProxyFromEnvironment to honour it.
	logger.logf("HTTP_PROXY=%q HTTPS_PROXY=%q NO_PROXY=%q",
		os.Getenv("HTTP_PROXY"), os.Getenv("HTTPS_PROXY"), os.Getenv("NO_PROXY"))

	awsCfg, err := awsconfig.LoadDefaultConfig(ctx, loadOpts...)
	if err != nil {
		return nil, fmt.Errorf("failed to load AWS config: %w", err)
	}

	s3Opts := func(o *s3.Options) {
		if cfg.EndpointURL != "" {
			// Self-hosted backends (MinIO, Garage, Ceph) need a custom
			// endpoint and path-style addressing.
			o.BaseEndpoint = aws.String(cfg.EndpointURL)
			o.UsePathStyle = true
		}
	}

	return &s3Client{
		client: s3.NewFromConfig(awsCfg, s3Opts),
		bucket: cfg.Bucket,
		prefix: cfg.Prefix,
		logger: logger,
	}, nil
}

// objectKey turns a binary cache key into an S3 object key. The key is hex
// encoded and split as "ab/cdef..." (first two hex chars as a subdirectory) to
// avoid hot prefixes and slow listings in a flat namespace. An optional prefix
// is applied for sharing a bucket between projects.
func (c *s3Client) objectKey(key []byte) string {
	keyHex := hex.EncodeToString(key)

	var path string
	if len(keyHex) < 2 {
		path = keyHex
	} else {
		path = keyHex[:2] + "/" + keyHex[2:]
	}

	if c.prefix == "" {
		return path
	}
	return c.prefix + "/" + path
}

func (c *s3Client) exists(key []byte) (bool, error) {
	objKey := c.objectKey(key)
	c.logger.logf("HEAD s3://%s/%s", c.bucket, objKey)

	ctx, cancel := context.WithTimeout(context.Background(), s3OpTimeout)
	defer cancel()

	t0 := time.Now()
	_, err := c.client.HeadObject(ctx, &s3.HeadObjectInput{
		Bucket: aws.String(c.bucket),
		Key:    aws.String(objKey),
	})
	c.logger.logf("HEAD s3://%s/%s: %s (%v)", c.bucket, objKey, s3Result(err), time.Since(t0))
	if err != nil {
		if isNotFound(err) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

func (c *s3Client) get(key []byte) (io.ReadCloser, int64, bool, error) {
	objKey := c.objectKey(key)
	c.logger.logf("GET s3://%s/%s", c.bucket, objKey)

	ctx, cancel := context.WithTimeout(context.Background(), s3OpTimeout)
	defer cancel()

	t0 := time.Now()
	out, err := c.client.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(c.bucket),
		Key:    aws.String(objKey),
	})
	c.logger.logf("GET s3://%s/%s: %s (%v)", c.bucket, objKey, s3Result(err), time.Since(t0))
	if err != nil {
		if isNotFound(err) {
			return nil, 0, false, nil
		}
		return nil, 0, false, err
	}

	// Buffer the response body. out.Body is a live, unseekable HTTP response
	// stream tied to the AWS SDK transport; streaming it straight to the CRSH
	// socket means a mid-copy read error (reset connection, short read, a
	// ContentLength that disagrees with the bytes on the wire) surfaces only
	// after the OK+length header has already been written, desyncing the
	// protocol and potentially crashing the server. Read it fully up front so
	// any error is handled cleanly before we respond, and the reported length
	// always matches the payload. Mirrors the PUT-side buffering from v0.1.1.
	defer out.Body.Close()
	buf, err := io.ReadAll(out.Body)
	if err != nil {
		return nil, 0, false, fmt.Errorf("failed to read get body: %w", err)
	}

	return io.NopCloser(bytes.NewReader(buf)), int64(len(buf)), true, nil
}

func (c *s3Client) put(key []byte, value io.Reader, size int64, overwrite bool) (bool, error) {
	objKey := c.objectKey(key)
	c.logger.logf("PUT s3://%s/%s (%d bytes, overwrite=%v)", c.bucket, objKey, size, overwrite)

	// Buffer the body: the CRSH socket stream is not seekable, but the AWS SDK
	// needs to seek it to compute the SigV4 payload hash over plain HTTP.
	buf, err := io.ReadAll(value)
	if err != nil {
		return false, fmt.Errorf("failed to buffer put body: %w", err)
	}

	input := &s3.PutObjectInput{
		Bucket:        aws.String(c.bucket),
		Key:           aws.String(objKey),
		Body:          bytes.NewReader(buf),
		ContentLength: aws.Int64(size),
	}
	if !overwrite {
		// Conditional create: fail if the object already exists. Supported by
		// AWS S3 (2024+) and by MinIO/Garage.
		input.IfNoneMatch = aws.String("*")
	}

	ctx, cancel := context.WithTimeout(context.Background(), s3OpTimeout)
	defer cancel()

	t0 := time.Now()
	_, err = c.client.PutObject(ctx, input)
	c.logger.logf("PUT s3://%s/%s: %s (%v)", c.bucket, objKey, s3Result(err), time.Since(t0))
	if err != nil {
		if !overwrite && isPreconditionFailed(err) {
			// The object already exists; treat as "not stored", not an error.
			return false, nil
		}
		return false, err
	}
	return true, nil
}

func (c *s3Client) remove(key []byte) (bool, error) {
	objKey := c.objectKey(key)
	c.logger.logf("DELETE s3://%s/%s", c.bucket, objKey)

	// S3 DeleteObject is idempotent and does not report whether the object
	// existed, so probe first to return an accurate NOOP vs OK to ccache.
	existed, err := c.exists(key)
	if err != nil {
		return false, err
	}

	delCtx, delCancel := context.WithTimeout(context.Background(), s3OpTimeout)
	defer delCancel()

	t0 := time.Now()
	_, err = c.client.DeleteObject(delCtx, &s3.DeleteObjectInput{
		Bucket: aws.String(c.bucket),
		Key:    aws.String(objKey),
	})
	c.logger.logf("DELETE s3://%s/%s: %s (%v)", c.bucket, objKey, s3Result(err), time.Since(t0))
	if err != nil {
		return false, err
	}
	return existed, nil
}

// isNotFound reports whether an S3 error means the object/key is absent.
func isNotFound(err error) bool {
	var nsk *types.NoSuchKey
	if errors.As(err, &nsk) {
		return true
	}
	var nf *types.NotFound
	if errors.As(err, &nf) {
		return true
	}
	// HeadObject returns a generic API error with code "NotFound" or a 404.
	return hasAPIErrorCode(err, "NotFound", "NoSuchKey") || hasHTTPStatus(err, 404)
}

// isPreconditionFailed reports whether a conditional PutObject failed because
// the object already existed (HTTP 412).
func isPreconditionFailed(err error) bool {
	return hasAPIErrorCode(err, "PreconditionFailed") || hasHTTPStatus(err, 412)
}

func hasAPIErrorCode(err error, codes ...string) bool {
	var apiErr smithy.APIError
	if !errors.As(err, &apiErr) {
		return false
	}
	for _, code := range codes {
		if strings.EqualFold(apiErr.ErrorCode(), code) {
			return true
		}
	}
	return false
}

func hasHTTPStatus(err error, status int) bool {
	var respErr interface{ HTTPStatusCode() int }
	if errors.As(err, &respErr) {
		return respErr.HTTPStatusCode() == status
	}
	return false
}

// s3Result returns "ok" for nil errors and the error string otherwise.
// Used to produce a single log line after each S3 call.
func s3Result(err error) string {
	if err == nil {
		return "ok"
	}
	return err.Error()
}

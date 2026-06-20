// SPDX-License-Identifier: MIT
// Copyright 2026 blozano-tt

package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"sync"
	"time"
)

const ipcBufferSize = 64 << 10

type ipcServer struct {
	config    *config
	logger    *logger
	storage   storage
	listener  net.Listener
	ctx       context.Context
	cancel    context.CancelFunc
	idleTimer *time.Timer
	timerMu   sync.Mutex
}

func newServer(cfg *config, logger *logger) (*ipcServer, error) {
	store, err := newS3Client(cfg, logger)
	if err != nil {
		return nil, fmt.Errorf("failed to create storage: %w", err)
	}

	ctx, cancel := context.WithCancel(context.Background())

	return &ipcServer{
		config:  cfg,
		logger:  logger,
		storage: store,
		ctx:     ctx,
		cancel:  cancel,
	}, nil
}

func (s *ipcServer) run() error {
	listener, err := s.createListener()
	if err != nil {
		return fmt.Errorf("failed to create listener: %w", err)
	}
	s.listener = listener
	defer s.listener.Close()

	s.logger.logf("Server listening on %s", s.config.IPCEndpoint)
	s.resetIdleTimer()
	go s.acceptLoop()

	<-s.ctx.Done() // wait for STOP or idle timeout
	s.logger.logf("Server shutting down")
	s.listener.Close()

	return nil
}

func (s *ipcServer) acceptLoop() {
	for {
		conn, err := s.listener.Accept()
		if err != nil {
			select {
			case <-s.ctx.Done():
				return
			default:
				s.logger.logf("Accept error: %v", err)
				continue
			}
		}

		s.logger.logf("Client connected")
		s.resetIdleTimer()

		go s.handleConnection(conn)
	}
}

func (s *ipcServer) handleConnection(conn net.Conn) {
	defer conn.Close()

	// Recover from any panic on this connection goroutine. Without this, a
	// single panic (e.g. an unexpected nil dereference deep in a handler or the
	// AWS SDK transport) would unwind past the goroutine and take the whole
	// helper process down, killing the server after one bad request. Contain it
	// to the offending connection instead.
	defer func() {
		if r := recover(); r != nil {
			s.logger.logf("Recovered from panic in connection handler: %v", r)
		}
	}()

	writer := bufio.NewWriterSize(conn, ipcBufferSize)

	if err := writeGreeting(writer); err != nil {
		s.logger.logf("Failed to send greeting: %v", err)
		return
	}
	if err := writer.Flush(); err != nil {
		s.logger.logf("Failed to send greeting: %v", err)
		return
	}

	reader := bufio.NewReaderSize(conn, ipcBufferSize)

	for {
		shouldStop, err := processRequest(reader, writer, s.storage, s.logger, s.config)
		if err == nil {
			err = writer.Flush()
		}
		if err != nil {
			if err == io.EOF {
				s.logger.logf("Client disconnected")
			} else {
				s.logger.logf("Request processing error: %v", err)
			}
			return
		}

		if shouldStop {
			s.logger.logf("Stop requested, shutting down")
			s.cancel()
			return
		}

		s.resetIdleTimer()
	}
}

// resetIdleTimer (re)arms the inactivity timer. With IdleTimeout == 0 the helper
// never auto-exits.
func (s *ipcServer) resetIdleTimer() {
	if s.config.IdleTimeout == 0 {
		return
	}

	s.timerMu.Lock()
	defer s.timerMu.Unlock()

	if s.idleTimer != nil {
		s.idleTimer.Stop()
	}

	s.idleTimer = time.AfterFunc(s.config.IdleTimeout, func() {
		s.logger.logf("Idle timeout reached, shutting down")
		s.cancel()
	})
}

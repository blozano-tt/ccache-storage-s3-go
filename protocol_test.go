// SPDX-License-Identifier: MIT
// Copyright 2026 blozano-tt

package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"sync"
	"testing"
)

// memStorage is an in-memory storage backend for exercising the protocol layer.
type memStorage struct {
	mu   sync.Mutex
	data map[string][]byte
}

func newMemStorage() *memStorage {
	return &memStorage{data: make(map[string][]byte)}
}

func (m *memStorage) exists(key []byte) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.data[string(key)]
	return ok, nil
}

func (m *memStorage) get(key []byte) (io.ReadCloser, int64, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.data[string(key)]
	if !ok {
		return nil, 0, false, nil
	}
	return io.NopCloser(bytes.NewReader(v)), int64(len(v)), true, nil
}

func (m *memStorage) put(key []byte, value io.Reader, _ int64, overwrite bool) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !overwrite {
		if _, ok := m.data[string(key)]; ok {
			return false, nil
		}
	}
	b, err := io.ReadAll(value)
	if err != nil {
		return false, err
	}
	m.data[string(key)] = b
	return true, nil
}

func (m *memStorage) remove(key []byte) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.data[string(key)]; !ok {
		return false, nil
	}
	delete(m.data, string(key))
	return true, nil
}

func putRequest(key, value []byte, overwrite bool) []byte {
	var b bytes.Buffer
	b.WriteByte(requestPut)
	b.WriteByte(byte(len(key)))
	b.Write(key)
	var flags byte
	if overwrite {
		flags = putFlagOverwrite
	}
	b.WriteByte(flags)
	var lenBuf [8]byte
	binary.NativeEndian.PutUint64(lenBuf[:], uint64(len(value)))
	b.Write(lenBuf[:])
	b.Write(value)
	return b.Bytes()
}

func keyRequest(reqType byte, key []byte) []byte {
	var b bytes.Buffer
	b.WriteByte(reqType)
	b.WriteByte(byte(len(key)))
	b.Write(key)
	return b.Bytes()
}

func run(t *testing.T, s storage, request []byte) (stop bool, resp []byte) {
	t.Helper()
	r := bytes.NewReader(request)
	var w bytes.Buffer
	logger := newLogger("")
	cfg := &config{}
	stop, err := processRequest(r, &w, s, logger, cfg)
	if err != nil && !errors.Is(err, io.EOF) {
		t.Fatalf("processRequest error: %v", err)
	}
	return stop, w.Bytes()
}

func TestGreeting(t *testing.T) {
	var w bytes.Buffer
	if err := writeGreeting(&w); err != nil {
		t.Fatal(err)
	}
	want := []byte{protocolVersion, 0x03, capGetPutRemove, capInfo, capExists}
	if !bytes.Equal(w.Bytes(), want) {
		t.Fatalf("greeting = %v, want %v", w.Bytes(), want)
	}
}

func TestPutThenGet(t *testing.T) {
	s := newMemStorage()
	key := []byte{0xab, 0xcd}
	value := []byte("hello s3")

	_, resp := run(t, s, putRequest(key, value, true))
	if len(resp) != 1 || resp[0] != responseOK {
		t.Fatalf("PUT resp = %v, want [OK]", resp)
	}

	_, resp = run(t, s, keyRequest(requestGet, key))
	if resp[0] != responseOK {
		t.Fatalf("GET status = %#x, want OK", resp[0])
	}
	gotLen := binary.NativeEndian.Uint64(resp[1:9])
	if gotLen != uint64(len(value)) {
		t.Fatalf("GET len = %d, want %d", gotLen, len(value))
	}
	if !bytes.Equal(resp[9:], value) {
		t.Fatalf("GET value = %q, want %q", resp[9:], value)
	}
}

func TestGetMissingIsNoop(t *testing.T) {
	s := newMemStorage()
	_, resp := run(t, s, keyRequest(requestGet, []byte{0x01}))
	if len(resp) != 1 || resp[0] != responseNoop {
		t.Fatalf("GET missing resp = %v, want [NOOP]", resp)
	}
}

func TestPutWithoutOverwriteIsNoopWhenExists(t *testing.T) {
	s := newMemStorage()
	key := []byte{0x11}

	_, resp := run(t, s, putRequest(key, []byte("first"), true))
	if resp[0] != responseOK {
		t.Fatalf("first PUT = %v, want OK", resp)
	}

	_, resp = run(t, s, putRequest(key, []byte("second"), false))
	if resp[0] != responseNoop {
		t.Fatalf("second PUT (no overwrite) = %v, want NOOP", resp)
	}

	_, resp = run(t, s, keyRequest(requestGet, key))
	if !bytes.Equal(resp[9:], []byte("first")) {
		t.Fatalf("value after no-overwrite PUT = %q, want %q", resp[9:], "first")
	}
}

func TestExists(t *testing.T) {
	s := newMemStorage()
	key := []byte{0x22}

	_, resp := run(t, s, keyRequest(requestExists, key))
	if resp[0] != responseOK || resp[1] != 0x00 {
		t.Fatalf("EXISTS (absent) = %v, want [OK, false]", resp)
	}

	run(t, s, putRequest(key, []byte("x"), true))

	_, resp = run(t, s, keyRequest(requestExists, key))
	if resp[0] != responseOK || resp[1] != 0x01 {
		t.Fatalf("EXISTS (present) = %v, want [OK, true]", resp)
	}
}

func TestRemove(t *testing.T) {
	s := newMemStorage()
	key := []byte{0x33}

	_, resp := run(t, s, keyRequest(requestRemove, key))
	if resp[0] != responseNoop {
		t.Fatalf("REMOVE (absent) = %v, want NOOP", resp)
	}

	run(t, s, putRequest(key, []byte("x"), true))

	_, resp = run(t, s, keyRequest(requestRemove, key))
	if resp[0] != responseOK {
		t.Fatalf("REMOVE (present) = %v, want OK", resp)
	}
}

func TestStop(t *testing.T) {
	s := newMemStorage()
	stop, resp := run(t, s, []byte{requestStop})
	if !stop {
		t.Fatal("STOP did not signal stop")
	}
	if len(resp) != 1 || resp[0] != responseOK {
		t.Fatalf("STOP resp = %v, want [OK]", resp)
	}
}

func TestInfo(t *testing.T) {
	r := bytes.NewReader([]byte{requestInfo})
	var w bytes.Buffer
	cfg := &config{Diagnostics: []string{"warning: test"}}
	if _, err := processRequest(r, &w, newMemStorage(), newLogger(""), cfg); err != nil {
		t.Fatal(err)
	}
	out := w.Bytes()
	idLen := int(out[0])
	identity := string(out[1 : 1+idLen])
	if identity != "ccache-storage-s3 "+version {
		t.Fatalf("INFO identity = %q", identity)
	}
	diagCount := int(out[1+idLen])
	if diagCount != 1 {
		t.Fatalf("INFO diag count = %d, want 1", diagCount)
	}
}

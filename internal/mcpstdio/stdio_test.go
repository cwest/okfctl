// Copyright 2026 Google LLC
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package mcpstdio

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
)

// pipeConn returns a connection over an in-memory stdin pipe, the writer that
// feeds it, and a buffer collecting everything written to stdout.
func pipeConn(t *testing.T) (*Conn, *io.PipeWriter, *syncBuffer) {
	t.Helper()
	pr, pw := io.Pipe()
	out := &syncBuffer{}
	c, err := (&Transport{In: pr, Out: out}).Connect(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c.(*Conn), pw, out
}

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) lines() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	sc := bufio.NewScanner(bytes.NewReader(s.b.Bytes()))
	for sc.Scan() {
		out = append(out, sc.Text())
	}
	return out
}

type wireError struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Error   struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func decodeErr(t *testing.T, line string) wireError {
	t.Helper()
	var w wireError
	if err := json.Unmarshal([]byte(line), &w); err != nil {
		t.Fatalf("stdout line is not JSON: %q: %v", line, err)
	}
	return w
}

func readWithin(t *testing.T, c *Conn) (jsonrpc.Message, error) {
	t.Helper()
	type res struct {
		m   jsonrpc.Message
		err error
	}
	ch := make(chan res, 1)
	go func() {
		m, err := c.Read(context.Background())
		ch <- res{m, err}
	}()
	select {
	case r := <-ch:
		return r.m, r.err
	case <-time.After(5 * time.Second):
		t.Fatal("Read did not return within 5s")
		return nil, nil
	}
}

// JSON-RPC 2.0 §5.1: a line that is not JSON at all is a parse error, -32700,
// with a null id. The connection answers it on stdout and keeps reading: the
// next valid request still comes through Read.
func TestConn_UnparseableLineIsParseErrorAndKeepsServing(t *testing.T) {
	c, in, out := pipeConn(t)
	go func() {
		_, _ = io.WriteString(in, "garbage\n")
		_, _ = io.WriteString(in, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`+"\n")
	}()
	msg, err := readWithin(t, c)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	req, ok := msg.(*jsonrpc.Request)
	if !ok || req.Method != "tools/list" {
		t.Fatalf("Read = %#v, want the tools/list request after the bad line", msg)
	}
	lines := out.lines()
	if len(lines) != 1 {
		t.Fatalf("stdout = %q, want exactly one error response", lines)
	}
	w := decodeErr(t, lines[0])
	if w.JSONRPC != "2.0" || string(w.ID) != "null" || w.Error.Code != jsonrpc.CodeParseError {
		t.Fatalf("got %s, want jsonrpc 2.0, id null, code -32700", lines[0])
	}
}

// JSON-RPC 2.0 §5.1: valid JSON that is not a Request object is -32600,
// Invalid Request, with a null id. A batch array gets the same answer: MCP
// removed batching in 2025-06-18 and okfctl serves no batches.
func TestConn_ValidJSONThatIsNotARequestIsInvalidRequest(t *testing.T) {
	for _, line := range []string{
		`{"foo":1}`,
		`{"jsonrpc":"1.0","id":1,"method":"tools/list"}`,
		`[{"jsonrpc":"2.0","id":1,"method":"tools/list"}]`,
		`[]`,
		`42`,
		`{"jsonrpc":"2.0","id":{},"method":"tools/list"}`,
	} {
		t.Run(line, func(t *testing.T) {
			c, in, out := pipeConn(t)
			go func() {
				_, _ = io.WriteString(in, line+"\n")
				_, _ = io.WriteString(in, `{"jsonrpc":"2.0","id":2,"method":"ping"}`+"\n")
			}()
			if _, err := readWithin(t, c); err != nil {
				t.Fatalf("Read: %v", err)
			}
			lines := out.lines()
			if len(lines) != 1 {
				t.Fatalf("stdout = %q, want one error response", lines)
			}
			w := decodeErr(t, lines[0])
			if string(w.ID) != "null" || w.Error.Code != jsonrpc.CodeInvalidRequest {
				t.Fatalf("got %s, want id null and code -32600", lines[0])
			}
		})
	}
}

// A message with an id and no method decodes as a response, but one carrying
// neither result nor error is not a valid Response object either, so it is
// -32600 rather than a silent drop.
func TestConn_ResponseWithoutResultOrErrorIsInvalidRequest(t *testing.T) {
	c, in, out := pipeConn(t)
	go func() {
		_, _ = io.WriteString(in, `{"jsonrpc":"2.0","id":99}`+"\n")
		_, _ = io.WriteString(in, `{"jsonrpc":"2.0","id":2,"method":"ping"}`+"\n")
	}()
	msg, err := readWithin(t, c)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if req, ok := msg.(*jsonrpc.Request); !ok || req.Method != "ping" {
		t.Fatalf("Read = %#v, want the ping after the bad line", msg)
	}
	lines := out.lines()
	if len(lines) != 1 || decodeErr(t, lines[0]).Error.Code != jsonrpc.CodeInvalidRequest {
		t.Fatalf("stdout = %q, want one -32600", lines)
	}
}

// Negative control: a well-formed response (a client answering a server
// request) passes through to the SDK unanswered.
func TestConn_WellFormedResponsePassesThrough(t *testing.T) {
	c, in, out := pipeConn(t)
	go func() {
		_, _ = io.WriteString(in, `{"jsonrpc":"2.0","id":5,"result":{}}`+"\n")
	}()
	msg, err := readWithin(t, c)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := msg.(*jsonrpc.Response); !ok {
		t.Fatalf("Read = %#v, want the response", msg)
	}
	if lines := out.lines(); len(lines) != 0 {
		t.Fatalf("stdout = %q, want nothing", lines)
	}
}

// Negative control: blank lines are framing noise, not requests, so they get
// no response at all.
func TestConn_BlankLinesAreIgnored(t *testing.T) {
	c, in, out := pipeConn(t)
	go func() {
		_, _ = io.WriteString(in, "\n  \r\n"+`{"jsonrpc":"2.0","id":1,"method":"ping"}`+"\n")
	}()
	if _, err := readWithin(t, c); err != nil {
		t.Fatalf("Read: %v", err)
	}
	if lines := out.lines(); len(lines) != 0 {
		t.Fatalf("stdout = %q, want nothing for blank lines", lines)
	}
}

// EOF on stdin is held until every call already read has had its response
// written, so `printf '<request>\n' | okfctl mcp serve` prints the response.
func TestConn_EOFWaitsForPendingResponses(t *testing.T) {
	c, in, out := pipeConn(t)
	go func() {
		_, _ = io.WriteString(in, `{"jsonrpc":"2.0","id":7,"method":"tools/list"}`+"\n")
		_ = in.Close()
	}()
	msg, err := readWithin(t, c)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	req := msg.(*jsonrpc.Request)

	eof := make(chan error, 1)
	go func() {
		_, err := c.Read(context.Background())
		eof <- err
	}()
	select {
	case err := <-eof:
		t.Fatalf("Read returned %v before the pending response was written", err)
	case <-time.After(100 * time.Millisecond):
	}

	resp := &jsonrpc.Response{ID: req.ID, Result: json.RawMessage(`{}`)}
	if err := c.Write(context.Background(), resp); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-eof:
		if !errors.Is(err, io.EOF) {
			t.Fatalf("Read after drain = %v, want io.EOF", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Read did not report EOF after the last response was written")
	}
	if lines := out.lines(); len(lines) != 1 || !strings.Contains(lines[0], `"id":7`) {
		t.Fatalf("stdout = %q, want the one response for id 7", lines)
	}
}

// Negative control: notifications get no response, so they never hold EOF.
func TestConn_NotificationsDoNotHoldEOF(t *testing.T) {
	c, in, _ := pipeConn(t)
	go func() {
		_, _ = io.WriteString(in, `{"jsonrpc":"2.0","method":"notifications/initialized"}`+"\n")
		_ = in.Close()
	}()
	if _, err := readWithin(t, c); err != nil {
		t.Fatal(err)
	}
	if _, err := readWithin(t, c); !errors.Is(err, io.EOF) {
		t.Fatalf("Read = %v, want io.EOF with nothing pending", err)
	}
}

// A call that reuses the id of a call still in flight is answered -32600 by
// the connection; passing it on would leave two calls owed one response.
func TestConn_DuplicatePendingIDIsInvalidRequest(t *testing.T) {
	c, in, out := pipeConn(t)
	go func() {
		_, _ = io.WriteString(in, `{"jsonrpc":"2.0","id":1,"method":"ping"}`+"\n")
		_, _ = io.WriteString(in, `{"jsonrpc":"2.0","id":1,"method":"ping"}`+"\n")
		_, _ = io.WriteString(in, `{"jsonrpc":"2.0","id":2,"method":"ping"}`+"\n")
	}()
	first, _ := readWithin(t, c)
	second, _ := readWithin(t, c)
	if first.(*jsonrpc.Request).ID.Raw() != int64(1) || second.(*jsonrpc.Request).ID.Raw() != int64(2) {
		t.Fatalf("Read gave ids %v then %v, want 1 then 2", first.(*jsonrpc.Request).ID.Raw(), second.(*jsonrpc.Request).ID.Raw())
	}
	lines := out.lines()
	if len(lines) != 1 || decodeErr(t, lines[0]).Error.Code != jsonrpc.CodeInvalidRequest {
		t.Fatalf("stdout = %q, want one -32600 for the duplicate", lines)
	}
}

// Close unblocks a Read waiting on stdin, as mcp.Connection requires.
func TestConn_CloseUnblocksRead(t *testing.T) {
	c, _, _ := pipeConn(t)
	done := make(chan error, 1)
	go func() {
		_, err := c.Read(context.Background())
		done <- err
	}()
	time.Sleep(20 * time.Millisecond)
	_ = c.Close()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("Read returned no error after Close")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Close did not unblock Read")
	}
}

// Every write is one line: the encoded message and a newline, nothing else.
func TestConn_WriteIsOneLine(t *testing.T) {
	c, _, out := pipeConn(t)
	id, _ := jsonrpc.MakeID(float64(3))
	if err := c.Write(context.Background(), &jsonrpc.Response{ID: id, Result: json.RawMessage("{\n  \"a\": 1\n}")}); err != nil {
		t.Fatal(err)
	}
	lines := out.lines()
	if len(lines) != 1 {
		t.Fatalf("stdout = %q, want one line", lines)
	}
	var v map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &v); err != nil {
		t.Fatalf("line is not JSON: %v", err)
	}
}

// blockingWriter holds every Write until release is closed, standing in for
// a stdout whose reader is slow to drain the pipe.
type blockingWriter struct {
	started chan struct{}
	release chan struct{}
	once    sync.Once
	buf     syncBuffer
}

func (b *blockingWriter) Write(p []byte) (int, error) {
	b.once.Do(func() { close(b.started) })
	<-b.release
	return b.buf.Write(p)
}

// EOF is held until the last response has reached stdout, not merely until
// Write has begun: with a writer that blocks, Read must not report EOF (and
// let mcp serve exit) while the response bytes are still in flight.
func TestConn_EOFWaitsForBlockedResponseWrite(t *testing.T) {
	pr, pw := io.Pipe()
	out := &blockingWriter{started: make(chan struct{}), release: make(chan struct{})}
	conn, err := (&Transport{In: pr, Out: out}).Connect(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	c := conn.(*Conn)
	t.Cleanup(func() { _ = c.Close() })
	go func() {
		_, _ = io.WriteString(pw, `{"jsonrpc":"2.0","id":7,"method":"tools/list"}`+"\n")
		_ = pw.Close()
	}()
	msg, err := readWithin(t, c)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	req := msg.(*jsonrpc.Request)

	written := make(chan error, 1)
	go func() {
		written <- c.Write(context.Background(), &jsonrpc.Response{ID: req.ID, Result: json.RawMessage(`{}`)})
	}()
	<-out.started

	eof := make(chan error, 1)
	go func() {
		_, err := c.Read(context.Background())
		eof <- err
	}()
	select {
	case err := <-eof:
		t.Fatalf("Read returned %v while the response write was still blocked (%d lines on stdout)", err, len(out.buf.lines()))
	case <-time.After(100 * time.Millisecond):
	}

	close(out.release)
	if err := <-written; err != nil {
		t.Fatalf("Write: %v", err)
	}
	select {
	case err := <-eof:
		if !errors.Is(err, io.EOF) {
			t.Fatalf("Read after drain = %v, want io.EOF", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Read did not report EOF after the response was written")
	}
	if lines := out.buf.lines(); len(lines) != 1 || !strings.Contains(lines[0], `"id":7`) {
		t.Fatalf("stdout = %q, want the one response for id 7", lines)
	}
}

// A response whose Write is abandoned because its context is done still
// retires its call: otherwise the call stays pending forever and EOF on stdin
// never ends the session.
func TestConn_CancelledWriteRetiresCall(t *testing.T) {
	c, in, out := pipeConn(t)
	go func() {
		_, _ = io.WriteString(in, `{"jsonrpc":"2.0","id":8,"method":"tools/list"}`+"\n")
		_ = in.Close()
	}()
	msg, err := readWithin(t, c)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	req := msg.(*jsonrpc.Request)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := c.Write(ctx, &jsonrpc.Response{ID: req.ID, Result: json.RawMessage(`{}`)}); !errors.Is(err, context.Canceled) {
		t.Fatalf("Write with a cancelled context = %v, want context.Canceled", err)
	}
	if _, err := readWithin(t, c); !errors.Is(err, io.EOF) {
		t.Fatalf("Read = %v, want io.EOF once the abandoned call is retired", err)
	}
	if lines := out.lines(); len(lines) != 0 {
		t.Fatalf("stdout = %q, want nothing for the abandoned write", lines)
	}
}

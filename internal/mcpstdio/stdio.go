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

// Package mcpstdio is the line-framed stdio transport okfctl mcp serve runs
// on. ADR 0009 decision 3 calls for it: the SDK's own StdioTransport ends the
// server on the first line that isn't JSON-RPC 2.0, and loses the reply to a
// request whose stdin closes right behind it. This transport answers a bad
// line with a JSON-RPC error and keeps reading, and holds EOF until every call
// it has read has had its response written.
package mcpstdio

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// MaxLineLength bounds one inbound line, the same 16 MiB default the SDK's
// stdio transport uses. A longer line is answered as a parse error and
// skipped.
const MaxLineLength = mcp.DefaultMaxLineLength

// Transport connects an MCP server to newline-delimited JSON-RPC on In and
// Out. Out receives protocol messages only.
type Transport struct {
	In  io.Reader
	Out io.Writer
}

// Connect implements mcp.Transport. It starts reading In at once.
func (t *Transport) Connect(context.Context) (mcp.Connection, error) {
	c := &Conn{
		out:      t.Out,
		in:       t.In,
		incoming: make(chan jsonrpc.Message),
		eof:      make(chan error, 1),
		closed:   make(chan struct{}),
		pending:  map[jsonrpc.ID]bool{},
		dropped:  map[jsonrpc.ID]bool{},
	}
	c.drained = sync.NewCond(&c.mu)
	go c.readLoop()
	return c, nil
}

// Conn is one stdio connection. It implements mcp.Connection.
type Conn struct {
	in  io.Reader
	out io.Writer

	writeMu sync.Mutex // one line at a time on Out

	mu      sync.Mutex
	drained *sync.Cond
	pending map[jsonrpc.ID]bool // calls read and not yet answered
	dropped map[jsonrpc.ID]bool // calls the peer cancelled: answer nothing
	done    bool                // closed

	incoming chan jsonrpc.Message
	eof      chan error // the read loop's terminal error, once
	closed   chan struct{}
	once     sync.Once
}

// SessionID implements mcp.Connection; a stdio connection has no session ID.
func (c *Conn) SessionID() string { return "" }

// Read returns the next request or response from In. At end of input it
// waits until every call already read has its response written, then returns
// io.EOF, so a reply is never lost to a closing stdin.
func (c *Conn) Read(ctx context.Context) (jsonrpc.Message, error) {
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-c.closed:
		return nil, io.EOF
	case m := <-c.incoming:
		return m, nil
	case err := <-c.eof:
		c.eof <- err // every later Read sees it too
		c.waitDrained()
		return nil, err
	}
}

// waitDrained blocks until no call is waiting for its response, or the
// connection closes.
func (c *Conn) waitDrained() {
	c.mu.Lock()
	defer c.mu.Unlock()
	for len(c.pending) > 0 && !c.done {
		c.drained.Wait()
	}
}

// Write sends one message as one line. A response retires its call once Write
// returns, after its line has reached Out or the write has failed, so EOF is
// never reported while the reply is still in flight. The response to a call
// the peer cancelled is not sent (the cancellation sections of every MCP
// revision say the receiver sends none).
func (c *Conn) Write(ctx context.Context, msg jsonrpc.Message) error {
	if resp, ok := msg.(*jsonrpc.Response); ok {
		defer c.retire(resp.ID)
		c.mu.Lock()
		drop := c.dropped[resp.ID]
		delete(c.dropped, resp.ID)
		c.mu.Unlock()
		if drop {
			return nil
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	data, err := jsonrpc.EncodeMessage(msg)
	if err != nil {
		return fmt.Errorf("encoding message: %w", err)
	}
	return c.writeLine(data)
}

// retire marks the call with this ID answered and wakes a Read waiting to
// report EOF once none is left.
func (c *Conn) retire(id jsonrpc.ID) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.pending, id)
	delete(c.dropped, id) // a cancel that arrived while the line was in flight
	if len(c.pending) == 0 {
		c.drained.Broadcast()
	}
}

// DropResponse implements the SDK's response dropper: the peer cancelled the
// call with this ID, so Write discards its response.
func (c *Conn) DropResponse(id jsonrpc.ID) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.pending[id] {
		c.dropped[id] = true
	}
}

// Close stops the connection and unblocks Read.
func (c *Conn) Close() error {
	var err error
	c.once.Do(func() {
		c.mu.Lock()
		c.done = true
		c.drained.Broadcast()
		c.mu.Unlock()
		close(c.closed)
		if rc, ok := c.in.(io.Closer); ok {
			err = rc.Close()
		}
	})
	return err
}

func (c *Conn) writeLine(data []byte) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	_, err := c.out.Write(append(data, '\n'))
	return err
}

// readLoop reads In line by line until it ends, answering lines that are not
// JSON-RPC requests itself and handing the rest to Read.
func (c *Conn) readLoop() {
	r := bufio.NewReaderSize(c.in, 64*1024)
	for {
		line, tooLong, err := readLine(r, MaxLineLength)
		if len(line) > 0 || tooLong {
			if m, ok := c.accept(line, tooLong); ok {
				select {
				case c.incoming <- m:
				case <-c.closed:
					return
				}
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				err = io.EOF
			}
			c.eof <- err
			return
		}
	}
}

// accept classifies one line. It returns the message for Read, or answers the
// line itself and returns ok=false.
func (c *Conn) accept(line []byte, tooLong bool) (jsonrpc.Message, bool) {
	line = bytes.TrimSpace(line)
	if len(line) == 0 && !tooLong {
		return nil, false // blank lines are framing, not requests
	}
	// JSON-RPC 2.0 section 5.1: invalid JSON is -32700 Parse error; JSON that
	// is not a Request object is -32600 Invalid Request. Both carry a null id.
	if tooLong {
		c.replyError(jsonrpc.CodeParseError, fmt.Sprintf("Parse error: line longer than %d bytes", MaxLineLength))
		return nil, false
	}
	if !json.Valid(line) {
		c.replyError(jsonrpc.CodeParseError, "Parse error: the line is not valid JSON")
		return nil, false
	}
	if line[0] == '[' {
		// MCP dropped JSON-RPC batching in revision 2025-06-18.
		c.replyError(jsonrpc.CodeInvalidRequest, "Invalid Request: batches are not supported")
		return nil, false
	}
	msg, err := jsonrpc.DecodeMessage(line)
	if err != nil {
		c.replyError(jsonrpc.CodeInvalidRequest, "Invalid Request: "+err.Error())
		return nil, false
	}
	if resp, ok := msg.(*jsonrpc.Response); ok && resp.Result == nil && resp.Error == nil {
		// JSON-RPC 2.0 section 5: a Response carries result or error. With
		// neither it is no valid object at all, and the SDK would drop it
		// without a word.
		c.replyError(jsonrpc.CodeInvalidRequest, "Invalid Request: no method, result, or error member")
		return nil, false
	}
	if req, ok := msg.(*jsonrpc.Request); ok && req.IsCall() {
		c.mu.Lock()
		dup := c.pending[req.ID]
		if !dup {
			c.pending[req.ID] = true
		}
		c.mu.Unlock()
		if dup {
			c.replyError(jsonrpc.CodeInvalidRequest, fmt.Sprintf("Invalid Request: id %v is already in use by a call in progress", req.ID.Raw()))
			return nil, false
		}
	}
	return msg, true
}

// replyError writes a JSON-RPC error response with a null id: the request
// it answers has no id the server could read.
func (c *Conn) replyError(code int, message string) {
	data, err := json.Marshal(struct {
		JSONRPC string `json:"jsonrpc"`
		ID      any    `json:"id"`
		Error   struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}{
		JSONRPC: "2.0",
		Error: struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		}{code, message},
	})
	if err != nil {
		return
	}
	_ = c.writeLine(data)
}

// readLine returns the next line without its newline. A line longer than
// limit is consumed and reported with tooLong set and no bytes. err is the
// reader's error, returned with the last line when input ends without a
// trailing newline.
func readLine(r *bufio.Reader, limit int) (line []byte, tooLong bool, err error) {
	for {
		chunk, rerr := r.ReadSlice('\n')
		if !tooLong {
			if len(line)+len(chunk) > limit+1 {
				tooLong, line = true, nil
			} else {
				line = append(line, chunk...)
			}
		}
		if errors.Is(rerr, bufio.ErrBufferFull) {
			continue
		}
		if !tooLong {
			line = bytes.TrimSuffix(line, []byte("\n"))
		}
		return line, tooLong, rerr
	}
}

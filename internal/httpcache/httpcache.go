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

// Package httpcache serves response bodies that are computed once: each Asset
// holds its identity bytes and a gzip copy made at construction, with a strong
// ETag (a SHA-256 content hash) for each. A request picks gzip when its
// Accept-Encoding allows it, gets a 304 when its If-None-Match names the
// representation it would receive, and otherwise gets the stored bytes with
// no work beyond the write. It uses only the standard library.
package httpcache

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"strconv"
	"strings"
)

// NoCache is the Cache-Control value for every route serve has: the client
// revalidates on each use, which with an ETag is a cheap 304. serve has no
// fingerprinted asset URL, so no route may tell a client to keep its bytes
// without asking; a new page would never reach a browser holding the old one.
const NoCache = "no-cache"

// representation is one encoding of an Asset's content.
type representation struct {
	body []byte
	etag string
}

// Asset is a precomputed response: content type, cache policy, and the
// identity and (when smaller) gzip representations with their ETags. An Asset
// is immutable after New, so one may serve any number of concurrent requests.
type Asset struct {
	contentType  string
	cacheControl string
	identity     representation
	gzip         *representation
}

// New builds an Asset from body. It gzips body once, at the best compression
// level, and keeps the gzip copy only when it is smaller.
func New(contentType, cacheControl string, body []byte) *Asset {
	a := &Asset{
		contentType:  contentType,
		cacheControl: cacheControl,
		identity:     representation{body: body, etag: etagOf(body, "")},
	}
	if gz := gzipBytes(body); len(gz) < len(body) {
		a.gzip = &representation{body: gz, etag: etagOf(body, "-gz")}
	}
	return a
}

// ETag returns the identity representation's strong ETag.
func (a *Asset) ETag() string { return a.identity.etag }

// Size returns the identity body's length in bytes.
func (a *Asset) Size() int { return len(a.identity.body) }

// GzipSize returns the gzip body's length, or the identity length when gzip
// would not be smaller and so is never sent.
func (a *Asset) GzipSize() int {
	if a.gzip == nil {
		return len(a.identity.body)
	}
	return len(a.gzip.body)
}

// Body returns the identity bytes. Callers must not modify them.
func (a *Asset) Body() []byte { return a.identity.body }

// ServeHTTP answers GET and HEAD with the representation the request accepts.
func (a *Asset) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	rep := &a.identity
	gz := a.gzip != nil && acceptsGzip(r.Header.Get("Accept-Encoding"))
	if gz {
		rep = a.gzip
	}
	h := w.Header()
	h.Set("Content-Type", a.contentType)
	h.Set("Cache-Control", a.cacheControl)
	h.Set("Vary", "Accept-Encoding")
	h.Set("ETag", rep.etag)
	if noneMatch(r.Header.Get("If-None-Match"), rep.etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	if gz {
		h.Set("Content-Encoding", "gzip")
	}
	h.Set("Content-Length", strconv.Itoa(len(rep.body)))
	w.WriteHeader(http.StatusOK)
	if r.Method == http.MethodHead {
		return
	}
	// A write error means the client hung up; headers are sent, nothing to do.
	_, _ = w.Write(rep.body)
}

// Write serves body built for this one request with the same validators and
// encoding choice an Asset gives, for routes whose answer depends on the query.
func Write(w http.ResponseWriter, r *http.Request, contentType, cacheControl string, body []byte) {
	New(contentType, cacheControl, body).ServeHTTP(w, r)
}

// etagOf is a strong ETag: the URL-safe base64 of the first 16 bytes of the
// body's SHA-256, with a suffix naming the encoding, so the gzip and identity
// representations never share a tag (RFC 9110 §8.8.3).
func etagOf(body []byte, suffix string) string {
	sum := sha256.Sum256(body)
	return `"` + base64.RawURLEncoding.EncodeToString(sum[:16]) + suffix + `"`
}

func gzipBytes(body []byte) []byte {
	var buf bytes.Buffer
	// BestCompression is a valid level, so NewWriterLevel cannot fail, and a
	// bytes.Buffer write never fails.
	zw, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	_, _ = zw.Write(body)
	_ = zw.Close()
	return buf.Bytes()
}

// acceptsGzip reports whether an Accept-Encoding value allows gzip (RFC 9110
// §12.5.3): gzip or x-gzip listed with a non-zero q, or * with a non-zero q
// when gzip is not listed at all.
func acceptsGzip(header string) bool {
	gzipQ, starQ := -1.0, -1.0
	for _, part := range strings.Split(header, ",") {
		name, params, _ := strings.Cut(part, ";")
		name = strings.ToLower(strings.TrimSpace(name))
		q := 1.0
		for _, p := range strings.Split(params, ";") {
			k, v, ok := strings.Cut(p, "=")
			if ok && strings.EqualFold(strings.TrimSpace(k), "q") {
				if f, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil {
					q = f
				}
			}
		}
		switch name {
		case "gzip", "x-gzip":
			gzipQ = q
		case "*":
			starQ = q
		}
	}
	if gzipQ >= 0 {
		return gzipQ > 0
	}
	return starQ > 0
}

// noneMatch reports whether an If-None-Match value matches etag. RFC 9110
// §13.1.2 uses the weak comparison here, so W/"x" matches "x".
func noneMatch(header, etag string) bool {
	if header == "" {
		return false
	}
	for _, t := range strings.Split(header, ",") {
		t = strings.TrimSpace(t)
		if t == "*" || strings.TrimPrefix(t, "W/") == etag {
			return true
		}
	}
	return false
}

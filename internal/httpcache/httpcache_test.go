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

package httpcache

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

var body = []byte(strings.Repeat(`{"path":"wine/tannin.md","title":"Tannin"},`, 200))

func get(t *testing.T, h http.Handler, method string, hdr map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, "/x", nil)
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func gunzip(t *testing.T, b []byte) []byte {
	t.Helper()
	zr, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		t.Fatalf("gzip reader: %v", err)
	}
	out, err := io.ReadAll(zr)
	if err != nil {
		t.Fatalf("gunzip: %v", err)
	}
	return out
}

// Positive control: a client that accepts gzip gets the precompressed body,
// which decompresses to the identity bytes.
func TestAsset_GzipWhenAccepted(t *testing.T) {
	a := New("application/json", NoCache, body)
	rec := get(t, a, http.MethodGet, map[string]string{"Accept-Encoding": "br, gzip;q=0.8"})
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
	if got := rec.Header().Get("Content-Encoding"); got != "gzip" {
		t.Fatalf("Content-Encoding = %q, want gzip", got)
	}
	if got := gunzip(t, rec.Body.Bytes()); !bytes.Equal(got, body) {
		t.Fatal("gzip body does not decompress to the identity body")
	}
	if rec.Body.Len() >= len(body) {
		t.Fatalf("gzip body %d not smaller than identity %d", rec.Body.Len(), len(body))
	}
	if got := rec.Header().Get("Vary"); got != "Accept-Encoding" {
		t.Errorf("Vary = %q", got)
	}
}

// Negative control: no Accept-Encoding, or gzip refused with q=0, means
// identity bytes and no Content-Encoding.
func TestAsset_IdentityWithoutGzip(t *testing.T) {
	a := New("application/json", NoCache, body)
	for _, ae := range []string{"", "identity", "br", "gzip;q=0", "gzip; q=0.000"} {
		rec := get(t, a, http.MethodGet, map[string]string{"Accept-Encoding": ae})
		if got := rec.Header().Get("Content-Encoding"); got != "" {
			t.Errorf("AE %q: Content-Encoding = %q, want none", ae, got)
		}
		if !bytes.Equal(rec.Body.Bytes(), body) {
			t.Errorf("AE %q: body is not the identity bytes", ae)
		}
		if got := rec.Header().Get("Vary"); got != "Accept-Encoding" {
			t.Errorf("AE %q: Vary = %q", ae, got)
		}
	}
}

func TestAsset_ETagAnd304(t *testing.T) {
	a := New("application/json", NoCache, body)
	rec := get(t, a, http.MethodGet, nil)
	etag := rec.Header().Get("ETag")
	if !strings.HasPrefix(etag, `"`) || !strings.HasSuffix(etag, `"`) || len(etag) < 10 {
		t.Fatalf("ETag %q is not a strong quoted tag", etag)
	}
	if got := rec.Header().Get("Cache-Control"); got != NoCache {
		t.Errorf("Cache-Control = %q", got)
	}
	// Positive control: the matching tag is a 304 with no body.
	rec = get(t, a, http.MethodGet, map[string]string{"If-None-Match": etag})
	if rec.Code != http.StatusNotModified {
		t.Fatalf("matching If-None-Match = %d, want 304", rec.Code)
	}
	if rec.Body.Len() != 0 {
		t.Errorf("304 carried a body")
	}
	if rec.Header().Get("ETag") != etag {
		t.Errorf("304 must repeat the ETag")
	}
	// A list, and the weak form of the same tag, also match (RFC 9110 §13.1.2
	// uses the weak comparison for If-None-Match).
	for _, inm := range []string{`"nope", ` + etag, "W/" + etag, "*"} {
		if rec := get(t, a, http.MethodGet, map[string]string{"If-None-Match": inm}); rec.Code != http.StatusNotModified {
			t.Errorf("If-None-Match %q = %d, want 304", inm, rec.Code)
		}
	}
	// Negative control: a stale tag is a full 200.
	rec = get(t, a, http.MethodGet, map[string]string{"If-None-Match": `"stale"`})
	if rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), body) {
		t.Fatalf("stale If-None-Match = %d, want 200 with the body", rec.Code)
	}
}

// The gzip and identity representations carry different strong tags, and a
// tag only revalidates the representation it names.
func TestAsset_ETagPerRepresentation(t *testing.T) {
	a := New("application/json", NoCache, body)
	plain := get(t, a, http.MethodGet, nil).Header().Get("ETag")
	gz := get(t, a, http.MethodGet, map[string]string{"Accept-Encoding": "gzip"}).Header().Get("ETag")
	if plain == gz {
		t.Fatalf("gzip and identity share ETag %q", plain)
	}
	if rec := get(t, a, http.MethodGet, map[string]string{"Accept-Encoding": "gzip", "If-None-Match": gz}); rec.Code != http.StatusNotModified {
		t.Errorf("gzip tag on gzip request = %d, want 304", rec.Code)
	}
	if rec := get(t, a, http.MethodGet, map[string]string{"If-None-Match": gz}); rec.Code != http.StatusOK {
		t.Errorf("gzip tag on identity request = %d, want 200", rec.Code)
	}
}

// Same bytes, same tag: the tag is a content hash, so it is stable across
// builds and changes only when the content does.
func TestAsset_ETagIsContentHash(t *testing.T) {
	a := New("text/plain", NoCache, []byte("one"))
	b := New("text/plain", NoCache, []byte("one"))
	c := New("text/plain", NoCache, []byte("two"))
	if a.ETag() != b.ETag() {
		t.Error("same content, different tags")
	}
	if a.ETag() == c.ETag() {
		t.Error("different content, same tag")
	}
}

// A body gzip can't shrink is served as identity even to a gzip client.
func TestAsset_TinyBodyStaysIdentity(t *testing.T) {
	a := New("text/plain", NoCache, []byte("ok"))
	rec := get(t, a, http.MethodGet, map[string]string{"Accept-Encoding": "gzip"})
	if rec.Header().Get("Content-Encoding") != "" || rec.Body.String() != "ok" {
		t.Errorf("tiny body: CE=%q body=%q", rec.Header().Get("Content-Encoding"), rec.Body.String())
	}
}

func TestAsset_HeadAndMethods(t *testing.T) {
	const longLived = "public, max-age=31536000, immutable"
	a := New("application/json", longLived, body)
	rec := get(t, a, http.MethodHead, map[string]string{"Accept-Encoding": "gzip"})
	if rec.Code != http.StatusOK || rec.Body.Len() != 0 {
		t.Fatalf("HEAD = %d with %d body bytes", rec.Code, rec.Body.Len())
	}
	if rec.Header().Get("Content-Length") == "" || rec.Header().Get("Cache-Control") != longLived {
		t.Errorf("HEAD headers: %v", rec.Header())
	}
	rec = get(t, a, http.MethodPost, nil)
	if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != "GET, HEAD" {
		t.Errorf("POST = %d Allow=%q", rec.Code, rec.Header().Get("Allow"))
	}
}

func TestAcceptsGzip(t *testing.T) {
	cases := map[string]bool{
		"":                 false,
		"gzip":             true,
		"GZIP":             true,
		"x-gzip":           true,
		"deflate, gzip":    true,
		"gzip;q=0":         false,
		"gzip;q=0.0":       false,
		"gzip;q=0.5":       true,
		"*":                true,
		"*;q=0":            false,
		"gzip;q=0, *":      false,
		"identity, *;q=1":  true,
		"br;q=1, deflate":  false,
		"gzipx":            false,
		"gzip ; q = 0.001": true,
	}
	for in, want := range cases {
		if got := acceptsGzip(in); got != want {
			t.Errorf("acceptsGzip(%q) = %v, want %v", in, got, want)
		}
	}
}

// Dynamic writes the same validators and gzip choice for a body built per
// request, so a search result revalidates like a precomputed route.
func TestWrite_DynamicBody(t *testing.T) {
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		Write(w, r, "application/json", NoCache, body)
	})
	rec := get(t, h, http.MethodGet, map[string]string{"Accept-Encoding": "gzip"})
	if rec.Header().Get("Content-Encoding") != "gzip" || !bytes.Equal(gunzip(t, rec.Body.Bytes()), body) {
		t.Fatal("dynamic gzip body wrong")
	}
	etag := rec.Header().Get("ETag")
	if rec := get(t, h, http.MethodGet, map[string]string{"Accept-Encoding": "gzip", "If-None-Match": etag}); rec.Code != http.StatusNotModified {
		t.Errorf("dynamic revalidation = %d, want 304", rec.Code)
	}
	if rec := get(t, h, http.MethodGet, map[string]string{"If-None-Match": `"stale"`}); rec.Code != http.StatusOK {
		t.Errorf("dynamic stale tag = %d, want 200", rec.Code)
	}
}

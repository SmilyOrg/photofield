package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"
)

// TestServeSafeContentType verifies that serveSafeContent derives the
// Content-Type from the file data (never the URL filename), restricts it
// to media types, and always sets nosniff. This covers the stored-XSS
// vector from GHSA-4x5f-j9xq-g43f: attacker-chosen filenames like
// payload.html must not produce an executable Content-Type.
func TestServeSafeContentType(t *testing.T) {
	cases := []struct {
		name string
		data []byte
		want string
	}{
		{"jpeg", append([]byte{0xFF, 0xD8, 0xFF}, bytes.Repeat([]byte{0x00}, 64)...), "image/jpeg"},
		{"png", append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte{0x00}, 64)...), "image/png"},
		// A valid ftyp box: size (multiple of 4) + "ftyp" + major brand "isom".
		{"mp4", []byte{0, 0, 0, 24, 'f', 't', 'y', 'p', 'i', 's', 'o', 'm', 0, 0, 2, 0, 'm', 'p', '4', '2', 'i', 's', 'o', 'm'}, "video/mp4"},
		{"webm", append([]byte("\x1a\x45\xdf\xa3"), bytes.Repeat([]byte{0x00}, 64)...), "video/webm"},
		{"ogg", append([]byte("OggS\x00"), bytes.Repeat([]byte{0x00}, 64)...), "application/ogg"},
		// Dangerous types must be downgraded, never declared as-is.
		{"html", []byte("<html><body><script>alert(1)</script></body></html>"), "application/octet-stream"},
		{"html doctype", []byte("<!DOCTYPE html>\n<h1>hi</h1>"), "application/octet-stream"},
		{"svg as xml", []byte("<?xml version=\"1.0\"?><svg onload=\"alert(1)\"></svg>"), "application/octet-stream"},
		{"xml", []byte("<?xml version=\"1.0\"?><foo/>"), "application/octet-stream"},
		{"javascript", []byte("alert(document.cookie)//\nvar x = 1;"), "application/octet-stream"},
		{"empty", nil, "application/octet-stream"},
		{"random bytes", bytes.Repeat([]byte{0x41, 0x42, 0x43}, 32), "application/octet-stream"}, // sniffs as text/plain, downgraded
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// A client-supplied filename that would map to text/html must
			// not influence the response type.
			r := httptest.NewRequest("GET", "/files/1/variants/M/payload.html", nil)
			w := httptest.NewRecorder()

			serveSafeContent(w, r, bytes.NewReader(tc.data), "", time.Time{})

			if got := w.Header().Get("Content-Type"); got != tc.want {
				t.Errorf("Content-Type = %q, want %q", got, tc.want)
			}
			if got := w.Header().Get("X-Content-Type-Options"); got != "nosniff" {
				t.Errorf("X-Content-Type-Options = %q, want nosniff", got)
			}
			// Body must be the full content: the sniffer consumed up to 512
			// bytes and must have rewound before ServeContent.
			if w.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200", w.Code)
			}
			if !bytes.Equal(w.Body.Bytes(), tc.data) {
				t.Errorf("body mismatch: got %d bytes, want %d", w.Body.Len(), len(tc.data))
			}
		})
	}
}

func TestMediaOnly(t *testing.T) {
	allowed := []string{"image/jpeg", "image/png", "image/svg+xml", "video/mp4", "audio/mpeg", "application/ogg"}
	denied := []string{
		"text/html", "text/html; charset=utf-8",
		"text/xml", // how SVG sniffs
		"application/xhtml+xml",
		"text/javascript", "application/javascript",
		"text/plain", "application/octet-stream",
	}
	for _, ct := range allowed {
		if !mediaOnly(ct) {
			t.Errorf("mediaOnly(%q) = false, want true", ct)
		}
	}
	for _, ct := range denied {
		if mediaOnly(ct) {
			t.Errorf("mediaOnly(%q) = true, want false", ct)
		}
	}
}

func TestServeStoredFile(t *testing.T) {
	dir := t.TempDir()
	p := dir + "/payload.html"
	if err := os.WriteFile(p, []byte("<html><script>alert(1)</script></html>"), 0o644); err != nil {
		t.Fatal(err)
	}

	r := httptest.NewRequest("GET", "/files/1", nil)
	w := httptest.NewRecorder()
	serveStoredFile(w, r, p)

	if got := w.Header().Get("Content-Type"); got != "application/octet-stream" {
		t.Errorf("Content-Type = %q, want application/octet-stream", got)
	}
	if got := w.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("X-Content-Type-Options = %q, want nosniff", got)
	}
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
}

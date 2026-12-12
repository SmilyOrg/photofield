package mcp

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"photofield/internal/collection"
)

func newTestServer(t *testing.T) *Server {
	t.Helper()
	collections := []collection.Collection{}
	srv, err := New(&collections, nil, ":0", "/api")
	if err != nil {
		t.Fatalf("mcp.New: %v", err)
	}
	return srv
}

func baseURLOf(srv *Server) string {
	return srv.baseURL.Load().(string)
}

// postMCP sends a minimal JSON-RPC POST to the handler with the given Host
// header. localAddr simulates the server-side local address the http server
// would attach via http.LocalAddrContextKey (nil means unknown, as when the
// handler is invoked without a real server). The SDK may reject the request
// (e.g. 403 for a non-local Host on a loopback listener), but the wrapped
// handler's base URL decision happens before the SDK sees the request,
// which is what we are testing.
func postMCP(t *testing.T, h http.Handler, host string, localAddr net.Addr) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if host != "" {
		req.Host = host
	}
	if localAddr != nil {
		req = req.WithContext(context.WithValue(req.Context(), http.LocalAddrContextKey, localAddr))
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

// Regression test for GHSA-2fxc-x88g-38qw: a spoofed Host header must not
// overwrite the shared base URL used to build photo URLs for other clients.
func TestSpoofedHostDoesNotPoisonBaseURL(t *testing.T) {
	srv := newTestServer(t)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	legitimateAddr := ts.Listener.Addr() // e.g. 127.0.0.1:PORT
	legitimateHost := legitimateAddr.String()

	// A legitimate request from the real local address updates the base URL.
	postMCP(t, srv.Handler(), legitimateHost, legitimateAddr)
	if got := baseURLOf(srv); got != "http://"+legitimateHost {
		t.Fatalf("legitimate Host %q: baseURL = %q, want %q", legitimateHost, got, "http://"+legitimateHost)
	}

	// A spoofed Host header must leave the base URL untouched.
	postMCP(t, srv.Handler(), "attacker.example", legitimateAddr)
	if got := baseURLOf(srv); strings.Contains(got, "attacker.example") {
		t.Fatalf("spoofed Host poisoned baseURL: %q", got)
	}
	if got := baseURLOf(srv); got != "http://"+legitimateHost {
		t.Fatalf("spoofed Host changed baseURL: %q, want %q", got, "http://"+legitimateHost)
	}

	// Hammer with spoofed Hosts concurrently with legitimate calls, mirroring
	// the advisory's race scenario: the base URL must never pick up the
	// attacker-chosen host.
	var wg sync.WaitGroup
	stop := make(chan struct{})
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
					postMCP(t, srv.Handler(), "attacker.example", legitimateAddr)
				}
			}
		}()
	}
	for i := 0; i < 50; i++ {
		postMCP(t, srv.Handler(), legitimateHost, legitimateAddr)
		if got := baseURLOf(srv); strings.Contains(got, "attacker.example") {
			t.Fatalf("baseURL poisoned by concurrent spoofed Host: %q", got)
		}
	}
	close(stop)
	wg.Wait()

	if got := baseURLOf(srv); strings.Contains(got, "attacker.example") {
		t.Fatalf("baseURL poisoned after concurrent spoofing: %q", got)
	}
}

// The fallback (listener-derived) base URL must remain in place when the
// Host header is absent or cannot be trusted.
func TestUntrustedHostKeepsFallback(t *testing.T) {
	srv := newTestServer(t)

	// No server context (no http.LocalAddrContextKey): Host cannot be
	// validated, so it must be ignored and the fallback kept.
	before := baseURLOf(srv)
	postMCP(t, srv.Handler(), "attacker.example", nil)
	if got := baseURLOf(srv); got != before {
		t.Fatalf("unverifiable Host changed baseURL: %q -> %q", before, got)
	}
	if !strings.HasPrefix(before, "http://localhost:") {
		t.Fatalf("initial baseURL %q is not the localhost fallback", before)
	}
}

// hostMatchesLocalAddr normalizes IPv6 addresses so bracketed Host values
// compare correctly against the server's local address.
func TestHostMatchesLocalAddr(t *testing.T) {
	tests := []struct {
		host string
		addr string
		want bool
	}{
		{"127.0.0.1:8080", "127.0.0.1:8080", true},
		{"localhost:8080", "127.0.0.1:8080", false},
		{"[::1]:8080", "[::1]:8080", true},
		{"ATTACKER.EXAMPLE:8080", "127.0.0.1:8080", false},
	}
	for _, tt := range tests {
		// Build a TCPAddr from "host:port"-style test data.
		host, portStr, err := net.SplitHostPort(tt.addr)
		if err != nil {
			t.Fatalf("split %q: %v", tt.addr, err)
		}
		port, err := strconv.Atoi(portStr)
		if err != nil {
			t.Fatalf("port %q: %v", portStr, err)
		}
		ip := net.ParseIP(host)
		if ip == nil {
			t.Fatalf("parse ip %q", host)
		}
		addrTCP := &net.TCPAddr{IP: ip, Port: port}
		if got := hostMatchesLocalAddr(tt.host, addrTCP); got != tt.want {
			t.Errorf("hostMatchesLocalAddr(%q, %v) = %v, want %v", tt.host, addrTCP, got, tt.want)
		}
	}
}

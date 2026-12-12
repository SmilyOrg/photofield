package main

import (
	"context"
	"strings"
	"testing"

	"photofield/internal/render"
)

// Regression test for GHSA-4m48-rw9j-c9pj: the regions range endpoint used
// to loop unbounded (`for id := startId; id <= endId; id++`) over arbitrary
// attacker-controlled ranges, e.g. id_range=0:9223372036854775807, which
// either ran effectively forever (integer wraparound keeps id <= endId) or
// burned a full CPU core scanning a gigantic span. Excessive ranges must now
// be rejected up front.
func TestHandleRegionsByRange_RejectsExcessiveSpans(t *testing.T) {
	scene := &render.Scene{}

	tests := []struct {
		name     string
		rangeStr string
	}{
		{
			name:     "advisory payload: 0 to MaxInt64",
			rangeStr: "0:9223372036854775807",
		},
		{
			name:     "span one over the maximum",
			rangeStr: "0:1000001",
		},
		{
			name:     "negative start to MaxInt64",
			rangeStr: "-9223372036854775808:9223372036854775807",
		},
		{
			name:     "huge span around zero",
			rangeStr: "-1000000:9223372036854775807",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Called synchronously: with the span bound in place this returns
			// immediately. If the bound is ever removed the loop runs away and
			// the test binary's timeout fails the suite instead.
			_, err := handleRegionsByRange(context.Background(), scene, tt.rangeStr, 0)
			if err == nil {
				t.Fatalf("handleRegionsByRange(%q) succeeded, want rejection of excessive span", tt.rangeStr)
			}
			if !strings.Contains(err.Error(), "span exceeds maximum") {
				t.Errorf("handleRegionsByRange(%q) error = %v, want span-limit error", tt.rangeStr, err)
			}
		})
	}
}

// A span exactly at the maximum must be accepted (and terminate promptly
// with an empty scene rather than running away).
func TestHandleRegionsByRange_AcceptsBoundedSpan(t *testing.T) {
	scene := &render.Scene{}

	regions, err := handleRegionsByRange(context.Background(), scene, "0:1000000", 0)
	if err != nil {
		t.Fatalf("handleRegionsByRange with span at maximum failed: %v", err)
	}
	if len(regions) != 0 {
		t.Errorf("expected no regions from empty scene, got %v", len(regions))
	}
}

// A cancelled context must abort the scan instead of pinning a CPU core.
func TestHandleRegionsByRange_RespectsContextCancellation(t *testing.T) {
	scene := &render.Scene{}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := handleRegionsByRange(ctx, scene, "0:1000000", 0)
	if err == nil {
		t.Fatal("expected error from cancelled context, got nil")
	}
	if !strings.Contains(err.Error(), "context canceled") {
		t.Errorf("error = %v, want context cancellation", err)
	}
}

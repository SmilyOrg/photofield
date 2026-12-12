package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"photofield/internal/openapi"
)

// TestValidateTileSize bounds proves the tile size validator rejects
// values that would cause unbounded image allocation in getImagePool
// (GHSA-h64m-4g94-cvjr: unauthenticated memory-exhaustion DoS via
// unbounded tile_size) while accepting sane values.
func TestValidateTileSizeBounds(t *testing.T) {
	testCases := []struct {
		tileSize int
		valid    bool
	}{
		{1, true},
		{256, true}, // default tile size
		{512, true}, // tile size used by the UI
		{MaxTileSize, true},
		{0, false}, // would make Tile = 1/0 = +Inf in drawTile
		{-1, false},
		{MaxTileSize + 1, false},
		{4096, false},    // 4 * 4096^2 = 64 MiB per tile image
		{1 << 20, false}, // 4 * (1<<20)^2 = 4 TiB per tile image
	}
	for _, tc := range testCases {
		if got := validateTileSize(tc.tileSize); got != tc.valid {
			t.Errorf("validateTileSize(%d) = %v, want %v", tc.tileSize, got, tc.valid)
		}
	}
}

// TestTilesEndpointRejectsOversizedTileSize drives the tiles endpoint
// handler directly and proves an oversized (or otherwise invalid)
// tile_size is rejected with 400 before any image is allocated.
func TestTilesEndpointRejectsOversizedTileSize(t *testing.T) {
	testCases := []struct {
		name     string
		tileSize int
	}{
		{"zero", 0},
		{"negative", -1},
		{"oversized", 1 << 20},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			r := httptest.NewRequest(http.MethodGet, "/api/scenes/test/tiles", nil)
			GetScenesSceneIdTilesImpl(w, r, openapi.SceneId("test"), openapi.GetScenesSceneIdTilesParams{
				TileSize: tc.tileSize,
			})

			if w.Code != http.StatusBadRequest {
				t.Fatalf("tile_size=%d: status = %d, want %d (body: %s)", tc.tileSize, w.Code, http.StatusBadRequest, w.Body.String())
			}
			var p Problem
			if err := json.Unmarshal(w.Body.Bytes(), &p); err != nil {
				t.Fatalf("unmarshal problem response: %v", err)
			}
			if p.Status != http.StatusBadRequest {
				t.Errorf("problem status = %d, want %d", p.Status, http.StatusBadRequest)
			}
		})
	}
}

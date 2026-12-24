package main

import (
	"bytes"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"photofield/internal/image"
	"photofield/internal/layout"
	"photofield/internal/openapi"
	"photofield/internal/scene"
)

// signalWriter signals once a log line containing match is written.
type signalWriter struct {
	match []byte
	found chan struct{}
}

func (w signalWriter) Write(p []byte) (int, error) {
	if bytes.Contains(p, w.match) {
		select {
		case w.found <- struct{}{}:
		default:
		}
	}
	return len(p), nil
}

// Regression test for #196: scenes created before a config reload kept using
// the closed image source, so region requests on them panicked.
func TestReloadDropsScenes(t *testing.T) {
	dataDir := t.TempDir()
	photoDir := filepath.ToSlash(filepath.Join(dataDir, "photos"))
	if err := os.Mkdir(photoDir, 0755); err != nil {
		t.Fatal(err)
	}
	config := "collections:\n  - name: test\n    dirs: [\"" + photoDir + "\"]\n"
	if err := os.WriteFile(filepath.Join(dataDir, CONFIG_FILENAME), []byte(config), 0644); err != nil {
		t.Fatal(err)
	}

	initDefaults()
	appConfig, err := loadConfig(dataDir)
	if err != nil {
		t.Fatal(err)
	}

	previousSceneSource := sceneSource
	sceneSource = scene.NewSceneSource()
	defer func() { sceneSource = previousSceneSource }()

	applyConfig(appConfig)

	db := imageSource.DB()
	path := photoDir + "/photo.jpg"
	if err := db.Write(path, image.Info{}, image.AppendPath); err != nil {
		t.Fatal(err)
	}
	info := image.Info{Width: 400, Height: 300, DateTime: time.Now()}
	if err := db.Write(path, info, image.UpdateMeta); err != nil {
		t.Fatal(err)
	}
	<-db.CommitBarrier()

	loaded := signalWriter{match: []byte("photos 1, scene"), found: make(chan struct{}, 1)}
	logOutput := log.Writer()
	log.SetOutput(io.MultiWriter(logOutput, loaded))
	defer log.SetOutput(logOutput)

	sceneConfig := defaultSceneConfig
	sceneConfig.Collection = &collections[0]
	sceneConfig.Layout.Type = layout.Wall
	sceneConfig.Layout.ViewportWidth = 1000
	sceneConfig.Layout.ViewportHeight = 1000
	sceneConfig.Layout.ImageHeight = 200
	created := sceneSource.Add(sceneConfig, imageSource)

	select {
	case <-loaded.found:
	case <-time.After(10 * time.Second):
		t.Fatal("scene did not load")
	}

	getRegion := func() int {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		(&Api{}).GetScenesSceneIdRegionsId(w, r, openapi.SceneId(created.Id), 1)
		return w.Code
	}

	if code := getRegion(); code != http.StatusOK {
		t.Fatalf("region before reload: status %d, want %d", code, http.StatusOK)
	}

	applyConfig(appConfig)

	if code := getRegion(); code != http.StatusBadRequest {
		t.Errorf("region after reload: status %d, want %d (scene not found)", code, http.StatusBadRequest)
	}
	if scenes := sceneSource.GetScenesWithConfig(sceneConfig); len(scenes) != 0 {
		t.Errorf("got %d scenes after reload, want 0", len(scenes))
	}
}

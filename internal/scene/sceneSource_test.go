package scene

import (
	"testing"
	"time"

	"photofield/internal/render"
)

// blockingDependency pauses the staleness check, which GetSceneById does
// between loading a scene and caching it.
type blockingDependency struct {
	entered chan struct{}
	release chan struct{}
}

func (d *blockingDependency) UpdatedAt() time.Time {
	d.entered <- struct{}{}
	<-d.release
	return time.Time{}
}

func TestClearDuringLookupDoesNotRecacheScene(t *testing.T) {
	source := NewSceneSource()
	dep := &blockingDependency{
		entered: make(chan struct{}, 2),
		release: make(chan struct{}),
	}
	source.scenes.Store("old", storedScene{
		scene: &render.Scene{Id: "old", Dependencies: []render.Dependency{dep}},
	})

	lookedUp := make(chan struct{})
	go func() {
		defer close(lookedUp)
		source.GetSceneById("old", nil)
	}()
	<-dep.entered

	cleared := make(chan struct{})
	go func() {
		defer close(cleared)
		source.Clear()
	}()

	// Clear has to wait for the lookup. Give it a chance to finish early, so
	// that the lookup would cache the scene after it.
	select {
	case <-cleared:
		t.Error("Clear finished while a lookup was still running")
	case <-time.After(100 * time.Millisecond):
	}

	close(dep.release)
	<-lookedUp
	<-cleared
	source.sceneCache.Wait()

	if source.GetSceneById("old", nil) != nil {
		t.Error("scene is still available after Clear")
	}
}

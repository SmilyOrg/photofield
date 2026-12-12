package image

import (
	"encoding/binary"
	"math"
	"testing"

	"github.com/x448/float16"
	"photofield/internal/ai"
	"photofield/internal/tag"
)

// GHSA-fh7h-xgmr-x68h: classifyEmbedding used to call
// make(knnImageHeap, 0, k) with an attacker-supplied negative k, which
// panics with "makeslice: cap out of range". ListKnn runs it in a
// background goroutine, so chi's Recoverer could not catch it and the
// whole process exited. These tests pin the panic away.
func TestClassifyEmbeddingNegativeKDoesNotPanic(t *testing.T) {
	// A unit 2D embedding, encoded the way clip_emb stores it.
	norm := float32(math.Sqrt(2))
	f := [2]uint16{
		float16.Fromfloat32(1 / norm).Bits(),
		float16.Fromfloat32(1 / norm).Bits(),
	}
	buf := make([]byte, 4)
	binary.LittleEndian.PutUint16(buf[0:2], f[0])
	binary.LittleEndian.PutUint16(buf[2:4], f[1])
	emb := ai.FromRaw(buf, 0x3C00)

	timgs := []taggedImage{
		{
			Id:         1,
			TagId:      tag.Id(10),
			Emb:        []float32{1 / norm, 1 / norm},
			EmbInvNorm: 1.0,
			Weight:     1,
		},
	}

	source := &Source{}
	for _, k := range []int{math.MinInt, -1, -2, -100} {
		t.Run("", func(t *testing.T) {
			defer func() {
				if r := recover(); r != nil {
					t.Fatalf("classifyEmbedding with negative k=%d panicked: %v", k, r)
				}
			}()
			id, dist, err := source.classifyEmbedding(timgs, emb, k)
			// A negative k must not surface results either.
			if id != tag.Id(0) || dist != 0 {
				t.Errorf("classifyEmbedding with k=%d returned (%d, %f), want (0, 0)", k, id, dist)
			}
			if err != nil {
				t.Errorf("classifyEmbedding with k=%d returned error: %v", k, err)
			}
		})
	}
}

// A huge k must not be able to force a huge preallocation either: the
// heap can never hold more entries than there are candidate images.
func TestClassifyEmbeddingHugeKDoesNotPanic(t *testing.T) {
	emb := ai.FromRaw(make([]byte, 4), 0x3C00)
	source := &Source{}
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("classifyEmbedding with huge k panicked: %v", r)
		}
	}()
	source.classifyEmbedding(nil, emb, math.MaxInt64)
}
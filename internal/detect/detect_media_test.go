package detect

import (
	"testing"

	"rogerai.fm/roger/v7/internal/protocol"
)

// A media offer's inferred category is derived from its modality, like voice and search
// (docs/media-api.md P6): generation/image or generation/video, never a chat guess from the id.
func TestInferTaxonomyMediaIsGeneration(t *testing.T) {
	for _, c := range []struct{ model, modality string }{
		{"qwen/qwen-image-3", protocol.ModalityImage},
		{"alibaba/wan-3.0", protocol.ModalityVideo},
		{"some-coder-model", protocol.ModalityImage},
	} {
		got := InferTaxonomy(c.model, c.modality, nil)
		if got.Category != "generation" || got.Subcategory != c.modality {
			t.Fatalf("%s %s: got %s/%s, want generation/%s", c.model, c.modality, got.Category, got.Subcategory, c.modality)
		}
	}
}

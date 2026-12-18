package engine

import (
	"strings"
	"testing"

	"github.com/marcellovictorino/tts-axi/internal/voices"
)

// Intent (AGENTS.md: downloads are pinned; the helper loads voices/<name>.pt
// from the pinned folder): every Kokoro voice tts-axi offers has a pinned
// file, and no pinned voice file lacks a voice, so a listed voice cannot fail
// for want of its download.
func TestEveryKokoroVoiceHasAPinnedFile(t *testing.T) {
	pinned := map[string]bool{}
	for _, f := range kokoroFiles {
		pinned[f.Path] = true
	}
	offered := map[string]bool{}
	for _, v := range voices.Kokoro() {
		offered["voices/"+v.Name+".pt"] = true
		if !pinned["voices/"+v.Name+".pt"] {
			t.Errorf("voice %s has no pinned file", v.Name)
		}
	}
	for path := range pinned {
		if strings.HasPrefix(path, "voices/") && !offered[path] {
			t.Errorf("%s is downloaded but no voice offers it", path)
		}
	}
}

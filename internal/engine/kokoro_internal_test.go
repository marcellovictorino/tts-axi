package engine

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/marcellovictorino/tts-axi/internal/config"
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

// Intent (captain's bug report: PyTorch 2.16 removes torch.jit.script): the
// uv command used by Kokoro rendering must constrain PyTorch before its script.
func TestKokoroArgsConstrainTorchBeforePythonCommand(t *testing.T) {
	e := &Engine{Paths: config.Paths{Home: t.TempDir()}}
	args := e.KokoroArgs(filepath.Join(t.TempDir(), "helper.py"))
	python := -1
	for i, arg := range args {
		if arg == "python" {
			python = i
			break
		}
	}
	if python < 0 {
		t.Fatalf("uv arguments %q have no Python command", args)
	}
	for i := 0; i+1 < python; i++ {
		if args[i] == "--with" && args[i+1] == "torch<2.16" {
			return
		}
	}
	t.Fatalf("uv arguments %q do not pin PyTorch before the Python command", args)
}

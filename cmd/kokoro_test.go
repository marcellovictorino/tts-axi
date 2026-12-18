package cmd

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/marcellovictorino/tts-axi/internal/engine"
	"github.com/marcellovictorino/tts-axi/internal/testutil"
)

// Intent (owner, 16 Dec 2026, after listening: af_heart "was the best by far -
// that would become the default"): a line with no voice goes to the Kokoro
// helper as af_heart, offline, after downloading the pinned model on first
// use, in a deck too; the first uv call puts the PyTorch cap before its Python
// command, and naming Hugh still reaches Phonon.
func TestAfHeartIsTheEnglishDefault(t *testing.T) {
	e := newEnv(t)
	jobs := testutil.LogJobs(t)

	r := e.run("say", "Good morning.").ok(t)
	for _, want := range []string{"model: kokoro", "engine: kokoro-cpu", "voices[1]: af_heart"} {
		if !strings.Contains(r.out, want) {
			t.Errorf("missing %q in:\n%s", want, r.out)
		}
	}
	folder := filepath.Join(e.dir, "tts", "models", engine.KokoroName)
	j := jobs()
	if len(j) != 1 || j[0].Model != folder || !j[0].Offline || j[0].Items[0].Voice != "af_heart" {
		t.Fatalf("kokoro job: %+v", j)
	}
	python := -1
	for i, arg := range j[0].Args {
		if arg == "python" {
			python = i
			break
		}
	}
	if python < 0 {
		t.Fatalf("uv arguments have no Python command: %q", j[0].Args)
	}
	pinned := false
	for i := 0; i+1 < python; i++ {
		if j[0].Args[i] == "--with" && j[0].Args[i+1] == "torch<2.16" {
			pinned = true
			break
		}
	}
	if !pinned {
		t.Errorf("uv arguments do not pin PyTorch before the Python command: %q", j[0].Args)
	}
	if _, err := os.Stat(filepath.Join(folder, "kokoro-v1_0.pth")); err != nil {
		t.Errorf("the first use should have downloaded the model: %v", err)
	}
	if eps := e.episodes(); len(eps) != 1 || eps[0].Models[0] != "kokoro" || eps[0].Engines[0] != "kokoro-cpu" {
		t.Errorf("episode: %+v", e.episodes())
	}

	deck := e.write("talk.md", "# Hello\n\n<!-- Welcome to the talk. -->\n")
	e.run("deck", deck).ok(t)
	for _, ep := range e.episodes() {
		if ep.Kind == "deck" && (len(ep.Voices) != 1 || ep.Voices[0] != "af_heart") {
			t.Errorf("a deck with no voice named: %+v", ep)
		}
	}

	r = e.run("say", "Good morning.", "--voice", "Hugh").ok(t)
	if !strings.Contains(r.out, "model: phonon") || !strings.Contains(r.out, "voices[1]: Hugh") {
		t.Errorf("--voice Hugh must speak with Phonon:\n%s", r.out)
	}
	if j := jobs(); len(j) != 3 || j[2].Model == folder {
		t.Errorf("Hugh reached the Kokoro helper: %+v", j[2:])
	}
}

// Intent (--speed is "Phonon duration_delta: 0 is the model's pace, positive
// is slower"; a Kokoro voice keeps that meaning): the default 0.15 asks
// Kokoro for factor 1/1.15, and 0 for its own pace, factor 1.
func TestKokoroKeepsTheSpeedFlagsMeaning(t *testing.T) {
	e := newEnv(t)
	jobs := testutil.LogJobs(t)
	e.run("say", "One.", "--voice", "bm_george").ok(t)
	e.run("say", "Two.", "--voice", "bm_george", "--speed", "0").ok(t)
	j := jobs()
	if len(j) != 2 || j[0].Speed == nil || j[1].Speed == nil {
		t.Fatalf("jobs: %+v", j)
	}
	if got := *j[0].Speed; math.Abs(got-1/1.15) > 1e-9 {
		t.Errorf("default speed sent %v, want 1/1.15", got)
	}
	if got := *j[1].Speed; got != 1 {
		t.Errorf("--speed 0 sent %v, want 1", got)
	}
}

// Intent (a script may mix voices): a Phonon speaker and a speaker mapped to
// a Kokoro voice in the front matter run as two helper jobs, one per model.
// Kokoro's lowercase names cannot start a speaker line, so the mapping is the
// way in.
func TestRenderMixesPhononAndKokoro(t *testing.T) {
	e := newEnv(t)
	jobs := testutil.LogJobs(t)
	script := e.write("duo.md", "---\nvoices: {Host: af_heart}\n---\nHugh: Morning.\n\nHost: Hello there.\n")
	if r := e.run("render", script).ok(t); !strings.Contains(r.out, `model: "kokoro,phonon"`) {
		t.Errorf("render:\n%s", r.out)
	}
	j := jobs()
	if len(j) != 2 || filepath.Base(j[0].Model) == engine.KokoroName || filepath.Base(j[1].Model) != engine.KokoroName ||
		j[0].Items[0].Voice != "Hugh" || j[1].Items[0].Voice != "af_heart" {
		t.Fatalf("render jobs: %+v", j)
	}
}

// Intent (Kokoro voices are easy to tell apart): voices lists them with model
// kokoro and engine kokoro-cpu, and they complete like any voice.
func TestKokoroVoicesAreListedAndCompleted(t *testing.T) {
	e := newEnv(t)
	r := e.run("voices", "--lang", "en").ok(t)
	if !strings.Contains(r.out, "\n  bf_emma,en,\"\",kokoro,kokoro-cpu,") && !strings.Contains(r.out, "\n  bf_emma,en,,kokoro,kokoro-cpu,") {
		t.Errorf("voices:\n%s", r.out)
	}
	if c := e.run("__complete", "say", "--voice", ""); !strings.Contains(c.out, "af_heart\tkokoro\n") {
		t.Errorf("completion:\n%s", c.out)
	}
}

// Intent (AGENTS.md: downloads are pinned by size and SHA-256): a Kokoro file
// that does not match its pin is refused, nothing is written, and the model
// is not marked complete; doctor --fix downloads a matching one.
func TestKokoroDownloadMustMatchItsPin(t *testing.T) {
	e := newEnv(t)
	good := e.kokoro.Files[0].SHA256
	e.kokoro.Files[0].SHA256 = strings.Repeat("0", 64)
	e.run("say", "Hello.", "--voice", "af_heart").fails(t, 1, "checksum mismatch")
	if len(e.episodes()) != 0 {
		t.Error("a refused download still wrote an episode")
	}
	if r := e.run("doctor"); !strings.Contains(r.out, "kokoro model,warn,") {
		t.Errorf("a refused download counted as installed:\n%s", r.out)
	}
	e.kokoro.Files[0].SHA256 = good
	e.run("doctor", "--fix").ok(t)
	if r := e.run("doctor").ok(t); !strings.Contains(r.out, "kokoro model,ok,") {
		t.Errorf("doctor after --fix:\n%s", r.out)
	}
}

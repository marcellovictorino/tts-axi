package engine

import (
	"bytes"
	"context"
	_ "embed"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/marcellovictorino/tts-axi/internal/config"
)

// KokoroHelper is the Kokoro helper: hexgrad's kokoro package with PyTorch on
// the CPU, run by uv in a throwaway environment like the other Python helpers.
//
//go:embed kokoro/helper.py
var KokoroHelper []byte

// Kokoro voices speak hexgrad/Kokoro-82M v1.0 (Apache 2.0, 327 MB), the
// official weights, fetched from Hugging Face at one pinned revision; the
// repository is public, so no account or token is needed. Its English
// pronouncer (misaki) tags words with spaCy's small English model, which
// comes from spaCy's GitHub release as a wheel; without it misaki would try
// to install the model itself on first use. Every file is pinned by size and
// SHA-256.
const (
	KokoroName     = "kokoro-82m-v1.0" // folder under ~/.tts-axi/models
	KokoroRepo     = "hexgrad/Kokoro-82M"
	KokoroRevision = "f3ff3571791e39611d31c381e3a41a3af07b4987"
	// KokoroVersion is the kokoro release uv installs for the helper.
	KokoroVersion = "0.9.4"
	// The wheel's name must stay a valid wheel file name for uv to take it.
	spacyWheel = "en_core_web_sm-3.8.0-py3-none-any.whl"
	spacyURL   = "https://github.com/explosion/spacy-models/releases/download/en_core_web_sm-3.8.0/" + spacyWheel
)

// kokoroFiles are the config, the weights, the English voices graded C or
// better in the model's VOICES.md (internal/voices lists the same names), and
// the spaCy wheel.
var kokoroFiles = []ModelFile{
	{"config.json", 2351, "5abb01e2403b072bf03d04fde160443e209d7a0dad49a423be15196b9b43c17f"},
	{"kokoro-v1_0.pth", 327212226, "496dba118d1a58f5f3db2efc88dbdc216e0483fc89fe6e47ee1f2c53f18ad1e4"},
	{"voices/af_alloy.pt", 523425, "6d877149dd8b348fbad12e5845b7e43d975390e9f3b68a811d1d86168bef5aa3"},
	{"voices/af_aoede.pt", 523425, "c03bd1a4c3716c2d8eaa3d50022f62d5c31cfbd6e15933a00b17fefe13841cc4"},
	{"voices/af_bella.pt", 523425, "8cb64e02fcc8de0327a8e13817e49c76c945ecf0052ceac97d3081480e8e48d6"},
	{"voices/af_heart.pt", 523425, "0ab5709b8ffab19bfd849cd11d98f75b60af7733253ad0d67b12382a102cb4ff"},
	{"voices/af_kore.pt", 523420, "8bfbc512321c3db49dff984ac675fa5ac7eaed5a96cc31104d3a9080e179d69d"},
	{"voices/af_nicole.pt", 523430, "c5561808bcf5250fe8c5f5de32caf2d94f27e57e95befdb098c5c85991d4c5da"},
	{"voices/af_nova.pt", 523420, "e0233676ddc21908c37a1f102f6b88a59e4e5c1bd764983616eb9eda629dbcd2"},
	{"voices/af_sarah.pt", 523425, "49bd364ea3be9eb3e9685e8f9a15448c4883112a7c0ff7ab139fa4088b08cef9"},
	{"voices/am_fenrir.pt", 523430, "98e507eca1db08230ae3b6232d59c10aec9630022d19accac4f5d12fcec3c37a"},
	{"voices/am_michael.pt", 523435, "9a443b79a4b22489a5b0ab7c651a0bcd1a30bef675c28333f06971abbd47bd37"},
	{"voices/am_puck.pt", 523420, "dd1d8973f4ce4b7d8ae407c77a435f485dabc052081b80ea75c4f30b84f36223"},
	{"voices/bf_emma.pt", 523420, "d0a423deabf4a52b4f49318c51742c54e21bb89bbbe9a12141e7758ddb5da701"},
	{"voices/bf_isabella.pt", 523440, "cdd4c37003805104d1d08fb1e05855c8fb2c68de24ca6e71f264a30aaa59eefd"},
	{"voices/bm_fable.pt", 523425, "d44935f3135257a9064df99f007fc1342ff1aa767552b4a4fa4c3b2e6e59079c"},
	{"voices/bm_george.pt", 523430, "f1bc812213dc59774769e5c80004b13eeb79bd78130b11b2d7f934542dab811b"},
	{spacyWheel, 12806118, "1932429db727d4bff3deed6b34cfc05df17794f4a52eeb26cf8928f7c1a0fb85"},
}

func (e *Engine) kokoroSource() ModelSource {
	if e.Kokoro.BaseURL != "" {
		return e.Kokoro
	}
	return ModelSource{
		BaseURL: huggingFace + "/" + KokoroRepo + "/resolve/" + KokoroRevision,
		Files:   kokoroFiles,
		URLs:    map[string]string{spacyWheel: spacyURL},
	}
}

// KokoroDir is the local model folder the helper loads.
func (e *Engine) KokoroDir() string { return filepath.Join(e.Paths.ModelsDir(), KokoroName) }

// KokoroInstalled reports whether the model is in place and verified.
func (e *Engine) KokoroInstalled() bool { return pinnedInstalled(e.kokoroSource(), e.KokoroDir()) }

// InstallKokoro downloads the model files that are missing or the wrong size.
func (e *Engine) InstallKokoro(ctx context.Context) error {
	return e.installPinned(ctx, e.kokoroSource(), e.KokoroDir(), "the Kokoro model", KokoroRevision)
}

// WriteKokoroHelper writes the Kokoro helper script if it changed.
func (e *Engine) WriteKokoroHelper() (string, error) {
	path := filepath.Join(e.Paths.KokoroHelperDir(), "helper.py")
	if old, err := os.ReadFile(path); err == nil && bytes.Equal(old, KokoroHelper) {
		return path, nil
	}
	if err := os.MkdirAll(e.Paths.KokoroHelperDir(), 0o755); err != nil {
		return "", err
	}
	return path, config.WriteFileAtomic(path, KokoroHelper, 0o644)
}

// KokoroArgs is the uv command line that runs the Kokoro helper in a cached,
// isolated environment with the pinned kokoro and the downloaded spaCy wheel.
// kokoro supports Python 3.10 to 3.12.
func (e *Engine) KokoroArgs(script string) []string {
	return append(e.kokoroEnv(), "python", "-I", script)
}

func (e *Engine) kokoroEnv() []string {
	return []string{"run", "--quiet", "--no-project", "--python", "3.12",
		"--with", "kokoro==" + KokoroVersion, "--with", "torch<2.16",
		"--with", filepath.Join(e.KokoroDir(), spacyWheel)}
}

// WarmKokoro makes uv fetch kokoro and PyTorch now, so the first Kokoro render
// does not wait for them. It needs the model folder for the spaCy wheel, and
// loads no model.
func (e *Engine) WarmKokoro(ctx context.Context) error {
	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, e.uv(), append(e.kokoroEnv(), "python", "-I", "-c", "import kokoro, en_core_web_sm")...)
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("installing kokoro with uv failed: %s", firstLines(stderr.String(), 3))
	}
	return nil
}

// kokoroSpeed turns tts-axi's --speed, Phonon's duration_delta, into Kokoro's
// speed factor with the flag's meaning kept: 0 is the model's own pace and a
// positive delta is slower. At the default 0.15 (factor 0.87) Kokoro's voices
// read the sample briefing in 19 to 25 s against Hugh's 22 s; at factor 1
// they took 18 to 22 s.
func kokoroSpeed(delta float64) float64 { return 1 / (1 + delta) }

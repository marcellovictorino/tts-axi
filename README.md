# tts-axi

Local text to speech for any agent. `tts-axi` turns text, multi-voice scripts and slide speaker notes into audio with [Phonon](https://github.com/gradium-ai/xn-ptts), on the Neural Engine of an Apple silicon Mac.

> Issues are welcome. Pull requests are not accepted; please open an issue instead.

- **say**: text, a file or standard input, in one voice, into one audio file.
- **render**: a script with several voices, `## chapters` and `[pause 2s]` marks, into one mp3 or m4a with chapter marks.
- **deck**: one clip per slide from the speaker notes, plus a player page that turns the slides as the narration plays. With `--slidev`, a Slidev deck whose clicks follow the voice; with `--video`, an MP4 of it.

Everything lands in one library folder, `~/Music/tts-axi`, with an `index.html` page that plays every episode and a `feed.xml` podcast feed. Delete an episode by deleting its folder.

Like [pill](https://github.com/marcellovictorino/pill), it follows the axi conventions for agent-facing tools: compact [TOON](https://github.com/toon-format/toon) output when piped, tables on a terminal, `help[n]:` next steps, exit codes `0`/`1`/`2`, and a skill for Claude Code, Codex and Pi.

Apple silicon, macOS 15 or later.

## Requirements

- Go, to build: `brew install go`
- ffmpeg, to join and encode audio: `brew install ffmpeg`
- Xcode Command Line Tools, for `swiftc`, which builds the speech helper: `xcode-select --install`
- uv, for Portuguese and French: `brew install uv`
- Node.js 22.22 or later, only to record Slidev decks: `brew install node`

## Install

```bash
go install github.com/marcellovictorino/tts-axi@latest
tts-axi doctor --fix      # downloads the runtime (39 MB), the English model (137 MB) and the
                          # Portuguese and French model (122 MB), builds the helper
tts-axi skill install     # teaches Claude Code, Codex and Pi to use it
```

`doctor --fix` checks every download against a pinned SHA-256, and loads no model. Running it again is a no-op.

No language needs an account, a sign-in or a token.

From a checkout, [just](https://github.com/casey/just) (`brew install just`) runs the same steps:

```bash
just install    # go install . into ~/go/bin
just setup      # tts-axi doctor --fix
just skill      # tts-axi skill install
just smoke      # speak one line for real into a throwaway library and check it
just validate   # lint, tests, install, setup, doctor and smoke, in that order
```

## Quick start

```bash
tts-axi say "Good morning. Here is your briefing for today."
tts-axi say --file notes.md --voice Bryony
echo "Bom dia a todos." | tts-axi say - --lang pt
tts-axi render day.md
tts-axi deck talk.md
tts-axi library            # list episodes; open ~/Music/tts-axi/index.html to play them
```

A script for `render`:

```markdown
---
title: Your day ahead
voices: {Host: Hugh, Guest: Bryony}
---
## Calendar
Host: Morning. Three things today.
[pause 1s]
Guest: First, the ten o'clock review.

## Weather
Host: A little rain this afternoon.
```

A deck for `deck` is Markdown slides separated by `---` (Marp or Slidev), with each slide's narration in an HTML comment, `<!-- like this -->`. Pass `--images` with exported slide pictures to show them in the player instead of the simple built-in rendering.

## Narrated Slidev decks

```bash
tts-axi deck slides.md --slidev   # a narrated copy of the deck, in slides-narration/
tts-axi deck slides.md --video    # the same, recorded to deck.mp4
tts-axi deck slides.md --video --out ~/Desktop/talk   # somewhere else
```

For a [Slidev](https://sli.dev) deck, mark each animation step in the notes with `[click]`: the words before the first `[click]` play when the slide opens, and the words after each `[click]` play after that click.

```markdown
<div v-click="1">One clip per step</div>

<!--
Here is how it works.
[click] Every step is spoken as its own clip, so the timing is exact.
-->
```

tts-axi speaks each step as its own clip and writes the click times (`start`, `cues`, `clicks`) into each slide's frontmatter in a copy of the deck, in the narration folder's `slidev/`, with a narration player (`p` plays it), a laser pointer, a counter, CSS marks and a scripted terminal. The source deck is never changed, and the narration is not added to the library: it belongs with the deck, in `<name>-narration/` beside it (or `--out`), which a later run replaces. `--video` plays that copy in a hidden Chrome for Testing and writes `deck.mp4` (H.264, chapter marks), `chapters.txt` for a YouTube description and `captions.srt`.

### A hosted voice

The local voice is the default and the free draft. For a more expressive polished version, `--hosted` speaks the same deck through [OpenRouter](https://openrouter.ai)'s speech endpoint:

```bash
export OPENROUTER_API_KEY=...   # read from the environment, never printed or stored
tts-axi deck slides.md --slidev --hosted elevenlabs/eleven-v4-turbo --voice george --estimate
tts-axi deck slides.md --slidev --hosted elevenlabs/eleven-v4-turbo --voice george --max-cost 1
tts-axi deck bedtime.md --hosted elevenlabs/eleven-v4-turbo --voice lily   # a plain deck: one clip per slide
```

This sends the notes' text to OpenRouter and costs money, so it happens only when you pass `--hosted`; nothing falls back to it. `--estimate` prints the characters, the clips already saved and the cost (OpenRouter's live price) and speaks nothing; a render over `--max-cost` (default 1 dollar) is refused before anything is paid for. Each clip is saved in `~/.tts-axi/cache/hosted` by model, voice, language and text, so a repeat render, a retry after a failure or an edit to one step pays only for what changed. A plain deck (no `--slidev`) takes the same flags and keeps its shape: each slide's notes are spoken into `slides/slide-NN.mp3` and published to the library, with the same cap, estimate and saved clips. Click times in a Slidev deck come from the hosted clips' real lengths. `--speed` is Phonon's pace and is refused with `--hosted`; a hosted voice sets its own. In a hosted render, a bracketed delivery direction in the notes, such as `[warm]`, `[softly]` or `[playful]`, is sent to Eleven v3 and v4 models and removed for every other model, transcript and caption; an unknown bracket is refused before spending. In a Slidev deck the directions are also removed for the local voice. `[pause]` works in every deck; `[click]` is Slidev only, so a plain deck has none. Defaults can go in `config.toml`: `[hosted]` with `voice` and `max_cost`. Each click step is its own request, so tone can differ a little from one step to the next. For a polished version, keep the approved deck as it is and add the directions to a separate copy of it (for example `slides-polished.md`); tts-axi does not make the copy. The saved clips are the paid audio of your notes: they stay in `~/.tts-axi/cache/hosted` until you delete that folder (no expiry, and `doctor --fix` does not recreate them), and deleting it means the next hosted render pays for them again. A Slidev deck's headmatter can carry a `say:` list, such as `say: {Slidev: slide dev}`, which both the local and the hosted voice follow; captions keep the written word. A plain deck honours neither `say:` nor `delivery:`. The key is withheld from the deck recorder, and OpenRouter's replies are never printed, so an error shows only the status.

Other models and commands. Grok Voice (`x-ai/grok-voice-tts-1.0`) receives plain text without directions or delivery instructions. Models that take instructions rather than inline directions (Gemini `google/...`, OpenAI `openai/...`) are told how to speak by a delivery line: in a Slidev deck, put `delivery: warm, unhurried` in the deck's first frontmatter, or in a slide's own frontmatter to change it there (a plain deck ignores the `delivery:` field; use `--delivery` on `say` and `render`). Directions in the notes are removed for them; Eleven models do not receive the delivery line. Gemini is priced per token, so its estimate is worked out from the token prices and errs high. `say` and `render` take `--hosted`, `--voice`, `--max-cost` and `--estimate` the same way (`--delivery "bright, friendly"` stands in for the frontmatter line, and `render` takes hosted voices as `--voice Speaker=voice`). For a take you did not like in a Slidev deck, `deck --slidev --hosted ... --retake 4.2` speaks slide 4's second step again, whatever is saved, and replaces its saved clip; step 1 is what plays when the slide opens.

`--slidev` needs nothing beyond tts-axi itself; presenting the copy live needs Node.js (`npm ci && npm run dev` in its folder). `--video` needs Node.js 22.22 or later, Slidev and Chrome for Testing, which `tts-axi doctor --fix` installs into `~/.tts-axi` (about 760 MB, pinned). Plain decks need none of these. The skill's [Slidev reference](skills/tts-axi/references/slidev.md) covers the effects, pacing and sharing.

## Voices and speed

| Language | Voices, in order | Engine |
|---|---|---|
| English | af_heart, Hugh | Kokoro 82M on the CPU for af_heart; Phonon 31M on the Neural Engine, CPU fallback, for Hugh |
| Portuguese (Brazil) | Davi, Kauã, Manuela-Lu, Débora | Phonon 40M multilingual on the CPU |
| French | Augustin, Coralie | Phonon 40M multilingual on the CPU |
| Spanish | Noa, Marcos, Candela, Iker | Phonon 40M multilingual on the CPU |
| German | Henrik, Annika, Anton, Josefine | Phonon 40M multilingual on the CPU |

The first voice speaks by default; script speakers take the others in order. `tts-axi voices` lists all 102 catalog voices, and `just samples pt` (or `en`, `fr`, `es`, `de`) speaks one sentence in every voice of a language into a library episode with a chapter per voice, so you can pick by ear. The samples are made on your Mac; the repository keeps no audio. The default speed is Phonon's `duration_delta` at `0.15`, a little slower than the model's own pace; `--speed` changes it.

## Cloned voices

A cloned voice speaks with [Qwen3-TTS](https://huggingface.co/mlx-community/Qwen3-TTS-12Hz-1.7B-Base-8bit) (Apache 2.0) through [mlx-audio](https://github.com/Blaizzy/mlx-audio), run by uv, on this Mac. The clip and its words never leave it. Built-in voices never reach it: `tts-axi voices` has a `model` column (`phonon`, `kokoro` or `qwen`) and every result and episode names the model that spoke.

```bash
tts-axi voice add mf --clip recording.m4a --text-file words.md   # or --text "exact words"
tts-axi say "Good morning." --voice mf
tts-axi render day.md --voice mf          # mf narrates the text no speaker owns
tts-axi deck talk.md --voice mf
```

`voice add` converts the clip to a 24 kHz mono WAV and keeps it with its words in `~/.tts-axi/voices/<name>`, outside any repository and the library. Give the exact words said in the clip: double quote marks are dropped and lines are joined with single spaces. A clip of 15 to 30 seconds is enough; a longer one raises the time and memory of every render. A cloned voice is English for now, and in a script a speaker named in `voices: {Host: mf}` or `--voice Host=mf` uses it (script speaker names start with a capital letter, so `mf:` alone is not a speaker).

`doctor --fix` downloads the model, `Qwen3-TTS-12Hz-1.7B-Base-8bit` (3 GB), from Hugging Face with no account, pinned to one revision with every file's size and SHA-256 checked; a cloned render downloads it on first use if it is missing. Qwen costs far more than Phonon: about 10 to 14 seconds per 10 seconds of audio and 2.3 to 3.4 GB of memory, against 1 to 2 seconds and under 0.3 GB. The memory guard applies, relaxed only for the model's first load: until the first line is spoken, only critical pressure that lasts 5 seconds stops the run (loading 3 GB flickers critical pressure for under a second on a busy Mac). After that, swap growth is measured from that moment, pressure at warning is tolerated, and critical pressure stops it at once. On a Mac whose swap is nearly full, a render with several lines can still be stopped; close memory-hungry apps and run it again. Only clone a voice you have the right to use.

## Kokoro voices

[Kokoro 82M](https://huggingface.co/hexgrad/Kokoro-82M) v1.0 (Apache 2.0) speaks English in 15 more voices, through hexgrad's `kokoro` package and PyTorch on the CPU, run by uv. `af_heart` is the default English voice, chosen by ear over Phonon's Hugh, who is the second; the other Kokoro voices speak when you name them. To go back to Hugh, set `en = ["Hugh", "Bryony"]` under `[voices]` in `config.toml`.

```bash
tts-axi say "Good morning." --voice af_heart
tts-axi voices --lang en                  # Kokoro's rows have model kokoro
```

The names are Kokoro's own: the first letter is the accent (`a` American, `b` British) and the second the gender, for example `af_heart`, `bf_emma`, `bm_george`. tts-axi offers the voices graded C or better in the model's [voice list](https://huggingface.co/hexgrad/Kokoro-82M/blob/main/VOICES.md); its best voices are female, and every male voice is graded C or C+. In a script, map a speaker to one, as in `voices: {Host: af_heart}` or `--voice Host=af_heart`, since a speaker line starts with a capital letter. `--speed` keeps its meaning: `0` is Kokoro's own pace, and the default `0.15` reads at about Hugh's pace.

`doctor --fix` downloads the official weights, 15 voice files and spaCy's small English model, which Kokoro's pronouncer needs (348 MB in all, no account), each pinned by size and SHA-256; a Kokoro render downloads them on first use if they are missing. The weights are PyTorch files, which Kokoro loads with PyTorch's tensor-only loader. Kokoro costs more than Phonon: on an M4 with 24 GB, a 20-second clip took 6 to 9 seconds from start to finish and up to 2 GB of memory, against under 2 seconds and 130 MB for Hugh. The full memory guard applies, as for the other CPU routes.

## Portuguese and French

Portuguese, French, Spanish and German use Gradium's [phonon-40m-multilingual](https://huggingface.co/gradium/phonon-40m-multilingual) model (CC BY-NC 4.0, non-commercial) through ptts, Gradium's Python runtime, on the CPU. `tts-axi doctor --fix` downloads it once, with nothing to set up: `tts-axi doctor` then shows `multilingual model: ok`. Try `tts-axi say "Bom dia" --lang pt`.

**Where the model comes from.** Gradium gates the model on Hugging Face, which needs an account, accepting its terms and a token. [Ollama](https://ollama.com/library/phonon) publishes the same weights as `phonon:40m-multilingual` with no sign-in, so tts-axi downloads them from Ollama's registry instead, the way `ollama pull` does. Ollama itself is not installed or run: tts-axi keeps its own runtime, its speed setting and its memory guard. We chose this to make setup easier: no Hugging Face account or key, and the same model.

- **Same model.** Ollama's copy names Hugging Face revision `1537ce4` as its source. Its config and tokenizer are byte-identical to Gradium's, every model tensor matches by name and shape, and the default voice tts-axi builds from it is byte-identical to Gradium's file. Ollama ships the weights mostly in 16-bit, and ptts quantizes them to 8-bit on load, as it did with Gradium's 8-bit file; clips from both copies have the same length to the sample.
- **Pinned.** tts-axi pins the manifest by size and SHA-256, and the manifest names every file by its SHA-256, so a changed or tampered file is refused.
- **Undocumented address.** Ollama does not document its registry address (`registry.ollama.ai/v2/library/phonon/...`). If Ollama moves or removes it, `doctor --fix` fails with the address it tried; a model already downloaded keeps working.

`doctor --fix` merges Ollama's tensor files into `~/.tts-axi/models/phonon-40m-multilingual/`: `model.safetensors`, `default-voice.safetensors`, `config.json`, `tokenizer.json` and `LICENSE`. The voices come from Gradium's catalog, [phonon-voices](https://huggingface.co/gradium/phonon-voices), which is not gated. `TTS_AXI_MULTILINGUAL_MODEL` points tts-axi at another ptts model folder instead.

The multilingual model itself speaks five languages: English, French, German, Portuguese (Brazil) and Spanish, and tts-axi uses it for all of them but English, which stays on the smaller Neural Engine model. Try `tts-axi say "Hola a todos" --lang es` or `tts-axi say "Guten Morgen" --lang de`. Italian is available only through the hosted ElevenLabs voice: `tts-axi say "Buongiorno" --hosted elevenlabs/eleven-v4-turbo --voice george --lang it`.

## Memory

A render loads a model only while it speaks, then exits. English on the Neural Engine peaks around 100 MB. One render runs at a time; others wait for a file lock.

While a helper speaks, tts-axi watches memory pressure and swap, and stops and unloads the model at once on:

- critical memory pressure;
- any rise in pressure above where the render started;
- swap growing by more than 256 MiB within a minute.

It then waits for pressure to settle and retries once on the CPU. If that is stopped too, the render fails and writes nothing. English starts on the CPU when pressure is already above normal, and falls back to the CPU if the Neural Engine fails. Every result names the model (`phonon`, `kokoro` or `qwen`) and the engine that spoke it (`ane`, `cpu`, `ptts-cpu`, `kokoro-cpu` or `qwen-mlx`); `--engine cpu` forces the CPU.

## On your phone

The library is a folder of static files. To play it on your phone privately over [Tailscale](https://tailscale.com):

```bash
tailscale serve --bg ~/Music/tts-axi
```

Open the address it prints on the phone. To give `feed.xml` full links, put that address in `~/.config/tts-axi/config.toml` as `base_url`. Podcast apps that fetch feeds from their own servers cannot reach a private address; the web page works everywhere.

## Shell completion

Commands, flags, voice names, languages and episode ids complete in the shell. For zsh, one line:

```bash
echo 'source <(tts-axi completion zsh)' >> ~/.zshrc
```

Open a new terminal afterwards. Your `~/.zshrc` must load completion first (`autoload -U compinit && compinit`), which most setups, Oh My Zsh included, already do. `tts-axi completion --help` covers bash and fish.

## Configuration

Everything is optional. `~/.config/tts-axi/config.toml`:

```toml
speed = 0.15                     # Phonon duration_delta
base_url = "https://my-mac.example.ts.net"
library = "~/Music/tts-axi"

[voices]
en = ["af_heart", "Hugh"]        # default voice order per language
```

Environment overrides: `TTS_AXI_HOME` (runtime, helper and models, default `~/.tts-axi`), `TTS_AXI_LIBRARY`, `TTS_AXI_BASE_URL`, `TTS_AXI_MULTILINGUAL_MODEL` (another ptts model folder for Portuguese and French).

## How it works

```
tts-axi (Go)                        flags, scripts, voices, lock, memory guard,
  │                                  ffmpeg joins, library page and feed
  ├── tts-axi-helper (Swift)        English: Phonon 31M through Gradium's Core ML
  │                                  runtime, Neural Engine or CPU
  ├── uv run ptts (Python)          Portuguese, French: Phonon 40M multilingual, CPU,
  │                                  weights from Ollama's registry
  ├── uv run kokoro (Python)        Kokoro voices: Kokoro 82M v1.0, CPU, weights from
  │                                  Hugging Face
  ├── uv run mlx-audio (Python)     cloned voices: Qwen3-TTS Base, GPU, weights from
  │                                  Hugging Face
  └── node record.mjs               deck --video: Slidev and Chrome for Testing,
                                     recorded on the wall clock
```

`doctor --fix` fetches everything a render needs ahead of time: Gradium's runtime and English Core ML bundle from its GitHub release, and the multilingual weights from Ollama's registry, merged into one folder ptts loads. Each download is pinned by SHA-256.

Each helper reads a batch of lines as JSON, loads the model once, writes one WAV per line and exits. tts-axi trims each clip, inserts the gaps and pauses as real silence, and joins everything with ffmpeg, writing chapter marks into the file.

Phonon's speed is a conditioning input. The Python runtime takes it per call; the released Core ML bundle bakes it in at `0`. tts-axi prepares a bundle per speed by shifting that baked-in vector with the speed conditioner's weights, which it reads (128 KiB) from the original checkpoint on Hugging Face.

## Development

See [AGENTS.md](AGENTS.md). `just check` runs what CI runs (vet, lint, tests); `just` lists every recipe. Every pull request that changes the program adds a line to [CHANGELOG.md](CHANGELOG.md), and CI checks it. Releases are `just release <version>` (a pull request that bumps the version), then `just tag <version>` once it merges. The tests need no model, network or Neural Engine: the helpers are faked.

## Licence

MIT. Phonon's models and runtime are Gradium's, under their own licences.

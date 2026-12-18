# Changelog

All notable changes to tts-axi are documented here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions follow
[Semantic Versioning](https://semver.org/) (0.x while the interface settles).

## [Unreleased]

## [0.6.0] - 2026-12-18

### Changed

- The default English voice is Kokoro's `af_heart`, with Phonon's Hugh second (for a script's second speaker) instead of Bryony. A render with no voice named now runs Kokoro on the CPU: on an M4, a 20-second clip takes 6 to 9 seconds and up to 2 GB of memory, against under 2 seconds and 130 MB for Hugh. `voices.en = ["Hugh", "Bryony"]` in `config.toml` brings back the earlier order, and `--voice Hugh` picks him for one run.

### Fixed

- Kokoro's uv environment caps PyTorch below 2.16; 2.16 removed `torch.jit.script`, which Kokoro needs to render.
- `say` with a `lang:` it does not know in the text's front matter (Italian without `--hosted`, for one) is refused with the list of valid languages instead of crashing.

### Added

- Kokoro voices: `af_heart` (and 14 more English voices listed by `tts-axi voices` with model `kokoro`) speaks with Kokoro 82M v1.0 through PyTorch on the CPU, under the full memory guard. Its official weights and voices come from Hugging Face, with spaCy's small English model from GitHub, 348 MB in all, each pinned by size and SHA-256, by `doctor --fix` or on first use.
- `--lang it` works with `--hosted` on an ElevenLabs model (`say`, `render` and `deck`): Italian is sent as the clip's language, and the estimate, `--max-cost` cap and saved-clip cache behave as for any language. The local voices still speak only English, Portuguese, French, Spanish and German and refuse Italian.

## [0.5.0] - 2026-12-04

### Added

- Grok Voice (`x-ai/grok-voice-tts-1.0`) is available as an opt-in hosted voice; directions are stripped and delivery instructions are not sent.
- `--hosted`, `--voice`, `--max-cost` and `--estimate` also work on a plain deck (no `--slidev`): each slide's notes are spoken through the hosted voice into its own `slides/slide-NN.mp3` and published to the library, with the same cost cap, estimate and saved-clip cache. `--speed` is now refused with `--hosted`, since a hosted voice sets its own pace. `[softly]` and `[playful]` join the accepted delivery directions.
- A pronunciation list for Slidev decks. `say: {Slidev: slide dev, tts-axi: T T S axi}` in the deck's headmatter (inline, or as indented lines) respells words for both the local and the hosted voice; whole words only, ignoring case, never inside a `[direction]`, and slides, captions and the transcript keep the word as written.
- The skill's Slidev reference gains the review flow for a polished version (local draft, approval, a separate annotated copy, estimate, render) and a guide to writing delivery directions per model family: which models act on them, the accepted list and how sparingly to use them.
- A hosted voice for narrated Slidev decks, opt-in per run. `tts-axi deck slides.md --slidev --hosted elevenlabs/eleven-v4-turbo --voice george` speaks each click step through OpenRouter's speech endpoint instead of the local voice, and the click times follow the hosted clips' real lengths. The key comes from `OPENROUTER_API_KEY`; the notes' text leaves the Mac only when `--hosted` is passed, and nothing falls back to it. `--estimate` prints the characters, saved clips and cost without speaking, `--max-cost` (default 1 dollar, or `max_cost` under `[hosted]` in `config.toml`) refuses a dearer render before anything is paid for, and every clip is saved under `~/.tts-axi/cache/hosted` by model, voice, language and text, so a repeat render, a retry after a failure or an edit to one step pays only for what changed. `doctor` reports whether the key is set.

- Hosted models that take instructions (Gemini `google/...`, OpenAI `openai/...`) are told how to speak by a `delivery:` line in a Slidev deck's headmatter, or in a slide's own frontmatter; the line is part of a clip's saved identity and its billed characters, and directions in the notes are removed for them. Gemini is asked for wav, which it requires, and its estimate is worked out from OpenRouter's token prices.
- `say` and `render` take `--hosted`, `--voice`, `--max-cost` and `--estimate` like `deck`, plus `--delivery`; `render` names hosted voices with `--voice Speaker=voice`.
- `deck --hosted --retake 4.2` speaks slide 4's second step again, whatever is saved, and replaces its saved clip.

### Changed

- Fish Audio hosted models are no longer supported.
- In a Slidev deck's notes, a bracketed delivery direction such as `[warm]` is now removed from the text the local voices speak and from the transcript and captions, where it used to be spoken aloud. A hosted Eleven v3 or v4 model receives the directions it knows; any other bracketed word is refused before spending.

## [0.4.0] - 2026-11-23

### Added

- German. `--lang de` works in `say`, `deck`, `render` and `voices`, speaking the 13 German catalog voices through the multilingual model on the CPU, with Henrik as the default (then Annika, Anton, Josefine). No new download: `doctor --fix` already fetches the model.

## [0.3.0] - 2026-11-23

### Added

- Spanish. `--lang es` works in `say`, `deck`, `render` and `voices`, speaking the 25 Spanish catalog voices through the multilingual model on the CPU, with Noa as the default (then Marcos, Candela, Iker). No new download: `doctor --fix` already fetches the model.
- Narrated Slidev decks. `tts-axi deck slides.md --slidev` splits each slide's notes at `[click]`, speaks one clip per step and writes the click times into a copy of the deck with a narration player, a laser pointer, a counter, CSS marks and a scripted terminal; `--video` records that copy in a hidden Chrome for Testing to an H.264 MP4 with chapters, plus YouTube chapter lines and captions. `tts-axi doctor --fix` installs Slidev and Chrome for Testing into `~/.tts-axi`, pinned, when Node.js is present. A Slidev narration is written beside the deck, to `<name>-narration/` or `--out`, not to the library. The skill gains a Slidev reference.

### Fixed

- Short pauses no longer move later timings: each `[pause]` is written to the nearest 10 ms, and timings, chapters and the player now count that length instead of the one asked for.

## [0.2.0] - 2026-10-30

### Added

- Spanish. `--lang es` works in `say`, `deck`, `render` and `voices`, speaking the 25 Spanish catalog voices through the multilingual model on the CPU, with Noa as the default (then Marcos, Candela, Iker). No new download: `doctor --fix` already fetches the model.
- Cloned voices. `tts-axi voice add <name> --clip <audio> --text "<words>"` (or `--text-file`) converts a recording to a 24 kHz mono WAV and keeps it with its words in `~/.tts-axi/voices/<name>`, outside the repository and the library. `--voice <name>` then works in `say`, `deck` and `render` (a bare `--voice` in `render` is the narrator's voice), for English, spoken by Qwen3-TTS 1.7B Base (8-bit) through mlx-audio, run by uv, under the memory guard. `doctor --fix` downloads the 3 GB model from Hugging Face with no account, pinned by size and SHA-256 per file; a cloned render downloads it on first use if it is missing.
- `tts-axi voices` lists cloned voices and has a `model` column (`phonon` or `qwen`); results, `library` and `episode.json` name the model that spoke. Built-in voices stay on Phonon, the default.
- The memory guard treats a cloned voice's first load leniently: until the first line is spoken only critical pressure lasting 5 seconds stops the run, then swap growth is measured from that moment, pressure at warning is tolerated and critical pressure stops it at once. Built-in voices keep the existing stops.

### Changed

- Portuguese and French no longer need a Hugging Face account or token. `tts-axi doctor --fix` downloads the same phonon-40m-multilingual weights from Ollama's registry (`phonon:40m-multilingual`, 122 MB, pinned by SHA-256) with no sign-in, and merges them into `~/.tts-axi/models/phonon-40m-multilingual`, which ptts loads. Ollama itself is not needed. Run `tts-axi doctor --fix` once after upgrading; the old copy in the Hugging Face cache (`~/.cache/huggingface/hub/models--gradium--phonon-40m-multilingual`) is no longer used and can be deleted.

## [0.1.0] - 2026-10-21

### Added

- Spanish. `--lang es` works in `say`, `deck`, `render` and `voices`, speaking the 25 Spanish catalog voices through the multilingual model on the CPU, with Noa as the default (then Marcos, Candela, Iker). No new download: `doctor --fix` already fetches the model.
- `tts-axi say` speaks text, a file or standard input in one voice into one audio file (mp3, m4a or wav), split by paragraph, with Markdown marks dropped.
- `tts-axi render` speaks a multi-voice script with `## chapter` headings, `Speaker: line` turns and `[pause 2s]` marks into one file with chapter marks and real silence.
- `tts-axi deck` narrates Markdown slides from their speaker notes: one clip per slide, `deck.mp3` with a chapter per slide, `timings.json` and an auto-advancing `player.html`; `--images` shows exported slide pictures.
- English speaks with Phonon 31M through Gradium's Core ML runtime (xn-ptts v0.4.0) on the Neural Engine, built into a small Swift helper by `tts-axi doctor --fix`. It falls back to the same bundle on the CPU when the Neural Engine fails or memory pressure is above normal at start; `--engine cpu` forces the CPU.
- Portuguese and French speak with phonon-40m-multilingual through ptts 0.4.1 on the CPU, run by uv.
- A memory guard stops and unloads a helper on critical pressure, any pressure rise or swap growth over 256 MiB a minute, waits for pressure to settle, retries once on the CPU, and otherwise fails without writing anything. One render runs at a time.
- Default voices: Hugh then Bryony (English), Davi then Kauã, Manuela-Lu, Débora (Portuguese), Augustin then Coralie (French); default speed duration_delta 0.15, also on the Core ML route, whose bundle is prepared per speed.
- The library at `~/Music/tts-axi`: one folder per episode with its audio, transcript and `episode.json`, plus a regenerated `index.html` and `feed.xml`. `tts-axi library` lists, `library rm` deletes, `library rebuild` refreshes.
- The multilingual model is pinned to one revision and downloaded once by `tts-axi doctor --fix` with a Hugging Face token; renders then read it from the cache with no token. The README's "Portuguese and French" section walks through the account, the token, and keeping it in 1Password or the Keychain.
- Shell completion for voices, languages, engines, formats and episode ids: `source <(tts-axi completion zsh)`.
- `just samples <lang>` speaks one sentence in every catalog voice of en, pt or fr into one library episode, a chapter per voice.
- Releases: `just release <version>` prepares a release pull request and `just tag <version>` tags it after the merge; CI fails a pull request that changes the program without a changelog line.
- A justfile: `just check`, `just install`, `just setup`, `just smoke` (one real spoken line) and `just validate`.
- `tts-axi voices`, `tts-axi doctor [--fix]`, `tts-axi skill install` (Claude Code, Codex and Pi) and `tts-axi version`.

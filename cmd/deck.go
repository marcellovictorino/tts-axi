package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/marcellovictorino/tts-axi/internal/audio"
	"github.com/marcellovictorino/tts-axi/internal/library"
	"github.com/marcellovictorino/tts-axi/internal/output"
	"github.com/marcellovictorino/tts-axi/internal/script"
	"github.com/marcellovictorino/tts-axi/internal/slidev"
	"github.com/marcellovictorino/tts-axi/internal/voices"
)

// slideGap is the stillness between one slide's narration and the next
// slide; the player waits the same time.
const slideGap = 600 * time.Millisecond

func newDeckCmd(a *App) *cobra.Command {
	var f speakFlags
	var voice, images, outDir, hostedModel string
	var retake []string
	var maxCost float64
	var estimateOnly bool
	var silent time.Duration
	var slidevMode, video bool
	c := &cobra.Command{
		Use:   "deck <slides.md>",
		Short: "Narrate a slide deck from its speaker notes, with an auto-advancing player",
		Long: `Speak each slide's speaker notes into its own clip and build a player page
that shows each slide while its clip plays, then moves on.

Slides are Markdown separated by lines of "---" (Marp and Slidev both work).
A slide's narration is its HTML comments, <!-- like this -->; Marp
directives such as <!-- _class: lead --> are ignored. Slides without notes
stay up for --silent seconds.

The episode folder holds slides/slide-NN.mp3, deck.mp3 (all slides, one
chapter per slide), timings.json and player.html. With --images, the player
shows your exported slide pictures (sorted by name, one per slide) instead
of the simple built-in rendering.

With --slidev the deck is a Slidev slides.md: each slide's presenter notes
(its last HTML comment) are split at [click] markers, the words before the
first marker play when the slide opens and each later part after its click.
Every part is spoken as its own clip, so the click times are exact. The
narration belongs with the deck, so it is not added to the library: it is
written to a folder beside the deck, <name>-narration/ (or --out), which
holds deck.mp3, player.html, timings.json and slidev/, a copy of the deck
with each slide's start, cues and clicks written into its frontmatter, plus
tts-axi's narration layer: a player (press p), a laser pointer
(data-laser), CountUp, marks, spotlight, bars and a PiTerminal emulation.
Running it again replaces that folder. The original deck is not changed.

--video also records the narrated deck in a hidden Chrome into deck.mp4
(H.264 with AAC sound and chapter marks), with chapters.txt (YouTube
chapter lines) and captions.srt. It needs Node.js 22.22 or later, Slidev
and Chrome for Testing, which tts-axi doctor --fix installs. Recording runs
the deck's own code (components, setup/, vite.config, a local theme) the
way slidev does: record only decks you trust.

  tts-axi deck talk.md
  tts-axi deck talk.md --images exported-pngs/ --voice Bryony
  tts-axi deck slides.md --slidev --video

--hosted <model> speaks a deck, plain or Slidev, with a paid voice through OpenRouter
instead of the local voice, for example
--hosted elevenlabs/eleven-v4-turbo --voice george. It is opt-in per run:
the notes' text is sent to OpenRouter, using the key in OPENROUTER_API_KEY,
and nothing falls back to it. Delivery directions in the notes, such as
[warm], are sent to models that act on them (Eleven v3 and v4) and removed
for the rest and from captions. A local plain deck speaks its notes as
written, brackets included; a Slidev deck's local voice does not say them.
[click] markers, say: and delivery: are Slidev only. --estimate prints the
characters, saved clips and cost without speaking; a render whose cost is
over --max-cost (default 1 dollar) is refused before anything is paid for.
Each clip is saved by model, voice, language and text, so a repeat render
or a retry pays only for clips that changed. In a --slidev deck,
--retake 4.2 speaks slide 4's second step again (step 1 plays when the slide
opens) and replaces its saved clip, for a take you did not like; the other
clips stay as they are. A plain deck has no steps and refuses --retake.

In a --slidev deck, models that take instructions (Gemini google/..., OpenAI
openai/..., Fish fish-audio/...) are told how to say each slide by a delivery
line: put delivery: warm, unhurried in the deck's first frontmatter for every
slide, or in a slide's own frontmatter to change it there (a plain deck
ignores it). [direction] words in the notes are removed for these models. A model that takes directions in the
notes (Eleven v3 and v4) does not receive the line.

  tts-axi deck slides.md --slidev --hosted elevenlabs/eleven-v4-turbo --voice george --estimate`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := a.load(); err != nil {
				return err
			}
			if outDir != "" && !slidevMode && !video {
				return output.Usage([]string{"drop --out: a plain deck goes to the library"}, "--out applies to --slidev")
			}
			if (slidevMode || video) && args[0] == "-" {
				return output.Usage([]string{"pass the path to slides.md, so its components and pictures can be copied"}, "--slidev reads a file, not standard input")
			}
			src, err := readInput(a, args[0])
			if err != nil {
				return err
			}
			speed, format, err := f.resolve(a)
			if err != nil {
				return err
			}
			if format == "wav" {
				return output.Usage([]string{"use --as mp3 or --as m4a"}, "a deck's clips are mp3 or m4a")
			}
			if video {
				slidevMode = true
			}
			if hostedModel == "" && (estimateOnly || cmd.Flags().Changed("max-cost")) {
				return output.Usage([]string{"add --hosted <model>, or drop the flag"}, "--estimate and --max-cost apply to --hosted")
			}
			if hostedModel == "" && len(retake) > 0 {
				return output.Usage([]string{"add --hosted <model>, or drop --retake"}, "--retake applies to --hosted")
			}
			// --speed is Phonon's duration_delta; a hosted voice paces itself, so
			// a pace that would be silently dropped is refused instead. A
			// speed set in config.toml is not a request and is simply unused.
			if hostedModel != "" && !slidevMode && len(retake) > 0 {
				return output.Usage([]string{"a plain deck has no steps: each slide is spoken as it is", "add --slidev for a Slidev deck, or drop --retake"}, "--retake applies to --slidev decks, which split a slide's notes into steps")
			}
			if hostedModel != "" && cmd.Flags().Changed("speed") {
				return output.Usage([]string{"drop --speed: a hosted voice sets its own pace"}, "--speed does not apply to --hosted")
			}
			var sd slidev.Deck
			var d script.Deck
			if slidevMode {
				if images != "" {
					return output.Usage([]string{"drop --images: a Slidev deck is shown by Slidev itself"}, "--images does not apply to --slidev")
				}
				if sd, d, err = parseSlidev(a, src, args[0], video); err != nil {
					return err
				}
				if outDir, err = narrationDir(args[0], outDir); err != nil {
					return err
				}
			} else if d, err = script.ParseDeck(src); err != nil {
				return output.Usage(nil, "%v", err)
			}
			var pictures []string
			if images != "" {
				if pictures, err = listImages(images); err != nil {
					return err
				}
				if len(pictures) != len(d.Slides) {
					return output.Usage([]string{"export one picture per slide, named so they sort in slide order"}, "%s has %d pictures for %d slides", images, len(pictures), len(d.Slides))
				}
			}
			lang := firstNonEmpty(f.lang, d.Lang)
			var v voices.Voice
			var h *hostedRun
			if hostedModel != "" {
				if lang == "" {
					lang = "en"
				}
				if !voices.IsLanguage(lang) {
					return output.Usage([]string{"valid languages: " + strings.Join(voices.Languages, ", ")}, "unknown lang %q", lang)
				}
				if h, err = newHostedRun(a, hostedModel, voice, lang, maxCost, cmd.Flags().Changed("max-cost")); err != nil {
					return err
				}
				v = voices.Voice{Name: h.Voice, Lang: lang}
			} else if voice != "" {
				var ok bool
				if v, ok = a.voices.Find(voice); !ok {
					return output.Usage([]string{"run `tts-axi voices` to see the voices"}, "unknown voice %q", voice)
				}
				if lang != "" && v.Lang != lang {
					return output.Usage(nil, "%s is a %s voice, not %s", v.Name, v.Lang, lang)
				}
			} else {
				if lang == "" {
					lang = "en"
				}
				if !voices.IsLanguage(lang) {
					return output.Usage([]string{"valid languages: " + strings.Join(voices.Languages, ", ")}, "unknown lang %q", lang)
				}
				v, _ = voices.Find(a.voices.Default(lang))
			}
			title := firstNonEmpty(f.title, d.Title)
			var lines []line
			var directions []string
			var finish deckFinish
			if slidevMode {
				lines, directions = slidevLines(sd, v)
				finish = func(ctx context.Context, s *session, staged string, l deckLayout) (output.Obj, error) {
					return finishSlidev(ctx, a, s, staged, filepath.Dir(args[0]), sd, lines, l, video)
				}
			} else {
				for i, s := range d.Slides {
					for _, seg := range script.NotesScript(s.Notes) {
						seg.Chapter = i
						if h == nil {
							// A local plain deck speaks its notes as written: a
							// bracketed word such as [Appendix] is text there.
							lines = append(lines, line{Segment: seg, Voice: v})
							continue
						}
						l, dirs, ok := directedLine(seg, v, nil)
						directions = append(directions, dirs...)
						if ok {
							lines = append(lines, l)
						}
					}
				}
			}
			if h != nil {
				if err := h.setRetakes(lines, retake); err != nil {
					return err
				}
				if done, err := h.preflight(cmd.Context(), lines, directions, estimateOnly); done || err != nil {
					return err
				}
			}
			return produceDeck(cmd, a, &f, title, d, lines, pictures, speed, format, silent, outDir, h, finish)
		},
	}
	f.register(c, false)
	c.Flags().StringVar(&f.as, "as", "", "clip format: mp3 or m4a (default mp3)")
	c.Flags().StringVar(&voice, "voice", "", "narrator voice (see `tts-axi voices`); with --hosted, a voice of the hosted model")
	c.Flags().StringVar(&images, "images", "", "folder of exported slide pictures (png, jpg or webp), one per slide")
	c.Flags().DurationVar(&silent, "silent", 4*time.Second, "how long a slide without notes stays up")
	c.Flags().BoolVar(&slidevMode, "slidev", false, "narrate a Slidev deck: split notes at [click], write the cues into a copy with the narration layer")
	c.Flags().BoolVar(&video, "video", false, "with --slidev (implied): also record deck.mp4, chapters.txt and captions.srt")
	c.Flags().StringVar(&hostedModel, "hosted", "", "speak with a paid OpenRouter model, for example elevenlabs/eleven-v4-turbo; sends the notes' text off this Mac")
	c.Flags().Float64Var(&maxCost, "max-cost", 1, "with --hosted: refuse a render that would cost more than this many US dollars")
	c.Flags().BoolVar(&estimateOnly, "estimate", false, "with --hosted: print the characters, saved clips and cost, and speak nothing")
	c.Flags().StringArrayVar(&retake, "retake", nil, "with --hosted and --slidev: speak this step again, whatever is saved, as slide.step (4.2 is slide 4's second step); repeatable")
	c.Flags().StringVarP(&outDir, "out", "o", "", "with --slidev: write the narration into this folder (default: <name>-narration beside the deck)")
	completeSpeakFlags(c)
	_ = c.RegisterFlagCompletionFunc("voice", completeVoices(a))
	_ = c.MarkFlagDirname("images")
	return c
}

// deckLayout is where everything landed in deck's audio: each slide's start
// and each line's start, both from the beginning of the deck.
type deckLayout struct {
	slideAt []time.Duration
	lineAt  []time.Duration
	lengths []time.Duration // each line's length; pauses included
	total   time.Duration
	audio   string // the staged deck audio
	dir     string // the episode folder once published
}

// deckFinish adds to a staged deck episode before it is published, and
// returns fields for the result.
type deckFinish func(ctx context.Context, s *session, staged string, l deckLayout) (output.Obj, error)

// produceDeck speaks a deck and publishes it to the library, or, when
// outDir is set, writes the episode folder there instead.
func produceDeck(cmd *cobra.Command, a *App, f *speakFlags, title string, d script.Deck, lines []line, pictures []string, speed float64, format string, silent time.Duration, outDir string, h *hostedRun, finish deckFinish) error {
	ctx := cmd.Context()
	s, err := startSession(ctx, a, f.wait)
	if err != nil {
		return err
	}
	defer s.close()
	sp, err := speakLines(ctx, a, s.stage, lines, speed, f.engine == "cpu", h)
	if err != nil {
		return err
	}
	staged := filepath.Join(s.stage, "episode")
	if err := mkdir(filepath.Join(staged, "slides")); err != nil {
		return err
	}
	silence := filepath.Join(s.stage, "slide-silent.wav")
	if err := audio.WriteSilence(silence, silent); err != nil {
		return output.Fail(nil, "%v", err)
	}
	gap := filepath.Join(s.stage, "slide-gap.wav")
	if err := audio.WriteSilence(gap, slideGap); err != nil {
		return output.Fail(nil, "%v", err)
	}

	layout := deckLayout{lineAt: make([]time.Duration, len(lines)), lengths: sp.lengths}
	var full []string
	var marks []audio.Chapter
	var timings []library.Timing
	var player []library.PlayerSlide
	var at time.Duration
	for i, slide := range d.Slides {
		// This slide's lines, in order, with their indexes into the spoken set.
		var idx []int
		for j, l := range lines {
			if l.Chapter == i {
				idx = append(idx, j)
			}
		}
		ps := library.PlayerSlide{Title: slide.Title, HTML: library.SlideHTML(slide.Body)}
		if pictures != nil {
			name := fmt.Sprintf("slide-%02d%s", i+1, strings.ToLower(filepath.Ext(pictures[i])))
			if err := copyFile(pictures[i], filepath.Join(staged, "slides", name)); err != nil {
				return output.Fail(nil, "%v", err)
			}
			ps.Image = "slides/" + name
		}
		t := library.Timing{Slide: i + 1, Title: slide.Title, Start: ms(at)}
		layout.slideAt = append(layout.slideAt, at)
		var length time.Duration
		if len(idx) == 0 {
			length = silent
			full = append(full, silence)
		} else {
			sub := make([]line, len(idx))
			subSp := spoken{wavs: make([]string, len(idx)), lengths: make([]time.Duration, len(idx))}
			for k, j := range idx {
				sub[k], subSp.wavs[k], subSp.lengths[k] = lines[j], sp.wavs[j], sp.lengths[j]
			}
			clips, starts, total, err := timeline(s.stage, sub, subSp)
			if err != nil {
				return output.Fail(nil, "%v", err)
			}
			for k, j := range idx {
				layout.lineAt[j] = at + starts[k]
			}
			wav := filepath.Join(s.stage, fmt.Sprintf("slide-%02d.wav", i+1))
			if err := audio.Join(ctx, "ffmpeg", s.stage, clips, nil, audio.Meta{}, wav); err != nil {
				return output.Fail([]string{"nothing was written"}, "%v", err)
			}
			clip := fmt.Sprintf("slides/slide-%02d.%s", i+1, format)
			if err := audio.Encode(ctx, "ffmpeg", wav, filepath.Join(staged, filepath.FromSlash(clip))); err != nil {
				return output.Fail([]string{"nothing was written"}, "%v", err)
			}
			length = total
			full = append(full, wav)
			t.Audio, ps.Audio = clip, clip
		}
		// The slide stays up for its clip plus the gap, as the player does.
		length += slideGap
		full = append(full, gap)
		t.Seconds = ms(length)
		ps.Seconds = ms(length)
		marks = append(marks, audio.Chapter{Title: slide.Title, Start: at, End: at + length})
		at += length
		timings = append(timings, t)
		player = append(player, ps)
	}

	engines, models, voiceNames, langs, fallback := summary(lines, sp)
	now := a.deps.Now()
	var titles []string
	for _, sl := range d.Slides {
		titles = append(titles, sl.Title)
	}
	ep := library.Episode{
		ID: a.library().NewID(title, now), Title: title, Kind: "deck", Created: now,
		Seconds: at.Seconds(), Audio: "deck." + format, Player: "player.html",
		Engines: engines, Models: models, Voices: voiceNames, Lang: langs, Chapters: titles, Fallback: fallback,
	}
	meta := audio.Meta{Title: title, Artist: strings.Join(voiceNames, ", "), Album: "tts-axi"}
	if err := audio.Join(ctx, "ffmpeg", s.stage, full, marks, meta, filepath.Join(staged, ep.Audio)); err != nil {
		return output.Fail([]string{"nothing was written"}, "%v", err)
	}
	tj, _ := json.MarshalIndent(timings, "", "  ")
	if err := writeText(filepath.Join(staged, "timings.json"), string(tj)+"\n"); err != nil {
		return err
	}
	if err := writeText(filepath.Join(staged, "player.html"), library.RenderPlayer(title, player)); err != nil {
		return err
	}
	if err := writeText(filepath.Join(staged, "transcript.md"), transcript(title, titles, lines)); err != nil {
		return err
	}
	extra := output.Obj{}.Set("slides", len(d.Slides))
	if finish != nil {
		layout.total, layout.audio, layout.dir = at, filepath.Join(staged, ep.Audio), filepath.Join(a.paths.Library, ep.ID)
		if outDir != "" {
			layout.dir = outDir
		}
		more, err := finish(ctx, s, staged, layout)
		if err != nil {
			return err
		}
		extra = append(extra, more...)
	}
	if outDir != "" {
		return deliverFolder(a, ep, staged, outDir, extra)
	}
	if err := deliver(a, f, ep, staged, ep.Audio, extra); err != nil {
		return err
	}
	return nil
}

// ms rounds a duration to whole milliseconds, in seconds.
func ms(d time.Duration) float64 { return float64(d.Milliseconds()) / 1000 }

// listImages returns the slide pictures in a folder, sorted by name.
func listImages(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, output.Fail(nil, "%v", err)
	}
	var out []string
	for _, e := range entries {
		switch strings.ToLower(filepath.Ext(e.Name())) {
		case ".png", ".jpg", ".jpeg", ".webp":
			out = append(out, filepath.Join(dir, e.Name()))
		}
	}
	// Natural order, so slide-2 comes before slide-10.
	sort.Slice(out, func(i, j int) bool { return naturalLess(filepath.Base(out[i]), filepath.Base(out[j])) })
	return out, nil
}

func naturalLess(a, b string) bool {
	for a != "" && b != "" {
		da, db := digits(a), digits(b)
		if da != "" && db != "" {
			if len(strings.TrimLeft(da, "0")) != len(strings.TrimLeft(db, "0")) {
				return len(strings.TrimLeft(da, "0")) < len(strings.TrimLeft(db, "0"))
			}
			if strings.TrimLeft(da, "0") != strings.TrimLeft(db, "0") {
				return strings.TrimLeft(da, "0") < strings.TrimLeft(db, "0")
			}
			a, b = a[len(da):], b[len(db):]
			continue
		}
		if a[0] != b[0] {
			return a[0] < b[0]
		}
		a, b = a[1:], b[1:]
	}
	return len(a) < len(b)
}

func digits(s string) string {
	i := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	return s[:i]
}

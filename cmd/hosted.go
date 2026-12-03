package cmd

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/marcellovictorino/tts-axi/internal/audio"
	"github.com/marcellovictorino/tts-axi/internal/engine"
	"github.com/marcellovictorino/tts-axi/internal/hosted"
	"github.com/marcellovictorino/tts-axi/internal/output"
	"github.com/marcellovictorino/tts-axi/internal/voices"
)

// maxStep is the longest clip one click step may take; a longer reply is
// refused rather than decoded.
const maxStep = 10 * time.Minute

// hostedRun is one --hosted render: the model and voice that speak, the
// language, and the cap on what it may cost.
type hostedRun struct {
	Model, Voice, Lang string
	MaxCost            float64
	price              float64 // dollars per character, read once by estimate
	priced             bool
	client             hosted.Client
	cache              hosted.Cache
	a                  *App
	// retake lists the steps to speak again whatever the cache holds.
	retake []stepRef
}

// stepRef names one click step of a deck: the narrated slide's number and the
// step within it, 1 being the words that play when the slide opens.
type stepRef struct{ slide, step int }

// newHostedRun checks the hosted flags and settings. It never reads the key:
// an estimate needs none.
func newHostedRun(a *App, model, voice, lang string, maxCost float64, maxCostGiven bool) (*hostedRun, error) {
	if _, err := hosted.PolicyFor(model); err != nil {
		return nil, output.Usage([]string{"for example --hosted elevenlabs/eleven-v4-turbo"}, "%v", err)
	}
	if voice == "" {
		voice = a.settings.Hosted.Voice
	}
	if voice == "" {
		return nil, output.Usage([]string{"pass --voice with a voice of that model, for example --voice george, or set voice under [hosted] in " + a.paths.Config}, "--hosted needs a hosted voice")
	}
	if !maxCostGiven && a.settings.Hosted.MaxCost != nil {
		maxCost = *a.settings.Hosted.MaxCost
	}
	if !(maxCost > 0) || math.IsInf(maxCost, 0) {
		return nil, output.Usage([]string{"for example --max-cost 1"}, "--max-cost must be more than 0 dollars")
	}
	return &hostedRun{
		Model: model, Voice: voice, Lang: lang, MaxCost: maxCost,
		client: hosted.Client{HTTP: a.deps.HTTP, Base: a.deps.HostedBase},
		cache:  hosted.Cache{Dir: a.paths.HostedCacheDir()},
		a:      a,
	}, nil
}

// prepare sets each spoken line's text as sent, before any spend: directions
// kept for models that act on them, removed for the rest. A direction the
// model does not know is a usage error.
func (h *hostedRun) prepare(lines []line, directions []string) error {
	// Every direction is checked, including those on a line that held nothing
	// else and so is not sent: a typo there would otherwise pass silently.
	if err := hosted.Check(h.Model, directions); err != nil {
		return output.Usage([]string{"accepted directions: " + joinWords(hosted.KnownDirections()), "or remove the bracket; nothing was spoken or paid for"}, "%v", err)
	}
	dropped := false
	for i, l := range lines {
		if l.IsPause() {
			continue
		}
		sent, err := hosted.Prepare(h.Model, l.Sent)
		if err != nil {
			return output.Usage(nil, "%v", err)
		}
		lines[i].Sent = sent
		if !hosted.TakesInstructions(h.Model) {
			dropped = dropped || l.Instr != ""
			lines[i].Instr = ""
		}
	}
	if dropped {
		// The model would not act on the line, so nothing is sent or paid for
		// it. This is on stderr whatever the terminal: a dropped line must
		// not be silent for an agent either.
		fmt.Fprintf(h.a.printer.Err, "note: %s takes directions in the notes, not a delivery line: the delivery line is not sent\n", h.Model)
	}
	return nil
}

// setRetakes marks the steps named by --retake (4.2: slide 4, step 2) and
// refuses one that is not a spoken step, before any spend.
func (h *hostedRun) setRetakes(lines []line, specs []string) error {
	have := map[stepRef]bool{}
	var valid []string
	for _, l := range lines {
		if l.step == 0 || l.IsPause() {
			continue
		}
		ref := stepRef{l.Chapter + 1, l.step}
		if !have[ref] {
			have[ref] = true
			valid = append(valid, fmt.Sprintf("%d.%d", ref.slide, ref.step))
		}
	}
	if len(specs) > 0 && len(valid) == 0 {
		return output.Usage([]string{"a plain deck has no steps: each slide is one clip", "to speak a slide again, edit its notes (changed text is paid for again) or delete its saved clip"},
			"--retake applies to --slidev decks, which split a slide's notes into steps")
	}
	for _, spec := range specs {
		sl, st, ok := strings.Cut(spec, ".")
		n, err1 := strconv.Atoi(sl)
		k, err2 := strconv.Atoi(st)
		if !ok || err1 != nil || err2 != nil || !have[stepRef{n, k}] {
			return output.Usage([]string{"name a slide and a step as slide.step, for example --retake 4.2; step 1 plays when the slide opens", "spoken steps: " + joinWords(valid)},
				"--retake %q is not a spoken step of this deck", spec)
		}
		h.retake = append(h.retake, stepRef{n, k})
	}
	return nil
}

// voiceOf is the hosted voice that speaks a line: the line's own in a script
// with several speakers, else the run's.
func (h *hostedRun) voiceOf(l line) string { return firstNonEmpty(l.Voice.Name, h.Voice) }

// retaking says whether a line belongs to a step to speak again.
func (h *hostedRun) retaking(l line) bool {
	for _, r := range h.retake {
		if l.step != 0 && r == (stepRef{l.Chapter + 1, l.step}) {
			return true
		}
	}
	return false
}

// preflight prepares and prices a render before it takes its lock. It returns
// done when --estimate was asked and has been printed.
func (h *hostedRun) preflight(ctx context.Context, lines []line, directions []string, estimateOnly bool) (done bool, err error) {
	if err := h.prepare(lines, directions); err != nil {
		return false, err
	}
	est, err := h.estimate(ctx, lines)
	if err != nil {
		return false, err
	}
	if estimateOnly {
		h.a.printer.Emit(output.Obj{}.Set("model", h.Model).Set("voice", h.Voice).
			Set("clips", est.Clips).Set("cached", est.Cached).Set("characters", est.Chars).
			Set("usd_per_million", usd(est.PerMillion)).Set("cost_usd", usd(est.Cost)).Set("max_cost_usd", usd(h.MaxCost)).
			Set("within_cap", est.Cost <= h.MaxCost).
			Set("help", []string{"nothing was spoken or paid for", "drop --estimate to render it"}))
		return true, nil
	}
	if est.Cost > h.MaxCost {
		return false, output.Fail([]string{fmt.Sprintf("raise the cap: --max-cost %.2f", est.Cost+0.005), "nothing was spoken or paid for"},
			"this render would cost about $%s, over the --max-cost of $%s (%d characters in %d new clips)", usd(est.Cost), usd(h.MaxCost), est.Chars, est.Clips-est.Cached)
	}
	return false, nil
}

func joinWords(w []string) string {
	out := ""
	for i, s := range w {
		if i > 0 {
			out += ", "
		}
		out += s
	}
	return out
}

// estimate is what a render would cost: the clips it needs, how many are
// already saved, and the price of the rest.
type estimate struct {
	Clips, Cached, Chars int
	PerMillion, Cost     float64
}

func (h *hostedRun) estimate(ctx context.Context, lines []line) (estimate, error) {
	var e estimate
	// One lookup per command: the render's re-estimate under its lock reuses
	// the price, so it cannot fail on the network or see a different quote.
	if !h.priced {
		price, err := h.client.PricePerChar(ctx, h.Model)
		if err != nil {
			return e, output.Fail([]string{"check the model name against https://openrouter.ai/models?output_modalities=speech", "nothing was spoken or paid for"}, "%v", err)
		}
		h.price, h.priced = price, true
	}
	price := h.price
	seen := map[string]bool{}
	for _, l := range lines {
		if l.IsPause() {
			continue
		}
		key := hosted.Key(h.Model, h.voiceOf(l), h.Lang, l.Sent, l.Instr)
		if seen[key] {
			continue
		}
		seen[key] = true
		e.Clips++
		if _, ok := h.cache.Path(key); ok && !h.retaking(l) {
			e.Cached++
			continue
		}
		e.Chars += hosted.Chars(l.Sent, l.Instr)
	}
	e.PerMillion = price * 1e6
	e.Cost = float64(e.Chars) * price
	if math.IsNaN(e.Cost) || math.IsInf(e.Cost, 0) {
		return e, output.Fail([]string{"nothing was spoken or paid for"}, "the cost of this render cannot be worked out")
	}
	return e, nil
}

func usd(v float64) string { return strconv.FormatFloat(v, 'f', 4, 64) }

// speakHosted speaks every line through the hosted voice and returns a WAV
// per line. A clip already saved is not requested again, and a clip paid for
// stays saved when a later one fails, so a retry pays only for what is left.
func speakHosted(ctx context.Context, a *App, stage string, lines []line, h *hostedRun) (spoken, error) {
	res := spoken{wavs: make([]string, len(lines)), lengths: make([]time.Duration, len(lines)), outcomes: map[string]engine.Outcome{"hosted": {Route: engine.Hosted}}, hostedModel: h.Model}
	var todo int
	for _, l := range lines {
		if !l.IsPause() {
			todo++
		}
	}
	// The estimate in deck.go ran before this render took its lock, and the
	// cache can change while it waited. Price the whole render again now, so
	// an over-cap deck is refused before its first payment.
	est, err := h.estimate(ctx, lines)
	if err != nil {
		return res, err
	}
	if est.Cost > h.MaxCost {
		return res, output.Fail([]string{fmt.Sprintf("raise the cap: --max-cost %.2f", est.Cost+0.005), "nothing was spoken or paid for"},
			"this render would now cost about $%s, over the --max-cost of $%s: saved clips went missing while it waited", usd(est.Cost), usd(h.MaxCost))
	}
	h.client.Key = os.Getenv(hosted.KeyEnv)
	done, chars := 0, 0
	for i, l := range lines {
		if l.IsPause() {
			continue
		}
		done++
		key := hosted.Key(h.Model, h.voiceOf(l), h.Lang, l.Sent, l.Instr)
		src, ok := h.cache.Path(key)
		// A retaken step is requested again and its new clip replaces the
		// saved one; if that request fails the old clip stays.
		if !ok || h.retaking(l) {
			if h.client.Key == "" {
				return res, output.Fail([]string{"export " + hosted.KeyEnv + " with an OpenRouter key; tts-axi reads it from the environment and never prints or stores it", "nothing was written"},
					"--hosted needs %s, which is not set", hosted.KeyEnv)
			}
			// The cap was checked against the clips saved when the estimate was
			// made; a clip that has gone since is a request the estimate did
			// not price, so every request is held to the same cap.
			chars += hosted.Chars(l.Sent, l.Instr)
			if float64(chars)*h.price > h.MaxCost {
				return res, output.Fail([]string{"a saved clip went missing since the estimate; run again to price it, or raise --max-cost", "clips already paid for are saved", "nothing was written"},
					"clip %d would take this render over the --max-cost of $%s", done, usd(h.MaxCost))
			}
			a.printer.Progress("speaking hosted clip %d of %d", done, todo)
			mp3, err := h.client.Speak(ctx, hosted.Request{Model: h.Model, Voice: h.voiceOf(l), Lang: h.Lang, Text: l.Sent, Instructions: l.Instr})
			if err != nil {
				return res, hostedError(err)
			}
			// Decode before saving, so a reply that is not audio is never kept.
			tmp := filepath.Join(stage, fmt.Sprintf("hosted-%04d.%s", i+1, hosted.Format(h.Model)))
			if err := os.WriteFile(tmp, mp3, 0o644); err != nil {
				return res, output.Fail(nil, "%v", err)
			}
			wav := filepath.Join(stage, fmt.Sprintf("line-%04d.wav", i+1))
			if err := audio.ClipToReference(ctx, "ffmpeg", hosted.Format(h.Model), tmp, wav, maxStep); err != nil {
				return res, output.Fail([]string{"nothing was written"}, "OpenRouter's reply for clip %d is not usable audio: %v", done, err)
			}
			if err := h.cache.Put(key, mp3); err != nil {
				return res, output.Fail(nil, "saving the clip: %v", err)
			}
			res.wavs[i] = wav
		} else {
			res.wavs[i] = filepath.Join(stage, fmt.Sprintf("line-%04d.wav", i+1))
			if err := audio.ClipToReference(ctx, "ffmpeg", hosted.Format(h.Model), src, res.wavs[i], maxStep); err != nil {
				return res, output.Fail([]string{"delete " + src + " and run again"}, "the saved clip is damaged: %v", err)
			}
		}
		if err := audio.TrimSilence(res.wavs[i], clipPad); err != nil {
			return res, output.Fail(nil, "%v", err)
		}
		d, err := audio.Duration(res.wavs[i])
		if err != nil {
			return res, output.Fail(nil, "%v", err)
		}
		res.lengths[i] = d
	}
	return res, nil
}

// hostedError turns a refusal into next steps. Paid clips stay saved.
func hostedError(err error) error {
	var se *hosted.StatusError
	help := []string{"nothing was written; clips already paid for are saved, so running again pays only for the rest"}
	if errors.As(err, &se) {
		switch se.Status {
		case 401, 403:
			help = append([]string{"check " + hosted.KeyEnv + ": OpenRouter did not accept the key"}, help...)
		case 402:
			help = append([]string{"add credit at https://openrouter.ai/settings/credits"}, help...)
		case 429:
			help = append([]string{"wait a minute and run again"}, help...)
		}
	}
	return output.Fail(help, "%v", err)
}

// hostedFlags are say's and render's flags for the opt-in hosted voice; deck
// has its own because its flags also apply to Slidev.
type hostedFlags struct {
	model, delivery string
	maxCost         float64
	estimate        bool
}

func (hf *hostedFlags) register(c *cobra.Command) {
	c.Flags().StringVar(&hf.model, "hosted", "", "speak with a paid OpenRouter model, for example elevenlabs/eleven-v4-turbo; sends the text off this Mac")
	c.Flags().Float64Var(&hf.maxCost, "max-cost", 1, "with --hosted: refuse a render that would cost more than this many US dollars")
	c.Flags().BoolVar(&hf.estimate, "estimate", false, "with --hosted: print the characters, saved clips and cost, and speak nothing")
	c.Flags().StringVar(&hf.delivery, "delivery", "", "with --hosted: how a model that takes instructions (Gemini, OpenAI, Fish) should say the text, for example \"warm, unhurried\"")
}

// check refuses the flags that need --hosted when it is not given.
func (hf *hostedFlags) check(cmd *cobra.Command) error {
	if hf.model == "" && (hf.estimate || hf.delivery != "" || cmd.Flags().Changed("max-cost")) {
		return output.Usage([]string{"add --hosted <model>, or drop the flag"}, "--estimate, --max-cost and --delivery apply to --hosted")
	}
	return nil
}

// build makes the hosted run for a say or render, or nil without --hosted.
func (hf *hostedFlags) build(cmd *cobra.Command, a *App, voice, lang string) (*hostedRun, error) {
	if hf.model == "" {
		return nil, nil
	}
	if !voices.IsLanguage(lang) {
		return nil, output.Usage([]string{"valid languages: " + strings.Join(voices.Languages, ", ")}, "unknown lang %q", lang)
	}
	return newHostedRun(a, hf.model, voice, lang, hf.maxCost, cmd.Flags().Changed("max-cost"))
}

// directionLines gives each spoken line its text as sent (directions kept)
// and its delivery line, and removes the directions from the text that
// captions and the transcript show. A line holding only directions is
// dropped. It returns the directions found, for checking before any spend.
func directionLines(lines []line, delivery string) (out []line, directions []string) {
	for _, l := range lines {
		if !l.IsPause() {
			sent := l.Text
			directions = append(directions, hosted.Directions(sent)...)
			if l.Text = hosted.Strip(sent); l.Text == "" {
				continue
			}
			l.Sent, l.Instr = sent, delivery
		}
		out = append(out, l)
	}
	return out, directions
}

// hasSpeech reports whether any line is speech rather than silence.
func hasSpeech(lines []line) bool {
	for _, l := range lines {
		if !l.IsPause() {
			return true
		}
	}
	return false
}

// prepareHosted is the hosted part of say and render before the render takes
// its lock: directions and delivery set, the cost estimated and held to the
// cap. It returns the lines to speak, and done when --estimate printed.
func prepareHosted(cmd *cobra.Command, h *hostedRun, hf *hostedFlags, lines []line) (_ []line, done bool, err error) {
	lines, directions := directionLines(lines, hf.delivery)
	if !hasSpeech(lines) {
		return nil, false, output.Usage([]string{"the text holds only directions; add words to speak"}, "nothing to say")
	}
	done, err = h.preflight(cmd.Context(), lines, directions, hf.estimate)
	return lines, done, err
}

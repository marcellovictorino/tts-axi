package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/marcellovictorino/tts-axi/internal/audio"
	"github.com/marcellovictorino/tts-axi/internal/engine"
	"github.com/marcellovictorino/tts-axi/internal/hosted"
	"github.com/marcellovictorino/tts-axi/internal/output"
)

// hostedBase is where the speech endpoint lives; tests point it at a
// stand-in server with TTS_AXI_OPENROUTER_BASE.
func hostedBase() string {
	if v := os.Getenv("TTS_AXI_OPENROUTER_BASE"); v != "" {
		return v
	}
	return hosted.DefaultBase
}

// hostedRun is one --hosted render: the model and voice that speak, the
// language, and the cap on what it may cost.
type hostedRun struct {
	Model, Voice, Lang string
	MaxCost            float64
	client             hosted.Client
	cache              hosted.Cache
}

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
	if maxCost <= 0 {
		return nil, output.Usage([]string{"for example --max-cost 1"}, "--max-cost must be more than 0 dollars")
	}
	return &hostedRun{
		Model: model, Voice: voice, Lang: lang, MaxCost: maxCost,
		client: hosted.Client{HTTP: a.deps.HTTP, Base: hostedBase()},
		cache:  hosted.Cache{Dir: a.paths.HostedCacheDir()},
	}, nil
}

// prepare sets each spoken line's text as sent, before any spend: directions
// kept for models that act on them, removed for the rest. A direction the
// model does not know is a usage error.
func (h *hostedRun) prepare(lines []line) error {
	for i, l := range lines {
		if l.IsPause() {
			continue
		}
		sent, err := hosted.Prepare(h.Model, l.Sent)
		if err != nil {
			return output.Usage([]string{"accepted directions: " + joinWords(hosted.KnownDirections()), "or remove the bracket; nothing was spoken or paid for"}, "%v", err)
		}
		lines[i].Sent = sent
	}
	return nil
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
	price, err := h.client.PricePerChar(ctx, h.Model)
	if err != nil {
		return e, output.Fail([]string{"check the model name against https://openrouter.ai/models?output_modalities=speech", "nothing was spoken or paid for"}, "%v", err)
	}
	seen := map[string]bool{}
	for _, l := range lines {
		if l.IsPause() {
			continue
		}
		key := hosted.Key(h.Model, h.Voice, h.Lang, l.Sent)
		if seen[key] {
			continue
		}
		seen[key] = true
		e.Clips++
		if _, ok := h.cache.Path(key); ok {
			e.Cached++
			continue
		}
		e.Chars += hosted.Chars(l.Sent)
	}
	e.PerMillion = price * 1e6
	e.Cost = float64(e.Chars) * price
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
	h.client.Key = os.Getenv(hosted.KeyEnv)
	done := 0
	for i, l := range lines {
		if l.IsPause() {
			continue
		}
		done++
		key := hosted.Key(h.Model, h.Voice, h.Lang, l.Sent)
		src, ok := h.cache.Path(key)
		if !ok {
			if h.client.Key == "" {
				return res, output.Fail([]string{"export " + hosted.KeyEnv + " with an OpenRouter key; tts-axi reads it from the environment and never prints or stores it", "nothing was written"},
					"--hosted needs %s, which is not set", hosted.KeyEnv)
			}
			a.printer.Progress("speaking hosted clip %d of %d", done, todo)
			mp3, err := h.client.Speak(ctx, hosted.Request{Model: h.Model, Voice: h.Voice, Lang: h.Lang, Text: l.Sent})
			if err != nil {
				return res, hostedError(err)
			}
			// Decode before saving, so a reply that is not audio is never kept.
			tmp := filepath.Join(stage, fmt.Sprintf("hosted-%04d.mp3", i+1))
			if err := os.WriteFile(tmp, mp3, 0o644); err != nil {
				return res, output.Fail(nil, "%v", err)
			}
			wav := filepath.Join(stage, fmt.Sprintf("line-%04d.wav", i+1))
			if err := audio.ToReference(ctx, "ffmpeg", tmp, wav); err != nil {
				return res, output.Fail([]string{"nothing was written"}, "OpenRouter's reply for clip %d is not audio: %v", done, err)
			}
			if err := h.cache.Put(key, mp3); err != nil {
				return res, output.Fail(nil, "saving the clip: %v", err)
			}
			res.wavs[i] = wav
		} else {
			res.wavs[i] = filepath.Join(stage, fmt.Sprintf("line-%04d.wav", i+1))
			if err := audio.ToReference(ctx, "ffmpeg", src, res.wavs[i]); err != nil {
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

package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/marcellovictorino/tts-axi/internal/testutil"
)

// styledDeck sets a deck-wide delivery line in its headmatter and a different
// one on slide 2: three spoken clips.
const styledDeck = "---\ntitle: Talk\ndelivery: warm, unhurried\n---\n\n# One\n\n<!-- [warm] Welcome to the talk. [click] Twenty two of twenty two. -->\n\n---\ndelivery: brisk and punchy\n---\n\n# Two\n\n<!-- Second slide. -->\n"

const (
	gemini = "google/gemini-3.8-flash-tts"
)

func (e *env) hostedWith(model, voice, deck string, extra ...string) result {
	return e.run(append([]string{"deck", deck, "--slidev", "--hosted", model, "--voice", voice}, extra...)...)
}

// Intent (TTS-20 slice 3: instruction-style models take a delivery style
// line): Gemini gets the text without directions and the slide's delivery line
// as instructions, the slide's own line winning over the deck's, and no
// ElevenLabs-only option.
func TestInstructionModelGetsTheSlidesDeliveryLine(t *testing.T) {
	e, srv, _ := hostedEnv(t)
	deck := e.write("talk.md", styledDeck)
	e.hostedWith(gemini, "Kore", deck).ok(t)
	type want struct{ text, instr string }
	for i, w := range []want{
		{"Welcome to the talk.", "warm, unhurried"},
		{"Twenty two of twenty two.", "warm, unhurried"},
		{"Second slide.", "brisk and punchy"},
	} {
		q := srv.Requests()[i]
		if q.Text() != w.text || q.Body["instructions"] != w.instr || q.Body["provider"] != nil || q.Body["response_format"] != "wav" {
			t.Errorf("request %d: %+v", i+1, q.Body)
		}
	}
}

// Intent (Grok Voice uses plain text, without delivery instructions).
func TestGrokVoiceUsesPlainTextAndEstimatesCost(t *testing.T) {
	e, srv, _ := hostedEnv(t)
	deck := e.write("talk.md", styledDeck)
	model := "x-ai/grok-voice-tts-1.0"
	r := e.hostedWith(model, "ara", deck, "--estimate").ok(t)
	t.Logf("estimate output:\n%s", r.out)
	if !strings.Contains(r.out, "usd_per_million: \"15.0000\"") || !strings.Contains(r.out, "characters: 58") {
		t.Errorf("unexpected estimate:\n%s", r.out)
	}
	e.hostedWith(model, "ara", deck).ok(t)
	reqs := srv.Requests()
	if len(reqs) != 3 {
		t.Fatalf("got %d requests, want 3", len(reqs))
	}
	for i, text := range []string{"Welcome to the talk.", "Twenty two of twenty two.", "Second slide."} {
		t.Logf("request %d: input=%q instructions=%v format=%v", i+1, reqs[i].Text(), reqs[i].Body["instructions"], reqs[i].Body["response_format"])
		if reqs[i].Text() != text || reqs[i].Body["instructions"] != nil || reqs[i].Body["response_format"] != "mp3" {
			t.Errorf("request %d: %+v", i+1, reqs[i].Body)
		}
	}
}

// Intent (Gemini TTS refuses mp3 and is priced per token): Gemini is asked
// for wav, which decodes and re-times the clicks, and its estimate works the
// per-character price out from the token prices, at 0.0000005/4 for text plus
// 0.000009 times 2.2 audio tokens for each spoken character.
func TestGeminiIsAskedForWavAndPricedFromTokens(t *testing.T) {
	e, srv, _ := hostedEnv(t)
	deck := e.write("talk.md", styledDeck)
	r := e.hostedWith(gemini, "Kore", deck, "--estimate").ok(t)
	// 20 + 25 + 13 characters of text, plus 15, 15 and 16 of delivery lines.
	for _, w := range []string{"usd_per_million: \"19.9250\"", "characters: 104"} {
		if !strings.Contains(r.out, w) {
			t.Errorf("estimate lacks %q:\n%s", w, r.out)
		}
	}
	e.hostedWith(gemini, "Kore", deck).ok(t)
	for i, q := range srv.Requests() {
		if q.Body["response_format"] != "wav" || q.Body["instructions"] == nil {
			t.Errorf("request %d: %+v", i+1, q.Body)
		}
	}
	src, _ := os.ReadFile(filepath.Join(e.narration(), "slidev", "slides.md"))
	if _, cues := readCues(t, string(src), 0); len(cues) != 1 {
		t.Errorf("click cues %v, want one", cues)
	}
}

// Intent (a delivery line is only for models that take instructions): an
// ElevenLabs model neither receives the line nor is the line dropped
// silently.
func TestDeliveryLineIsNotSentToAModelThatTakesDirections(t *testing.T) {
	e, srv, _ := hostedEnv(t)
	deck := e.write("talk.md", styledDeck)
	r := e.hostedWith(turbo, "george", deck).ok(t)
	if !strings.Contains(r.err, "delivery line is not sent") {
		t.Errorf("no word that the delivery line was dropped:\n%s", r.err)
	}
	for i, q := range srv.Requests() {
		if q.Body["instructions"] != nil {
			t.Errorf("request %d carried instructions: %+v", i+1, q.Body)
		}
	}
}

// Intent (--retake re-speaks one step, bypassing its cache entry): a retake
// of slide 1's second step requests only that step's two clips and prices
// them in the estimate; the new clip replaces the saved one, so a later
// render pays for nothing; a failed retake keeps the old clip.
func TestRetakeSpeaksOneStepAgain(t *testing.T) {
	e, srv, deck := hostedEnv(t)
	e.hostedRun(deck).ok(t)
	if n := len(srv.Requests()); n != 4 {
		t.Fatalf("%d requests for the first render, want 4", n)
	}
	r := e.hostedRun(deck, "--retake", "1.2", "--estimate").ok(t)
	// Step 2 holds "[proud] Twenty two of twenty two." and "[curious] Really?".
	for _, w := range []string{"cached: 2", "characters: 50"} {
		if !strings.Contains(r.out, w) {
			t.Errorf("retake estimate lacks %q:\n%s", w, r.out)
		}
	}
	srv.SetFailAt(5)
	e.hostedRun(deck, "--retake", "1.2").fails(t, 1, "answered 429")
	e.hostedRun(deck).ok(t)
	if n := len(srv.Requests()); n != 5 {
		t.Fatalf("%d requests after a failed retake and a plain render, want 5: the failed retake must keep the old clip", n)
	}
	e.hostedRun(deck, "--retake", "1.2").ok(t)
	reqs := srv.Requests()
	if len(reqs) != 7 || reqs[5].Text() != "[proud] Twenty two of twenty two." || reqs[6].Text() != "[curious] Really?" {
		t.Fatalf("a retake of one step sent %d requests in all", len(reqs))
	}
	e.hostedRun(deck).ok(t)
	if n := len(srv.Requests()); n != 7 {
		t.Errorf("a render after a retake sent %d requests in all, want 7", n)
	}
}

// Intent (--retake is checked before any spend): a step that does not exist,
// a malformed one, or --retake without --hosted is a usage error that names
// the steps there are.
func TestRetakeMistakesAreRefusedBeforeAnyRequest(t *testing.T) {
	e, srv, deck := hostedEnv(t)
	e.hostedRun(deck, "--retake", "1.3").fails(t, 2, "spoken steps: 1.1, 1.2, 2.1")
	e.hostedRun(deck, "--retake", "second").fails(t, 2, "slide.step")
	e.run("deck", deck, "--slidev", "--retake", "1.1").fails(t, 2, "--retake applies to --hosted")
	if n := len(srv.Requests()); n != 0 {
		t.Errorf("%d requests before the mistakes were refused", n)
	}
}

// Intent (say gains --hosted): say sends the text with its directions to a
// model that acts on them, shows none in the transcript, runs no local helper,
// and refuses the hosted-only flags without --hosted.
func TestSayHosted(t *testing.T) {
	e, srv, _ := hostedEnv(t)
	jobs := testutil.LogJobs(t)
	e.run("say", "[warm] Good morning. Here is the briefing.", "--hosted", turbo, "--voice", "george").ok(t)
	reqs := srv.Requests()
	if len(reqs) != 1 || reqs[0].Text() != "[warm] Good morning. Here is the briefing." || reqs[0].Body["voice"] != "george" {
		t.Fatalf("requests: %+v", reqs)
	}
	if n := len(jobs()); n != 0 {
		t.Errorf("%d local helper jobs ran", n)
	}
	eps := e.episodes()
	if len(eps) != 1 || strings.Join(eps[0].Engines, ",") != "hosted" {
		t.Fatalf("episodes: %+v", eps)
	}
	tr, _ := os.ReadFile(filepath.Join(e.lib(), eps[0].ID, "transcript.md"))
	if strings.Contains(string(tr), "warm") {
		t.Errorf("the transcript shows a direction:\n%s", tr)
	}
	e.run("say", "Hello", "--delivery", "calm").fails(t, 2, "apply to --hosted")
	e.run("say", "Hello", "--hosted", turbo).fails(t, 2, "needs a hosted voice")
	r := e.run("say", "Hello there.", "--hosted", gemini, "--voice", "Kore", "--delivery", "bright", "--estimate").ok(t)
	if !strings.Contains(r.out, "within_cap: true") || len(srv.Requests()) != 1 {
		t.Errorf("estimate printed or spoke wrongly:\n%s", r.out)
	}
}

// Intent (render gains --hosted): each speaker gets the hosted voice named
// for them with --voice Speaker=voice, everyone else the default one, in one
// episode; the script's own local voice names are not used.
func TestRenderHostedCastsSpeakersFromVoiceFlags(t *testing.T) {
	e, srv, _ := hostedEnv(t)
	script := e.write("show.md", "---\ntitle: Show\nvoices: {Host: Hugh}\n---\nHost: Morning.\n\nGuest: [curious] Hello there.\n")
	e.run("render", script, "--hosted", turbo, "--voice", "george", "--voice", "Guest=sarah").ok(t)
	reqs := srv.Requests()
	if len(reqs) != 2 || reqs[0].Body["voice"] != "george" || reqs[1].Body["voice"] != "sarah" || reqs[1].Text() != "[curious] Hello there." {
		t.Fatalf("requests: %+v", reqs)
	}
}

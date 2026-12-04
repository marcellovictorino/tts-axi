package cmd

import (
	"bytes"
	"context"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/marcellovictorino/tts-axi/internal/engine"
	"github.com/marcellovictorino/tts-axi/internal/hosted"
	"github.com/marcellovictorino/tts-axi/internal/output"
	"github.com/marcellovictorino/tts-axi/internal/script"
	"github.com/marcellovictorino/tts-axi/internal/testutil"
)

// directedDeck is a two-slide Slidev deck whose first slide's notes carry
// delivery directions, one click and a [pause]: four spoken clips.
const directedDeck = "# One\n\n<!-- [warm] Welcome to the talk. [click] [proud] Twenty two of twenty two. [pause 0.5s] [curious] Really? -->\n\n---\n\n# Two\n\n<!-- Second slide. -->\n"

const turbo = "elevenlabs/eleven-v4-turbo"

// hostedEnv points the hosted route at the stand-in server with a key that
// must never appear in an output.
func hostedEnv(t *testing.T) (*env, *testutil.OpenRouter, string) {
	t.Helper()
	e := newEnv(t)
	srv := testutil.StartOpenRouter(t)
	e.hosted = srv.URL
	t.Setenv("OPENROUTER_API_KEY", "sk-or-test-key-123")
	return e, srv, e.write("talk.md", directedDeck)
}

func (e *env) narration() string { return filepath.Join(e.dir, "talk-narration") }

func (e *env) hostedRun(deck string, extra ...string) result {
	args := append([]string{"deck", deck, "--slidev", "--hosted", turbo, "--voice", "george"}, extra...)
	return e.run(args...)
}

// Intent (the captain's ask: a flag that uses a hosted model, local the
// default): deck --hosted speaks each click step as its own paid request,
// sends the directions to a model that acts on them, and re-times the
// clicks from the hosted clips' real lengths. Captions and the transcript
// never show a direction.
func TestHostedDeckSpeaksEachStepAndRetimesFromTheClips(t *testing.T) {
	e, srv, deck := hostedEnv(t)
	jobs := testutil.LogJobs(t)
	r := e.hostedRun(deck).ok(t)
	if !strings.Contains(r.out, "engine: hosted") || !strings.Contains(r.out, "model: "+turbo) {
		t.Errorf("the result does not name the hosted route:\n%s", r.out)
	}
	if n := len(jobs()); n != 0 {
		t.Errorf("%d local helper jobs ran for a hosted render", n)
	}
	reqs := srv.Requests()
	want := []string{"[warm] Welcome to the talk.", "[proud] Twenty two of twenty two.", "[curious] Really?", "Second slide."}
	if len(reqs) != len(want) {
		t.Fatalf("%d speech requests, want %d", len(reqs), len(want))
	}
	for i, w := range want {
		q := reqs[i]
		opts, _ := q.Body["provider"].(map[string]any)["options"].(map[string]any)["elevenlabs"].(map[string]any)
		if q.Text() != w || q.Body["model"] != turbo || q.Body["voice"] != "george" || q.Body["response_format"] != "mp3" ||
			opts["language_code"] != "en" || q.Auth != "Bearer sk-or-test-key-123" {
			t.Errorf("request %d: %+v", i+1, q)
		}
	}
	if strings.Contains(r.out+r.err, "sk-or-test-key-123") {
		t.Error("the key reached an output")
	}

	// The click fires clickLead after the first clip ends. The stand-in's
	// clip is as long as the text it was sent, so a timeline built from the
	// stripped text (20 characters, not 27) would be 0.28 s shorter.
	src, _ := os.ReadFile(filepath.Join(e.narration(), "slidev", "slides.md"))
	_, cues := readCues(t, string(src), 0)
	first := testutil.SpeechLength(want[0]).Seconds() + 2*clipPad.Seconds()
	if len(cues) != 1 || math.Abs(cues[0]-(first+clickLead.Seconds())) > 0.12 {
		t.Errorf("click cues %v, want one near %.2f s", cues, first+clickLead.Seconds())
	}
	tr, _ := os.ReadFile(filepath.Join(e.narration(), "transcript.md"))
	for _, d := range []string{"warm", "proud", "curious"} {
		if strings.Contains(string(tr), d) {
			t.Errorf("the transcript shows the direction %q:\n%s", d, tr)
		}
	}
}

// Intent (the plan: the local voice stays the default, and Phonon would say
// a bracketed word aloud): without --hosted nothing is sent anywhere and the
// local voice receives the notes with the directions removed.
func TestLocalVoiceNeverSpeaksDirectionsAndSendsNothing(t *testing.T) {
	e, srv, deck := hostedEnv(t)
	jobs := testutil.LogJobs(t)
	e.run("deck", deck, "--slidev").ok(t)
	if n := len(srv.Requests()); n != 0 {
		t.Errorf("%d requests reached the hosted service without --hosted", n)
	}
	var spoken []string
	for _, j := range jobs() {
		for _, it := range j.Items {
			spoken = append(spoken, it.Text)
		}
	}
	if got := strings.Join(spoken, "|"); got != "Welcome to the talk.|Twenty two of twenty two.|Really?|Second slide." {
		t.Errorf("the local voice was given %q", got)
	}
}

// Intent (cost estimate and cap): --estimate prints characters, saved clips
// and cost, needs no key and speaks nothing; a render over --max-cost is
// refused before a single paid request.
func TestHostedEstimateAndCostCap(t *testing.T) {
	e, srv, deck := hostedEnv(t)
	t.Setenv("OPENROUTER_API_KEY", "")
	r := e.hostedRun(deck, "--estimate").ok(t)
	// 27 + 33 + 17 + 13 characters at $40 per million.
	for _, w := range []string{"characters: 90", "clips: 4", "cached: 0", "cost_usd: \"0.0036\"", "within_cap: true"} {
		if !strings.Contains(r.out, w) {
			t.Errorf("estimate lacks %q:\n%s", w, r.out)
		}
	}
	t.Setenv("OPENROUTER_API_KEY", "sk-or-test-key-123")
	e.hostedRun(deck, "--max-cost", "0.001").fails(t, 1, "over the --max-cost")
	if n := len(srv.Requests()); n != 0 {
		t.Errorf("%d paid requests before the cap refused the render", n)
	}
	if _, err := os.Stat(e.narration()); err == nil {
		t.Error("a refused render wrote the narration")
	}
	e.hostedRun(deck, "--max-cost", "0.01").ok(t)
}

// Intent (cache and retakes: edit one slide, pay only for what changed): a
// clip is saved by model, voice, language and text.
func TestHostedClipsAreSavedByWhatMadeThem(t *testing.T) {
	e, srv, deck := hostedEnv(t)
	e.hostedRun(deck).ok(t)
	e.hostedRun(deck).ok(t)
	if n := len(srv.Requests()); n != 4 {
		t.Fatalf("%d requests after a repeat render, want 4", n)
	}
	r := e.hostedRun(deck, "--estimate").ok(t)
	if !strings.Contains(r.out, "cached: 4") || !strings.Contains(r.out, "cost_usd: \"0.0000\"") {
		t.Errorf("estimate after a render:\n%s", r.out)
	}
	e.write("talk.md", strings.Replace(directedDeck, "Second slide.", "Another slide.", 1))
	e.hostedRun(deck).ok(t)
	reqs := srv.Requests()
	if len(reqs) != 5 || reqs[4].Text() != "Another slide." {
		t.Errorf("an edit to one step sent %d requests in all", len(reqs))
	}
	e.run("deck", deck, "--slidev", "--hosted", turbo, "--voice", "liam").ok(t)
	if n := len(srv.Requests()); n != 9 {
		t.Errorf("a new voice sent %d requests in all, want 9: it must not reuse another voice's clips", n)
	}
}

// Intent (failure mid-deck: nothing written, paid clips kept): a refusal
// after two clips writes no narration, keeps the two paid clips, and the
// retry pays only for the other two. The failure output holds no key.
func TestHostedFailureMidDeckKeepsPaidClips(t *testing.T) {
	e, srv, deck := hostedEnv(t)
	srv.SetFailAt(3)
	r := e.hostedRun(deck).fails(t, 1, "answered 429")
	// The stand-in's 429 body echoes the key; no provider text may be printed.
	if strings.Contains(r.out+r.err, "sk-or-test-key-123") || strings.Contains(r.out+r.err, "rate limited") {
		t.Errorf("provider text reached an error:\n%s%s", r.out, r.err)
	}
	if _, err := os.Stat(e.narration()); err == nil {
		t.Error("a failed render wrote the narration")
	}
	if len(e.episodes()) != 0 {
		t.Error("a failed render reached the library")
	}
	saved, _ := filepath.Glob(filepath.Join(e.dir, "tts", "cache", "hosted", "*.mp3"))
	if len(saved) != 2 {
		t.Errorf("%d clips saved after the failure, want the 2 that were paid for", len(saved))
	}
	e.hostedRun(deck).ok(t)
	if n := len(srv.Requests()); n != 5 {
		t.Errorf("%d requests in all, want 3 then 2", n)
	}
}

// Intent (key handling): the key comes from OPENROUTER_API_KEY; without it
// a render fails before any request, with a help line, and doctor reports
// presence without the value.
func TestHostedNeedsTheKeyAndDoctorNeverPrintsIt(t *testing.T) {
	e, srv, deck := hostedEnv(t)
	t.Setenv("OPENROUTER_API_KEY", "")
	e.hostedRun(deck).fails(t, 1, "OPENROUTER_API_KEY")
	if n := len(srv.Requests()); n != 0 {
		t.Errorf("%d requests without a key", n)
	}
	t.Setenv("OPENROUTER_API_KEY", "sk-or-test-key-123")
	r := e.run("doctor")
	if !strings.Contains(r.out, "OPENROUTER_API_KEY is set") || strings.Contains(r.out+r.err, "sk-or-test-key-123") {
		t.Errorf("doctor:\n%s", r.out)
	}
}

// Intent (direction handling per model): a model with tags gets the
// directions it knows and refuses others before any spend; a model without
// tags gets plain text.
func TestHostedDirectionsFollowTheModel(t *testing.T) {
	e, srv, deck := hostedEnv(t)
	bad := e.write("bad.md", strings.Replace(directedDeck, "[warm]", "[sparkly]", 1))
	e.hostedRun(bad).fails(t, 2, "[sparkly] is not a direction")
	if n := len(srv.Requests()); n != 0 {
		t.Errorf("%d requests for an unknown direction", n)
	}
	e.run("deck", deck, "--slidev", "--hosted", "elevenlabs/eleven-flash-v2.5", "--voice", "george").ok(t)
	for _, q := range srv.Requests() {
		if strings.Contains(q.Text(), "[") {
			t.Errorf("a model without tags was sent %q", q.Text())
		}
	}
}

// Intent (opt-in only): --hosted needs a voice and a supported model, and
// --speed is refused with it (an empty --speed= too); its companions need
// --hosted; a [hosted] voice and cap in config.toml fill in what a run leaves
// out.
func TestHostedFlagMistakes(t *testing.T) {
	e, srv, deck := hostedEnv(t)
	e.run("deck", deck, "--hosted", turbo, "--voice", "george", "--speed", "0.2").fails(t, 2, "--speed does not apply to --hosted")
	e.run("deck", deck, "--hosted", turbo, "--voice", "george", "--speed=").fails(t, 2, "--speed does not apply to --hosted")
	e.run("deck", deck, "--slidev", "--hosted", turbo, "--voice", "george", "--speed", "0.2").fails(t, 2, "--speed does not apply to --hosted")
	e.run("deck", deck, "--slidev", "--hosted", turbo).fails(t, 2, "needs a hosted voice")
	e.run("deck", deck, "--slidev", "--hosted", "heygen/heygen-voice-1", "--voice", "nadine").fails(t, 2, "only for ElevenLabs")
	e.run("deck", deck, "--slidev", "--estimate").fails(t, 2, "apply to --hosted")
	e.run("deck", deck, "--slidev", "--max-cost", "2").fails(t, 2, "apply to --hosted")
	e.run("deck", deck, "--slidev", "--hosted", turbo, "--voice", "george", "--max-cost", "0").fails(t, 2, "more than 0 dollars")
	cfg := filepath.Join(e.dir, "config", "tts-axi", "config.toml")
	if err := os.MkdirAll(filepath.Dir(cfg), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfg, []byte("[hosted]\nvoice = \"alice\"\nmax_cost = 0.001\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r := e.run("deck", deck, "--slidev", "--hosted", turbo, "--estimate").ok(t)
	if !strings.Contains(r.out, "voice: alice") || !strings.Contains(r.out, "within_cap: false") {
		t.Errorf("config defaults not applied:\n%s", r.out)
	}
	if n := len(srv.Requests()); n != 0 {
		t.Errorf("%d requests from mistakes and estimates", n)
	}
}

// Intent (review: the key and the notes go only to OpenRouter): a redirect
// from the service is not followed, so neither the key nor the notes reach
// another address.
func TestHostedDoesNotFollowRedirects(t *testing.T) {
	e, srv, deck := hostedEnv(t)
	elsewhere := testutil.StartOpenRouter(t)
	srv.SetRedirect(elsewhere.URL + "/audio/speech")
	e.hostedRun(deck).fails(t, 1, "answered 307")
	if n := len(elsewhere.Requests()); n != 0 {
		t.Errorf("%d requests followed a redirect, carrying the key and the notes", n)
	}
	// A malformed Location makes Go's client fail with the header's text in
	// its error; provider text must not reach the output.
	srv.SetRedirect("http://sk-or-leaky-host:bad port/x")
	r := e.hostedRun(deck).fails(t, 1, "could not reach OpenRouter")
	if strings.Contains(r.out+r.err, "leaky-host") {
		t.Errorf("a redirect's text reached the output:\n%s%s", r.out, r.err)
	}
}

// Intent (valid spending limits, the approved cap): a price that is not a
// finite number, or a model with none, refuses the render before any request.
func TestHostedRefusesAnUnusablePrice(t *testing.T) {
	e, srv, deck := hostedEnv(t)
	e.run("deck", deck, "--slidev", "--hosted", "elevenlabs/eleven-nan-price", "--voice", "george").fails(t, 1, "no usable price")
	e.run("deck", deck, "--slidev", "--hosted", "elevenlabs/eleven-unlisted", "--voice", "george").fails(t, 1, "lists no speech model")
	for _, cap := range []string{"NaN", "Inf"} {
		e.hostedRun(deck, "--max-cost", cap).fails(t, 2, "--max-cost")
	}
	if n := len(srv.Requests()); n != 0 {
		t.Errorf("%d requests with an unusable price or cap", n)
	}
}

// Intent (the cap holds when a saved clip goes between the estimate and the
// render): clip B is saved when the command estimates, so the estimate is
// $0.0006 for clip A against a $0.001 cap. B is deleted while the render
// waits for its lock. The render recounts under the lock, finds the deck is
// now $0.0012, and refuses before paying for A. Reusing the first estimate
// would pay for A and refuse only at B.
func TestHostedRenderRecountsMissingClipsUnderItsLock(t *testing.T) {
	e, srv, _ := hostedEnv(t)
	a := &App{deps: Deps{}}
	var out, errOut strings.Builder
	a.printer, _ = output.NewPrinter(&out, &errOut, "toon", false)
	cache := hosted.Cache{Dir: filepath.Join(e.dir, "cache")}
	h := &hostedRun{Model: turbo, Voice: "george", Lang: "en", MaxCost: 0.001,
		client: hosted.Client{Base: srv.URL}, cache: cache}
	lines := []line{
		{Segment: script.Segment{Text: "x"}, Sent: strings.Repeat("a", 15)},
		{Segment: script.Segment{Text: "y"}, Sent: strings.Repeat("b", 15)},
	}
	keyB := hosted.Key(turbo, "george", "en", lines[1].Sent, "")
	if err := cache.Put(keyB, mustMP3(t, lines[1].Sent)); err != nil {
		t.Fatal(err)
	}
	est, err := h.estimate(context.Background(), lines)
	if err != nil || est.Cached != 1 || est.Cost > h.MaxCost {
		t.Fatalf("the first estimate should fit the cap with one clip saved: %+v, %v", est, err)
	}
	if err := os.Remove(filepath.Join(cache.Dir, keyB)); err != nil {
		t.Fatal(err)
	}
	if _, err := speakHosted(context.Background(), a, e.dir, lines, h); err == nil || !strings.Contains(err.Error(), "over the --max-cost") {
		t.Errorf("speakHosted: %v", err)
	}
	if n := len(srv.Requests()); n != 0 {
		t.Errorf("%d requests were paid for before the deck was found over the cap", n)
	}
}

// Intent (the review: a reply is checked before it is trusted): a reply that
// is not an mp3 is refused and never saved as a clip.
func TestHostedRefusesAReplyThatIsNotAnMP3(t *testing.T) {
	e, srv, deck := hostedEnv(t)
	for _, reply := range [][]byte{testutil.SpeechWAV("Welcome to the talk."), []byte("<html>not audio</html>")} {
		srv.SetReply(reply)
		e.hostedRun(deck).fails(t, 1, "not usable audio")
	}
	if saved, _ := filepath.Glob(filepath.Join(e.dir, "tts", "cache", "hosted", "*")); len(saved) != 0 {
		t.Errorf("a bad reply was saved: %v", saved)
	}
}

// Intent (the review: a direction typo is refused before spend, whichever
// model and wherever it sits): a step that holds only a direction, and an
// accented one, are checked too, for a model that removes directions as well.
func TestHostedChecksEveryDirection(t *testing.T) {
	e, srv, _ := hostedEnv(t)
	for name, notes := range map[string]string{
		"alone":    "One. [click] [sparkly] [click] Three.",
		"accented": "One. [chaleureux] Two.",
	} {
		deck := e.write(name+".md", "# One\n\n<!-- "+notes+" -->\n")
		e.run("deck", deck, "--slidev", "--hosted", "elevenlabs/eleven-flash-v2.5", "--voice", "george").fails(t, 2, "is not a direction")
	}
	if n := len(srv.Requests()); n != 0 {
		t.Errorf("%d requests for unknown directions", n)
	}
}

// Intent (the review: hosted video shows no direction): the published
// captions and transcript carry the spoken words without the directions.
func TestHostedVideoCaptionsHaveNoDirections(t *testing.T) {
	e, _, deck := hostedEnv(t)
	testutil.SetNodeVersion(t, engine.SlidevNode)
	testutil.InstallSlidev(t, filepath.Join(e.dir, "tts"))
	e.run("deck", deck, "--video", "--hosted", turbo, "--voice", "george").ok(t)
	srt, err := os.ReadFile(filepath.Join(e.narration(), "captions.srt"))
	if err != nil {
		t.Fatal(err)
	}
	tr, err := os.ReadFile(filepath.Join(e.narration(), "transcript.md"))
	if err != nil {
		t.Fatal(err)
	}
	for name, b := range map[string][]byte{"captions.srt": srt, "transcript.md": tr} {
		if !strings.Contains(string(b), "Welcome to the talk.") {
			t.Errorf("%s lacks the words:\n%s", name, b)
		}
		for _, d := range []string{"warm", "proud", "curious"} {
			if strings.Contains(string(b), d) {
				t.Errorf("%s shows the direction %q", name, d)
			}
		}
	}
}

// Intent (the cap holds when a saved clip goes during the render): clip B is
// saved when the render prices the deck, so $0.0006 for clip A fits a $0.0007
// cap. B is deleted while A is being paid for; B would now cost $0.0006 more,
// so the per-request check stops it after the one request.
func TestHostedCapHoldsForAClipLostMidRender(t *testing.T) {
	e, srv, _ := hostedEnv(t)
	a := &App{deps: Deps{}}
	var out, errOut strings.Builder
	a.printer, _ = output.NewPrinter(&out, &errOut, "toon", false)
	cache := hosted.Cache{Dir: filepath.Join(e.dir, "cache")}
	h := &hostedRun{Model: turbo, Voice: "george", Lang: "en", MaxCost: 0.0007,
		client: hosted.Client{Base: srv.URL}, cache: cache}
	lines := []line{
		{Segment: script.Segment{Text: "x"}, Sent: strings.Repeat("a", 15)},
		{Segment: script.Segment{Text: "y"}, Sent: strings.Repeat("b", 15)},
	}
	keyB := hosted.Key(turbo, "george", "en", lines[1].Sent, "")
	if err := cache.Put(keyB, mustMP3(t, lines[1].Sent)); err != nil {
		t.Fatal(err)
	}
	srv.SetOnSpeech(func() { _ = os.Remove(filepath.Join(cache.Dir, keyB)) })
	if _, err := speakHosted(context.Background(), a, e.dir, lines, h); err == nil || !strings.Contains(err.Error(), "over the --max-cost") {
		t.Errorf("speakHosted: %v", err)
	}
	if n := len(srv.Requests()); n != 1 {
		t.Errorf("%d requests, want only clip A", n)
	}
}

// mustMP3 makes an mp3 of a text the way the stand-in does.
func mustMP3(t *testing.T, text string) []byte {
	t.Helper()
	cmd := exec.Command("ffmpeg", "-v", "error", "-f", "wav", "-i", "-", "-f", "mp3", "-")
	cmd.Stdin = bytes.NewReader(testutil.SpeechWAV(text))
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// Intent (review: provider text never reaches the output): a reply whose body
// cannot be read, here a chunked body with a malformed trailer that carries a
// marker, is reported with a local message only.
func TestHostedUnreadableReplyShowsNoProviderText(t *testing.T) {
	e, srv, deck := hostedEnv(t)
	srv.SetRawReply("HTTP/1.1 200 OK\r\nContent-Type: audio/mpeg\r\nTransfer-Encoding: chunked\r\n\r\n0\r\nsk-or-leaky-trailer\r\n\r\n")
	r := e.hostedRun(deck).fails(t, 1, "could not read OpenRouter's answer")
	if strings.Contains(r.out+r.err, "leaky-trailer") {
		t.Errorf("provider text reached the output:\n%s%s", r.out, r.err)
	}
}

// Intent (review: one price lookup per render): a render reads the model list
// once, so a second fetch cannot add a failure point or mistake a changed
// quote for a lost clip.
func TestHostedRenderReadsThePriceOnce(t *testing.T) {
	e, srv, deck := hostedEnv(t)
	e.hostedRun(deck).ok(t)
	if n := srv.ModelRequests(); n != 1 {
		t.Errorf("%d model-list requests for one render, want 1", n)
	}
}

// Intent (the approved plan: the stand-in serves one real recorded ElevenLabs
// clip): the mp3 in testdata is a real Eleven v4 Turbo reply through
// OpenRouter (3.36 s, 44.1 kHz mono, an ID3 tag, a Lavf encoder tag), unlike
// the clips ffmpeg makes for the other tests. The render accepts it, caches
// the reply as sent, and times the click from its measured length.
func TestHostedRenderAcceptsARecordedElevenLabsReply(t *testing.T) {
	e, srv, _ := hostedEnv(t)
	clip, err := os.ReadFile(filepath.Join("testdata", "elevenlabs-v4-turbo-recorded.mp3"))
	if err != nil {
		t.Fatal(err)
	}
	srv.SetReply(clip)
	deck := e.write("recorded.md", "# One\n\n<!-- Hello, this is a short test of the hosted voice. [click] Second. -->\n")
	e.hostedRun(deck).ok(t)

	saved, _ := filepath.Glob(filepath.Join(e.dir, "tts", "cache", "hosted", "*.mp3"))
	if len(saved) != 2 {
		t.Fatalf("%d cached clips, want 2: %v", len(saved), saved)
	}
	found := false
	for _, p := range saved {
		if b, _ := os.ReadFile(p); string(b) == string(clip) {
			found = true
		}
	}
	if !found {
		t.Error("the recorded reply was not cached as sent")
	}

	src, _ := os.ReadFile(filepath.Join(e.dir, "recorded-narration", "slidev", "slides.md"))
	_, cues := readCues(t, string(src), 0)
	// The fixture's first and last samples at or above the trim threshold
	// (500 of 32767), measured by a separate decode at 24 kHz, leave 3.188 s
	// once 60 ms of padding is kept; the click fires clickLead after that.
	const trimmed = 3.188
	want := trimmed + clickLead.Seconds()
	if len(cues) != 1 || math.Abs(cues[0]-want) > 0.02 {
		t.Errorf("click cues %v, want one near %.3f s (the trimmed %.3f s plus the click lead)", cues, want, trimmed)
	}
}

// Intent (slice 2: the say-as list applies to both voices): the local voice
// and the hosted voice are given the respelled words, directions survive for
// the hosted one, and captions and the transcript keep the words as written.
func TestSayAsAppliesToBothVoicesButNotCaptions(t *testing.T) {
	e, srv, _ := hostedEnv(t)
	deck := e.write("say.md", "---\nsay: {Slidev: slide dev}\n---\n\n# One\n\n<!-- [warm] Welcome to Slidev. [click] Slidev again. -->\n")

	jobs := testutil.LogJobs(t)
	e.run("deck", deck, "--slidev").ok(t)
	var spoken []string
	for _, j := range jobs() {
		for _, it := range j.Items {
			spoken = append(spoken, it.Text)
		}
	}
	if got := strings.Join(spoken, "|"); got != "Welcome to slide dev.|slide dev again." {
		t.Errorf("the local voice was given %q", got)
	}

	e.hostedRun(deck, "--out", filepath.Join(e.dir, "hosted-out")).ok(t)
	var sent []string
	for _, q := range srv.Requests() {
		sent = append(sent, q.Text())
	}
	if got := strings.Join(sent, "|"); got != "[warm] Welcome to slide dev.|slide dev again." {
		t.Errorf("the hosted voice was sent %q", got)
	}
	tr, err := os.ReadFile(filepath.Join(e.dir, "hosted-out", "transcript.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(tr), "Welcome to Slidev.") || strings.Contains(string(tr), "slide dev") {
		t.Errorf("the transcript does not keep the written words:\n%s", tr)
	}
}

// plainDeck is a two-slide plain deck for the game's build: slide one's notes
// have two paragraphs and a direction, slide two has a different direction.
const plainDeck = "# One\n\n<!-- [softly] Time for bed, little one.\n\n[playful] Sweet dreams! -->\n\n---\n\n# Two\n\n<!-- [cheerful] Good morning. -->\n"

// Intent (the captain's ask: use ElevenLabs for the game's cheerful lines,
// which tools/build_voice.py builds as plain decks and reads from
// slides/slide-N.mp3): a plain deck accepts --hosted, speaks every paragraph
// as a paid request with its direction, keeps one clip per slide, runs no
// local helper and never prints the key.
func TestHostedPlainDeckKeepsOneClipPerSlide(t *testing.T) {
	e, srv, _ := hostedEnv(t)
	jobs := testutil.LogJobs(t)
	deck := e.write("plain.md", plainDeck)
	r := e.run("deck", deck, "--hosted", turbo, "--voice", "lily").ok(t)
	if !strings.Contains(r.out, "engine: hosted") || strings.Contains(r.out+r.err, "sk-or-test-key-123") {
		t.Errorf("result:\n%s%s", r.out, r.err)
	}
	if n := len(jobs()); n != 0 {
		t.Errorf("%d local helper jobs ran for a hosted render", n)
	}
	var got []string
	for _, q := range srv.Requests() {
		if q.Body["voice"] != "lily" || q.Body["model"] != turbo {
			t.Errorf("request %+v", q)
		}
		got = append(got, q.Text())
	}
	want := "[softly] Time for bed, little one.|[playful] Sweet dreams!|[cheerful] Good morning."
	if strings.Join(got, "|") != want {
		t.Errorf("requests %q, want %q", got, want)
	}
	eps := e.episodes()
	if len(eps) != 1 {
		t.Fatalf("%d episodes", len(eps))
	}
	dir := filepath.Join(e.lib(), eps[0].ID)
	// The stand-in's clip is as long as the text it was sent, so each slide's
	// file must be as long as its own paragraphs: swapped or empty clips differ.
	pad := 2 * clipPad.Seconds()
	slide1 := testutil.SpeechLength("[softly] Time for bed, little one.").Seconds() + testutil.SpeechLength("[playful] Sweet dreams!").Seconds() + 2*pad
	slide2 := testutil.SpeechLength("[cheerful] Good morning.").Seconds() + pad
	for n, want := range map[string]float64{"slides/slide-01.mp3": slide1, "slides/slide-02.mp3": slide2} {
		got, _ := probe(t, filepath.Join(dir, n))
		if math.Abs(got-want) > 0.4 {
			t.Errorf("%s lasts %.2f s, want about %.2f s", n, got, want)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "deck.mp3")); err != nil {
		t.Error(err)
	}
	tr, err := os.ReadFile(filepath.Join(dir, "transcript.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{"Time for bed, little one.", "Sweet dreams!", "Good morning."} {
		if !strings.Contains(string(tr), w) {
			t.Errorf("the transcript lacks %q:\n%s", w, tr)
		}
	}
	for _, d := range []string{"softly", "playful", "cheerful"} {
		if strings.Contains(string(tr), d) {
			t.Errorf("the transcript shows the direction %q", d)
		}
	}
}

// Intent (the plan: plain decks reuse the same cap, estimate and cache, and
// the local voice is the default): a plain deck's estimate needs no key and
// speaks nothing, a render over --max-cost is refused before any payment, a
// repeat render pays nothing, and without --hosted nothing leaves the Mac.
func TestHostedPlainDeckSharesTheCapAndCache(t *testing.T) {
	e, srv, _ := hostedEnv(t)
	deck := e.write("plain.md", plainDeck)
	t.Setenv("OPENROUTER_API_KEY", "")
	// 34 + 23 + 24 characters at $40 per million.
	r := e.run("deck", deck, "--hosted", turbo, "--voice", "lily", "--estimate").ok(t)
	for _, w := range []string{"characters: 81", "clips: 3", "cached: 0", "cost_usd: \"0.0032\"", "within_cap: true"} {
		if !strings.Contains(r.out, w) {
			t.Errorf("estimate lacks %q:\n%s", w, r.out)
		}
	}
	t.Setenv("OPENROUTER_API_KEY", "sk-or-test-key-123")
	e.run("deck", deck, "--hosted", turbo, "--voice", "lily", "--max-cost", "0.001").fails(t, 1, "over the --max-cost")
	if len(srv.Requests()) != 0 || len(e.episodes()) != 0 {
		t.Error("a refused render paid for or wrote something")
	}
	e.run("deck", deck, "--hosted", turbo, "--voice", "lily").ok(t)
	e.run("deck", deck, "--hosted", turbo, "--voice", "lily").ok(t)
	if n := len(srv.Requests()); n != 3 {
		t.Errorf("%d requests after a repeat render, want 3", n)
	}

	e.run("deck", deck).ok(t)
	if n := len(srv.Requests()); n != 3 {
		t.Errorf("a local render reached the hosted service: %d requests", n)
	}
}

// Intent (the review: --hosted extends the route only): a local plain deck
// speaks bracketed text as written, so a literal [Appendix] is not dropped.
func TestLocalPlainDeckKeepsBracketedText(t *testing.T) {
	e, srv, _ := hostedEnv(t)
	jobs := testutil.LogJobs(t)
	deck := e.write("literal.md", "# One\n\n<!-- See [Appendix] for more. -->\n")
	e.run("deck", deck).ok(t)
	var spoken []string
	for _, j := range jobs() {
		for _, it := range j.Items {
			spoken = append(spoken, it.Text)
		}
	}
	if got := strings.Join(spoken, "|"); got != "See [Appendix] for more." {
		t.Errorf("the local voice was given %q", got)
	}
	if n := len(srv.Requests()); n != 0 {
		t.Errorf("%d hosted requests", n)
	}
}

// Intent (the game's bedtime and kid tags): softly and playful are accepted
// directions, and a typo beside them is still refused before any spend.
func TestHostedPlainDeckRefusesAnUnknownDirectionBeforeSpend(t *testing.T) {
	e, srv, _ := hostedEnv(t)
	deck := e.write("typo.md", strings.Replace(plainDeck, "[playful]", "[playfull]", 1))
	e.run("deck", deck, "--hosted", turbo, "--voice", "lily").fails(t, 2, "[playfull] is not a direction")
	alone := e.write("alone.md", "# One\n\n<!-- Hello.\n\n[sparkly] -->\n")
	e.run("deck", alone, "--hosted", turbo, "--voice", "lily").fails(t, 2, "[sparkly] is not a direction")
	if n := len(srv.Requests()); n != 0 {
		t.Errorf("%d requests for an unknown direction", n)
	}
}

// Intent (the review: a plain deck's help must not send people to an option
// they cannot use): --retake on a plain deck names steps, which only Slidev
// decks have, so it is refused before any spend with a way forward.
func TestHostedPlainDeckRefusesRetakeBeforeSpend(t *testing.T) {
	e, srv, _ := hostedEnv(t)
	deck := e.write("plain.md", plainDeck)
	r := e.run("deck", deck, "--hosted", turbo, "--voice", "lily", "--retake", "1.1").fails(t, 2, "applies to --slidev decks")
	if !strings.Contains(r.out+r.err, "add --slidev for a Slidev deck") {
		t.Errorf("no way forward in:\n%s%s", r.out, r.err)
	}
	if n := len(srv.Requests()); n != 0 || len(e.episodes()) != 0 {
		t.Errorf("%d speech requests, %d episodes for a refused retake", n, len(e.episodes()))
	}
}

// Intent (the review: advice follows the deck's format): a Slidev deck whose
// notes hold only a pause has no spoken step, but it is still Slidev, so
// --retake gets the shared missing-step error, not plain-deck advice.
func TestHostedSlidevPauseOnlyRetakeKeepsTheStepError(t *testing.T) {
	e, srv, _ := hostedEnv(t)
	deck := e.write("pause.md", "# One\n\n<!-- [pause 1s] -->\n")
	r := e.run("deck", deck, "--slidev", "--hosted", turbo, "--voice", "lily", "--retake", "1.1").fails(t, 2, "is not a spoken step")
	if strings.Contains(r.out+r.err, "add --slidev") {
		t.Errorf("plain-deck advice for a Slidev deck:\n%s%s", r.out, r.err)
	}
	if n := len(srv.Requests()); n != 0 {
		t.Errorf("%d speech requests", n)
	}
}

// Intent (the game's Italian neighbour: ElevenLabs speaks Italian, Phonon
// does not): --lang it works with an ElevenLabs model on say, render and
// deck, sends language_code it, and a second run is served from the cache.
func TestHostedItalianIsSpokenAndCached(t *testing.T) {
	e, srv, deck := hostedEnv(t)
	out := filepath.Join(e.dir, "ciao.mp3")
	e.run("say", "Ciao a tutti.", "--hosted", turbo, "--voice", "george", "--lang", "it", "--out", out).ok(t)
	e.write("it.md", "---\nlang: it\n---\n\nBuongiorno.\n")
	e.run("render", filepath.Join(e.dir, "it.md"), "--hosted", turbo, "--voice", "george", "--out", filepath.Join(e.dir, "it.mp3")).ok(t)
	e.hostedRun(deck, "--lang", "it").ok(t)
	for i, q := range srv.Requests() {
		opts, _ := q.Body["provider"].(map[string]any)["options"].(map[string]any)["elevenlabs"].(map[string]any)
		if opts["language_code"] != "it" {
			t.Errorf("request %d asked for language %v, want it", i+1, opts["language_code"])
		}
	}
	if n := len(srv.Requests()); n != 6 {
		t.Fatalf("%d requests, want 6 (1 say, 1 render, 4 deck clips)", n)
	}
	e.run("say", "Ciao a tutti.", "--hosted", turbo, "--voice", "george", "--lang", "it", "--out", out).ok(t)
	e.hostedRun(deck, "--lang", "it").ok(t)
	if n := len(srv.Requests()); n != 6 {
		t.Errorf("repeating the Italian runs sent %d requests in all, want the cache to serve them", n)
	}
	// The same words in English are a different clip: the language is in the key.
	e.run("say", "Ciao a tutti.", "--hosted", turbo, "--voice", "george", "--out", out).ok(t)
	if n := len(srv.Requests()); n != 7 {
		t.Errorf("the English run sent %d requests in all, want 7", n)
	}
}

// Intent (estimate and cap unchanged): an Italian estimate speaks nothing and
// an Italian run over --max-cost is refused before any request.
func TestHostedItalianEstimateAndCap(t *testing.T) {
	e, srv, deck := hostedEnv(t)
	r := e.hostedRun(deck, "--lang", "it", "--estimate").ok(t)
	if !strings.Contains(r.out, "characters: 90") || !strings.Contains(r.out, "cost_usd: \"0.0036\"") {
		t.Errorf("Italian estimate:\n%s", r.out)
	}
	e.hostedRun(deck, "--lang", "it", "--max-cost", "0.001").fails(t, 1, "over the --max-cost")
	if n := len(srv.Requests()); n != 0 {
		t.Errorf("%d requests before the Italian estimate and the cap", n)
	}
}

// Intent (the local voices keep refusing Italian; only ElevenLabs takes it):
// Italian is a usage error without --hosted, with a model that ignores the
// language, and in a local script's front matter; an unknown code is refused
// with --hosted too. Nothing is sent and no helper runs.
func TestItalianIsRefusedOffTheElevenLabsRoute(t *testing.T) {
	e, srv, deck := hostedEnv(t)
	jobs := testutil.LogJobs(t)
	e.run("say", "Ciao", "--lang", "it").fails(t, 2, "valid languages: en, pt, fr, es, de")
	e.run("deck", deck, "--slidev", "--lang", "it").fails(t, 2, "unknown --lang")
	e.run("voices", "--lang", "it").fails(t, 2, "valid languages: en, pt, fr, es, de")
	e.run("say", "Ciao", "--hosted", "google/gemini-3.8-flash-tts", "--voice", "Kore", "--lang", "it").fails(t, 2, "valid languages: en, pt, fr, es, de")
	e.write("it.md", "---\nlang: it\n---\n\nBuongiorno.\n")
	e.run("render", filepath.Join(e.dir, "it.md")).fails(t, 2, "unknown lang")
	e.run("say", "--file", e.write("front.md", "---\nlang: it\n---\n\nBuongiorno."), "--out", filepath.Join(e.dir, "x.mp3")).fails(t, 2, "valid languages: en, pt, fr, es, de")
	e.run("say", "Ciao", "--hosted", turbo, "--voice", "george", "--lang", "xx").fails(t, 2, "valid languages: en, pt, fr, es, de, it")
	if n := len(srv.Requests()) + len(jobs()); n != 0 {
		t.Errorf("%d requests or helper jobs from refused runs", n)
	}
}

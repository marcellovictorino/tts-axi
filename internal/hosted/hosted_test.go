package hosted

import "testing"

// Intent (direction removal: Phonon would say a bracketed word aloud, and
// captions must not show one; unrelated local text stays as written): a
// direction goes with the spaces around it, nothing else changes, and a
// bracketed number is not a direction.
func TestStripRemovesDirectionsOnly(t *testing.T) {
	for in, want := range map[string]string{
		"[warm] Welcome to the talk.":     "Welcome to the talk.",
		"Well [sighs] , that is it.":      "Well, that is it.",
		"See reference [1] for details.":  "See reference [1] for details.",
		"[laughs softly] [proud] Twenty.": "Twenty.",
		"[curious]":                       "",
		"Bonjour : ça va ?  Oui !":        "Bonjour : ça va ?  Oui !",
		"Dites [chaleureux] bonjour.":     "Dites bonjour.",
	} {
		if got := Strip(in); got != want {
			t.Errorf("Strip(%q) = %q, want %q", in, got, want)
		}
	}
}

// Intent (unknown directions are refused before any spend, for every model):
// Check refuses an unlisted direction whichever model is chosen; Prepare keeps
// directions for v3 and v4, removes them for other ElevenLabs models, and
// refuses a model tts-axi cannot prepare text for.
func TestDirectionsFollowTheModel(t *testing.T) {
	for _, m := range []string{"elevenlabs/eleven-v3", "elevenlabs/eleven-flash-v2.5"} {
		if err := Check(m, Directions("[Warm] Hi. [sparkly] [laughs harder]")); err == nil || err.Error() != "[sparkly] is not a direction "+m+" acts on" {
			t.Errorf("%s: %v", m, err)
		}
	}
	if got, err := Prepare("elevenlabs/eleven-v4-turbo", "[Warm] Hello. [laughs harder] Ha."); err != nil || got != "[Warm] Hello. [laughs harder] Ha." {
		t.Errorf("v4 turbo: %q, %v", got, err)
	}
	if got, err := Prepare("elevenlabs/eleven-multilingual-v2", "[warm] Hi."); err != nil || got != "Hi." {
		t.Errorf("multilingual v2: %q, %v", got, err)
	}
	if _, err := Prepare("heygen/heygen-voice-1", "Hi."); err == nil {
		t.Error("a model tts-axi cannot prepare text for was accepted")
	}
}

// Intent (Grok Voice uses plain text; Fish is no longer supported).
func TestGrokRemovesDirectionsAndFishIsRefused(t *testing.T) {
	model := "x-ai/grok-voice-tts-1.0"
	if got, err := Prepare(model, "[warm] Hello there."); err != nil || got != "Hello there." {
		t.Errorf("Grok: %q, %v", got, err)
	}
	if TakesInstructions(model) {
		t.Error("Grok must not receive instructions")
	}
	if _, err := PolicyFor("fish-audio/s2.1-pro"); err == nil {
		t.Error("Fish should be refused")
	}
}

// Intent (cache): two clips differing in any one of model, voice, language or
// text have different keys, including when the parts shift between fields.
func TestKeySeparatesEveryPart(t *testing.T) {
	base := Key("m", "v", "en", "text", "")
	for name, k := range map[string]string{
		"model": Key("m2", "v", "en", "text", ""), "voice": Key("m", "v2", "en", "text", ""),
		"lang": Key("m", "v", "fr", "text", ""), "text": Key("m", "v", "en", "text2", ""), "instructions": Key("m", "v", "en", "text", "warm"),
		"shifted": Key("mv", "", "en", "text", ""),
	} {
		if k == base {
			t.Errorf("changing %s did not change the key", name)
		}
	}
}

// Intent (TTS-20 slice 3: instruction-style models take a delivery line, not
// inline directions): Gemini and OpenAI receive the text with
// directions removed and take instructions; ElevenLabs and Grok do not.
func TestInstructionModelsGetPlainTextAndTakeInstructions(t *testing.T) {
	for _, m := range []string{"google/gemini-3.8-flash-tts", "openai/gpt-4o-mini-tts"} {
		if got, err := Prepare(m, "[warm] Hi there."); err != nil || got != "Hi there." {
			t.Errorf("%s: %q, %v", m, got, err)
		}
		if !TakesInstructions(m) {
			t.Errorf("%s should take instructions", m)
		}
	}
	for _, m := range []string{"elevenlabs/eleven-v4-turbo", "elevenlabs/eleven-flash-v2.5", "x-ai/grok-voice-tts-1.0"} {
		if TakesInstructions(m) {
			t.Errorf("%s should not take instructions", m)
		}
	}
}

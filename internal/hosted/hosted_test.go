package hosted

import "testing"

// Intent (direction removal: Phonon would say a bracketed word aloud, and
// captions must not show one): a direction goes, the words and punctuation
// around it stay, and a bracketed number is not a direction.
func TestStripRemovesDirectionsOnly(t *testing.T) {
	for in, want := range map[string]string{
		"[warm] Welcome  to the talk.":    "Welcome to the talk.",
		"Well [sighs] , that is it.":      "Well, that is it.",
		"See reference [1] for details.":  "See reference [1] for details.",
		"[laughs softly] [proud] Twenty.": "Twenty.",
		"[curious]":                       "",
	} {
		if got := Strip(in); got != want {
			t.Errorf("Strip(%q) = %q, want %q", in, got, want)
		}
	}
}

// Intent (unknown directions are a usage error before any spend): v3 and v4
// models keep known directions and refuse others; other ElevenLabs models
// get plain text; a non-ElevenLabs model is refused.
func TestPrepareFollowsTheModel(t *testing.T) {
	got, err := Prepare("elevenlabs/eleven-v4-turbo", "[Warm]  Hello. [laughs harder] Ha.")
	if err != nil || got != "[Warm] Hello. [laughs harder] Ha." {
		t.Errorf("v4 turbo: %q, %v", got, err)
	}
	if _, err := Prepare("elevenlabs/eleven-v3", "[sparkly] Hi."); err == nil {
		t.Error("an unknown direction was accepted")
	}
	if got, err := Prepare("elevenlabs/eleven-multilingual-v2", "[warm] Hi."); err != nil || got != "Hi." {
		t.Errorf("multilingual v2: %q, %v", got, err)
	}
	if _, err := Prepare("openai/gpt-4o-mini-tts", "Hi."); err == nil {
		t.Error("a model tts-axi cannot prepare text for was accepted")
	}
}

// Intent (cache): two clips differing in any one of model, voice, language or
// text have different keys, including when the parts shift between fields.
func TestKeySeparatesEveryPart(t *testing.T) {
	base := Key("m", "v", "en", "text")
	for name, k := range map[string]string{
		"model": Key("m2", "v", "en", "text"), "voice": Key("m", "v2", "en", "text"),
		"lang": Key("m", "v", "fr", "text"), "text": Key("m", "v", "en", "text2"),
		"shifted": Key("mv", "", "en", "text"),
	} {
		if k == base {
			t.Errorf("changing %s did not change the key", name)
		}
	}
}

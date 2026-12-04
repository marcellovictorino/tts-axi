package hosted

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// A direction is a short bracketed word or phrase that tells an expressive
// voice how to say what follows: [warm], [laughs softly]. tts-axi's own
// [pause] marker, and in a Slidev deck [click], are parsed before text reaches
// this file, so a bracket seen here is a direction; in a plain deck a [click]
// is not parsed and is refused as an unknown direction. Digits are excluded so that a
// citation such as [1] is left alone.
var directionRE = regexp.MustCompile(`\[\s*(\p{L}[\p{L} '’-]*?)\s*\]`)

var spaceRE = regexp.MustCompile(`\s+`)

// Strip removes the directions from a text, for voices that would say them
// aloud and for captions and transcripts. A text without directions comes
// back untouched; otherwise only the spaces around each direction change.
func Strip(text string) string {
	idx := directionRE.FindAllStringIndex(text, -1)
	if idx == nil {
		return text
	}
	var b strings.Builder
	last := 0
	for _, m := range idx {
		b.WriteString(strings.TrimRight(text[last:m[0]], " \t"))
		last = m[1]
		rest := strings.TrimLeft(text[last:], " \t")
		last = len(text) - len(rest)
		// One space joins the words either side; none before punctuation.
		if b.Len() > 0 && rest != "" && !strings.ContainsRune(",.;:!?", []rune(rest)[0]) {
			b.WriteByte(' ')
		}
	}
	b.WriteString(text[last:])
	return strings.TrimSpace(b.String())
}

// Directions lists the directions in a text, lower-cased, in order.
func Directions(text string) []string {
	var out []string
	for _, m := range directionRE.FindAllStringSubmatch(text, -1) {
		out = append(out, strings.ToLower(spaceRE.ReplaceAllString(m[1], " ")))
	}
	return out
}

// known is the set of directions the ElevenLabs v3 and v4 models act on. An
// unlisted word would be spoken or ignored, and either way the clip is paid
// for, so tts-axi refuses before any spend. To allow another, add it here.
var known = map[string]bool{}

func init() {
	for _, d := range []string{
		"angry", "calm", "cheerful", "chuckles", "clears throat", "confident", "crying", "curious",
		"excited", "exhales", "gasps", "gentle", "happy", "hesitant", "laughs", "laughs harder",
		"laughing", "mischievously", "nervous", "playful", "proud", "sad", "sarcastic", "serious", "shouts",
		"sighs", "snorts", "softly", "starts laughing", "surprised", "thoughtful", "warm", "whispering",
		"whispers", "wheezing",
	} {
		known[d] = true
	}
}

// KnownDirections lists the accepted directions, sorted, for help lines.
func KnownDirections() []string {
	out := make([]string, 0, len(known))
	for d := range known {
		out = append(out, d)
	}
	sort.Strings(out)
	return out
}

// Policy says how a model gets directions: sent as written, removed, or
// removed with the delivery line sent as instructions.
type Policy int

const (
	// Remove strips directions before sending: the model has no tags.
	Remove Policy = iota
	// Pass sends directions as written.
	Pass
	// Instruct removes directions from the text, because the model would
	// read them aloud, and sends the delivery line as its instructions
	// (Gemini, OpenAI).
	Instruct
)

// PolicyFor returns how a model treats directions, or an error for a model
// tts-axi does not know how to prepare text for.
func PolicyFor(model string) (Policy, error) {
	for _, family := range []string{"google/", "openai/"} {
		if name, ok := strings.CutPrefix(model, family); ok && name != "" {
			return Instruct, nil
		}
	}
	if name, ok := strings.CutPrefix(model, "x-ai/"); ok && name != "" {
		return Remove, nil
	}
	name, ok := strings.CutPrefix(model, "elevenlabs/")
	if !ok || name == "" {
		return Remove, fmt.Errorf("tts-axi prepares text only for ElevenLabs (elevenlabs/...), Google (google/...), OpenAI (openai/...) and xAI (x-ai/...) models, not %q", model)
	}
	switch {
	case strings.HasPrefix(name, "eleven-v3"), strings.HasPrefix(name, "eleven-v4"):
		return Pass, nil
	}
	return Remove, nil
}

// Check refuses any direction the models do not know, whichever model is
// chosen: an unknown bracket is most likely a typo, and nothing should be paid
// for until it is fixed.
func Check(model string, directions []string) error {
	var bad []string
	for _, d := range directions {
		if !known[d] {
			bad = append(bad, "["+d+"]")
		}
	}
	if len(bad) > 0 {
		return fmt.Errorf("%s is not a direction %s acts on", strings.Join(bad, ", "), model)
	}
	return nil
}

// Prepare returns the text to send for a model: directions kept for a model
// that acts on them, removed for the rest (an instruct model gets its style
// from the delivery line instead). It assumes Check has passed.
func Prepare(model, text string) (string, error) {
	p, err := PolicyFor(model)
	if err != nil {
		return "", err
	}
	if p == Pass {
		return text, nil
	}
	return Strip(text), nil
}

// TakesLanguage says whether a model is told the clip's language, which is
// what lets it speak a language the local voices cannot.
func TakesLanguage(model string) bool { return strings.HasPrefix(model, "elevenlabs/") }

// TakesInstructions says whether a model acts on a delivery line.
func TakesInstructions(model string) bool {
	p, err := PolicyFor(model)
	return err == nil && p == Instruct
}

package script

import "testing"

// Intent (slice 2: a deck-level say-as list): a name a voice would misread is
// replaced by how to say it, whole words only, ignoring case, once, and never
// inside a [direction].
func TestApplySay(t *testing.T) {
	say := map[string]string{"Slidev": "slide dev", "tts-axi": "T T S axi", "tts-axi docs": "the docs", "Go": "golang"}
	for _, c := range []struct{ in, want string }{
		{"Slidev decks, made with tts-axi.", "slide dev decks, made with T T S axi."},
		{"slidev and SLIDEV", "slide dev and slide dev"},
		{"Google and Gopher go on", "Google and Gopher golang on"},
		{"Read the tts-axi docs.", "Read the the docs."},
		{"[Slidev] Slidev", "[Slidev] slide dev"},
		{"No names here.", "No names here."},
	} {
		if got := ApplySay(c.in, say); got != c.want {
			t.Errorf("ApplySay(%q) = %q, want %q", c.in, got, c.want)
		}
	}
	// A spoken form that contains another entry's word is not replaced again.
	if got := ApplySay("Go", map[string]string{"Go": "go lang", "lang": "language"}); got != "go lang" {
		t.Errorf("a replacement was replaced again: %q", got)
	}
}

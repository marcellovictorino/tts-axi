package script

import (
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// ApplySay replaces each word or name in say with how it is pronounced:
// Slidev becomes "slide dev", so a voice that would misread it says it right.
// Matching ignores case and needs whole words, so "Go" leaves "Google" alone.
// Replacements are made in one pass, so a spoken form is never replaced again,
// and text inside a [direction] is left alone, since a hosted voice reads it
// as an instruction.
func ApplySay(text string, say map[string]string) string {
	if len(say) == 0 || text == "" {
		return text
	}
	terms := make([]string, 0, len(say))
	for k := range say {
		terms = append(terms, k)
	}
	// Longest first, so "tts-axi docs" wins over "tts-axi" at the same place.
	sort.Slice(terms, func(i, j int) bool {
		if len(terms[i]) != len(terms[j]) {
			return len(terms[i]) > len(terms[j])
		}
		return terms[i] < terms[j]
	})
	quoted := make([]string, len(terms))
	for i, t := range terms {
		quoted[i] = regexp.QuoteMeta(t)
	}
	re := regexp.MustCompile(`(?i)` + strings.Join(quoted, "|"))
	lower := make(map[string]string, len(say))
	for k, v := range say {
		lower[strings.ToLower(k)] = v
	}

	var b strings.Builder
	last := 0
	for _, m := range re.FindAllStringIndex(text, -1) {
		if m[0] < last || !wholeWord(text, m[0], m[1]) || inDirection(text, m[0]) {
			continue
		}
		b.WriteString(text[last:m[0]])
		b.WriteString(lower[strings.ToLower(text[m[0]:m[1]])])
		last = m[1]
	}
	b.WriteString(text[last:])
	return b.String()
}

func wordRune(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' }

// wholeWord reports whether text[from:to] is not part of a longer word.
func wholeWord(text string, from, to int) bool {
	if r, _ := utf8.DecodeLastRuneInString(text[:from]); from > 0 && wordRune(r) {
		return false
	}
	if r, _ := utf8.DecodeRuneInString(text[to:]); to < len(text) && wordRune(r) {
		return false
	}
	return true
}

// inDirection reports whether position i sits inside an open [bracket].
func inDirection(text string, i int) bool {
	open := strings.LastIndexByte(text[:i], '[')
	return open >= 0 && !strings.ContainsRune(text[open:i], ']')
}

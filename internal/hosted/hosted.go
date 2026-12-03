// Package hosted speaks text through OpenRouter's speech endpoint, the opt-in
// alternative to the local voices. Text leaves the Mac only when a person
// passes --hosted; nothing here is a fallback for a local failure.
package hosted

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/marcellovictorino/tts-axi/internal/config"
)

// DefaultBase is OpenRouter's API root.
const DefaultBase = "https://openrouter.ai/api/v1"

// KeyEnv is the environment variable the API key is read from. The key is
// never written to a file or an output.
const KeyEnv = "OPENROUTER_API_KEY"

// Client talks to the speech endpoint. Base is replaced in tests by a local
// stand-in server.
type Client struct {
	HTTP *http.Client
	Base string
	Key  string
}

// Request is one clip: a model, a voice, the language and the text as sent,
// and for models that take them, delivery instructions.
type Request struct {
	Model, Voice, Lang, Text, Instructions string
}

// Format is the audio format a model is asked for. Gemini TTS refuses mp3 and
// answers wav; every other model answers mp3.
func Format(model string) string {
	if strings.HasPrefix(model, "google/") {
		return "wav"
	}
	return "mp3"
}

// StatusError is a refusal from the service. It carries the status only: the
// reply's body is provider text that can echo the request, so it is never
// printed.
type StatusError struct{ Status int }

func (e *StatusError) Error() string { return fmt.Sprintf("OpenRouter answered %d", e.Status) }

func (c Client) base() string {
	if c.Base != "" {
		return strings.TrimRight(c.Base, "/")
	}
	return DefaultBase
}

// client refuses redirects: the key and the notes go to the address tts-axi
// was given and nowhere a reply points to.
func (c Client) client() *http.Client {
	base := c.HTTP
	if base == nil {
		base = http.DefaultClient
	}
	cp := *base
	cp.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &cp
}

// maxReply bounds one reply: an mp3 clip is a few hundred kilobytes, and
// Gemini's wav (24 kHz mono, 48 KB a second) is capped by its provider at 32 MiB.
const maxReply = 32 << 20

// Speak returns the audio for one clip, in the model's Format.
func (c Client) Speak(ctx context.Context, r Request) ([]byte, error) {
	body := map[string]any{
		"model": r.Model, "input": r.Text, "voice": r.Voice, "response_format": Format(r.Model),
	}
	if r.Instructions != "" {
		body["instructions"] = r.Instructions
	}
	if r.Lang != "" && strings.HasPrefix(r.Model, "elevenlabs/") {
		// ElevenLabs reads the language from this option; without it a
		// non-English deck would be spoken with English rules.
		body["provider"] = map[string]any{"options": map[string]any{"elevenlabs": map[string]any{"language_code": r.Lang}}}
	}
	data, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base()+"/audio/speech", bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.Key)
	req.Header.Set("Content-Type", "application/json")
	return c.do(req)
}

func (c Client) do(req *http.Request) ([]byte, error) {
	resp, err := c.client().Do(req)
	if err != nil {
		// The error is not wrapped: for a malformed redirect it quotes the
		// reply's own Location header, which is provider text.
		if cerr := req.Context().Err(); cerr != nil {
			return nil, cerr
		}
		return nil, errors.New("could not reach OpenRouter")
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, &StatusError{Status: resp.StatusCode}
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxReply+1))
	if err != nil {
		// Not wrapped: a malformed body or trailer is quoted in the error.
		if cerr := req.Context().Err(); cerr != nil {
			return nil, cerr
		}
		return nil, errors.New("could not read OpenRouter's answer")
	}
	if len(data) > maxReply {
		return nil, fmt.Errorf("OpenRouter's answer is larger than %d MiB", maxReply>>20)
	}
	return data, nil
}

// audioTokensPerChar bounds the audio tokens a token-priced model (Gemini)
// bills for each character spoken: at about 13 characters a second and 25
// audio tokens a second it is 1.9, rounded up so the estimate errs high.
const audioTokensPerChar = 2.2

// charsPerToken converts the text's own token price to a character price.
const charsPerToken = 4

// PricePerChar reads a speech model's price for one character of input from
// OpenRouter's model list. The list is public, so an estimate needs no key.
// Most models are priced per character of input. A model that also lists a
// completion price (Gemini) bills per token of input and of audio output, so
// its price is worked out per character from the two token prices; that is an
// estimate, which the cap treats like any other.
func (c Client) PricePerChar(ctx context.Context, model string) (float64, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base()+"/models?"+url.Values{"output_modalities": {"speech"}}.Encode(), nil)
	if err != nil {
		return 0, err
	}
	data, err := c.do(req)
	if err != nil {
		return 0, err
	}
	var list struct {
		Data []struct {
			ID      string `json:"id"`
			Pricing struct {
				Prompt     string `json:"prompt"`
				Completion string `json:"completion"`
			} `json:"pricing"`
		} `json:"data"`
	}
	if err := json.Unmarshal(data, &list); err != nil {
		return 0, fmt.Errorf("reading OpenRouter's model list: %w", err)
	}
	for _, m := range list.Data {
		if m.ID != model {
			continue
		}
		p, err := strconv.ParseFloat(m.Pricing.Prompt, 64)
		// ParseFloat accepts "NaN" and "Inf", which would defeat the cap.
		if err != nil || p < 0 || math.IsNaN(p) || math.IsInf(p, 0) {
			return 0, fmt.Errorf("OpenRouter lists no usable price for %s", model)
		}
		if m.Pricing.Completion == "" || m.Pricing.Completion == "0" {
			return p, nil
		}
		out, err := strconv.ParseFloat(m.Pricing.Completion, 64)
		if err != nil || out < 0 || math.IsNaN(out) || math.IsInf(out, 0) {
			return 0, fmt.Errorf("OpenRouter lists no usable price for %s", model)
		}
		return p/charsPerToken + out*audioTokensPerChar, nil
	}
	return 0, fmt.Errorf("OpenRouter lists no speech model %s", model)
}

// Cache keeps each paid clip by what made it, so a repeat render, a retry
// after a failure and an edit to one step pay only for the clips that changed.
type Cache struct{ Dir string }

// Key names a clip: the model, voice, language, text as sent and delivery
// instructions, with the audio format as its extension.
func Key(model, voice, lang, sent, instructions string) string {
	h := sha256.New()
	for _, part := range []string{Format(model), model, voice, lang, sent, instructions} {
		// A length prefix keeps ("ab","c") and ("a","bc") apart.
		fmt.Fprintf(h, "%d:%s;", len(part), part)
	}
	return hex.EncodeToString(h.Sum(nil)) + "." + Format(model)
}

func (c Cache) path(key string) string { return filepath.Join(c.Dir, key) }

// Path returns the saved clip's file when there is one.
func (c Cache) Path(key string) (string, bool) {
	p := c.path(key)
	fi, err := os.Stat(p)
	return p, err == nil && fi.Size() > 0
}

// Put saves a clip, replacing the one with the same key.
func (c Cache) Put(key string, mp3 []byte) error {
	if err := os.MkdirAll(c.Dir, 0o755); err != nil {
		return err
	}
	return config.WriteFileAtomic(c.path(key), mp3, 0o644)
}

// Chars counts the characters OpenRouter bills for a clip: its text, and any
// delivery instructions (Fish adds them to the text it bills).
func Chars(text, instructions string) int {
	return utf8.RuneCountInString(text) + utf8.RuneCountInString(instructions)
}

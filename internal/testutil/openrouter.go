package testutil

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"sync"
	"testing"
)

// SpeechRequest is one POST to the stand-in's /audio/speech.
type SpeechRequest struct {
	Auth string
	Body map[string]any
}

// Text is the request's input.
func (r SpeechRequest) Text() string { s, _ := r.Body["input"].(string); return s }

// OpenRouter is a local stand-in for OpenRouter's speech API: the model list
// with prices and the speech endpoint. It answers each speech request with an
// mp3 whose length follows the text (SpeechLength), the way a real clip's
// length follows the words, and records what it was asked. Real replies are
// paid for, so no test calls the service.
type OpenRouter struct {
	URL string

	mu       sync.Mutex
	requests []SpeechRequest
	// The fields below are set with the Set methods, which share the lock
	// the handler reads them under.
	failAt     int
	redirectTo string
	onSpeech   func()
	reply      []byte
	rawReply   string
	models     int
}

// SetFailAt answers the n-th speech request with 429 and a body that echoes
// the request's credentials, as a careless provider might.
func (o *OpenRouter) SetFailAt(n int) { o.mu.Lock(); o.failAt = n; o.mu.Unlock() }

// SetRedirect answers every speech request with a redirect to url.
func (o *OpenRouter) SetRedirect(url string) { o.mu.Lock(); o.redirectTo = url; o.mu.Unlock() }

// SetOnSpeech runs f as each speech request arrives, to change the world
// mid-render.
func (o *OpenRouter) SetOnSpeech(f func()) { o.mu.Lock(); o.onSpeech = f; o.mu.Unlock() }

// SetReply replaces the mp3 the stand-in answers with.
func (o *OpenRouter) SetReply(b []byte) { o.mu.Lock(); o.reply = b; o.mu.Unlock() }

// SetRawReply answers every speech request with these bytes written straight
// to the connection, to serve a response Go's HTTP client cannot parse.
func (o *OpenRouter) SetRawReply(s string) { o.mu.Lock(); o.rawReply = s; o.mu.Unlock() }

// ModelRequests counts the requests for the model list.
func (o *OpenRouter) ModelRequests() int { o.mu.Lock(); defer o.mu.Unlock(); return o.models }

// openRouterPrices are the prompt and completion prices as OpenRouter lists
// them. ElevenLabs and Fish are priced per character of input ($40 per
// million for the Turbo and Flash models, $80 for v4, $15 for Fish) with no
// completion price; Gemini is priced per token of input and of audio output.
var openRouterPrices = map[string][2]string{
	"elevenlabs/eleven-v4-turbo":   {"0.00004", "0"},
	"elevenlabs/eleven-v4":         {"0.00008", "0"},
	"elevenlabs/eleven-flash-v2.5": {"0.00004", "0"},
	"fish-audio/s2.1-pro":          {"0.000015", "0"},
	"google/gemini-3.8-flash-tts":  {"0.0000005", "0.000009"},
	// A catalogue entry whose price would defeat a cost cap.
	"elevenlabs/eleven-nan-price": {"NaN", "0"},
}

// StartOpenRouter serves the stand-in until the test ends.
func StartOpenRouter(t *testing.T) *OpenRouter {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg is not installed")
	}
	o := &OpenRouter{}
	mux := http.NewServeMux()
	mux.HandleFunc("/models", func(w http.ResponseWriter, r *http.Request) {
		o.mu.Lock()
		o.models++
		o.mu.Unlock()
		var list []map[string]any
		for id, p := range openRouterPrices {
			list = append(list, map[string]any{"id": id, "pricing": map[string]string{"prompt": p[0], "completion": p[1]}})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": list})
	})
	mux.HandleFunc("/audio/speech", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, "bad body", http.StatusBadRequest)
			return
		}
		o.mu.Lock()
		onSpeech := o.onSpeech
		o.mu.Unlock()
		if onSpeech != nil {
			onSpeech()
		}
		o.mu.Lock()
		o.requests = append(o.requests, SpeechRequest{Auth: r.Header.Get("Authorization"), Body: body})
		n := len(o.requests)
		fail := o.failAt > 0 && n == o.failAt
		redirect, raw, reply := o.redirectTo, o.rawReply, o.reply
		o.mu.Unlock()
		if raw != "" {
			conn, buf, err := w.(http.Hijacker).Hijack()
			if err != nil {
				return
			}
			_, _ = buf.WriteString(raw)
			_ = buf.Flush()
			_ = conn.Close()
			return
		}
		if redirect != "" {
			http.Redirect(w, r, redirect, http.StatusTemporaryRedirect)
			return
		}
		if fail {
			http.Error(w, `{"error":"rate limited","echo":"`+r.Header.Get("Authorization")+`"}`, http.StatusTooManyRequests)
			return
		}
		if reply != nil {
			_, _ = w.Write(reply)
			return
		}
		text, _ := body["input"].(string)
		// Gemini TTS refuses mp3, as the real service does, and answers wav.
		model, _ := body["model"].(string)
		format, _ := body["response_format"].(string)
		if strings.HasPrefix(model, "google/") != (format == "wav") {
			http.Error(w, "unsupported response_format", http.StatusBadRequest)
			return
		}
		if format == "wav" {
			w.Header().Set("Content-Type", "audio/wav")
			_, _ = w.Write(SpeechWAV(text))
			return
		}
		cmd := exec.Command("ffmpeg", "-v", "error", "-f", "wav", "-i", "-", "-f", "mp3", "-")
		cmd.Stdin = bytes.NewReader(SpeechWAV(text))
		out, err := cmd.Output()
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "audio/mpeg")
		_, _ = io.Copy(w, bytes.NewReader(out))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	o.URL = srv.URL
	return o
}

// Requests returns the speech requests so far.
func (o *OpenRouter) Requests() []SpeechRequest {
	o.mu.Lock()
	defer o.mu.Unlock()
	return append([]SpeechRequest(nil), o.requests...)
}

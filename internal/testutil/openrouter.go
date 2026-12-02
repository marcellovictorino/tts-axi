package testutil

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os/exec"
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
	// FailAt, when above zero, answers the FailAt-th speech request with 429
	// and a body that echoes the request's credentials, as a careless
	// provider might.
	FailAt int
	// RedirectTo, when set, answers every speech request with a redirect.
	RedirectTo string
	// OnSpeech, when set, runs as each speech request arrives, to change the
	// world mid-render.
	OnSpeech func()
	// Reply, when set, replaces the mp3 the stand-in answers with.
	Reply []byte
}

// Prices are dollars per character, as OpenRouter lists them: $40 per million
// characters for the Turbo and Flash models, $80 for v4.
var openRouterPrices = map[string]string{
	"elevenlabs/eleven-v4-turbo":   "0.00004",
	"elevenlabs/eleven-v4":         "0.00008",
	"elevenlabs/eleven-flash-v2.5": "0.00004",
	// A catalogue entry whose price would defeat a cost cap.
	"elevenlabs/eleven-nan-price": "NaN",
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
		var list []map[string]any
		for id, p := range openRouterPrices {
			list = append(list, map[string]any{"id": id, "pricing": map[string]string{"prompt": p, "completion": "0"}})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": list})
	})
	mux.HandleFunc("/audio/speech", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, "bad body", http.StatusBadRequest)
			return
		}
		if o.OnSpeech != nil {
			o.OnSpeech()
		}
		o.mu.Lock()
		o.requests = append(o.requests, SpeechRequest{Auth: r.Header.Get("Authorization"), Body: body})
		n := len(o.requests)
		fail := o.FailAt > 0 && n == o.FailAt
		redirect := o.RedirectTo
		o.mu.Unlock()
		if redirect != "" {
			http.Redirect(w, r, redirect, http.StatusTemporaryRedirect)
			return
		}
		if fail {
			http.Error(w, `{"error":"rate limited","echo":"`+r.Header.Get("Authorization")+`"}`, http.StatusTooManyRequests)
			return
		}
		o.mu.Lock()
		reply := o.Reply
		o.mu.Unlock()
		if reply != nil {
			_, _ = w.Write(reply)
			return
		}
		text, _ := body["input"].(string)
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

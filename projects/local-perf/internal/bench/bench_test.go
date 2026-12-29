package bench

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// newFakeFermionChat serves one streamed /v1/chat/completions response in
// the shape the real Fermion server produces: role, reasoning_content
// deltas, content deltas, then a terminal chunk carrying usage and
// fermion_stats, then [DONE]. It records the request body.
func newFakeFermionChat(t *testing.T, auth *string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*auth = r.Header.Get("Authorization")
		if r.URL.Path != "/v1/chat/completions" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		chunk := func(v any) {
			b, _ := json.Marshal(v)
			_, _ = w.Write([]byte("data: " + string(b) + "\n\n"))
			w.(http.Flusher).Flush()
		}
		chunk(map[string]any{"choices": []map[string]any{{"delta": map[string]any{"role": "assistant", "content": ""}}}})
		chunk(map[string]any{"choices": []map[string]any{{"delta": map[string]any{"reasoning_content": "Let"}}}})
		chunk(map[string]any{"choices": []map[string]any{{"delta": map[string]any{"reasoning_content": " me think."}}}})
		chunk(map[string]any{"choices": []map[string]any{{"delta": map[string]any{"content": "Hello"}}}})
		chunk(map[string]any{"choices": []map[string]any{{"delta": map[string]any{"content": " there"}}}})
		chunk(map[string]any{
			"choices": []map[string]any{{"delta": map[string]any{}, "finish_reason": "stop"}},
			"usage": map[string]any{
				"prompt_tokens": 36, "completion_tokens": 8, "total_tokens": 44,
			},
			"fermion_stats": map[string]any{
				"prompt_tokens": 36, "prefill_new_tokens": 36, "cached_tokens": 0,
				"cache_source": "cold", "restore_ms": 0.0, "completion_tokens": 8,
				"prefill_s": 1.065, "spec_active": false, "spec_mode": "off",
				"decode_tok_s": 7.42,
			},
		})
		_, _ = w.Write([]byte("data: [DONE]\n\n"))
	}))
}

func TestRunFermionStream(t *testing.T) {
	var auth string
	srv := newFakeFermionChat(t, &auth)
	defer srv.Close()

	res, err := Run(Options{
		BaseURL:   srv.URL,
		Model:     "neutrino-2",
		Prompt:    "Say hello",
		Timeout:   10 * time.Second,
		MaxTokens: 8,
		APIKey:    "fermion-local",
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Text != "Hello there" {
		t.Errorf("Text = %q, want %q", res.Text, "Hello there")
	}
	if res.Thinking != "Let me think." {
		t.Errorf("Thinking = %q, want %q", res.Thinking, "Let me think.")
	}
	if res.Tokens != 8 {
		t.Errorf("Tokens = %d, want 8", res.Tokens)
	}
	if res.PromptTokens != 36 {
		t.Errorf("PromptTokens = %d, want 36", res.PromptTokens)
	}
	if res.TTFT <= 0 || res.TTFT > res.Total {
		t.Errorf("TTFT %v should be in (0, Total=%v]", res.TTFT, res.Total)
	}
	if auth != "Bearer fermion-local" {
		t.Errorf("Authorization = %q, want %q", auth, "Bearer fermion-local")
	}
	fs := res.FermionStats
	if fs == nil {
		t.Fatal("FermionStats is nil, want parsed fermion_stats block")
	}
	if fs.PrefillSeconds != 1.065 || fs.DecodeTokSec != 7.42 || fs.PromptTokens != 36 || fs.Completion != 8 {
		t.Errorf("FermionStats = %+v, want prompt 36, completion 8, prefill 1.065, decode 7.42", fs)
	}
}

func TestRunForwardsSamplingOptions(t *testing.T) {
	var gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var raw map[string]any
		_ = json.NewDecoder(r.Body).Decode(&raw)
		gotBody = raw["model"].(string)
		if raw["temperature"] != 0.7 {
			t.Errorf("temperature = %v, want 0.7", raw["temperature"])
		}
		if raw["top_p"] != 0.9 {
			t.Errorf("top_p = %v, want 0.9", raw["top_p"])
		}
		if raw["seed"] != float64(42) {
			t.Errorf("seed = %v, want 42", raw["seed"])
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"ok\"}}],\"usage\":{\"prompt_tokens\":1,\"completion_tokens\":1}}\n\ndata: [DONE]\n\n"))
	}))
	defer srv.Close()

	temp, topP, seed := 0.7, 0.9, 42
	res, err := Run(Options{
		BaseURL: srv.URL, Model: "m", Prompt: "p",
		Timeout: 10 * time.Second, MaxTokens: 4,
		Temperature: &temp, TopP: &topP, Seed: &seed,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if gotBody != "m" {
		t.Errorf("model = %q, want m", gotBody)
	}
	if res.Tokens != 1 || res.Text != "ok" {
		t.Errorf("result = %+v, want 1 token %q", res, "ok")
	}
	if res.FermionStats != nil {
		t.Errorf("FermionStats = %+v, want nil for non-fermion server", res.FermionStats)
	}
}

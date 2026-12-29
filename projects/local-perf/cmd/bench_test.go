package cmd

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestNormalizeBaseURL(t *testing.T) {
	cases := map[string]string{
		"http://127.0.0.1:8000":       "http://127.0.0.1:8000",
		"http://127.0.0.1:8000/":      "http://127.0.0.1:8000",
		"http://127.0.0.1:8000/v1":    "http://127.0.0.1:8000",
		"http://127.0.0.1:8000/v1/":   "http://127.0.0.1:8000",
		"http://127.0.0.1:8000/v1//":  "http://127.0.0.1:8000",
		"http://localhost:11434/v1":   "http://localhost:11434",
		"http://127.0.0.1:1234/api":   "http://127.0.0.1:1234/api",
		"http://127.0.0.1:8000/v1foo": "http://127.0.0.1:8000/v1foo",
	}
	for in, want := range cases {
		if got := normalizeBaseURL(in); got != want {
			t.Errorf("normalizeBaseURL(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestResolveBackendFermion(t *testing.T) {
	t.Setenv("FERMIN_HOST", "")

	backend, url, err := resolveBackend(benchConfig{backend: "fermion"})
	if err != nil {
		t.Fatalf("resolveBackend fermion: %v", err)
	}
	if backend != "fermion" || url != "http://127.0.0.1:8000" {
		t.Errorf("got (%q, %q), want (fermion, http://127.0.0.1:8000)", backend, url)
	}

	// Explicit --url wins, with /v1 normalized away.
	_, url, err = resolveBackend(benchConfig{backend: "fermion", baseURL: "http://127.0.0.1:8000/v1/"})
	if err != nil || url != "http://127.0.0.1:8000" {
		t.Errorf("explicit /v1 url: got (%q, %v), want http://127.0.0.1:8000", url, err)
	}

	// FERMIN_HOST wins over the default when --url is unset.
	t.Setenv("FERMIN_HOST", "http://127.0.0.1:9000/v1")
	_, url, err = resolveBackend(benchConfig{backend: "fermion"})
	if err != nil || url != "http://127.0.0.1:9000" {
		t.Errorf("FERMIN_HOST: got (%q, %v), want http://127.0.0.1:9000", url, err)
	}
}

func TestResolveBackendUnknown(t *testing.T) {
	if _, _, err := resolveBackend(benchConfig{backend: "bogus"}); err == nil {
		t.Fatal("resolveBackend(bogus) should error")
	}
}

func TestDefaultAPIKey(t *testing.T) {
	if got := defaultAPIKey("fermion", ""); got != "fermion-local" {
		t.Errorf("defaultAPIKey(fermion, \"\") = %q, want fermion-local", got)
	}
	if got := defaultAPIKey("fermion", "custom"); got != "custom" {
		t.Errorf("defaultAPIKey(fermion, custom) = %q, want custom", got)
	}
	if got := defaultAPIKey("ollama", ""); got != "" {
		t.Errorf("defaultAPIKey(ollama, \"\") = %q, want empty", got)
	}
	if got := defaultAPIKey("llamacpp", ""); got != "" {
		t.Errorf("defaultAPIKey(llamacpp, \"\") = %q, want empty", got)
	}
}

func TestDefaultFermionModel(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"object": "list",
			"data":   []map[string]any{{"id": "neutrino-2", "owned_by": "fermion-research"}},
		})
	}))
	defer srv.Close()
	if got, err := defaultFermionModel(srv.URL); err != nil || got != "neutrino-2" {
		t.Errorf("defaultFermionModel = (%q, %v), want (neutrino-2, nil)", got, err)
	}

	// Unreachable server falls back to the hardcoded name.
	if got, err := defaultFermionModel("http://127.0.0.1:1"); err != nil || got != "neutrino-2" {
		t.Errorf("defaultFermionModel(unreachable) = (%q, %v), want (neutrino-2, nil)", got, err)
	}
}

func TestPaddedPrompt(t *testing.T) {
	// Already long enough: returned untouched.
	long := strings.Repeat("a", 400)
	if got := paddedPrompt(long, 100); got != long {
		t.Errorf("paddedPrompt(long) modified prompt")
	}
	// Short prompt: padded until estimate reaches the target.
	got := paddedPrompt("hello", 1000)
	if !strings.HasPrefix(got, "hello") {
		t.Errorf("padded prompt lost prefix: %q...", got[:20])
	}
	if est := estimateTokens(got); est < 1000 {
		t.Errorf("estimateTokens(padded) = %d, want >= 1000", est)
	}
	// Non-positive target: no-op.
	if got := paddedPrompt("hello", 0); got != "hello" {
		t.Errorf("paddedPrompt(target 0) = %q, want hello", got)
	}
}

package sys

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
)

// newFakeOllama returns a server that mimics the Ollama + OpenAI-compatible
// endpoints, counting requests so tests can assert on noise.
func newFakeOllama(t *testing.T, showCalls *int) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/api/tags", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"models": []map[string]any{
				{
					"name": "qwen3.8:27b-mlx",
					"details": map[string]any{
						"quantization_level": "nvfp4",
						"runner":             "mlx",
						// mlx models often omit context_length in /api/tags.
					},
					"capabilities": []string{"completion", "thinking"},
				},
				{
					"name": "gemma4:e2b-mlx",
					"details": map[string]any{
						"parameter_size":     "8.0B",
						"quantization_level": "Q4_K_M",
						"runner":             "ggml",
						"context_length":     131072,
					},
					"capabilities": []string{"completion", "vision"},
				},
			},
		})
	})
	mux.HandleFunc("/api/ps", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"models": []map[string]any{
				{"name": "qwen3.8:27b-mlx", "context_length": 262144},
			},
		})
	})
	mux.HandleFunc("/api/show", func(w http.ResponseWriter, r *http.Request) {
		*showCalls++
		json.NewEncoder(w).Encode(map[string]any{
			"details": map[string]any{
				"parameter_size":     "27.8B",
				"quantization_level": "nvfp4",
				"runner":             "mlx",
			},
			"model_info": map[string]any{
				"qwen3_5.context_length": 262144,
			},
			"capabilities": []string{"completion", "thinking"},
		})
	})
	mux.HandleFunc("/v1/models", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"object": "list",
			"data": []map[string]any{
				{"id": "qwen3.8:27b-mlx", "owned_by": "library"},
				{"id": "gemma4:e2b-mlx", "owned_by": "library"},
			},
		})
	})
	return httptest.NewServer(mux)
}

func TestOllamaModelsFastNoShow(t *testing.T) {
	showCalls := 0
	srv := newFakeOllama(t, &showCalls)
	defer srv.Close()

	models, err := OllamaModels(srv.URL)
	if err != nil {
		t.Fatalf("OllamaModels: %v", err)
	}
	if len(models) != 2 {
		t.Fatalf("expected 2 models, got %d", len(models))
	}
	// Fast path must not call /api/show at all.
	if showCalls != 0 {
		t.Fatalf("fast listing called /api/show %d times, want 0", showCalls)
	}
	// gemma4 reports context in /api/tags; qwen3.8 gets it from /api/ps.
	byName := map[string]OllamaModelInfo{}
	for _, m := range models {
		byName[m.Name] = m
	}
	if byName["gemma4:e2b-mlx"].ContextLength != 131072 {
		t.Errorf("gemma4 context = %d, want 131072", byName["gemma4:e2b-mlx"].ContextLength)
	}
	if byName["qwen3.8:27b-mlx"].ContextLength != 262144 {
		t.Errorf("qwen3.8 context = %d, want 262144 (from /api/ps)", byName["qwen3.8:27b-mlx"].ContextLength)
	}
	if !byName["qwen3.8:27b-mlx"].Loaded {
		t.Errorf("qwen3.8 should be marked loaded")
	}
}

func TestOllamaModelsDetailedEnrichesMissing(t *testing.T) {
	showCalls := 0
	srv := newFakeOllama(t, &showCalls)
	defer srv.Close()

	models, err := OllamaModelsDetailed(srv.URL)
	if err != nil {
		t.Fatalf("OllamaModelsDetailed: %v", err)
	}
	byName := map[string]OllamaModelInfo{}
	for _, m := range models {
		byName[m.Name] = m
	}
	// qwen3.8 already has context from /api/ps, so /api/show is only called for
	// models still missing a context length. Here both have context, so 0 shows.
	if showCalls != 0 {
		t.Fatalf("detailed called /api/show %d times, want 0 (both have context)", showCalls)
	}
	if byName["qwen3.8:27b-mlx"].ContextLength != 262144 {
		t.Errorf("qwen3.8 context = %d, want 262144", byName["qwen3.8:27b-mlx"].ContextLength)
	}
}

func TestOpenAIListModels(t *testing.T) {
	showCalls := 0
	srv := newFakeOllama(t, &showCalls)
	defer srv.Close()

	models, err := OpenAIListModels(srv.URL)
	if err != nil {
		t.Fatalf("OpenAIListModels: %v", err)
	}
	if len(models) != 2 {
		t.Fatalf("expected 2 models, got %d", len(models))
	}
	if models[0].Name != "qwen3.8:27b-mlx" || models[0].Owner != "library" {
		t.Errorf("unexpected first model: %+v", models[0])
	}
}

func TestDiscoverModelsAutoPrefersOllama(t *testing.T) {
	showCalls := 0
	srv := newFakeOllama(t, &showCalls)
	defer srv.Close()

	models, err := DiscoverModels(srv.URL, "auto")
	if err != nil {
		t.Fatalf("DiscoverModels auto: %v", err)
	}
	if len(models) != 2 {
		t.Fatalf("expected 2 models, got %d", len(models))
	}
	// Ollama path carries context lengths; OpenAI path would not.
	if models[0].ContextLength == 0 && models[1].ContextLength == 0 {
		t.Errorf("auto discovery should have used Ollama /api/tags (context lengths present)")
	}
}

func TestModelContextCatalogLazyShow(t *testing.T) {
	showCalls := 0
	srv := newFakeOllama(t, &showCalls)
	defer srv.Close()

	cat, err := NewModelContextCatalog(srv.URL)
	if err != nil {
		t.Fatalf("NewModelContextCatalog: %v", err)
	}
	// Known model: served from catalog, no /api/show.
	if n, err := cat.ContextLength("qwen3.8:27b-mlx"); err != nil || n != 262144 {
		t.Errorf("catalog context = %d, err %v; want 262144", n, err)
	}
	if showCalls != 0 {
		t.Fatalf("catalog lookup for known model called /api/show %d times, want 0", showCalls)
	}
	// Unknown model: one /api/show, then cached.
	if _, err := cat.ContextLength("unknown:1b"); err != nil {
		t.Fatalf("catalog lookup for unknown model: %v", err)
	}
	if showCalls != 1 {
		t.Fatalf("expected 1 /api/show for unknown model, got %d", showCalls)
	}
	if _, err := cat.ContextLength("unknown:1b"); err != nil {
		t.Fatalf("cached lookup: %v", err)
	}
	if showCalls != 1 {
		t.Fatalf("cached lookup should not call /api/show again, got %d", showCalls)
	}
}

// A model present in the catalog but with a zero context length (mlx models
// often report 0 in /api/tags) must fall back to /api/show.
func TestModelContextCatalogZeroFallsBack(t *testing.T) {
	showCalls := 0
	srv := newFakeOllama(t, &showCalls)
	defer srv.Close()

	cat, err := NewModelContextCatalog(srv.URL)
	if err != nil {
		t.Fatalf("NewModelContextCatalog: %v", err)
	}
	// qwen3.8:27b-mlx has context from /api/ps (262144); gemma4 has 131072.
	// Force a zero entry to exercise the fallback path.
	cat.ctx["zero:1b"] = 0
	if n, err := cat.ContextLength("zero:1b"); err != nil || n != 262144 {
		t.Fatalf("zero entry should fall back to /api/show (262144), got %d err %v", n, err)
	}
	if showCalls != 1 {
		t.Fatalf("expected 1 /api/show for zero entry, got %d", showCalls)
	}
}

// newFakeFermion returns a server mimicking the Fermion Research
// OpenAI-compatible /v1/models endpoint.
func newFakeFermion(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/models", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"object": "list",
			"data": []map[string]any{
				{"id": "neutrino-2", "owned_by": "fermion-research", "context_window": 262144, "context_length": 262144, "max_model_len": 262144},
				{"id": "other-1", "owned_by": "fermion-research", "max_model_len": 8192},
			},
		})
	})
	return httptest.NewServer(mux)
}

func TestOpenAIListModelsFermionContext(t *testing.T) {
	srv := newFakeFermion(t)
	defer srv.Close()

	models, err := OpenAIListModels(srv.URL)
	if err != nil {
		t.Fatalf("OpenAIListModels: %v", err)
	}
	if len(models) != 2 {
		t.Fatalf("expected 2 models, got %d", len(models))
	}
	if models[0].Name != "neutrino-2" || models[0].Owner != "fermion-research" {
		t.Errorf("unexpected first model: %+v", models[0])
	}
	if models[0].ContextLength != 262144 {
		t.Errorf("neutrino-2 context = %d, want 262144", models[0].ContextLength)
	}
	if models[1].ContextLength != 8192 {
		t.Errorf("other-1 context = %d, want 8192 (max_model_len fallback)", models[1].ContextLength)
	}
}

func TestDiscoverModelsFermion(t *testing.T) {
	srv := newFakeFermion(t)
	defer srv.Close()

	models, err := DiscoverModels(srv.URL, "fermion")
	if err != nil {
		t.Fatalf("DiscoverModels fermion: %v", err)
	}
	if len(models) != 2 || models[0].Name != "neutrino-2" || models[0].ContextLength != 262144 {
		t.Errorf("unexpected fermion models: %+v", models)
	}
}

func TestIsHealthyFermion(t *testing.T) {
	srv := newFakeFermion(t)
	defer srv.Close()
	if !IsHealthyFermion(srv.URL) {
		t.Errorf("IsHealthyFermion(%s) = false, want true", srv.URL)
	}

	dead := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer dead.Close()
	if IsHealthyFermion(dead.URL) {
		t.Errorf("IsHealthyFermion(%s) = true, want false for 404", dead.URL)
	}
}

func TestLoadLocalModelList(t *testing.T) {
	dir := t.TempDir()
	// Object form.
	objPath := dir + "/obj.json"
	if err := os.WriteFile(objPath, []byte(`{"models":["a:1","b:2","  "],"extra":true}`), 0o644); err != nil {
		t.Fatal(err)
	}
	names, err := LoadLocalModelList(objPath)
	if err != nil {
		t.Fatalf("LoadLocalModelList object: %v", err)
	}
	if len(names) != 2 || names[0] != "a:1" || names[1] != "b:2" {
		t.Errorf("object form = %v, want [a:1 b:2]", names)
	}
	// Bare array form.
	barePath := dir + "/bare.json"
	if err := os.WriteFile(barePath, []byte(`["x:1","y:2"]`), 0o644); err != nil {
		t.Fatal(err)
	}
	names, err = LoadLocalModelList(barePath)
	if err != nil {
		t.Fatalf("LoadLocalModelList bare: %v", err)
	}
	if len(names) != 2 || names[0] != "x:1" || names[1] != "y:2" {
		t.Errorf("bare form = %v, want [x:1 y:2]", names)
	}
}

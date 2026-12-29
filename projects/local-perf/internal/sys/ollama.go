package sys

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

// OllamaModel is a model available to Ollama.
type OllamaModel struct {
	Name  string `json:"name"`
	Model string `json:"model"`
	Size  int64  `json:"size"`
}

// OllamaLoadedModel is a model currently loaded in Ollama.
type OllamaLoadedModel struct {
	Name          string `json:"name"`
	Model         string `json:"model"`
	SizeVRAM      int64  `json:"size_vram"`
	ContextLength int64  `json:"context_length"`
}

// OllamaModelInfo is the capability/context info for a model. It is the
// backend-agnostic model record used across discovery paths.
type OllamaModelInfo struct {
	Name          string   `json:"name"`
	ParameterSize string   `json:"parameter_size,omitempty"`
	Quantization  string   `json:"quantization,omitempty"`
	ContextLength int64    `json:"context_length,omitempty"`
	Capabilities  []string `json:"capabilities,omitempty"`
	Runner        string   `json:"runner,omitempty"`
	Loaded        bool     `json:"loaded,omitempty"`
	Owner         string   `json:"owner,omitempty"` // OpenAI-compatible "owned_by"; empty for Ollama
}

// ollamaTagsResponse is the /api/tags response. details carries most of the
// fields we used to fetch per-model via /api/show, so a single /api/tags call
// is enough for a fast listing.
type ollamaTagsResponse struct {
	Models []struct {
		Name       string `json:"name"`
		Model      string `json:"model"`
		Size       int64  `json:"size"`
		ModifiedAt string `json:"modified_at"`
		Digest     string `json:"digest"`
		Details    struct {
			ParentModel       string `json:"parent_model"`
			Format            string `json:"format"`
			Family            string `json:"family"`
			ParameterSize     string `json:"parameter_size"`
			QuantizationLevel string `json:"quantization_level"`
			Runner            string `json:"runner"`
			ContextLength     int64  `json:"context_length"`
			EmbeddingLength   int64  `json:"embedding_length"`
		} `json:"details"`
		Capabilities []string `json:"capabilities"`
	} `json:"models"`
}

// OllamaShowModel fetches detailed info for a model via /api/show. It is cheap
// and does not load the model, but it is a per-model request, so callers should
// use it lazily (only when a field is missing from the fast listing).
func OllamaShowModel(baseURL, model string) (*OllamaModelInfo, error) {
	body, err := postJSON(baseURL+"/api/show", map[string]any{"name": model})
	if err != nil {
		return nil, err
	}
	var out struct {
		Details struct {
			ParameterSize     string `json:"parameter_size"`
			QuantizationLevel string `json:"quantization_level"`
			Runner            string `json:"runner"`
		} `json:"details"`
		ModelInfo    map[string]any `json:"model_info"`
		Capabilities []string       `json:"capabilities"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("parsing /api/show response: %w", err)
	}
	info := &OllamaModelInfo{
		Name:          model,
		ParameterSize: out.Details.ParameterSize,
		Quantization:  out.Details.QuantizationLevel,
		Capabilities:  out.Capabilities,
		Runner:        out.Details.Runner,
	}
	// model_info keys look like "inkling2_loop.context_length" — grab the first int.
	for k, v := range out.ModelInfo {
		if strings.HasSuffix(k, ".context_length") {
			switch n := v.(type) {
			case float64:
				info.ContextLength = int64(n)
			case int64:
				info.ContextLength = n
			case int:
				info.ContextLength = int64(n)
			}
			break
		}
	}
	return info, nil
}

// OllamaModels lists models using only /api/tags and /api/ps — no per-model
// /api/show. This is the fast, low-noise default.
func OllamaModels(baseURL string) ([]OllamaModelInfo, error) {
	tags, err := getJSON(baseURL+"/api/tags", func(data []byte) (*ollamaTagsResponse, error) {
		var out ollamaTagsResponse
		if err := json.Unmarshal(data, &out); err != nil {
			return nil, err
		}
		return &out, nil
	})
	if err != nil {
		return nil, err
	}
	loaded, _ := OllamaLoadedModels(baseURL)
	loadedSet := map[string]bool{}
	loadedContext := map[string]int64{}
	for _, m := range loaded {
		name := m.Name
		if name == "" {
			name = m.Model
		}
		loadedSet[name] = true
		if m.ContextLength > 0 {
			loadedContext[name] = m.ContextLength
		}
	}
	out := make([]OllamaModelInfo, 0, len(tags.Models))
	for _, m := range tags.Models {
		name := m.Name
		if name == "" {
			name = m.Model
		}
		info := OllamaModelInfo{
			Name:          name,
			ParameterSize: m.Details.ParameterSize,
			Quantization:  m.Details.QuantizationLevel,
			Capabilities:  m.Capabilities,
			Runner:        m.Details.Runner,
			ContextLength: m.Details.ContextLength,
			Loaded:        loadedSet[name],
		}
		if info.ContextLength == 0 {
			info.ContextLength = loadedContext[name]
		}
		out = append(out, info)
	}
	return out, nil
}

// OllamaModelsDetailed enriches the fast listing with /api/show only for models
// whose context length is still unknown (e.g. mlx models that don't report it in
// /api/tags). It keeps noise low by calling /api/show lazily.
func OllamaModelsDetailed(baseURL string) ([]OllamaModelInfo, error) {
	models, err := OllamaModels(baseURL)
	if err != nil {
		return nil, err
	}
	for i := range models {
		if models[i].ContextLength > 0 {
			continue
		}
		detailed, err := OllamaShowModel(baseURL, models[i].Name)
		if err != nil {
			continue
		}
		if detailed.ContextLength > 0 {
			models[i].ContextLength = detailed.ContextLength
		}
		if models[i].ParameterSize == "" {
			models[i].ParameterSize = detailed.ParameterSize
		}
		if models[i].Quantization == "" {
			models[i].Quantization = detailed.Quantization
		}
		if len(models[i].Capabilities) == 0 {
			models[i].Capabilities = detailed.Capabilities
		}
		if models[i].Runner == "" {
			models[i].Runner = detailed.Runner
		}
	}
	return models, nil
}

// OpenAIModel is a model entry from an OpenAI-compatible /v1/models endpoint.
// The context fields are not part of the standard schema; Fermion reports
// the model's window under context_window/context_length/max_model_len.
type OpenAIModel struct {
	ID            string `json:"id"`
	Owner         string `json:"owned_by"`
	ContextWindow int64  `json:"context_window,omitempty"`
	ContextLength int64  `json:"context_length,omitempty"`
	MaxModelLen   int64  `json:"max_model_len,omitempty"`
}

// OpenAIListModels lists models via the OpenAI-compatible /v1/models endpoint.
// This works for Ollama, llama.cpp, and other OpenAI-compatible servers. It
// returns only the model id and owner; context/params are not part of that
// response.
func OpenAIListModels(baseURL string) ([]OllamaModelInfo, error) {
	data, err := getJSON(baseURL+"/v1/models", func(data []byte) ([]OpenAIModel, error) {
		var out struct {
			Data []OpenAIModel `json:"data"`
		}
		if err := json.Unmarshal(data, &out); err != nil {
			return nil, err
		}
		return out.Data, nil
	})
	if err != nil {
		return nil, err
	}
	out := make([]OllamaModelInfo, 0, len(data))
	for _, m := range data {
		info := OllamaModelInfo{Name: m.ID, Owner: m.Owner}
		for _, n := range []int64{m.ContextWindow, m.ContextLength, m.MaxModelLen} {
			if n > 0 {
				info.ContextLength = n
				break
			}
		}
		out = append(out, info)
	}
	return out, nil
}

// LocalModelList is the on-disk catalog of model names to scan, independent of
// any running server. Shape: {"models": ["qwen3.8:27b-mlx", ...]}. A bare JSON
// array of names is also accepted.
type LocalModelList struct {
	Models []string `json:"models"`
}

// LoadLocalModelList reads a local model catalog from path.
func LoadLocalModelList(path string) ([]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var list LocalModelList
	if err := json.Unmarshal(data, &list); err != nil {
		// Tolerate a bare JSON array of names.
		var bare []string
		if err2 := json.Unmarshal(data, &bare); err2 != nil {
			return nil, fmt.Errorf("parsing model list %s: %w", path, err)
		}
		list.Models = bare
	}
	out := make([]string, 0, len(list.Models))
	for _, m := range list.Models {
		if m = strings.TrimSpace(m); m != "" {
			out = append(out, m)
		}
	}
	return out, nil
}

// DefaultLocalModelListPath returns the default local catalog path, honoring
// PERF_MODELS_FILE.
func DefaultLocalModelListPath() string {
	if p := os.Getenv("PERF_MODELS_FILE"); p != "" {
		return p
	}
	return "models.json"
}

// ModelContextCatalog is a one-shot fetch of the fast Ollama listing, reused
// across models so a sweep/bench does not re-query /api/tags + /api/ps per
// model. Context lengths are looked up from the catalog; a model missing from
// it falls back to a single /api/show.
type ModelContextCatalog struct {
	baseURL string
	ctx     map[string]int64
}

// NewModelContextCatalog fetches /api/tags + /api/ps once.
func NewModelContextCatalog(baseURL string) (*ModelContextCatalog, error) {
	models, err := OllamaModels(baseURL)
	if err != nil {
		return nil, err
	}
	cat := &ModelContextCatalog{baseURL: baseURL, ctx: map[string]int64{}}
	for _, m := range models {
		cat.ctx[m.Name] = m.ContextLength
	}
	return cat, nil
}

// ContextLength returns the known context length for model, falling back to a
// single /api/show when the catalog has no entry or a zero value (mlx models
// often report context_length 0 in /api/tags). It caches the result.
func (c *ModelContextCatalog) ContextLength(model string) (int64, error) {
	if n, ok := c.ctx[model]; ok && n > 0 {
		return n, nil
	}
	info, err := OllamaShowModel(c.baseURL, model)
	if err != nil {
		return 0, err
	}
	c.ctx[model] = info.ContextLength
	return info.ContextLength, nil
}

// DiscoverModels lists models for a backend, backend-agnostic:
//
//	"ollama"     → /api/tags (+ /api/ps for loaded state)
//	"llamacpp"   → /v1/models (OpenAI-compatible)
//	"openai"     → /v1/models
//	"fermion"    → /v1/models (Fermion Research Neutrino-2, OpenAI-compatible)
//	"auto"       → prefer Ollama's richer /api/tags, fall back to /v1/models
func DiscoverModels(baseURL, backend string) ([]OllamaModelInfo, error) {
	switch backend {
	case "ollama":
		return OllamaModels(baseURL)
	case "llamacpp", "llama.cpp", "llama-server", "openai", "fermion":
		return OpenAIListModels(baseURL)
	case "", "auto":
		if models, err := OllamaModels(baseURL); err == nil && len(models) > 0 {
			return models, nil
		}
		return OpenAIListModels(baseURL)
	default:
		return nil, fmt.Errorf("unknown backend %q (expected auto, ollama, llamacpp, or fermion)", backend)
	}
}

// postJSON POSTs a JSON body and returns the response body.
func postJSON(url string, payload map[string]any) ([]byte, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Post(url, "application/json", strings.NewReader(string(body)))
	if err != nil {
		return nil, fmt.Errorf("ollama discovery failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("ollama discovery failed: status %d: %s", resp.StatusCode, string(b))
	}
	return io.ReadAll(resp.Body)
}

// OllamaListModels returns the models known to the Ollama server at baseURL.
func OllamaListModels(baseURL string) ([]OllamaModel, error) {
	return getJSON(baseURL+"/api/tags", func(data []byte) ([]OllamaModel, error) {
		var out struct {
			Models []OllamaModel `json:"models"`
		}
		if err := json.Unmarshal(data, &out); err != nil {
			return nil, err
		}
		return out.Models, nil
	})
}

// OllamaLoadedModels returns the models currently loaded in Ollama at baseURL.
func OllamaLoadedModels(baseURL string) ([]OllamaLoadedModel, error) {
	return getJSON(baseURL+"/api/ps", func(data []byte) ([]OllamaLoadedModel, error) {
		var out struct {
			Models []OllamaLoadedModel `json:"models"`
		}
		if err := json.Unmarshal(data, &out); err != nil {
			return nil, err
		}
		return out.Models, nil
	})
}

// OllamaDefaultModel picks a sensible default model: the first currently
// loaded model, else the first listed model, else "".
func OllamaDefaultModel(baseURL string) (string, error) {
	if loaded, err := OllamaLoadedModels(baseURL); err == nil && len(loaded) > 0 {
		name := loaded[0].Name
		if name == "" {
			name = loaded[0].Model
		}
		if name != "" {
			return name, nil
		}
	}
	models, err := OllamaListModels(baseURL)
	if err != nil {
		return "", err
	}
	if len(models) == 0 {
		return "", fmt.Errorf("no models available in Ollama at %s", baseURL)
	}
	name := models[0].Name
	if name == "" {
		name = models[0].Model
	}
	return name, nil
}

func getJSON[T any](url string, parse func([]byte) (T, error)) (T, error) {
	var zero T
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Get(url)
	if err != nil {
		return zero, fmt.Errorf("ollama discovery failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return zero, fmt.Errorf("ollama discovery failed: status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return zero, fmt.Errorf("ollama discovery failed: %w", err)
	}
	return parse(body)
}

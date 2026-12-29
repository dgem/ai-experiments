package bench

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type Options struct {
	BaseURL   string
	Model     string
	Prompt    string
	Timeout   time.Duration
	MaxTokens int
	APIKey    string
	// Ollama-specific generation options (ignored by llama.cpp).
	ContextSize int      // num_ctx
	Temperature *float64 // temperature
	TopP        *float64 // top_p
	TopK        *int     // top_k
	Seed        *int     // seed
	Thinking    *string  // thinking level: "low", "medium", "high", "xhigh", "max", or "false" to disable
}

// FermionStats is the server-reported timing block Fermion includes in the
// final streamed chunk (fermion_stats). Nil for other servers.
type FermionStats struct {
	PromptTokens   int     `json:"prompt_tokens,omitempty"`
	PrefillNew     int     `json:"prefill_new_tokens,omitempty"`
	CachedTokens   int     `json:"cached_tokens,omitempty"`
	Completion     int     `json:"completion_tokens,omitempty"`
	PrefillSeconds float64 `json:"prefill_s,omitempty"`
	DecodeTokSec   float64 `json:"decode_tok_s,omitempty"`
}

type Result struct {
	Timestamp    time.Time
	TTFT         time.Duration
	Total        time.Duration
	Tokens       int
	PromptTokens int
	TokensPerSec float64
	Text         string
	Thinking     string
	FermionStats *FermionStats
	// Echo of the options used, for reports.
	ContextSize int
	Temperature *float64
	TopP        *float64
	TopK        *int
	Seed        *int
}

type chunk struct {
	Choices []struct {
		Delta struct {
			Content         string `json:"content"`
			Reasoning       string `json:"reasoning_content"`
			ReasoningLegacy string `json:"reasoning"`
		} `json:"delta"`
	} `json:"choices"`
	Usage *struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
	} `json:"usage"`
	FermionStats *struct {
		PromptTokens   int     `json:"prompt_tokens"`
		PrefillNew     int     `json:"prefill_new_tokens"`
		CachedTokens   int     `json:"cached_tokens"`
		Completion     int     `json:"completion_tokens"`
		PrefillSeconds float64 `json:"prefill_s"`
		DecodeTokSec   float64 `json:"decode_tok_s"`
	} `json:"fermion_stats"`
}

func Run(o Options) (*Result, error) {
	if o.Timeout == 0 {
		o.Timeout = 120 * time.Second
	}
	if o.MaxTokens == 0 {
		o.MaxTokens = 512
	}

	url := strings.TrimRight(o.BaseURL, "/") + "/v1/chat/completions"

	payloadMap := map[string]any{
		"model":      o.Model,
		"stream":     true,
		"max_tokens": o.MaxTokens,
		"messages":   []map[string]any{{"role": "user", "content": o.Prompt}},
	}
	if o.Temperature != nil {
		payloadMap["temperature"] = *o.Temperature
	}
	if o.TopP != nil {
		payloadMap["top_p"] = *o.TopP
	}
	if o.Seed != nil {
		payloadMap["seed"] = *o.Seed
	}
	payloadBytes, err := json.Marshal(payloadMap)
	if err != nil {
		return nil, err
	}
	payload := string(payloadBytes)

	req, err := http.NewRequest(http.MethodPost, url, strings.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if o.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+o.APIKey)
	}

	client := &http.Client{Timeout: o.Timeout}
	start := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
			return nil, fmt.Errorf("server refused the request (%d). If your llama-server requires an API key, pass --api-key or set PERF_API_KEY.\nResponse: %s", resp.StatusCode, string(body))
		}
		return nil, fmt.Errorf("server error %d: %s", resp.StatusCode, string(body))
	}

	res := &Result{Timestamp: start, Temperature: o.Temperature, TopP: o.TopP, Seed: o.Seed}
	var firstToken *time.Time
	var text strings.Builder
	var thinking strings.Builder
	var completionTokens, promptTokens int

	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 1024*1024), 1024*1024)
	for sc.Scan() {
		line := sc.Text()
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		data := strings.TrimPrefix(line, "data: ")
		if data == "[DONE]" {
			break
		}
		var c chunk
		if err := json.Unmarshal([]byte(data), &c); err != nil {
			continue
		}
		if len(c.Choices) > 0 {
			d := c.Choices[0].Delta
			reasoning := d.Reasoning
			if reasoning == "" {
				reasoning = d.ReasoningLegacy
			}
			if d.Content != "" || reasoning != "" {
				if firstToken == nil {
					t := time.Now()
					firstToken = &t
				}
				text.WriteString(d.Content)
				thinking.WriteString(reasoning)
			}
		}
		if c.Usage != nil {
			completionTokens = c.Usage.CompletionTokens
			promptTokens = c.Usage.PromptTokens
		}
		if c.FermionStats != nil {
			res.FermionStats = &FermionStats{
				PromptTokens:   c.FermionStats.PromptTokens,
				PrefillNew:     c.FermionStats.PrefillNew,
				CachedTokens:   c.FermionStats.CachedTokens,
				Completion:     c.FermionStats.Completion,
				PrefillSeconds: c.FermionStats.PrefillSeconds,
				DecodeTokSec:   c.FermionStats.DecodeTokSec,
			}
		}
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("reading stream: %w", err)
	}

	res.Total = time.Since(start)
	if firstToken != nil {
		res.TTFT = firstToken.Sub(start)
	} else {
		res.TTFT = res.Total
	}
	res.Text = text.String()
	res.Thinking = thinking.String()
	res.Tokens = completionTokens
	res.PromptTokens = promptTokens
	if res.Tokens == 0 {
		// fallback: estimate tokens from text
		res.Tokens = int(float64(len(res.Text)) / 4.0)
	}
	if res.Total > 0 {
		res.TokensPerSec = float64(res.Tokens) / res.Total.Seconds()
	}
	return res, nil
}

func WriteReports(dir string, r *Result, baseURL, model string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	rep := map[string]any{
		"timestamp":      r.Timestamp.Format(time.RFC3339),
		"base_url":       baseURL,
		"model":          model,
		"ttft_ms":        r.TTFT.Milliseconds(),
		"total_ms":       r.Total.Milliseconds(),
		"tokens":         r.Tokens,
		"prompt_tokens":  r.PromptTokens,
		"tokens_per_sec": r.TokensPerSec,
	}
	if r.ContextSize > 0 {
		rep["context_size"] = r.ContextSize
	}
	if r.Temperature != nil {
		rep["temperature"] = *r.Temperature
	}
	if r.TopP != nil {
		rep["top_p"] = *r.TopP
	}
	if r.TopK != nil {
		rep["top_k"] = *r.TopK
	}
	if r.Seed != nil {
		rep["seed"] = *r.Seed
	}
	if r.FermionStats != nil {
		rep["fermion_stats"] = r.FermionStats
	}
	data, _ := json.MarshalIndent(rep, "", "  ")
	if err := os.WriteFile(filepath.Join(dir, "report.json"), data, 0o644); err != nil {
		return err
	}

	optLines := ""
	if r.ContextSize > 0 {
		optLines += fmt.Sprintf("- context size: %d\n", r.ContextSize)
	}
	if r.Temperature != nil {
		optLines += fmt.Sprintf("- temperature: %.2f\n", *r.Temperature)
	}
	if r.TopP != nil {
		optLines += fmt.Sprintf("- top_p: %.2f\n", *r.TopP)
	}
	if r.TopK != nil {
		optLines += fmt.Sprintf("- top_k: %d\n", *r.TopK)
	}
	if r.Seed != nil {
		optLines += fmt.Sprintf("- seed: %d\n", *r.Seed)
	}

	thinkingSection := ""
	if r.Thinking != "" {
		thinkingSection = fmt.Sprintf("\n## Thinking\n\n%s\n", r.Thinking)
	}
	fermionSection := ""
	if r.FermionStats != nil {
		fs := r.FermionStats
		fermionSection = fmt.Sprintf("\n## Fermion stats\n\n- prompt tokens: %d\n- prefill new tokens: %d\n- cached tokens: %d\n- completion tokens: %d\n- prefill: %.3f s\n- decode: %.1f tok/s\n",
			fs.PromptTokens, fs.PrefillNew, fs.CachedTokens, fs.Completion, fs.PrefillSeconds, fs.DecodeTokSec)
	}

	md := fmt.Sprintf(`# perf report

- timestamp: %s
- url: %s
- model: %s
- TTFT: %d ms
- total: %d ms
- tokens: %d
- prompt tokens: %d
- tokens/sec: %.1f
%s
## Response

%s
%s%s`, rep["timestamp"], baseURL, model, rep["ttft_ms"], rep["total_ms"], rep["tokens"], rep["prompt_tokens"], rep["tokens_per_sec"], optLines, r.Text, thinkingSection, fermionSection)
	return os.WriteFile(filepath.Join(dir, "report.md"), []byte(md), 0o644)
}

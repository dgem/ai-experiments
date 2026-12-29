package bench

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// ollamaChunk is a single line in the Ollama /api/chat stream.
type ollamaChunk struct {
	Message struct {
		Role     string `json:"role"`
		Content  string `json:"content"`
		Thinking string `json:"thinking"`
	} `json:"message"`
	Done               bool   `json:"done"`
	DoneReason         string `json:"done_reason"`
	PromptEvalCount    int    `json:"prompt_eval_count"`
	PromptEvalDuration int64  `json:"prompt_eval_duration"`
	EvalCount          int    `json:"eval_count"`
	EvalDuration       int64  `json:"eval_duration"`
}

// RunOllama runs a benchmark against Ollama's native /api/chat endpoint.
// It reports accurate token counts and per-phase timings from the server.
func RunOllama(o Options) (*Result, error) {
	if o.Timeout == 0 {
		o.Timeout = 120 * time.Second
	}
	if o.MaxTokens == 0 {
		o.MaxTokens = 512
	}
	if o.Model == "" {
		return nil, fmt.Errorf("model is required for Ollama (pass --model or let it auto-discover)")
	}

	url := strings.TrimRight(o.BaseURL, "/") + "/api/chat"

	options := map[string]any{"num_predict": o.MaxTokens}
	if o.ContextSize > 0 {
		options["num_ctx"] = o.ContextSize
	}
	if o.Temperature != nil {
		options["temperature"] = *o.Temperature
	}
	if o.TopP != nil {
		options["top_p"] = *o.TopP
	}
	if o.TopK != nil {
		options["top_k"] = *o.TopK
	}
	if o.Seed != nil {
		options["seed"] = *o.Seed
	}
	if o.Thinking != nil {
		// Convert "false" string to boolean false for Ollama API
		if *o.Thinking == "false" {
			options["thinking"] = false
		} else {
			options["thinking"] = *o.Thinking
		}
	}

	payload := map[string]any{
		"model":   o.Model,
		"stream":  true,
		"options": options,
		"messages": []map[string]any{
			{"role": "user", "content": o.Prompt},
		},
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequest(http.MethodPost, url, strings.NewReader(string(body)))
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
		return nil, fmt.Errorf("server error %d: %s", resp.StatusCode, string(body))
	}

	res := &Result{Timestamp: start}
	var firstToken *time.Time
	var text strings.Builder
	var thinking strings.Builder
	var evalCount, promptEvalCount int
	var evalDuration int64

	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 1024*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var c ollamaChunk
		if err := json.Unmarshal([]byte(line), &c); err != nil {
			continue
		}
		if c.Message.Content != "" || c.Message.Thinking != "" {
			if firstToken == nil {
				t := time.Now()
				firstToken = &t
			}
			text.WriteString(c.Message.Content)
			thinking.WriteString(c.Message.Thinking)
		}
		if c.Done {
			evalCount = c.EvalCount
			promptEvalCount = c.PromptEvalCount
			evalDuration = c.EvalDuration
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
	res.Tokens = evalCount
	res.PromptTokens = promptEvalCount
	res.ContextSize = o.ContextSize
	res.Temperature = o.Temperature
	res.TopP = o.TopP
	res.TopK = o.TopK
	res.Seed = o.Seed
	if res.Tokens == 0 {
		res.Tokens = int(float64(len(res.Text)) / 4.0)
	}
	// Prefer server-reported generation throughput; fall back to wall-clock.
	if evalDuration > 0 && evalCount > 0 {
		res.TokensPerSec = float64(evalCount) / (float64(evalDuration) / 1e9)
	} else if res.Total > 0 {
		res.TokensPerSec = float64(res.Tokens) / res.Total.Seconds()
	}
	return res, nil
}

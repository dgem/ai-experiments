package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/dgem/ai-experiments/projects/local-perf/internal/bench"
	"github.com/dgem/ai-experiments/projects/local-perf/internal/sys"
)

type benchConfig struct {
	baseURL     string
	model       string
	prompt      string
	promptFile  string
	outDir      string
	latency     time.Duration
	apiKey      string
	backend     string
	maxTokens   int
	contextSize int
	temperature *float64
	topP        *float64
	topK        *int
	seed        *int
	thinking    *string
}

func newBenchCmd() *cobra.Command {
	var cfg benchConfig
	var temperature float64
	var topP float64
	var topK int
	var seed int
	var thinking string

	cmd := &cobra.Command{
		Use:   "bench",
		Short: "Benchmark a local LLM server (TTFT, total latency, tokens/sec)",
		Long: "Benchmark a local LLM server. Supports llama.cpp (auto-discovered via lsof)\n" +
			"and Ollama (auto-discovered via lsof or OLLAMA_HOST, using its native /api/chat\n" +
			"endpoint for accurate token counts).",
		RunE: func(cmd *cobra.Command, args []string) error {
			backend, baseURL, err := resolveBackend(cfg)
			if err != nil {
				return err
			}

			prompt, err := resolvePrompt(cfg.prompt, cfg.promptFile)
			if err != nil {
				return err
			}

			model := cfg.model
			if model == "" && backend == "ollama" {
				model, err = sys.OllamaDefaultModel(baseURL)
				if err != nil {
					return fmt.Errorf("could not determine Ollama model (pass --model): %w", err)
				}
				fmt.Printf("Using model: %s\n", model)
			}
			if model == "" && backend == "fermion" {
				m, err := defaultFermionModel(baseURL)
				if err != nil {
					return fmt.Errorf("could not determine fermion model (pass --model): %w", err)
				}
				model = m
				fmt.Printf("Using model: %s\n", model)
			}

			cfg.apiKey = defaultAPIKey(backend, cfg.apiKey)

			if backend == "ollama" {
				if info, err := sys.OllamaShowModel(baseURL, model); err == nil {
					fmt.Printf("Model: %s (%s, ctx %d)\n", model, info.ParameterSize, info.ContextLength)
				}
			}

			opts := bench.Options{
				BaseURL:     baseURL,
				Model:       model,
				Prompt:      prompt,
				Timeout:     cfg.latency,
				MaxTokens:   cfg.maxTokens,
				APIKey:      cfg.apiKey,
				ContextSize: cfg.contextSize,
			}
			if cmd.Flags().Changed("temperature") {
				opts.Temperature = &temperature
			}
			if cmd.Flags().Changed("top-p") {
				opts.TopP = &topP
			}
			if cmd.Flags().Changed("top-k") {
				opts.TopK = &topK
			}
			if cmd.Flags().Changed("seed") {
				opts.Seed = &seed
			}
			if cmd.Flags().Changed("thinking") {
				opts.Thinking = &thinking
			}

			var result *bench.Result
			if backend == "ollama" {
				result, err = bench.RunOllama(opts)
			} else {
				result, err = bench.Run(opts)
			}
			if err != nil {
				return err
			}

			out := filepath.Join(cfg.outDir, fmt.Sprintf("%d", time.Now().Unix()))
			if err := os.MkdirAll(out, 0o755); err != nil {
				return err
			}
			if err := bench.WriteReports(out, result, baseURL, model); err != nil {
				return err
			}

			fmt.Printf("Backend:     %s\n", backend)
			fmt.Printf("TTFT:        %s\n", result.TTFT.Round(time.Millisecond))
			fmt.Printf("Total:       %s  (%d tokens)\n", result.Total.Round(time.Millisecond), result.Tokens)
			fmt.Printf("Tokens/sec:  %.1f\n", result.TokensPerSec)
			fmt.Printf("Server:      %s\n", baseURL)
			fmt.Printf("Model:       %s\n", model)
			if cfg.contextSize > 0 {
				fmt.Printf("Context size: %d\n", cfg.contextSize)
			}
			if opts.Temperature != nil {
				fmt.Printf("Temperature:  %.2f\n", *opts.Temperature)
			}
			if opts.TopP != nil {
				fmt.Printf("Top-p:        %.2f\n", *opts.TopP)
			}
			if opts.TopK != nil {
				fmt.Printf("Top-k:        %d\n", *opts.TopK)
			}
			if opts.Seed != nil {
				fmt.Printf("Seed:         %d\n", *opts.Seed)
			}
			if result.Thinking != "" {
				fmt.Printf("\nThinking (%d chars):\n%s\n", len(result.Thinking), result.Thinking)
			}
			if result.FermionStats != nil {
				fs := result.FermionStats
				fmt.Printf("\nFermion stats: prompt %d (%d new, %d cached), completion %d, prefill %.3f s, decode %.1f tok/s\n",
					fs.PromptTokens, fs.PrefillNew, fs.CachedTokens, fs.Completion, fs.PrefillSeconds, fs.DecodeTokSec)
			}
			fmt.Printf("Reports:     %s\n", out)
			return nil
		},
	}
	cmd.Flags().StringVar(&cfg.baseURL, "url", "", "server base URL (default: auto-discover)")
	cmd.Flags().StringVar(&cfg.model, "model", "", "model name (default: auto-discover for Ollama, server default for llama.cpp)")
	cmd.Flags().StringVar(&cfg.prompt, "prompt", "Write a 150-word summary of the benefits of local LLM inference on Apple Silicon.", "prompt to send")
	cmd.Flags().StringVar(&cfg.promptFile, "prompt-file", "", "read prompt from a file (overrides --prompt)")
	cmd.Flags().StringVar(&cfg.outDir, "out", "runs", "output dir (relative to cwd)")
	cmd.Flags().DurationVar(&cfg.latency, "timeout", 120*time.Second, "max time for the request")
	cmd.Flags().StringVar(&cfg.apiKey, "api-key", os.Getenv("PERF_API_KEY"), "API key for the server (or set PERF_API_KEY)")
	cmd.Flags().StringVar(&cfg.backend, "backend", "auto", "backend: auto, ollama, llamacpp, fermion (default: auto)")
	cmd.Flags().IntVar(&cfg.maxTokens, "max-tokens", 512, "max tokens to generate")
	cmd.Flags().IntVar(&cfg.contextSize, "context-size", 0, "Ollama num_ctx (default: server default)")
	cmd.Flags().Float64Var(&temperature, "temperature", 0, "Ollama temperature (omit for server default)")
	cmd.Flags().Float64Var(&topP, "top-p", 0, "Ollama top_p (omit for server default)")
	cmd.Flags().IntVar(&topK, "top-k", 0, "Ollama top_k (omit for server default)")
	cmd.Flags().IntVar(&seed, "seed", -1, "Ollama seed (omit for server default)")
	cmd.Flags().StringVar(&thinking, "thinking", "", "Ollama thinking level: low, medium, high, xhigh, max, or false to disable (omit for server default)")
	return cmd
}

// defaultAPIKey returns the key to send for a backend. The fermion server
// expects a local API key by default; other backends use the explicit key
// only (empty means send no Authorization header).
func defaultAPIKey(backend, key string) string {
	if key != "" {
		return key
	}
	if backend == "fermion" {
		return "fermion-local"
	}
	return ""
}

// defaultFermionModel picks the first model listed by /v1/models, falling
// back to the hardcoded neutrino-2 when the server is unreachable or lists
// nothing.
func defaultFermionModel(baseURL string) (string, error) {
	models, err := sys.OpenAIListModels(baseURL)
	if err != nil || len(models) == 0 {
		return "neutrino-2", nil
	}
	return models[0].Name, nil
}

// normalizeBaseURL trims trailing slashes and a trailing /v1 suffix, so
// callers can pass either the host root (http://127.0.0.1:8000) or the
// OpenAI base (http://127.0.0.1:8000/v1). Call sites append /v1/... or
// /api/... themselves.
func normalizeBaseURL(u string) string {
	u = strings.TrimRight(u, "/")
	u = strings.TrimSuffix(u, "/v1")
	return strings.TrimRight(u, "/")
}

func resolveBackend(cfg benchConfig) (backend, baseURL string, err error) {
	switch cfg.backend {
	case "", "auto":
		// Prefer Ollama if running (the local default), then llama-server,
		// then a Fermion Research server on the default port.
		if port, err := sys.FindOllamaPort(); err == nil && port != 0 {
			return "ollama", fmt.Sprintf("http://127.0.0.1:%d", port), nil
		}
		if port, err := sys.FindLlamaServerPort(); err == nil && port != 0 {
			return "llamacpp", fmt.Sprintf("http://127.0.0.1:%d", port), nil
		}
		if sys.IsHealthyFermion("http://127.0.0.1:8000") {
			return "fermion", "http://127.0.0.1:8000", nil
		}
		return "ollama", "http://127.0.0.1:11434", nil
	case "ollama":
		if cfg.baseURL != "" {
			return "ollama", normalizeBaseURL(cfg.baseURL), nil
		}
		port, err := sys.FindOllamaPort()
		if err != nil || port == 0 {
			return "", "", fmt.Errorf("could not auto-discover Ollama (pass --url or set OLLAMA_HOST): %v", err)
		}
		return "ollama", fmt.Sprintf("http://127.0.0.1:%d", port), nil
	case "llamacpp", "llama.cpp", "llama-server":
		if cfg.baseURL != "" {
			return "llamacpp", normalizeBaseURL(cfg.baseURL), nil
		}
		port, err := sys.FindLlamaServerPort()
		if err != nil || port == 0 {
			return "", "", fmt.Errorf("could not auto-discover llama-server (pass --url): %v", err)
		}
		return "llamacpp", fmt.Sprintf("http://127.0.0.1:%d", port), nil
	case "fermion":
		// Fermion Research Neutrino-2 server (OpenAI-compatible).
		if cfg.baseURL != "" {
			return "fermion", normalizeBaseURL(cfg.baseURL), nil
		}
		if h := os.Getenv("FERMIN_HOST"); h != "" {
			return "fermion", normalizeBaseURL(h), nil
		}
		return "fermion", "http://127.0.0.1:8000", nil
	default:
		return "", "", fmt.Errorf("unknown backend %q (expected auto, ollama, llamacpp, or fermion)", cfg.backend)
	}
}

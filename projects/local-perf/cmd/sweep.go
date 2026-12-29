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

type sweepConfig struct {
	baseURL     string
	models      []string
	prompt      string
	promptFile  string
	outDir      string
	latency     time.Duration
	apiKey      string
	backend     string
	maxTokens   int
	floor       int
	start       int // 0 = half of model context
	maxStart    int // cap on the ladder start (0 = default 262144)
	warmup      bool
	temperature *float64
	topP        *float64
	topK        *int
	seed        *int
	thinking    *string
}

type sweepRow struct {
	Context   int
	TTFT      time.Duration
	Total     time.Duration
	Tokens    int
	TokPerSec float64
	Err       string
}

type sweepResult struct {
	Model    string
	ModelCtx int64
	LoadTime time.Duration // warmup request duration (model load), 0 if not warmed
	Rows     []sweepRow
}

func newSweepCmd() *cobra.Command {
	var cfg sweepConfig
	var temperature float64
	var topP float64
	var topK int
	var seed int
	var thinking string
	var models string

	cmd := &cobra.Command{
		Use:   "sweep",
		Short: "Sweep context sizes across one or more models",
		Long: "Run the bench across a context-size ladder for one or more models.\n" +
			"Ladder starts at --start (or half of each model's context) and halves\n" +
			"down to --floor. Writes a combined summary into runs/sweep-<timestamp>/.\n\n" +
			"Ollama sets num_ctx per rung; OpenAI-compatible backends (llamacpp,\n" +
			"fermion) have no such knob, so each rung pads the prompt with filler\n" +
			"until its estimated token count reaches the rung target.",
		RunE: func(cmd *cobra.Command, args []string) error {
			backend, baseURL, err := resolveBackend(benchConfig{baseURL: cfg.baseURL, backend: cfg.backend})
			if err != nil {
				return err
			}
			if backend != "ollama" && backend != "llamacpp" && backend != "fermion" {
				return fmt.Errorf("sweep does not support backend %q", backend)
			}

			prompt, err := resolvePrompt(cfg.prompt, cfg.promptFile)
			if err != nil {
				return err
			}

			cfg.prompt = prompt
			cfg.apiKey = defaultAPIKey(backend, cfg.apiKey)

			// Resolve model list
			models := cfg.models
			if len(models) == 0 {
				def, err := defaultSweepModel(backend, baseURL)
				if err != nil {
					return err
				}
				models = []string{def}
				fmt.Printf("Using model: %s\n", def)
			}

			// Context lengths: Ollama via the shared /api/tags + /api/ps
			// catalog, OpenAI-compatible via one /v1/models listing (empty
			// map when the server reports no context; --start is then
			// required). Built once and reused across models.
			var catalog *sys.ModelContextCatalog
			var ctxByModel map[string]int64
			if backend == "ollama" {
				catalog, err = sys.NewModelContextCatalog(baseURL)
				if err != nil {
					return fmt.Errorf("could not read model catalog: %w", err)
				}
			} else {
				listed, err := sys.OpenAIListModels(baseURL)
				if err != nil {
					return fmt.Errorf("could not list models: %w", err)
				}
				ctxByModel = make(map[string]int64, len(listed))
				for _, m := range listed {
					ctxByModel[m.Name] = m.ContextLength
				}
			}

			results := []sweepResult{}
			for _, model := range models {
				res, err := runModelSweep(model, backend, baseURL, cfg, catalog, ctxByModel, cmd)
				if err != nil {
					fmt.Printf("\n=== %s: skipped (%v) ===\n\n", model, err)
					results = append(results, sweepResult{Model: model, Rows: []sweepRow{{Context: 0, Err: err.Error()}}})
					continue
				}
				results = append(results, *res)
			}

			// Write summary
			out := filepath.Join(cfg.outDir, fmt.Sprintf("sweep-%d", time.Now().Unix()))
			if err := os.MkdirAll(out, 0o755); err != nil {
				return err
			}
			summaryPath := filepath.Join(out, "sweep.md")
			fmt.Printf("\nSummary: %s\n", summaryPath)
			writeSweepSummary(summaryPath, baseURL, results)

			// Print combined table
			for _, r := range results {
				fmt.Printf("\n=== %s ===\n", r.Model)
				if r.LoadTime > 0 {
					fmt.Printf("Load time: %s\n", r.LoadTime.Round(time.Millisecond))
				}
				fmt.Println("Context   TTFT      Total     Tokens  tok/s")
				fmt.Println("-------   -----      -----     ------  -----")
				for _, row := range r.Rows {
					if row.Err != "" {
						fmt.Printf("%-8d  error: %s\n", row.Context, row.Err)
						continue
					}
					fmt.Printf("%-8d  %-7s  %-8s  %-6d  %.1f\n",
						row.Context,
						row.TTFT.Round(time.Millisecond),
						row.Total.Round(time.Millisecond),
						row.Tokens,
						row.TokPerSec)
				}
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&cfg.baseURL, "url", "", "server base URL (default: auto-discover)")
	cmd.Flags().StringVar(&models, "models", "", "comma-separated model names (default: auto-discover)")
	cmd.Flags().StringVar(&cfg.prompt, "prompt", "Write a 150-word summary of the benefits of local LLM inference on Apple Silicon.", "prompt to send")
	cmd.Flags().StringVar(&cfg.promptFile, "prompt-file", "", "read prompt from a file (overrides --prompt)")
	cmd.Flags().StringVar(&cfg.outDir, "out", "runs", "output dir (relative to cwd)")
	cmd.Flags().DurationVar(&cfg.latency, "timeout", 120*time.Second, "max time per request")
	cmd.Flags().StringVar(&cfg.apiKey, "api-key", os.Getenv("PERF_API_KEY"), "API key for the server (or set PERF_API_KEY)")
	cmd.Flags().StringVar(&cfg.backend, "backend", "auto", "backend: auto, ollama, llamacpp, fermion (default: auto)")
	cmd.Flags().IntVar(&cfg.maxTokens, "max-tokens", 512, "max tokens to generate")
	cmd.Flags().IntVar(&cfg.start, "start", 0, "starting context size (default: half of model context)")
	cmd.Flags().IntVar(&cfg.floor, "floor", 32768, "stop at this context size (default: 32768)")
	cmd.Flags().IntVar(&cfg.maxStart, "max-start", 262144, "cap on the ladder start (default: 262144; raise to use a larger window)")
	cmd.Flags().BoolVar(&cfg.warmup, "warmup", true, "load each model with one throwaway request before the ladder (default: true)")
	cmd.Flags().Float64Var(&temperature, "temperature", 0, "Ollama temperature (omit for server default)")
	cmd.Flags().Float64Var(&topP, "top-p", 0, "Ollama top_p (omit for server default)")
	cmd.Flags().IntVar(&topK, "top-k", 0, "Ollama top_k (omit for server default)")
	cmd.Flags().IntVar(&seed, "seed", -1, "Ollama seed (omit for server default)")
	cmd.Flags().StringVar(&thinking, "thinking", "", "Ollama thinking level: low, medium, high, xhigh, max, or false to disable (omit for server default)")
	// Wire pointer options after flags are parsed
	cmd.PreRun = func(cmd *cobra.Command, args []string) {
		// Parse comma-separated model list
		if models != "" {
			for _, m := range strings.Split(models, ",") {
				if m = strings.TrimSpace(m); m != "" {
					cfg.models = append(cfg.models, m)
				}
			}
		}
		if cmd.Flags().Changed("temperature") {
			cfg.temperature = &temperature
		}
		if cmd.Flags().Changed("top-p") {
			cfg.topP = &topP
		}
		if cmd.Flags().Changed("top-k") {
			cfg.topK = &topK
		}
		if cmd.Flags().Changed("seed") {
			cfg.seed = &seed
		}
		if cmd.Flags().Changed("thinking") {
			cfg.thinking = &thinking
		}
	}
	return cmd
}

// defaultSweepModel resolves the single-model default for a backend.
func defaultSweepModel(backend, baseURL string) (string, error) {
	switch backend {
	case "ollama":
		return sys.OllamaDefaultModel(baseURL)
	case "fermion":
		return defaultFermionModel(baseURL)
	default: // llamacpp
		return "", fmt.Errorf("could not determine model (pass --models)")
	}
}

func runModelSweep(model, backend, baseURL string, cfg sweepConfig, catalog *sys.ModelContextCatalog, ctxByModel map[string]int64, cmd *cobra.Command) (*sweepResult, error) {
	fmt.Printf("\n=== %s ===\n", model)
	var ctxLen int64
	if backend == "ollama" {
		// Context length comes from the shared catalog; a single /api/show is
		// only issued if the model is not in the catalog.
		var err error
		ctxLen, err = catalog.ContextLength(model)
		if err != nil {
			return nil, fmt.Errorf("could not read model context length: %w", err)
		}
	} else {
		ctxLen = ctxByModel[model]
	}
	if ctxLen > 0 {
		fmt.Printf("Model: %s (ctx %d)\n", model, ctxLen)
	} else {
		fmt.Printf("Model: %s (context unknown; --start required)\n", model)
	}

	start := cfg.start
	if start <= 0 {
		start = int(ctxLen / 2)
		if start <= 0 {
			return nil, fmt.Errorf("could not determine model context length (pass --start)")
		}
	}
	// Cap the ladder start at a sane size to avoid multi-minute prefills.
	// The model may support 1M+ context, but sweeping that on a long prompt is
	// impractical. The cap is configurable via --max-start.
	maxStart := cfg.maxStart
	if maxStart <= 0 {
		maxStart = 262144
	}
	if start > maxStart {
		fmt.Printf("Note: capping sweep start from %d to %d (pass --max-start to override)\n", start, maxStart)
		start = maxStart
	}
	if cfg.floor <= 0 {
		cfg.floor = 32768
	}
	if cfg.floor > start {
		return nil, fmt.Errorf("--floor (%d) must be <= --start (%d)", cfg.floor, start)
	}

	// Build the context-size ladder: start, start/2, start/4, ... >= floor
	sizes := []int{}
	for sz := start; sz >= cfg.floor; sz /= 2 {
		sizes = append(sizes, sz)
	}
	fmt.Printf("Sweeping context sizes: %v\n\n", sizes)

	run := func(opts bench.Options) (*bench.Result, error) {
		if backend == "ollama" {
			return bench.RunOllama(opts)
		}
		return bench.Run(opts)
	}

	// Warm up: load the model with one throwaway request so the first rung
	// measures context size, not model-load time. A cold model's first request
	// absorbs load time (seconds), which otherwise masks the context signal.
	// The warmup request's total duration is the model-load time we capture.
	var loadTime time.Duration
	if cfg.warmup {
		fmt.Printf("--- warmup (loading model) ---\n")
		warmOpts := bench.Options{
			BaseURL:     baseURL,
			Model:       model,
			Prompt:      paddedPrompt(cfg.prompt, cfg.floor),
			Timeout:     cfg.latency,
			MaxTokens:   1,
			APIKey:      cfg.apiKey,
			ContextSize: cfg.floor,
			Temperature: cfg.temperature,
			TopP:        cfg.topP,
			TopK:        cfg.topK,
			Seed:        cfg.seed,
			Thinking:    cfg.thinking,
		}
		if warm, err := run(warmOpts); err != nil {
			fmt.Printf("  warmup failed: %v (continuing)\n", err)
		} else {
			loadTime = warm.Total
			fmt.Printf("  model loaded in %s\n", loadTime.Round(time.Millisecond))
		}
	}

	rows := []sweepRow{}
	for _, sz := range sizes {
		fmt.Printf("--- context %d ---\n", sz)
		// Scale timeout with context size: prefill cost grows with the ladder.
		scaledTimeout := cfg.latency
		if sz > cfg.floor {
			scaledTimeout = cfg.latency * time.Duration(sz/cfg.floor)
		}
		opts := bench.Options{
			BaseURL:     baseURL,
			Model:       model,
			Prompt:      paddedPrompt(cfg.prompt, sz),
			Timeout:     scaledTimeout,
			MaxTokens:   cfg.maxTokens,
			APIKey:      cfg.apiKey,
			ContextSize: sz,
			Temperature: cfg.temperature,
			TopP:        cfg.topP,
			TopK:        cfg.topK,
			Seed:        cfg.seed,
			Thinking:    cfg.thinking,
		}
		result, err := run(opts)
		if err != nil {
			fmt.Printf("  error: %v (timeout %s)\n", err, scaledTimeout.Round(time.Second))
			rows = append(rows, sweepRow{Context: sz, Err: err.Error()})
			continue
		}
		fmt.Printf("  TTFT %s  Total %s  %d tokens  %.1f tok/s\n",
			result.TTFT.Round(time.Millisecond), result.Total.Round(time.Millisecond),
			result.Tokens, result.TokensPerSec)
		rows = append(rows, sweepRow{
			Context:   sz,
			TTFT:      result.TTFT,
			Total:     result.Total,
			Tokens:    result.Tokens,
			TokPerSec: result.TokensPerSec,
		})
	}
	return &sweepResult{Model: model, ModelCtx: ctxLen, LoadTime: loadTime, Rows: rows}, nil
}

// paddedPrompt returns prompt padded with filler until its estimated token
// count reaches targetTokens, for OpenAI-compatible backends that have no
// num_ctx knob. For Ollama it is a no-op: num_ctx sets the window and
// padding would only waste prefill time. Estimate: 4 chars per token, the
// same fallback estimator bench.Run uses.
func paddedPrompt(prompt string, targetTokens int) string {
	if targetTokens <= 0 || estimateTokens(prompt) >= targetTokens {
		return prompt
	}
	filler := "\nPadding text to grow the prompt. "
	var b strings.Builder
	b.WriteString(prompt)
	for estimateTokens(b.String()) < targetTokens {
		b.WriteString(filler)
	}
	return b.String()
}

func estimateTokens(s string) int {
	return len(s) / 4
}

func writeSweepSummary(path, baseURL string, results []sweepResult) {
	var b []byte
	b = append(b, []byte("# Context-size sweep\n\n")...)
	b = append(b, fmt.Sprintf("- server: %s\n", baseURL)...)
	b = append(b, fmt.Sprintf("- timestamp: %s\n\n", time.Now().Format(time.RFC3339))...)
	for _, r := range results {
		b = append(b, fmt.Sprintf("## %s\n\n", r.Model)...)
		if r.ModelCtx > 0 {
			b = append(b, fmt.Sprintf("- model context: %d\n", r.ModelCtx)...)
		}
		if r.LoadTime > 0 {
			b = append(b, fmt.Sprintf("- load time: %s\n", r.LoadTime.Round(time.Millisecond))...)
		}
		b = append(b, []byte("\n| context | TTFT | total | tokens | tok/s |\n")...)
		b = append(b, []byte("| --- | --- | --- | --- | --- |\n")...)
		for _, row := range r.Rows {
			if row.Err != "" {
				b = append(b, fmt.Sprintf("| %d | error: %s | | | |\n", row.Context, row.Err)...)
				continue
			}
			b = append(b, fmt.Sprintf("| %d | %s | %s | %d | %.1f |\n",
				row.Context,
				row.TTFT.Round(time.Millisecond),
				row.Total.Round(time.Millisecond),
				row.Tokens,
				row.TokPerSec)...)
		}
		b = append(b, []byte("\n")...)
	}
	os.WriteFile(path, b, 0o644)
}

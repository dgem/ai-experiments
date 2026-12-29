package cmd

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/dgem/ai-experiments/projects/local-perf/internal/sys"
)

func newModelsCmd() *cobra.Command {
	var baseURL string
	var backend string
	var detail bool
	var jsonOut bool
	var modelsFile string

	cmd := &cobra.Command{
		Use:   "models",
		Short: "List models available to the local server (or a local catalog)",
		Long: "List models available to the local server, backend-agnostic.\n\n" +
			"Discovery sources:\n" +
			"  --models-file <path>  scan a local catalog (JSON), independent of any server\n" +
			"  --backend ollama      Ollama /api/tags (+ /api/ps for loaded state)\n" +
			"  --backend llamacpp    OpenAI-compatible /v1/models\n" +
			"  --backend fermion     Fermion Research Neutrino-2, OpenAI-compatible /v1/models\n" +
			"  --backend auto (def)  prefer Ollama /api/tags, fall back to /v1/models\n\n" +
			"The default listing is fast (no per-model /api/show). Pass --detail to\n" +
			"enrich missing fields (e.g. context length for mlx models) via /api/show.",
		RunE: func(cmd *cobra.Command, args []string) error {
			// Local catalog: no server calls at all.
			if modelsFile != "" {
				names, err := sys.LoadLocalModelList(modelsFile)
				if err != nil {
					return err
				}
				models := make([]sys.OllamaModelInfo, 0, len(names))
				for _, n := range names {
					models = append(models, sys.OllamaModelInfo{Name: n})
				}
				return renderModels(models, jsonOut, "local catalog "+modelsFile)
			}

			b, url, err := resolveBackend(benchConfig{baseURL: baseURL, backend: backend})
			if err != nil {
				return err
			}

			var models []sys.OllamaModelInfo
			if b == "ollama" {
				if detail {
					models, err = sys.OllamaModelsDetailed(url)
				} else {
					models, err = sys.OllamaModels(url)
				}
			} else {
				// OpenAI-compatible /v1/models (llama.cpp, Ollama, etc.).
				models, err = sys.OpenAIListModels(url)
			}
			if err != nil {
				return err
			}
			return renderModels(models, jsonOut, fmt.Sprintf("%s at %s", b, url))
		},
	}
	cmd.Flags().StringVar(&baseURL, "url", "", "server base URL (default: auto-discover)")
	cmd.Flags().StringVar(&backend, "backend", "auto", "backend: auto, ollama, llamacpp, fermion (default: auto)")
	cmd.Flags().BoolVar(&detail, "detail", false, "enrich missing fields via /api/show (Ollama only)")
	cmd.Flags().BoolVar(&jsonOut, "json", false, "emit machine-readable JSON")
	cmd.Flags().StringVar(&modelsFile, "models-file", "", "scan a local model catalog (JSON), independent of any server")
	return cmd
}

// renderModels prints the model list as a table or JSON.
func renderModels(models []sys.OllamaModelInfo, jsonOut bool, source string) error {
	if jsonOut {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(models)
	}
	if len(models) == 0 {
		fmt.Println("No models found.")
		return nil
	}
	fmt.Printf("%s\n\n", source)
	for _, m := range models {
		loaded := ""
		if m.Loaded {
			loaded = " [loaded]"
		}
		ctx := ""
		if m.ContextLength > 0 {
			ctx = fmt.Sprintf("ctx %d", m.ContextLength)
		}
		owner := ""
		if m.Owner != "" {
			owner = " (" + m.Owner + ")"
		}
		fmt.Printf("%-40s %-12s %-12s %-8s %s%s%s\n",
			m.Name, m.ParameterSize, m.Quantization, m.Runner, ctx, owner, loaded)
	}
	fmt.Printf("\n%d model(s)\n", len(models))
	return nil
}

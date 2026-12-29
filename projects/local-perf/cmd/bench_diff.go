package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"
)

type report struct {
	Timestamp    string  `json:"timestamp"`
	TTFTMs       float64 `json:"ttft_ms"`
	TotalMs      float64 `json:"total_ms"`
	Tokens       int64   `json:"tokens"`
	TokensPerSec float64 `json:"tokens_per_sec"`
}

func newBenchDiffCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "diff <report-a> <report-b>",
		Short: "Compare two bench reports",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			a, err := loadReport(args[0])
			if err != nil {
				return err
			}
			b, err := loadReport(args[1])
			if err != nil {
				return err
			}

			fmt.Printf("A (%s)\n  TTFT: %.0f ms   Total: %.0f ms   %.1f tok/s\n",
				filepath.Base(args[0]), a.TTFTMs, a.TotalMs, a.TokensPerSec)
			fmt.Printf("B (%s)\n  TTFT: %.0f ms   Total: %.0f ms   %.1f tok/s\n",
				filepath.Base(args[1]), b.TTFTMs, b.TotalMs, b.TokensPerSec)
			fmt.Printf("\nDelta: TTFT %+.0f ms   Total %+.0f ms   Tok/s %+.1f\n",
				b.TTFTMs-a.TTFTMs, b.TotalMs-a.TotalMs, b.TokensPerSec-a.TokensPerSec)
			return nil
		},
	}
}

func loadReport(path string) (*report, error) {
	if st, err := os.Stat(path); err == nil && st.IsDir() {
		path = filepath.Join(path, "report.json")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var r report
	if err := json.Unmarshal(data, &r); err != nil {
		return nil, err
	}
	return &r, nil
}

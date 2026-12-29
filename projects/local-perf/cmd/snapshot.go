package cmd

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/dgem/ai-experiments/projects/local-perf/internal/sys"
)

func newSnapshotCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "snapshot",
		Short: "Capture a memory/pressure snapshot of the machine",
		RunE: func(cmd *cobra.Command, args []string) error {
			snap, err := sys.Gather()
			if err != nil {
				return fmt.Errorf("gather snapshot: %w", err)
			}
			fmt.Print(snap.Render())
			return nil
		},
	}
}

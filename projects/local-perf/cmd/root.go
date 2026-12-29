package cmd

import "github.com/spf13/cobra"

var root = &cobra.Command{
	Use:   "local-perf",
	Short: "Local LLM performance tooling for Apple Silicon",
	Long:  "Measure system memory, LLM throughput and latency for local models.",
}

func addCommands() {
	root.AddCommand(newSnapshotCmd())
	root.AddCommand(newModelsCmd())
	root.AddCommand(newSweepCmd())
	root.AddCommand(newBenchCmd())
	root.AddCommand(newBenchDiffCmd())
}

func NewRootCmd(version string) *cobra.Command {
	root.Version = version
	addCommands()
	return root
}

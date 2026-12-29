package cmd

import (
	"fmt"
	"os"
)

// resolvePrompt returns the prompt text, reading from --prompt-file if set.
// If both are set, the file wins (it is the explicit source).
func resolvePrompt(promptFlag, promptFile string) (string, error) {
	if promptFile != "" {
		data, err := os.ReadFile(promptFile)
		if err != nil {
			return "", fmt.Errorf("reading prompt file: %w", err)
		}
		return string(data), nil
	}
	if promptFlag == "" {
		return "", fmt.Errorf("prompt is empty (pass --prompt or --prompt-file)")
	}
	return promptFlag, nil
}

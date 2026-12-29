# ai-experiements

This repo contains multiple AI experiment subprojects. Each subproject is isolated with its own data, prompts, and runs.

## Structure

- projects/<project-name>/
  - data/     Raw and curated inputs
  - prompts/  Prompt templates (Markdown)
  - runs/     Outputs and logs
  - README.md Project notes and how to run
- shared/    Reusable prompt parts, schemas, utilities

## Quick start

Run the example project:

- Build a run artifact: `make run PROJECT=example-review`
- View the output: `cat projects/example-review/runs/latest/output.md`

## local-perf

- Build: `make local-perf`
- Snapshot: `make local-perf-snapshot`
- Bench: `make local-perf-bench`
- Sweep (uses the shared long prompt by default): `make local-perf-sweep`
  - Override: `make local-perf-sweep SWEEP_MODELS=gemma4:e2b-mlx SWEEP_MAX_TOKENS=64 SWEEP_START=131072`
  - Flags: `SWEEP_PROMPT`, `SWEEP_MODELS`, `SWEEP_MAX_TOKENS`, `SWEEP_START`, `SWEEP_FLOOR`, `SWEEP_TIMEOUT`, `SWEEP_OUT`

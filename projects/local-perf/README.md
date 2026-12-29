# local-perf

CLI for measuring local LLM performance on Apple Silicon. Supports Ollama
(auto-discovered, native `/api/chat`), llama.cpp (`llama-server`, auto-discovered
via `lsof`), and Fermion Research Neutrino-2 (OpenAI-compatible, default
`http://127.0.0.1:8000/v1`).

## Commands

- `perf snapshot` — print a memory/pressure snapshot: free percentage, swap I/O, compressor, and the top processes by memory.
- `perf models` — list models, backend-agnostic. Fast by default (no per-model `/api/show`); `--detail` enriches missing fields, `--json` emits machine-readable output, and `--models-file` scans a local catalog independent of any server.
- `perf bench` — send a prompt to the local server and report TTFT, total latency, and tokens/sec. Writes `report.json` and `report.md` into `runs/<timestamp>/`.
- `perf sweep` — run bench across a context-size ladder for one or more models (default: half of each model's context, halving down to 32K). Writes `sweep.md` into `runs/sweep-<timestamp>/`.
- `perf diff <a> <b>` — compare two bench reports (paths to a report dir or `report.json`).

## Flags / env

- `--backend` — `auto` (default), `ollama`, `llamacpp`, or `fermion`.
- `--url` — server base URL. Default: auto-discover (Ollama preferred, then llama-server, then Fermion on `:8000`). Accepts either the host root (`http://127.0.0.1:8000`) or the OpenAI base (`http://127.0.0.1:8000/v1`) — a trailing `/v1` is normalized away.
- `--model` — model name. Default: auto-discovered for Ollama (first loaded model, else first listed), first `/v1/models` entry for fermion (falling back to `neutrino-2`), server default for llama.cpp.
- `FERMIN_HOST` — explicit fermion server URL (e.g. `http://127.0.0.1:8000/v1`), used when `--backend fermion` and `--url` is unset.
- `--prompt` — prompt to send.
- `--prompt-file` — read prompt from a file (overrides `--prompt`). Useful for long documents.
- `--max-tokens` — max tokens to generate (default: 512).
- `--start` / `--floor` — sweep ladder bounds (default: half of model context → 32768, capped at 262144). Per-rung timeout scales with context size.
- `--max-start` — cap on the ladder start (default: 262144; raise to use a larger window).
- `--warmup` — `sweep` only: load each model with one throwaway request before the ladder so the first rung measures context size, not model-load time (default: true; pass `--warmup=false` to disable).
- `--models` — comma-separated model list for `sweep` (default: auto-discover).
- `--models-file` — scan a local model catalog (JSON) instead of a server. Shape: `{"models": ["qwen3.8:27b-mlx", ...]}` (a bare JSON array of names also works). Honors env `PERF_MODELS_FILE`.
- `--detail` — `perf models` only: enrich missing fields (e.g. context length for mlx models) via `/api/show`. Off by default to keep request noise low.
- `--json` — `perf models` only: emit the model list as JSON.
- `--context-size` — Ollama `num_ctx` (default: server default).
- `--temperature` / `--top-p` / `--top-k` / `--seed` — Ollama generation options (omit for server default).
- `--thinking` — Ollama thinking level: `low`, `medium`, `high`, `xhigh`, `max`, or `false` to disable (omit for server default). Controls how much the model reasons before responding.
- `--timeout` — max time for the request.
- `--api-key` / env `PERF_API_KEY` — required if your server requires an API key. Fermion defaults to `fermion-local` when unset.
- `--out` — output directory (default: `runs/`).

## Examples

```sh
./bin/perf snapshot
./bin/perf models                                # fast: /api/tags + /api/ps only
./bin/perf models --detail                       # enrich missing fields via /api/show
./bin/perf models --json                         # machine-readable output
./bin/perf models --backend llamacpp             # OpenAI-compatible /v1/models
./bin/perf models --backend fermion              # Fermion :8000/v1 (ctx from /v1/models)
./bin/perf models --models-file models.json      # scan a local catalog, no server
./bin/perf bench                                # auto-discover Ollama + model
./bin/perf bench --model gemma4:e2b-mlx --context-size 8192
./bin/perf bench --model inkling-2-mini:26b-a5b-nvfp4 --temperature 0.7 --top-p 0.9 --seed 42
./bin/perf bench --model qwen4:35b-a3b-nvfp4 --thinking low --max-tokens 1024
./bin/perf bench --backend llamacpp
./bin/perf bench --backend fermion               # default http://127.0.0.1:8000/v1, model neutrino-2
./bin/perf bench --backend fermion --url http://127.0.0.1:8000/v1 --max-tokens 1024
./bin/perf bench --prompt-file ../example-review/data/input.txt --max-tokens 256
./bin/perf sweep --backend fermion --start 4096 --floor 1024 --max-tokens 32
./bin/perf sweep --models gemma4:e2b-mlx --max-tokens 32
./bin/perf sweep --models gemma4:e2b-mlx,inkling-2-mini:26b-a5b-nvfp4 --max-tokens 32
./bin/perf sweep --models gemma4:e2b-mlx --start 131072 --floor 32768 --max-tokens 32
./bin/perf sweep --models qwen3.8:27b-mlx --prompt-file ../coding-challenge/prompt.md --max-tokens 4096 --start 262144 --max-start 262144
./bin/perf diff runs/1699999999 runs/1700000499
```

## Coding Challenge

The `projects/coding-challenge/` directory contains a Go coding challenge
(rate limiter library) that can be used as a benchmark task. It includes:

- `CHALLENGE.md` — full specification
- `prompt.md` — condensed prompt for the local-perf tool
- `ratelimiter_test.go` — comprehensive test suite
- `runs/` — output directory for model responses (gitignored)

Use it to stress-test context-window behavior at large context sizes:

```sh
make local-perf-challenge
# or manually:
bin/local-perf sweep --prompt-file ../coding-challenge/prompt.md \
  --models qwen3.8:27b-mlx,qwen3.6:27b-mlx \
  --max-tokens 4096 --start 262144 --max-start 262144 --floor 32768 \
  --out ../projects/coding-challenge/runs

# With thinking control (e.g., low thinking for faster responses):
bin/local-perf bench --prompt-file ../coding-challenge/prompt.md \
  --model qwen4:35b-a3b-nvfp4 --max-tokens 131072 --thinking low --timeout 3000s
```

Model outputs are written to `projects/coding-challenge/runs/<timestamp>/`,
keeping the challenge folder clean and allowing multiple models to be compared.

The challenge is designed to test understanding of time-based algorithms,
concurrent data structures, and resource management. A competent implementation
should take 2-4 hours.

## Build

```sh
go build -o bin/perf .
```

## Notes

- macOS-specific (`memory_pressure`, `lsof`, `ps`). Gracefully degrades where tools are missing.
- Ollama autodiscovery probes candidate listeners with `/api/tags` and prefers the
  default `11434` port, so it works even with multiple Ollama processes running.
- `perf models` is fast by default: a single `/api/tags` + `/api/ps` pair, no
  per-model `/api/show`. `--detail` enriches only the models missing a context
  length. `sweep` builds one shared catalog and reuses context lengths across
  models, so it no longer re-queries metadata per model.
- Discovery is backend-agnostic: Ollama (`/api/tags`), any OpenAI-compatible
  server (`/v1/models`, e.g. llama.cpp and Fermion Research), or a local
  `--models-file` catalog. Fermion's `/v1/models` reports the context window,
  so `perf models --backend fermion` shows `ctx 262144` for `neutrino-2`.
- Fermion bench runs capture streamed `reasoning_content` as the thinking
  trace and the terminal `fermion_stats` block (prefill seconds, decode
  tok/s, cached tokens) into `report.json`/`report.md`.
- `sweep` supports OpenAI-compatible backends via prompt padding: each rung
  repeats filler until the prompt's estimated token count reaches the rung
  target, since there is no `num_ctx` equivalent. Ollama still uses `num_ctx`.
- Reports are written to `runs/<timestamp>/` and feed `perf diff`.
- TUI: future work.

PROJECT ?= example-review
PROVIDER ?= openai
MODEL ?= gpt-4.1-mini
RUN_DIR := $(CWD)/$(PROJECT)/runs/latest
LOCAL_PERF_DIR := projects/local-perf
BIN_DIR ?= $(shell pwd)/bin

# Default sweep inputs: realistic long prompt, auto-discovered models, 32K floor.
SWEEP_PROMPT ?= shared/prompt-pack/long-prompt.md
SWEEP_MODELS ?= inkling-2-mini:26b-a5b-nvfp4
SWEEP_MAX_TOKENS ?= 256
SWEEP_START ?=
SWEEP_FLOOR ?= 32768
SWEEP_TIMEOUT ?= 180s
SWEEP_OUT ?= runs

# Coding challenge sweep: Go rate limiter task at 262K context.
CHALLENGE_PROMPT ?= projects/coding-challenge/prompt.md
CHALLENGE_MODELS ?= qwen3.8:27b-mlx,qwen3.6:27b-mlx
CHALLENGE_MAX_TOKENS ?= 4096
CHALLENGE_START ?= 262144
CHALLENGE_FLOOR ?= 32768
CHALLENGE_TIMEOUT ?= 300s
CHALLENGE_OUT ?= projects/coding-challenge/runs

.PHONY: run clean list local-perf local-perf-snapshot local-perf-bench local-perf-sweep local-perf-clean local-perf-challenge local-perf-fermion

list:
	@echo "Available projects:" && ls -1 projects

run:
	@PROJECT=$(PROJECT) PROVIDER=$(PROVIDER) MODEL=$(MODEL) bash shared/scripts/run_prompt.sh

clean:
	@rm -rf projects/$(PROJECT)/runs/latest

local-perf-env:
	mkdir -p $(BIN_DIR)

local-perf: local-perf-env
	cd $(LOCAL_PERF_DIR) && go build -o $(BIN_DIR)/local-perf .

local-perf-install:
	cd $(LOCAL_PERF_DIR) && go install .

local-perf-snapshot: local-perf
	cd $(LOCAL_PERF_DIR) && $(BIN_DIR)/local-perf snapshot

local-perf-bench: local-perf
	cd $(LOCAL_PERF_DIR) && $(BIN_DIR)/local-perf bench

local-perf-sweep: local-perf
	cd $(LOCAL_PERF_DIR) && $(BIN_DIR)/local-perf sweep \
		--prompt-file $(SWEEP_PROMPT) \
		--models $(SWEEP_MODELS) \
		--max-tokens $(SWEEP_MAX_TOKENS) \
		--floor $(SWEEP_FLOOR) \
		--timeout $(SWEEP_TIMEOUT) \
		--out $(SWEEP_OUT) $(if $(SWEEP_START),--start $(SWEEP_START),)

local-perf-fermion: local-perf
	cd $(LOCAL_PERF_DIR) && $(BIN_DIR)/local-perf models --backend fermion && \
		$(BIN_DIR)/local-perf bench --backend fermion --url http://127.0.0.1:8000/v1 --max-tokens 512

local-perf-clean:
	cd $(LOCAL_PERF_DIR) && rm -rf $(BIN_DIR)/local-perf runs/[0-9]*

local-perf-challenge: local-perf
	cd $(LOCAL_PERF_DIR) && $(BIN_DIR)/local-perf sweep \
		--prompt-file ../$(CHALLENGE_PROMPT) \
		--models $(CHALLENGE_MODELS) \
		--max-tokens $(CHALLENGE_MAX_TOKENS) \
		--start $(CHALLENGE_START) \
		--floor $(CHALLENGE_FLOOR) \
		--max-start $(CHALLENGE_START) \
		--timeout $(CHALLENGE_TIMEOUT) \
		--out ../$(CHALLENGE_OUT)

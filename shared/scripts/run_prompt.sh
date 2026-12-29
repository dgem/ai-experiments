#!/usr/bin/env bash
set -euo pipefail

log_info() {
  printf '[info] %s\n' "$*" 1>&2
}

log_error() {
  printf '[error] %s\n' "$*" 1>&2
}

die() {
  log_error "$*"
  exit 1
}

trap 'log_error "run_prompt.sh failed at line ${LINENO}"' ERR

PROJECT="${PROJECT:-example-review}"
PROVIDER="${PROVIDER:-openai}"
MODEL="${MODEL:-gpt-4.1-mini}"
if [[ "${PROVIDER}" == "ollama" ]]; then
  if [[ -z "${MODEL}" || "${MODEL}" == "gpt-4.1-mini" ]]; then
    MODEL="llama2:13b"
  fi
fi
RUN_DIR="projects/${PROJECT}/runs/latest"
PROMPT_PATH="projects/${PROJECT}/prompts/prompt.md"
DATA_PATH="projects/${PROJECT}/data/input.txt"
OUT_PATH="${RUN_DIR}/output.md"
OLLAMA_HOST="${OLLAMA_HOST:-http://localhost:11434}"

ensure_prereqs() {
  if [[ "${PROVIDER}" == "ollama" ]]; then
    command -v ollama >/dev/null 2>&1 || die "ollama CLI not found"
  else
    [[ -n "${OPEN_API_KEY:-}" ]] || die "OPEN_API_KEY is not set"
  fi
  command -v jq >/dev/null 2>&1 || die "jq is required"
  command -v curl >/dev/null 2>&1 || die "curl is required"
}

build_input() {
  if [[ ! -f "${PROMPT_PATH}" ]]; then
    die "prompt file not found: ${PROMPT_PATH}"
  fi
  if [[ ! -f "${DATA_PATH}" ]]; then
    die "data file not found: ${DATA_PATH}"
  fi
  printf '%s\n\n# Data\n%s' "$(cat "${PROMPT_PATH}")" "$(cat "${DATA_PATH}")"
}

run_ollama() {
  local input="$1"
  local list
  if ! list=$(ollama list 2>&1); then
    die "ollama list failed: ${list}"
  fi
  if ! printf '%s' "${list}" | awk 'NR>1 {print $1}' | grep -qx "${MODEL}"; then
    die "ollama model not found: ${MODEL}. Try: ollama pull ${MODEL}"
  fi
  local payload response body status err text
  payload=$(jq -n --arg model "${MODEL}" --arg content "${input}" '{model: $model, messages: [{role:"user", content:$content}], stream: false}')
  response=$(curl -sS -w '\n%{http_code}' "${OLLAMA_HOST}/api/chat" \
    -H "Content-Type: application/json" \
    -d "${payload}")
  body=$(printf '%s' "${response}" | sed '$d')
  status=$(printf '%s' "${response}" | tail -n1)

  if [[ "${status}" != "200" ]]; then
    err=$(printf '%s' "${body}" | jq -r '.error // .')
    die "ollama chat error (${status}): ${err}"
  fi

  text=$(printf '%s' "${body}" | jq -r '.message.content // ""')
  printf '%s' "${text}"
}

run_openai() {
  local input="$1"
  local payload response body status err text
  payload=$(jq -n --arg model "${MODEL}" --arg input "${input}" '{model: $model, input: $input}')
  response=$(curl -sS -w '\n%{http_code}' https://api.openai.com/v1/responses \
    -H "Authorization: Bearer ${OPEN_API_KEY}" \
    -H "Content-Type: application/json" \
    -d "${payload}")

  body=$(printf '%s' "${response}" | sed '$d')
  status=$(printf '%s' "${response}" | tail -n1)

  if [[ "${status}" != "200" ]]; then
    err=$(printf '%s' "${body}" | jq -r '.error.message // .')
    die "OpenAI API error (${status}): ${err}"
  fi

  text=$(printf '%s' "${body}" | jq -r '(.output_text // ( [ .output[]?.content[]? | select(.type=="output_text") | .text ] | join("") )) // ""')
  printf '%s' "${text}"
}

write_output() {
  local text="$1"
  if [[ -z "${text}" ]]; then
    text="(No output returned)"
  fi
  mkdir -p "${RUN_DIR}"
  {
    printf '%s\n' '---'
    printf 'provider: %s\n' "${PROVIDER}"
    printf 'model: %s\n' "${MODEL}"
    printf 'project: %s\n' "${PROJECT}"
    printf 'run_at: %s\n' "$(date -u +%Y-%m-%dT%H:%M:%SZ)"
    printf '%s\n\n' '---'
    printf '%s\n' "${text}"
  } > "${OUT_PATH}"
}

ensure_prereqs
log_info "provider=${PROVIDER} model=${MODEL} project=${PROJECT}"

INPUT=$(build_input)

if [[ "${PROVIDER}" == "ollama" ]]; then
  TEXT=$(run_ollama "${INPUT}")
else
  TEXT=$(run_openai "${INPUT}")
fi

write_output "${TEXT}"
log_info "Wrote ${OUT_PATH}"

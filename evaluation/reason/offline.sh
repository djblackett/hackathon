#!/bin/bash
# Runs a command next to a local Ollama in a network namespace that holds only
# a loopback device. Nothing inside can reach another computer, so inference is
# local by construction and there is no cloud service to fall back to.
#   LLM_HOME=.m3-llm evaluation/reason/offline.sh COMMAND...
set -euo pipefail
cd "$(dirname "$0")/../.."
export LLM_HOME=$(realpath "${LLM_HOME:-.m3-llm}")
if [ "${1:-}" != --inside ]; then
	exec unshare --user --map-root-user --net -- "$0" --inside "$@"
fi
shift
ip link set lo up
[ "$(ip -o link | wc -l)" = 1 ] || { echo "another network device is present" >&2; exit 1; }
export HOME=$LLM_HOME/home OLLAMA_MODELS=$LLM_HOME/models OLLAMA_NO_CLOUD=1 OLLAMA_NUM_PARALLEL=${OLLAMA_NUM_PARALLEL:-1} OLLAMA_MAX_LOADED_MODELS=1
export LLAMA_ARG_CACHE_RAM=0 # else old prompts pile up in memory, up to 8 GB
port=${LLM_PORT:-11555}
OLLAMA_HOST=127.0.0.1:$port "$LLM_HOME/ollama/bin/ollama" serve >"$LLM_HOME/serve.log" 2>&1 &
server=$!
trap 'kill $server; wait $server 2>/dev/null || true' EXIT
for _ in $(seq 100); do curl -sf "http://127.0.0.1:$port/api/version" >/dev/null && break; sleep .1; done
OLLAMA_HOST=http://127.0.0.1:$port/api/generate "$@"

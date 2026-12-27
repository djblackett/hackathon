#!/usr/bin/env bash
# Offline after public acquisition. Use a private, unsynchronised checkout.
set -euo pipefail
umask 077
cd "$(dirname "$0")/../.."
if [[ $# -gt 1 || ( $# == 1 && $1 != --private ) ]]; then
  echo "usage: bash evaluation/real/replay.sh [--private]" >&2
  exit 2
fi
git diff --exit-code --quiet 1d9aa62 -- internal cmd go.mod go.sum evaluation/probe evaluation/names evaluation/results/m2.json || {
  echo "Use a clean M3a checkout with the frozen M2 engines and evidence harness." >&2
  exit 1
}
mkdir -p .m3
export CGO_ENABLED=0 GOPROXY=off
go build -o .m3/ ./evaluation/probe ./cmd/client ./cmd/recovername
python3 -B evaluation/real/corpus.py prepare "$@"
python3 -B evaluation/real/observe.py "$@"
python3 -B evaluation/real/sample.py "$@"
python3 -B evaluation/real/analyse.py "$@"

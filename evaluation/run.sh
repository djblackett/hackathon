#!/usr/bin/env bash
# Use an empty destination. Keep file previews and temporary probes out of git.
set -euo pipefail
output=$1
mkdir "$output"
output=$(realpath "$output")
stage=$(mktemp -d)
trap 'chmod -R u+w -- "$stage" && rm -rf -- "$stage"' EXIT
export PYTHONDONTWRITEBYTECODE=1
export M1_FIXTURES="$stage/fixtures"
export M1_GO_IMAGES="${M1_GO_IMAGES:-$(go env GOROOT)/src/image/testdata}"
# Only retrieve module sources after reviewing their fixture provenance.
GOMODCACHE="$M1_FIXTURES" go mod download $(awk '$1 ~ /\/(mscfb|pdf)$/ {print $1"@"$2}' go.mod)
(
 cd evaluation/reference
 GOMODCACHE="$M1_FIXTURES" go mod download $(awk '$1 ~ /\/mimetype$/ {print $1"@"$2}' go.mod)
 go build -o "$stage/ref" .
)
base="$stage/baseline"
mkdir "$base"
git archive 250b5b65cc18ee30d32617b7222a1857dfd8a008 cmd internal go.mod go.sum | tar -xf - -C "$base"
mkdir "$base/probe"
sed '/ev.Observations/d; /Replay already/,/^	}/d; /if os.Getenv("M2_PROBE")/,/^	}/d' evaluation/probe/main.go > "$base/probe/main.go"
build() {
 go build -buildvcs=false -o "$stage/$1-client" ./cmd/client
 go build -buildvcs=false -o "$stage/$1-recovery" ./cmd/recovername
 go build -buildvcs=false -o "$stage/$1" "$2"
}
(cd "$base" && build before ./probe)
build after ./evaluation/probe
go build -o "$stage/plain" ./evaluation/plain
python3 evaluation/run.py "$stage/before" >"$stage/before.jsonl"
python3 evaluation/run.py "$stage/after" >"$stage/after.jsonl"
python3 evaluation/run.py "$stage/plain" reference >"$stage/plain.jsonl"
python3 evaluation/run.py "$stage/ref" reference >"$stage/ref.jsonl"
python3 evaluation/compare.py "$stage"/{before,after,plain,ref}.jsonl > "$output/comparison.json"
python3 evaluation/cli.py "$stage/before" "$stage/after" > "$output/cli.json"

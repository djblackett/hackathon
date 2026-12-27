#!/bin/sh
# Builds every benchmark binary into .m3-images/bin. The first Rust build takes
# a few minutes because of link-time optimisation.
set -eu
cd "$(dirname "$0")/../.."
out="$PWD/.m3-images/bin"
mkdir -p "$out" .m3-images/results
export CGO_ENABLED=0
go build -trimpath -ldflags='-s -w' -o "$out/recovername" ./cmd/recovername
go build -trimpath -ldflags='-s -w' -o "$out/gobench" ./evaluation/image/bench
GOAMD64=v3 go build -trimpath -ldflags='-s -w' -o "$out/gobench-v3" ./evaluation/image/bench
cd evaluation/image/rust
cargo build --release --locked
cp target/release/imgx "$out/imgx"
RUSTFLAGS='-C target-cpu=x86-64-v3' cargo build --release --locked --target-dir target/v3 &
cargo build --release --locked --features count-alloc --target-dir target/count &
wait
cp target/v3/release/imgx "$out/imgx-v3"
cp target/count/release/imgx "$out/imgx-count"
cd ../../..
CGO_ENABLED=1 go build -tags rustffi -trimpath -ldflags='-s -w' -o "$out/interop" ./evaluation/image/interop
ls -la "$out"

#!/bin/sh
# Writes the TypeScript of the bound service again. The generator repeats the
# path of the module in its folders, which the page doesn't need.
set -e
cd "$(dirname "$0")"
new=$(mktemp -d)
trap 'rm -rf "$new"' EXIT
go run github.com/wailsapp/wails/v3/cmd/wails3@v3.2.0 generate bindings -ts -i -names -noevents -noindex -b -f '-tags purego,production' -d "$new" .
rm -rf bindings
mv "$new/github.com/djblackett/bootdev-hackathon" bindings

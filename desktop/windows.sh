#!/bin/sh
# Builds the programs for Windows into this folder, on Linux or WSL, and copies
# them to the folder that is given, as Windows starts them best from a drive of
# its own:   sh windows.sh /mnt/c/Users/YOU/FileReviewDev
# ReviewPdf.exe, which draws PDF pages, needs Visual Studio: native\pdf\build.cmd
set -e
cd "$(dirname "$0")"
npm run build
export GOOS=windows CGO_ENABLED=0
go build -tags production -ldflags="-H windowsgui" -o FileReview.exe .
go build -ldflags="-H windowsgui" -o ReviewReader.exe ./reader
go build -o fixture.exe ./fixture
go build -ldflags="-H windowsgui" -o quiet.exe ./native/quiet
[ -e ReviewPdf.exe ] || echo "ReviewPdf.exe is missing: no PDF pages in previews"
if [ -n "$1" ]; then
  mkdir -p "$1"
  for x in FileReview ReviewReader ReviewPdf fixture quiet; do [ ! -e $x.exe ] || cp $x.exe "$1/"; done
  mkdir -p "$1/native" && cp native/*.ps1 "$1/native/" # the checks
fi

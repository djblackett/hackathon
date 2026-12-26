#!/bin/bash
f="$1"; o="$2/$(basename "$f").out"; s=$(date +%s%N)
timeout 20 ~/work/bin/renamer --explain "$f" >"$o" 2>&1; rc=$?
echo "rc: $rc" >>"$o"; echo "ms: $(( ($(date +%s%N)-s)/1000000 ))" >>"$o"

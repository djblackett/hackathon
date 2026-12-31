// A module of its own, so that "go build ./..." in the project leaves these
// scripts out. evidence/scripts/xlang_main.go links a Rust library that has to
// be built first; see evidence/scripts/RUN.md.
module github.com/djblackett/bootdev-hackathon/ai-file-renamer-research

go 1.27.5

package main

import (
	"encoding/json"
	"io"
	"os"
	"time"

	"github.com/ledongthuc/pdf"
)

func main() {
	out := map[string]any{"text": "", "preview": ""}
	defer func() { json.NewEncoder(os.Stdout).Encode(out) }()
	f, err := os.Open(os.Args[1])
	if err != nil {
		panic(err)
	}
	defer f.Close()
	var header [5]byte
	if _, err = f.ReadAt(header[:], 0); err != nil || string(header[:]) != "%PDF-" {
		return
	}
	st, _ := f.Stat()
	start := time.Now()
	r, err := pdf.NewReader(f, st.Size())
	if err != nil {
		out["error"] = true
		return
	}
	data, err := r.GetPlainText()
	if err != nil {
		out["error"] = true
		return
	}
	b, err := io.ReadAll(io.LimitReader(data, 64<<10))
	out["text"] = string(b)
	out["error"] = err != nil
	out["plain_us"] = time.Since(start).Microseconds()
}

package main

import (
	"encoding/json"
	"io"
	"os"
	"time"

	"github.com/gabriel-vasile/mimetype"
	"github.com/klippa-app/go-pdfium/requests"
	"github.com/klippa-app/go-pdfium/webassembly"
)

func main() {
	f, err := os.Open(os.Args[1])
	if err != nil {
		panic(err)
	}
	defer f.Close()
	b, _ := io.ReadAll(io.LimitReader(f, 8192))
	start := time.Now()
	ext := mimetype.Detect(b).Extension()
	out := map[string]any{"mime": ext, "mime_us": time.Since(start).Microseconds(), "text": "", "preview": ""}
	defer func() { json.NewEncoder(os.Stdout).Encode(out) }()
	if string(b[:min(5, len(b))]) != "%PDF-" {
		return
	}
	b, _ = os.ReadFile(os.Args[1])
	pool, err := webassembly.Init(webassembly.Config{MinIdle: 1, MaxIdle: 1, MaxTotal: 1})
	if err != nil {
		panic(err)
	}
	defer pool.Close()
	inst, err := pool.GetInstance(3 * time.Second)
	if err != nil {
		panic(err)
	}
	defer inst.Close()
	doc, err := inst.OpenDocument(&requests.OpenDocument{File: &b})
	if err != nil {
		out["error"] = true
		return
	}
	defer inst.FPDF_CloseDocument(&requests.FPDF_CloseDocument{Document: doc.Document})
	count, err := inst.FPDF_GetPageCount(&requests.FPDF_GetPageCount{Document: doc.Document})
	if err != nil {
		out["error"] = true
		return
	}
	text := ""
	for i := 0; i < min(6, count.PageCount); i++ {
		page, err := inst.FPDFText_LoadPage(&requests.FPDFText_LoadPage{Page: requests.Page{ByIndex: &requests.PageByIndex{Index: i, Document: doc.Document}}})
		if err != nil {
			continue
		}
		n, err := inst.FPDFText_CountChars(&requests.FPDFText_CountChars{TextPage: page.TextPage})
		if err == nil && n.Count > 0 {
			t, e := inst.FPDFText_GetText(&requests.FPDFText_GetText{TextPage: page.TextPage, Count: min(n.Count, 8192)})
			if e == nil {
				text += t.Text
			}
		}
		inst.FPDFText_ClosePage(&requests.FPDFText_ClosePage{TextPage: page.TextPage})
	}
	out["text"] = text
}

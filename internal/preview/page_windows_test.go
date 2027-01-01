package preview

import (
	"bytes"
	"context"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/engine/enginetest/corpus"
	"golang.org/x/image/font/gofont/goregular"
)

func TestWindowsPDF(t *testing.T) {
	exe, _ := os.Executable()
	if _, err := os.Stat(filepath.Join(filepath.Dir(exe), "ReviewPdf.exe")); err != nil {
		t.Skip("build native/pdf beside test executable")
	}
	dir := t.TempDir()
	ordinary := corpus.PDF("0 0 300 200", "", 3)
	samples := map[string][]byte{
		"embedded": corpus.EmbeddedFont(goregular.TTF),
		"scan":     corpus.PDFContent("0 0 300 200", "", 3, "q 280 0 0 180 10 10 cm BI /W 2 /H 2 /CS /RGB /BPC 8 /F /AHx ID FF000000FF000000FFFFFFFF> EI Q"),
		"grid":     corpus.PDFContent("0 0 300 200", "", 3, "3 w 10 10 280 180 re 10 90 m 290 90 l 150 10 m 150 190 l S BT /F1 18 Tf 20 100 Td (Test) Tj ET"),
		"wide":     ordinary,
		"rotate":   corpus.PDF("0 0 300 200]/Rotate 90/CropBox[0 0 270 180", "", 3),
		"portrait": corpus.PDF("0 0 200 300", "", 3),
		"huge":     corpus.PDF("0 0 9000000 200", "", 3),
		"bad":      []byte("%PDF-junk"),
		"cut":      ordinary[:140],
	}
	for name, b := range samples {
		path := filepath.Join(dir, name+".pdf")
		if err := os.WriteFile(path, b, 0600); err != nil {
			t.Fatal(err)
		}
		for _, page := range []int{1, 3, 2, 4} {
			r := NewReader()
			start := time.Now()
			p, err := r.Page(t.Context(), path, page, 300)
			r.Close()
			t.Log(name, page, p.Status, p.Width, p.Height, p.Pages, time.Since(start), err)
			if err != nil {
				t.Fatal(err)
			}
			if page == 4 || name == "huge" || name == "bad" || name == "cut" {
				if p.Status != None {
					t.Fatal("unexpected rendering", name)
				}
				continue
			}
			if p.Status != Whole || p.Pages != 3 || p.Page != page || p.Width+p.Height != 500 || (p.Width > p.Height) != (name != "portrait" && name != "rotate") {
				t.Fatal("incorrect page", p.Why)
			}
			m, err := jpeg.Decode(bytes.NewReader(p.JPEG))
			if err != nil {
				t.Fatal(err)
			}
			dark := 0
			for y := range p.Height {
				for x := range p.Width {
					red, _, _, _ := m.At(x, y).RGBA()
					if red < 30000 {
						dark++
					}
				}
			}
			if dark < 50 {
				t.Fatal("blank page")
			}
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Millisecond)
	defer cancel()
	r := NewReader()
	defer r.Close()
	if _, err := r.Page(ctx, filepath.Join(dir, "wide.pdf"), 1, 2048); err == nil {
		t.Fatal("deadline ignored")
	}
}

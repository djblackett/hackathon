package extractors

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"github.com/djblackett/bootdev-hackathon/internal/salvage"
	"github.com/djblackett/bootdev-hackathon/internal/source"
	"github.com/ledongthuc/pdf"
)

type pdfExtractor struct{}

func (pdfExtractor) CanHandle(path string) bool {
	return strings.HasSuffix(strings.ToLower(path), ".pdf")
}
func (pdfExtractor) CanHandleType(t string) bool { return t == "pdf" }
func (p pdfExtractor) Extract(path string) (string, error) {
	info, err := p.ExtractInfo(path)
	return info.RawContent, err
}
func (pdfExtractor) ExtractInfo(path string) (info ExtractedFileInfo, err error) {
	info = NewExtractedFileInfo(path, "pdf", "")
	obs := &evidence.Observations{Status: "partial"}
	info.Observations = obs
	defer func() {
		if recover() != nil {
			info.Warnings = append(info.Warnings, "PDF parse interrupted")
			err = errors.New("invalid PDF")
		}
	}()
	f, err := source.Open(path)
	if err != nil {
		return info, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return info, err
	}
	if st.Size() > 64<<20 {
		return info, fmt.Errorf("a PDF of more than 64 MB is %w", ErrBudget)
	}
	r, err := pdf.NewReader(f, st.Size())
	if err != nil {
		info.Warnings = append(info.Warnings, "PDF damaged, protected or unsupported")
		return info, err
	}
	props := r.Trailer().Key("Info")
	for _, key := range []string{"Title", "Author", "Subject", "Creator", "CreationDate"} {
		if value := strings.TrimSpace(props.Key(key).Text()); value != "" {
			info.Metadata["pdf:"+key] = evidence.Clip(value, 512)
		}
	}
	pages := r.NumPage()
	if pages <= 0 {
		return info, errors.New("invalid page count")
	}
	obs.Status = "no-text"
	var known map[int][]evidence.Block
	for i := 1; i <= min(pages, pageBudget); i++ {
		page := r.Page(i)
		text, blocks, failed := pageText(page, i)
		if known == nil && unplaced(page) {
			known = otherReading(f, st.Size())
		}
		if lines := known[i]; len(lines) > 0 {
			text, blocks, failed = blockText(lines), lines, false
		}
		if failed {
			info.Warnings = append(info.Warnings, "PDF page incomplete")
			obs.Status = "partial"
		}
		if len(blocks) >= 32 || len(obs.Blocks)+len(blocks) > 64 {
			obs.Truncated = true
		}
		for _, block := range blocks {
			if len(block.Text) >= 509 {
				obs.Truncated = true
			}
		}
		if len(obs.Blocks) < 64 {
			obs.Blocks = append(obs.Blocks, blocks[:min(len(blocks), 64-len(obs.Blocks))]...)
		}
		combined := strings.TrimSpace(info.RawContent + "\n" + text)
		info.RawContent = evidence.Clip(combined, 16<<10)
		obs.Truncated = obs.Truncated || len(combined) > len(info.RawContent)
		if len(combined) > 16<<10 || (i >= 2 && evidence.Meaningful(info.RawContent)) {
			obs.Truncated = obs.Truncated || i < pages
			break
		}
	}
	if pages > pageBudget && !evidence.Meaningful(info.RawContent) {
		obs.Truncated = true
		info.Warnings = append(info.Warnings, "no readable text in leading pages; later pages not examined")
	}
	if evidence.Meaningful(info.RawContent) {
		if obs.Status != "partial" {
			obs.Status = "text"
		}
		info.TextSamples = append(info.TextSamples, TextSample{Source: "content", Text: info.RawContent, Score: 0.35})
		line := firstMeaningfulLine(info.RawContent)
		if len(obs.Blocks) > 0 && len(strings.Fields(obs.Blocks[0].Text)) > 12 {
			// Preserve the decoder's first line on pages with unreliable coordinates.
			plain, _ := r.Page(obs.Blocks[0].Page).GetPlainText(nil)
			if decoded := firstMeaningfulLine(plain); evidence.Meaningful(decoded) && strings.Contains(decoded, " ") {
				line = evidence.Clip(decoded, 512)
			}
		}
		if evidence.Meaningful(line) {
			info.TextSamples = append([]TextSample{{Source: "pdf-first-text", Text: line, Score: 0.7}}, info.TextSamples...)
		}
	} else {
		info.Warnings = append(info.Warnings, "no readable PDF text")
	}
	return info, nil
}

// pageBudget is how many leading pages are looked at.
const pageBudget = 6

// unplaced reports a page on which the library can't tell most letters or how
// wide they are, finds none, or finds some outside the visible part. It knows no widths of composite fonts, and takes the codes of
// fonts that number their letters themselves for letters.
func unplaced(page pdf.Page) (yes bool) {
	defer func() {
		if recover() != nil {
			yes = false
		}
	}()
	all, odd := 0, 0
	left, low, right, high := visible(page)
	for _, g := range page.Content().Text {
		if g.S == endMark {
			continue
		}
		r, _ := utf8.DecodeRuneInString(g.S)
		if unicode.IsSpace(r) {
			continue
		}
		if g.X < left || g.X > right || g.Y < low || g.Y > high {
			return true // no reader shows it, and the library doesn't say so
		}
		if all++; g.W == 0 || r == utf8.RuneError || unicode.IsControl(r) {
			odd++
		}
	}
	return odd*10 > all || all == 0 && hasForm(page)
}

// visible is the part of a page that readers show, a little enlarged.
func visible(page pdf.Page) (left, low, right, high float64) {
	left, low, right, high = math.Inf(-1), math.Inf(-1), math.Inf(1), math.Inf(1)
	for _, key := range []string{"MediaBox", "CropBox"} {
		v := page.V
		for i := 0; i < 32 && v.Key(key).IsNull() && !v.IsNull(); i++ {
			v = v.Key("Parent")
		}
		if box := v.Key(key); box.Len() == 4 {
			a, b, c, d := box.Index(0).Float64(), box.Index(1).Float64(), box.Index(2).Float64(), box.Index(3).Float64()
			left, right = max(left, min(a, c)-1), min(right, max(a, c)+1)
			low, high = max(low, min(b, d)-1), min(high, max(b, d)+1)
		}
	}
	return
}

// hasForm reports drawings that a page takes from elsewhere. The library
// doesn't look into them, although some programs put a whole page there.
func hasForm(page pdf.Page) bool {
	objects := page.Resources().Key("XObject")
	for i, name := range objects.Keys() {
		if i >= 64 {
			break
		}
		if objects.Key(name).Key("Subtype").Name() == "Form" {
			return true
		}
	}
	return false
}

// otherReading reads the leading pages with the code made for damaged files,
// which follows the letter tables and widths of every font. The result is
// empty, and never nil, if it can't do that reliably.
func otherReading(f source.File, size int64) map[int][]evidence.Block {
	out := map[int][]evidence.Block{}
	b := make([]byte, size)
	if n, err := f.ReadAt(b, 0); err != nil && err != io.EOF || int64(n) != size {
		return out
	}
	limits := salvage.Defaults
	limits.Time = 5 * time.Second // of the 30 that a file may take
	lines, ok := salvage.Leading(context.Background(), b, pageBudget, limits)
	if !ok {
		return out
	}
	for _, l := range lines {
		if n := len(out[l.Page]); n < 32 {
			out[l.Page] = append(out[l.Page], evidence.Block{Source: "pdf-content", Page: l.Page, Line: n + 1, FontSize: l.Size, X: l.X, Y: l.Y, Text: evidence.Clip(l.Text, 512)})
		}
	}
	return out
}

func blockText(blocks []evidence.Block) string {
	lines := make([]string, len(blocks))
	for i, b := range blocks {
		lines[i] = b.Text
	}
	return strings.Join(lines, "\n")
}

// endMark is what the library adds after every operator that shows text in
// pieces. It says nothing about spaces: many programs write one word in several
// pieces, for example around a letter from another font.
const endMark = "\n"

func pageText(page pdf.Page, num int) (text string, blocks []evidence.Block, failed bool) {
	defer func() {
		if recover() != nil {
			failed = true
		}
	}()

	var line strings.Builder
	var first, prev pdf.Text
	flush := func() {
		value := strings.Join(strings.Fields(line.String()), " ")
		if value != "" {
			blocks = append(blocks, evidence.Block{Source: "pdf-content", Page: num, Line: len(blocks) + 1, FontSize: first.FontSize, X: first.X, Y: first.Y, Text: evidence.Clip(value, 512)})
		}
		line.Reset()
	}
	for _, g := range page.Content().Text {
		if len(blocks) >= 32 {
			break
		}
		if g.S == endMark {
			continue
		}
		if math.IsNaN(g.X+g.Y+g.FontSize+g.W) || math.IsInf(g.X+g.Y+g.FontSize+g.W, 0) {
			continue
		}
		if line.Len() > 0 && (math.Abs(g.Y-prev.Y) > 1 || g.X < prev.X-1 || g.X-prev.X-prev.W > math.Max(24, prev.FontSize*3)) {
			flush()
		}
		if line.Len() == 0 {
			first = g
		} else if g.X-prev.X-prev.W > math.Max(1, g.FontSize*0.18) {
			line.WriteByte(' ')
		}
		if line.Len() < 1024 {
			line.WriteString(evidence.Clip(g.S, 1024-line.Len()))
		}
		prev = g
	}
	flush()
	// Positioning commands often replace literal spaces. Use a bounded
	// layout preview even if the plain decoder returned a longer page.
	if len(blocks) > 0 {
		text = blockText(blocks)
		return
	}
	plain, err := page.GetPlainText(nil)
	text = strings.TrimSpace(plain)
	failed = err != nil

	return
}
func init() { Register(pdfExtractor{}) }

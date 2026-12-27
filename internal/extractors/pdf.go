package extractors

import (
	"errors"
	"math"
	"os"
	"strings"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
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
	f, err := os.Open(path)
	if err != nil {
		return info, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return info, err
	}
	if st.Size() > 64<<20 {
		obs.Truncated = true
		return info, errors.New("PDF exceeds local budget")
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
	const pageBudget = 6
	for i := 1; i <= min(pages, pageBudget); i++ {
		page := r.Page(i)
		text, blocks, failed := pageText(page, i)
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
	lines := make([]string, 0, len(blocks))
	for _, block := range blocks {
		lines = append(lines, block.Text)
	}
	layout := strings.Join(lines, "\n")
	if len(lines) > 0 {
		text = layout
		return
	}
	plain, err := page.GetPlainText(nil)
	text = strings.TrimSpace(plain)
	failed = err != nil

	return
}
func init() { Register(pdfExtractor{}) }

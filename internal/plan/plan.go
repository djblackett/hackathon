package plan

import (
	"encoding/json"
	"fmt"
	"github.com/djblackett/bootdev-hackathon/internal/utils"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"github.com/djblackett/bootdev-hackathon/internal/naming"
)

type Plan struct {
	Outcomes            map[string]int `json:"outcomes,omitempty"`
	ExternalTikaService string         `json:"external_tika_service,omitempty"`

	Privacy           string `json:"privacy,omitempty"`
	ExternalTikaFiles int    `json:"external_tika_files"`
	Duration          int64  `json:"duration_ms,omitempty"`
	Version           int    `json:"version"`
	Root              string `json:"root"`
	GeneratedAt       string `json:"generatedAt,omitempty"`
	Items             []Item `json:"items"`
}

type Item struct {
	Status        string                `json:"status,omitempty"`
	ExternalTika  bool                  `json:"external_tika,omitempty"`
	OldPath       string                `json:"oldPath"`
	SuggestedPath string                `json:"suggestedPath"`
	Confidence    naming.Confidence     `json:"confidence"`
	Score         float64               `json:"score"`
	Evidence      evidence.FileEvidence `json:"evidence"`
	Reasons       []string              `json:"reasons"`
	Warnings      []string              `json:"warnings,omitempty"`
	Conflict      *ConflictResolution   `json:"conflict,omitempty"`
}

type ConflictResolution struct {
	OriginalSuggestedPath string `json:"originalSuggestedPath"`
	Reason                string `json:"reason"`
}

func Build(root string, files []evidence.FileEvidence, generatedAt time.Time) Plan {
	p := Plan{
		Version: 1,
		Root:    root,
		Items:   make([]Item, 0, len(files)),
	}
	if !generatedAt.IsZero() {
		p.GeneratedAt = generatedAt.UTC().Format(time.RFC3339)
	}

	reserved := map[string]struct{}{}
	for i, ev := range files {
		suggestion := naming.Generate(ev, i+1)
		suggested := filepath.Join(filepath.Dir(ev.Path), suggestion.Filename)
		resolved, conflict := reserveSuggestedPath(ev.Path, suggested, reserved)
		warnings := append([]string(nil), suggestion.Warnings...)
		for _, toolErr := range ev.Errors {
			warnings = append(warnings, string(toolErr.Source)+": "+toolErr.Message)
		}
		if conflict != nil {
			warnings = append(warnings, conflict.Reason)
		}

		p.Items = append(p.Items, Item{
			OldPath:       ev.Path,
			SuggestedPath: resolved,
			Confidence:    suggestion.Confidence,
			Score:         suggestion.Score,
			Evidence:      ev,
			Reasons:       suggestion.Reasons,
			Warnings:      warnings,
			Conflict:      conflict,
		})
	}
	return p
}

func Write(path string, p Plan) error {
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return utils.PrivateWrite(path, data, false)
}

func Read(path string) (Plan, error) {
	if err := utils.CheckPath(path); err != nil {
		return Plan{}, err
	}
	var p Plan
	data, err := os.ReadFile(path)
	if err != nil {
		return p, err
	}
	// Other reports are JSON as well, and would pass for a plan without items.
	var form struct {
		Schema string `json:"schema"`
	}
	if err := json.Unmarshal(data, &form); err != nil {
		return p, err
	}
	if form.Schema != "" {
		return p, fmt.Errorf("this is a file in the form %s and not a rename plan of scan", form.Schema)
	}
	if err := json.Unmarshal(data, &p); err != nil {
		return p, err
	}
	if p.Version > 1 { // hand-written plans may have none
		return Plan{}, fmt.Errorf("this rename plan has version %d, and this program knows version 1", p.Version)
	}
	return p, nil
}

func WriteReviewMarkdown(path string, p Plan) error {
	if path == "" {
		return nil
	}

	var b strings.Builder
	b.WriteString("# Rename Plan Review\n\n")
	fmt.Fprintf(&b, "- Root: `%s`\n", escapeMarkdownCode(p.Root))
	fmt.Fprintf(&b, "- Total files: %d\n", len(p.Items))
	fmt.Fprintf(&b, "- High confidence: %d\n", countPlanConfidence(p, naming.ConfidenceHigh))
	fmt.Fprintf(&b, "- Medium confidence: %d\n", countPlanConfidence(p, naming.ConfidenceMedium))
	fmt.Fprintf(&b, "- Low confidence: %d\n", countPlanConfidence(p, naming.ConfidenceLow))
	fmt.Fprintf(&b, "- No confidence: %d\n", countPlanConfidence(p, naming.ConfidenceNone))
	fmt.Fprintf(&b, "- Warnings: %d\n\n", countPlanWarnings(p))
	b.WriteString("Review low-confidence rows and any rows with warnings before applying or scripting changes from this plan.\n\n")
	b.WriteString("| Confidence | Score | Old Path | Suggested Path | OCR | Reasons | Warnings |\n")
	b.WriteString("|---|---:|---|---|---|---|---|\n")

	for _, item := range p.Items {
		fmt.Fprintf(
			&b,
			"| %s | %.2f | `%s` | `%s` | %s | %s | %s |\n",
			escapeMarkdownTable(string(item.Confidence)),
			item.Score,
			escapeMarkdownCode(item.OldPath),
			escapeMarkdownCode(item.SuggestedPath),
			escapeMarkdownTable(OCRSummary(item.Evidence)),
			escapeMarkdownTable(strings.Join(item.Reasons, "; ")),
			escapeMarkdownTable(strings.Join(item.Warnings, "; ")),
		)
	}

	return utils.PrivateWrite(path, []byte(b.String()), false)
}

func OCRSummary(ev evidence.FileEvidence) string {
	if !strings.EqualFold(ev.Metadata["ocr"], "true") {
		return ""
	}
	parts := []string{}
	if source := strings.TrimSpace(ev.Metadata["ocr_source"]); source != "" {
		parts = append(parts, "source="+source)
	}
	if quality := strings.TrimSpace(ev.Metadata["ocr_quality"]); quality != "" {
		parts = append(parts, "quality="+quality)
	}
	if avg := strings.TrimSpace(ev.Metadata["ocr_avg_confidence"]); avg != "" {
		parts = append(parts, "avg_conf="+avg)
	}
	if words := strings.TrimSpace(ev.Metadata["ocr_word_count"]); words != "" {
		parts = append(parts, "words="+words)
	}
	if pages := strings.TrimSpace(ev.Metadata["pdf_ocr_pages"]); pages != "" {
		pageSummary := "pages=" + pages
		if nonEmpty := strings.TrimSpace(ev.Metadata["pdf_ocr_non_empty_pages"]); nonEmpty != "" {
			pageSummary += " non_empty=" + nonEmpty
		}
		parts = append(parts, pageSummary)
	}
	return strings.Join(parts, "; ")
}

func countPlanConfidence(p Plan, confidence naming.Confidence) int {
	count := 0
	for _, item := range p.Items {
		if item.Confidence == confidence {
			count++
		}
	}
	return count
}

func countPlanWarnings(p Plan) int {
	count := 0
	for _, item := range p.Items {
		if len(item.Warnings) > 0 {
			count++
		}
	}
	return count
}

func reserveSuggestedPath(oldPath, suggested string, reserved map[string]struct{}) (string, *ConflictResolution) {
	if pathAvailable(oldPath, suggested, reserved) {
		reserved[suggested] = struct{}{}
		return suggested, nil
	}

	original := suggested
	ext := filepath.Ext(suggested)
	base := strings.TrimSuffix(suggested, ext)
	for i := 2; ; i++ {
		candidate := base + "_" + leftPad3(i) + ext
		if pathAvailable(oldPath, candidate, reserved) {
			reserved[candidate] = struct{}{}
			return candidate, &ConflictResolution{
				OriginalSuggestedPath: original,
				Reason:                "suggested path conflicted with another plan item or existing file",
			}
		}
	}
}

func pathAvailable(oldPath, candidate string, reserved map[string]struct{}) bool {
	if _, ok := reserved[candidate]; ok {
		return false
	}
	if sameCleanPath(oldPath, candidate) {
		return true
	}
	_, err := os.Lstat(candidate)
	return err != nil
}

func sameCleanPath(a, b string) bool {
	return filepath.Clean(a) == filepath.Clean(b)
}

func leftPad3(value int) string {
	return fmt.Sprintf("%03d", value)
}

func escapeMarkdownTable(s string) string {
	s = strings.ReplaceAll(s, "|", "\\|")
	s = strings.ReplaceAll(s, "\n", " ")
	return s
}

func escapeMarkdownCode(s string) string {
	return strings.ReplaceAll(s, "`", "'")
}

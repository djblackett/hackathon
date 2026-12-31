package report

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"strings"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"github.com/djblackett/bootdev-hackathon/internal/utils"
)

type Entry struct {
	Observations *evidence.Observations `json:"observations,omitempty"`
	AIService    string                 `json:"ai_service,omitempty"`
	AIError      bool                   `json:"ai_failure,omitempty"`

	Status    string   `json:"status,omitempty"`
	SHA256    string   `json:"sha256,omitempty"`
	Receipt   string   `json:"receipt,omitempty"`
	Privacy   string   `json:"privacy,omitempty"`
	External  []string `json:"external_attempts,omitempty"`
	NeedsAI   bool     `json:"needs_ai"`
	Prevented bool     `json:"insufficient_evidence,omitempty"`

	SourcePath      string   `json:"source_path"`
	DestinationPath string   `json:"destination_path"`
	SuggestedName   string   `json:"suggested_name"`
	Method          string   `json:"method"`
	Confidence      float64  `json:"confidence"`
	ConfidenceBand  string   `json:"confidence_band,omitempty"`
	Evidence        []string `json:"evidence,omitempty"`
	Reason          string   `json:"reason,omitempty"`
	Warnings        []string `json:"warnings,omitempty"`
	DryRun          bool     `json:"dry_run"`
	Skipped         bool     `json:"skipped,omitempty"`
	SkipReason      string   `json:"skip_reason,omitempty"`
	ReviewStatus    string   `json:"review_status,omitempty"`
	ReviewNote      string   `json:"review_note,omitempty"`
}

type Report struct {
	Summary Summary `json:"summary"`
	Entries []Entry `json:"entries"`
}

type Summary struct {
	Counts    map[string]int `json:"outcomes,omitempty"`
	Attempts  int            `json:"ai_attempts"`
	InvalidAI int            `json:"ai_failures"`

	Privacy       string         `json:"privacy,omitempty"`
	External      map[string]int `json:"external_attempts,omitempty"`
	Duration      int64          `json:"duration_ms"`
	ExternalFiles int            `json:"external_files"`
	Identified    int            `json:"identified"`
	Processed     int            `json:"processed"`
	Unsupported   int            `json:"unsupported"`
	Failed        int            `json:"failed"`
	Cancelled     int            `json:"cancelled"`
	Renamed       int            `json:"renamed"`
	NeedsAI       int            `json:"needs_ai"`
	Prevented     int            `json:"prevented"`

	TotalFiles         int `json:"total_files"`
	PlannedCount       int `json:"planned_count"`
	CopiedCount        int `json:"copied_count"`
	SkippedCount       int `json:"skipped_count"`
	LowConfidenceCount int `json:"low_confidence_count"`
	AIFallbackCount    int `json:"ai_fallback_count"`
	WarningsCount      int `json:"warnings_count"`
	PendingReviewCount int `json:"pending_review_count"`
	AcceptedCount      int `json:"accepted_count"`
	RejectedCount      int `json:"rejected_count"`
}

func Write(path string, entries []Entry) error { return Save(path, entries, false) }
func Save(path string, entries []Entry, update bool) error {
	summary := BuildSummary(entries)
	if update {
		previous, err := Read(path)
		if err != nil {
			return err
		}
		summary.Duration = previous.Summary.Duration
		summary.Privacy = previous.Summary.Privacy
	}
	return WriteRun(path, entries, summary, update)
}
func WriteRun(path string, entries []Entry, summary Summary, update bool) error {
	if path == "" {
		return nil
	}

	entries = roundedEntries(entries)
	data, err := json.MarshalIndent(Report{Summary: summary, Entries: entries}, "", "  ")
	if err != nil {
		return err
	}
	return utils.PrivateWrite(path, data, update)
}

func roundedEntries(entries []Entry) []Entry {
	out := make([]Entry, len(entries))
	for i, entry := range entries {
		entry.Confidence = roundConfidence(entry.Confidence)
		if strings.TrimSpace(entry.ConfidenceBand) == "" {
			entry.ConfidenceBand = ConfidenceBand(entry.Confidence)
		}
		out[i] = entry
	}
	return out
}

func roundConfidence(value float64) float64 {
	return math.Round(value*100) / 100
}

func ConfidenceBand(confidence float64) string {
	switch {
	case confidence >= 0.85:
		return "high"
	case confidence >= 0.75:
		return "medium"
	case confidence >= 0.4:
		return "review"
	default:
		return "low"
	}
}

func BuildSummary(entries []Entry) Summary {
	summary := Summary{TotalFiles: len(entries), Counts: map[string]int{}}
	for _, entry := range entries {
		if entry.Status != "" {
			summary.Counts[entry.Status]++
		}
		if entry.AIService != "" {
			summary.Attempts++
		}
		if entry.AIError {
			summary.InvalidAI++
		}
		if entry.Privacy != "" {
			summary.Privacy = entry.Privacy
		}

		if len(entry.External) > 0 {
			summary.ExternalFiles++
			if summary.External == nil {
				summary.External = map[string]int{}
			}
			for _, service := range entry.External {
				summary.External[service]++
			}
		}
		if entry.NeedsAI {
			summary.NeedsAI++
		}
		if entry.Prevented {
			summary.Prevented++
		}
		switch entry.Status {
		case "unsupported":
			summary.Unsupported++
		case "failed":
			summary.Failed++
		case "cancelled":
			summary.Cancelled++
		case "copied", "renamed", "planned", "skipped", "unidentified", "undone":
			summary.Processed++
			if entry.Status != "unidentified" {
				summary.Identified++
			}
			if !entry.Skipped && entry.Status != "undone" {
				summary.PlannedCount++
			}
			if entry.Status == "copied" {
				summary.CopiedCount++
			}
			if entry.Status == "renamed" {
				summary.Renamed++
			}
			if entry.Skipped {
				summary.SkippedCount++
			}
		case "":
			if entry.Skipped {
				summary.SkippedCount++
			} else {
				summary.PlannedCount++
				if !entry.DryRun {
					summary.CopiedCount++
				}
			}
		}
		if entry.Method != "" && entry.Confidence < 0.4 {
			summary.LowConfidenceCount++
		}
		if entry.Method == "ai-fallback" || entry.Method == "ai-only" {
			summary.AIFallbackCount++
		}
		if len(entry.Warnings) > 0 {
			summary.WarningsCount++
		}
		status := strings.ToLower(strings.TrimSpace(entry.ReviewStatus))
		if status == "" && entry.Skipped {
			status = "pending"
		}
		switch status {
		case "pending":
			summary.PendingReviewCount++
		case "accepted":
			summary.AcceptedCount++
		case "rejected":
			summary.RejectedCount++
		}
	}
	return summary
}

func Read(path string) (Report, error) {
	if err := utils.CheckPath(path); err != nil {
		return Report{}, err
	}
	var report Report
	data, err := os.ReadFile(path)
	if err != nil {
		return report, err
	}
	// Other reports are JSON as well, and would pass for one without entries.
	var form struct {
		Schema string          `json:"schema"`
		Items  json.RawMessage `json:"items"`
	}
	if err := json.Unmarshal(data, &form); err != nil {
		return report, err
	}
	if form.Schema != "" || form.Items != nil {
		return report, errors.New("this is not a report of the copying program (--report)")
	}
	if err := json.Unmarshal(data, &report); err != nil {
		return report, err
	}
	return report, nil
}

func WriteReviewMarkdown(path string, report Report) error {
	if path == "" {
		return nil
	}

	var b strings.Builder
	b.WriteString("# File Rename Review\n\n")
	fmt.Fprintf(&b, "- Privacy: %s\n- External files: %d\n- Outcomes: %v\n", report.Summary.Privacy, report.Summary.ExternalFiles, report.Summary.Counts)
	fmt.Fprintf(&b, "- Total files: %d\n", report.Summary.TotalFiles)
	fmt.Fprintf(&b, "- Planned/copied files: %d\n", report.Summary.PlannedCount)
	fmt.Fprintf(&b, "- Skipped files: %d\n", report.Summary.SkippedCount)
	fmt.Fprintf(&b, "- Pending review: %d\n", report.Summary.PendingReviewCount)
	fmt.Fprintf(&b, "- Accepted: %d\n", report.Summary.AcceptedCount)
	fmt.Fprintf(&b, "- Rejected: %d\n\n", report.Summary.RejectedCount)
	b.WriteString("To accept a skipped entry, edit the JSON report and set `review_status` to `accepted`. Then run `--apply-report report.json --include-skipped`.\n\n")
	b.WriteString("| Status | Confidence | Band | Method | Evidence | Source | Destination | Reason | Warnings | Notes |\n")
	b.WriteString("|---|---:|---|---|---|---|---|---|---|---|\n")

	for _, entry := range report.Entries {
		status := reviewDisplayStatus(entry)
		fmt.Fprintf(
			&b,
			"| %s | %.2f | %s | %s | %s | `%s` | `%s` | %s | %s | %s |\n",
			escapeMarkdownTable(status),
			entry.Confidence,
			escapeMarkdownTable(confidenceBandForReview(entry)),
			escapeMarkdownTable(entry.Method),
			escapeMarkdownTable(strings.Join(entry.Evidence, ", ")),
			escapeMarkdownCode(entry.SourcePath),
			escapeMarkdownCode(entry.DestinationPath),
			escapeMarkdownTable(reviewReason(entry)),
			escapeMarkdownTable(strings.Join(entry.Warnings, "; ")),
			escapeMarkdownTable(entry.ReviewNote),
		)
	}

	return utils.PrivateWrite(path, []byte(b.String()), false)
}

func confidenceBandForReview(entry Entry) string {
	if strings.TrimSpace(entry.ConfidenceBand) != "" {
		return entry.ConfidenceBand
	}
	return ConfidenceBand(entry.Confidence)
}

func reviewDisplayStatus(entry Entry) string {
	if entry.Status != "" && !entry.Skipped {
		return entry.Status
	}
	status := NormalizeReviewStatus(entry.ReviewStatus)
	switch {
	case entry.Skipped:
		return status
	case status == "accepted" || status == "rejected":
		return status
	default:
		return "planned"
	}
}

func reviewReason(entry Entry) string {
	if entry.SkipReason != "" {
		return entry.SkipReason
	}
	return entry.Reason
}

func NormalizeReviewStatus(status string) string {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "", "pending":
		return "pending"
	case "accepted", "accept", "approved", "approve":
		return "accepted"
	case "rejected", "reject", "denied", "deny":
		return "rejected"
	default:
		return "pending"
	}
}

func escapeMarkdownTable(s string) string {
	s = strings.ReplaceAll(s, "|", "\\|")
	s = strings.ReplaceAll(s, "\n", " ")
	return s
}

func escapeMarkdownCode(s string) string {
	return strings.ReplaceAll(s, "`", "'")
}

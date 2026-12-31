package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/ai"
	"github.com/djblackett/bootdev-hackathon/internal/analysis"
	"github.com/djblackett/bootdev-hackathon/internal/analyzecmd"
	pipeline "github.com/djblackett/bootdev-hackathon/internal/app"
	"github.com/djblackett/bootdev-hackathon/internal/config"
	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"github.com/djblackett/bootdev-hackathon/internal/extractors"
	"github.com/djblackett/bootdev-hackathon/internal/imaging"
	"github.com/djblackett/bootdev-hackathon/internal/naming"
	"github.com/djblackett/bootdev-hackathon/internal/ocr"
	"github.com/djblackett/bootdev-hackathon/internal/privacy"
	"github.com/djblackett/bootdev-hackathon/internal/report"
	"github.com/djblackett/bootdev-hackathon/internal/tools"
	"github.com/djblackett/bootdev-hackathon/internal/utils"
	"github.com/djblackett/bootdev-hackathon/internal/vision"
	"github.com/joho/godotenv"
	"github.com/urfave/cli/v2"
)

var newAIClient = ai.NewClient

func main() {
	parserMain()
	pipeline.WorkerMain()
	if err := runApp(os.Args); err != nil {
		os.Exit(analyzecmd.Fail("ai-file-renamer", err))
	}
}

// commands are the ones this program shares with recovername.
func commands() []*cli.Command {
	return append(analyzecmd.Commands(), analyzecmd.DoctorCommand())
}

func runApp(args []string) error {
	// Load environment variables from .env (useful during local dev).
	_ = godotenv.Load() // Ignore errors if .env is not present - for docker

	// Build a typed config object that holds OpenAI/Ollama creds, etc.
	cfg := config.FromEnv()

	// Reasonable default extensions; can be overridden with --types "csv,html,…".
	defaultFileTypes := []string{"txt", "text", "md", "markdown", "rtf", "csv", "pdf", "json", "yaml", "yml", "ipynb", "notebook", "epub", "odt", "ods", "odp", "opendocument", "zip", "tar", "tgz", "archive", "html", "xml", "musicxml", "log", "cfg", "ini", "docx", "xlsx", "pptx", "doc", "xls", "ppt", "ole", "office", "eml", "email", "image", "media"}

	// Define CLI application.
	app := &cli.App{
		Name:        "ai-file-renamer",
		Usage:       "verified copy by default; local analysis unless explicitly authorized",
		Commands:    commands(),
		Description: "Without a command, files are copied from --input to --output under new names.\n\n" + analyzecmd.Workflow,
		Flags: []cli.Flag{
			&cli.IntFlag{Name: "workers", Value: 4, Usage: "parallel file workers (1-32)"},
			&cli.DurationFlag{Name: "parser-timeout", Value: 30 * time.Second, Usage: "hard native parser deadline per file"},
			&cli.BoolFlag{Name: "allow-external", Usage: "permit external processing including remote Tika uploads"},
			&cli.StringFlag{Name: "provider", Usage: "explicit AI provider: openai or relay (requires --allow-external)"},
			&cli.StringFlag{ // where to start scanning; required.
				Name:  "input",
				Value: "files/input", // default input directory
				Usage: "input directory to scan for files",
			},
			&cli.StringFlag{ // where to write output files.
				Name:  "output",
				Value: "files/output", // default output directory
				Usage: "output directory for processed files",
			},
			&cli.BoolFlag{ // switch between OpenAI API and local Ollama.
				Name:  "local",
				Usage: "use local Ollama LLM",
			},
			&cli.StringFlag{ // e.g. "mistral", "gpt-4o".
				Name:  "model",
				Usage: "AI model ID (AI_MODEL or explicit flag required for paid services)",
			},
			&cli.BoolFlag{ // dry‑run means log only.
				Name:  "dry-run",
				Usage: "preview changes only",
			},
			&cli.BoolFlag{ // rename instead of copy; copy is safer default.
				Name:  "rename",
				Usage: "rename files in place instead of copying to output directory",
			},
			&cli.BoolFlag{
				Name:  "debug",
				Usage: "return joined file failures after writing the report",
			},
			&cli.BoolFlag{
				Name:  "quiet",
				Usage: "suppress progress logs and human-readable summaries",
			},
			&cli.BoolFlag{
				Name:  "json-summary",
				Usage: "print machine-readable JSON summaries",
			},
			&cli.BoolFlag{
				Name:  "flatten",
				Value: false,
				Usage: "flatten output directory structure",
			},
			&cli.StringFlag{
				Name:  "strategy",
				Value: "auto",
				Usage: "rename strategy: auto, metadata-only, or ai-only",
			},
			&cli.Float64Flag{
				Name:  "confidence-threshold",
				Value: 0.75,
				Usage: "minimum local confidence before auto mode skips AI fallback",
			},
			&cli.IntFlag{
				Name:  "max-ai-chars",
				Value: 2000,
				Usage: "maximum selected evidence bytes in all AI strategies (0 blocks requests)",
			},
			&cli.Float64Flag{
				Name:  "min-confidence-to-copy",
				Value: 0,
				Usage: "copy threshold; unidentified files are held for review",
			},
			&cli.StringFlag{
				Name:  "report",
				Usage: "write a JSON report of processed files",
			},
			&cli.StringFlag{
				Name:  "apply-report",
				Usage: "copy files using destinations from a previously generated JSON report",
			},
			&cli.StringFlag{
				Name:  "undo-report",
				Usage: "remove verified copies with matching original, digest and receipt",
			},
			&cli.StringFlag{
				Name:  "apply-accepted",
				Usage: "copy planned files and accepted skipped entries from a JSON report",
			},
			&cli.StringFlag{
				Name:  "list-pending",
				Usage: "print pending review entries from a JSON report",
			},
			&cli.StringFlag{
				Name:  "set-review-status",
				Usage: "update review status values in a JSON report",
			},
			&cli.StringSliceFlag{
				Name:  "review-entry",
				Usage: "review update in source=status form; status may be accepted, rejected, or pending",
			},
			&cli.StringSliceFlag{
				Name:  "review-note",
				Usage: "review note update in source=note form",
			},
			&cli.BoolFlag{Name: "experimental-naming", Usage: "include local M2 alternatives in --explain"},
			&cli.BoolFlag{Name: "unified-naming", Usage: "include unified local proposals and their evidence in --explain"},
			&cli.BoolFlag{Name: "fused-naming", Usage: "include names fused from all evidence gathered in --explain, with what is still missing"},
			&cli.StringFlag{Name: "goal", Usage: "with --fused-naming: recovery (default), descriptive or specific"},
			&cli.BoolFlag{Name: "image-analysis", Usage: "include local picture measurements and stored titles in --explain"},
			&cli.BoolFlag{Name: "local-ocr", Usage: "read a picture or scanned PDF locally when worthwhile, in --explain"},
			&cli.StringFlag{Name: "ocr-command", Usage: "with --local-ocr, ask this local engine program about pictures Tesseract cannot read"},
			&cli.BoolFlag{Name: "local-vision", Usage: "suggest what a picture shows with an optional local model, in --explain"},
			&cli.StringFlag{Name: "vision-dir", Usage: "with --local-vision, folder with the worker, runtime and model"},
			&cli.StringFlag{Name: "vision-device", Usage: "with --local-vision, cpu, cuda or auto (default cpu)"},
			&cli.BoolFlag{Name: "ascii-names", Usage: "restrict preview bases to ASCII"},
			&cli.IntFlag{Name: "name-bytes", Value: 80, Usage: "preview base limit (1-80 bytes)"},
			&cli.StringFlag{
				Name:  "explain",
				Usage: "explain the metadata filename suggestion for one file",
			},
			&cli.BoolFlag{
				Name:  "include-skipped",
				Usage: "when applying a report, also copy skipped entries marked review_status=accepted",
			},
			&cli.StringFlag{
				Name:  "review-report",
				Usage: "write a Markdown review file for skipped or reviewed report entries",
			},
			&cli.StringFlag{
				Name: "tika-url",

				Usage: "optional Apache Tika server URL for fallback extraction",
			},
			&cli.BoolFlag{
				Name:  "disable-tika",
				Usage: "disable Apache Tika fallback even when TIKA_URL is set",
			},
			&cli.StringSliceFlag{ // allowed extensions. Overrides defaultFileTypes.
				Name:  "types",
				Value: cli.NewStringSlice(defaultFileTypes...),
				Usage: "file types to process (comma-separated, e.g. txt,pdf,md)",
			},
		},
		Action: func(c *cli.Context) error {
			if err := analyzecmd.UnknownCommand(c); err != nil {
				return err // and don't copy files because of a mistyped word
			}
			// Harvest flag values.
			input := c.String("input")
			output := c.String("output")
			local := c.Bool("local")
			model := c.String("model")
			dry := c.Bool("dry-run")
			renameMode := c.Bool("rename")

			quiet := c.Bool("quiet")
			jsonSummary := c.Bool("json-summary")
			flatten := c.Bool("flatten")
			strategy := c.String("strategy")
			confidenceThreshold := c.Float64("confidence-threshold")
			maxAIChars := c.Int("max-ai-chars")
			minConfidenceToCopy := c.Float64("min-confidence-to-copy")
			reportPath := c.String("report")
			applyReportPath := c.String("apply-report")
			undoReportPath := c.String("undo-report")
			applyAcceptedPath := c.String("apply-accepted")
			listPendingPath := c.String("list-pending")
			setReviewStatusPath := c.String("set-review-status")
			reviewEntries := c.StringSlice("review-entry")
			reviewNotes := c.StringSlice("review-note")
			explainPath := c.String("explain")
			includeSkipped := c.Bool("include-skipped")
			reviewReportPath := c.String("review-report")
			tikaURL := c.String("tika-url")
			if !c.IsSet("tika-url") {
				tikaURL = cfg.TikaURL
			}
			if c.Bool("disable-tika") {
				tikaURL = ""
			}

			cfg.External = c.Bool("allow-external")
			cfg.Provider = c.String("provider")
			if local && cfg.Provider != "" {
				return errors.New("choose either --local or --provider")
			}
			if cfg.Provider != "" && (!cfg.External || (cfg.Provider != "openai" && cfg.Provider != "relay")) {
				return errors.New("choose openai or relay with --allow-external")
			}
			if model == "" && !local {
				model = cfg.Model
			}
			if local && model == "" {
				model = config.DefaultLocalModel
			}
			if cfg.Provider != "" && model == "" {
				return errors.New("explicit --model or AI_MODEL required")
			}
			if c.String("strategy") == "ai-only" && !local && cfg.Provider == "" {
				return errors.New("--strategy ai-only requires --local or an explicitly enabled provider")
			}
			if local || cfg.Provider != "" {
				if _, err := ai.NewClient(cfg, local, model); err != nil {
					return err
				}
			}
			if tikaURL != "" {
				if _, err := privacy.Endpoint(tikaURL, cfg.External); err != nil {
					return err
				}
			}

			if quiet {
				previous := log.Writer()
				log.SetOutput(io.Discard)
				defer log.SetOutput(previous)
			}
			if c.Bool("experimental-naming") && explainPath == "" {
				return errors.New("--experimental-naming requires --explain")
			}
			if c.Bool("unified-naming") && explainPath == "" {
				return errors.New("--unified-naming requires --explain")
			}
			if c.Bool("fused-naming") && explainPath == "" {
				return errors.New("--fused-naming requires --explain")
			}
			if c.String("goal") != "" && !c.Bool("fused-naming") {
				return errors.New("--goal requires --fused-naming")
			}
			goal, err := naming.ParseGoal(c.String("goal"))
			if err != nil {
				return err
			}
			if c.Bool("image-analysis") && explainPath == "" {
				return errors.New("--image-analysis requires --explain")
			}
			if c.Bool("local-ocr") && explainPath == "" {
				return errors.New("--local-ocr requires --explain")
			}
			if c.String("ocr-command") != "" && !c.Bool("local-ocr") {
				return errors.New("--ocr-command requires --local-ocr")
			}
			if c.Bool("local-vision") && explainPath == "" {
				return errors.New("--local-vision requires --explain")
			}
			if (c.String("vision-dir") != "" || c.String("vision-device") != "") && !c.Bool("local-vision") {
				return errors.New("--vision-dir and --vision-device require --local-vision")
			}
			if explainPath != "" {
				if c.Int("name-bytes") < 1 || c.Int("name-bytes") > 80 {
					return errors.New("--name-bytes must be 1-80")
				}
				show := previews{m2: c.Bool("experimental-naming"), unified: c.Bool("unified-naming"), fused: c.Bool("fused-naming"), goal: goal, images: c.Bool("image-analysis"), text: c.Bool("local-ocr"), engine: ocr.SplitCommand(c.String("ocr-command"))}
				if c.Bool("local-vision") {
					show.vision = &vision.Config{Dir: c.String("vision-dir"), Device: c.String("vision-device")}
				}
				return explainNames(c.Context, explainPath, os.Stdout, c.Duration("parser-timeout"), show, c.Int("name-bytes"), c.Bool("ascii-names"))
			}
			if setReviewStatusPath != "" {
				return updateReviewStatus(setReviewStatusPath, reviewEntries, reviewNotes)
			}
			if listPendingPath != "" {
				return listPendingReport(listPendingPath, os.Stdout)
			}
			if undoReportPath != "" {
				return undoReport(undoReportPath, dry, quiet, jsonSummary)
			}
			if applyAcceptedPath != "" {
				return applyReport(applyAcceptedPath, dry, true, reviewReportPath, quiet, jsonSummary)
			}
			if applyReportPath != "" {
				return applyReport(applyReportPath, dry, includeSkipped, reviewReportPath, quiet, jsonSummary)
			}

			switch strategy {
			case "auto", "metadata-only", "ai-only":
			default:
				return fmt.Errorf("invalid strategy %q: use auto, metadata-only, or ai-only", strategy)
			}

			// Build a set[string]struct{} for O(1) membership tests during walk.
			types := make(map[string]struct{})
			if !c.IsSet("types") && tikaURL != "" {
				types["unknown"] = struct{}{}
			}
			for _, t := range c.StringSlice("types") {
				types[t] = struct{}{}
			}

			return batch(c.Context, options{
				debug: c.Bool("debug"), input: input, output: output, types: types, dry: dry, move: renameMode, flatten: flatten, quiet: quiet, jsonSummary: jsonSummary,
				strategy: strategy, threshold: confidenceThreshold, minimum: minConfidenceToCopy, limit: maxAIChars,
				reportPath: reportPath, review: reviewReportPath, tikaURL: tikaURL, cfg: cfg, local: local, model: model,
				workers: c.Int("workers"), timeout: c.Duration("parser-timeout"),
			})
		},
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	analyzecmd.Prepare(app)
	return app.RunContext(ctx, args)
}

func applyReport(path string, dry bool, includeSkipped bool, reviewReportPath string, quiet bool, jsonSummary bool) error {
	planned, err := report.Read(path)
	if err != nil {
		return err
	}
	if reviewReportPath != "" {
		if err := report.WriteReviewMarkdown(reviewReportPath, planned); err != nil {
			return err
		}
	}

	applied := 0
	dryRunCount := 0
	skippedCount := 0
	for i, entry := range planned.Entries {
		if entry.Status != "" && entry.Status != "planned" && entry.Status != "skipped" && !(entry.Status == "unidentified" && entry.ReviewStatus == "accepted") {
			skippedCount++
			continue
		}
		if entry.SourcePath == "" && entry.DestinationPath == "" {
			skippedCount++
			continue
		}
		if entry.SourcePath == "" {
			return fmt.Errorf("report entry %d has empty source path", i)
		}
		if entry.DestinationPath == "" {
			return fmt.Errorf("report entry %d has empty destination path", i)
		}
		if err := utils.CheckPath(entry.SourcePath); err != nil {
			return err
		}
		if _, err := os.Stat(entry.SourcePath); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return fmt.Errorf("report entry %d source file does not exist: %s", i, entry.SourcePath)
			}
			return fmt.Errorf("report entry %d source file could not be checked: %s: %w", i, entry.SourcePath, err)
		}
		if report.NormalizeReviewStatus(entry.ReviewStatus) == "rejected" {
			skippedCount++
			continue
		}

		if entry.Skipped {
			status := report.NormalizeReviewStatus(entry.ReviewStatus)
			if !includeSkipped || status != "accepted" {
				skippedCount++
				log.Printf("[SKIP] %q", entry.DestinationPath)
				continue
			}
		}
		if entry.SHA256 == "" {
			return errors.New("missing source digest; regenerate report")
		}
		if err := utils.CheckDestination(entry.DestinationPath); err != nil {
			return err
		}
		if dry {
			dryRunCount++
			sum, err := utils.Digest(context.Background(), entry.SourcePath)
			if err != nil || sum != entry.SHA256 {
				return errors.New("missing or changed source")
			}
			log.Printf("[DRY] %q", entry.DestinationPath)
			continue
		}

		if _, err := utils.Publish(context.Background(), entry.SourcePath, entry.DestinationPath, entry.SHA256, false); err != nil {
			return err
		}
		recordCopy(&planned.Entries[i])
		if err := report.Save(path, planned.Entries, true); err != nil {
			return err
		}
		applied++
		log.Printf("[APPLY] %q", entry.DestinationPath)
	}

	printOperationSummary("apply_summary", operationSummary{Total: len(planned.Entries), Applied: applied, DryRun: dryRunCount, Skipped: skippedCount}, quiet, jsonSummary)
	return nil
}

func undoReport(path string, dry bool, quiet bool, jsonSummary bool) error {
	planned, err := report.Read(path)
	if err != nil {
		return err
	}
	removed := 0
	dryRunCount := 0
	skipped := 0
	for i, entry := range planned.Entries {
		if entry.DestinationPath == "" || entry.Status != "" && entry.Status != "copied" {
			skipped++
			continue
		}
		if entry.SourcePath != "" && samePath(entry.SourcePath, entry.DestinationPath) {
			return fmt.Errorf("report entry %d destination matches source path: %s", i, entry.DestinationPath)
		}
		if err := utils.CheckPath(entry.DestinationPath); err != nil {
			return err
		}
		if err := validateUndoDestination(entry.DestinationPath); err != nil {
			return fmt.Errorf("report entry %d cannot be undone safely: %w", i, err)
		}
		if _, err := os.Stat(entry.DestinationPath); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				skipped++
				continue
			}
			return fmt.Errorf("report entry %d destination could not be checked: %s: %w", i, entry.DestinationPath, err)
		}
		if err := verifyCopy(entry, entry.DestinationPath); err != nil {
			return err
		}
		if dry {
			dryRunCount++
			log.Printf("[DRY-UNDO] %q", entry.DestinationPath)
			continue
		}
		if err := undoCopy(entry); err != nil {
			return fmt.Errorf("report entry %d destination could not be removed: %s: %w", i, entry.DestinationPath, err)
		}
		planned.Entries[i].Status = "undone"
		if err := report.Save(path, planned.Entries, true); err != nil {
			return err
		}
		removed++
		log.Printf("[UNDO] %q", entry.DestinationPath)
	}
	printOperationSummary("undo_summary", operationSummary{Total: len(planned.Entries), Removed: removed, DryRun: dryRunCount, Skipped: skipped}, quiet, jsonSummary)
	return nil
}

func writeReviewFromEntries(path string, entries []report.Entry) error {
	return report.WriteReviewMarkdown(path, report.Report{
		Summary: report.BuildSummary(entries),
		Entries: entries,
	})
}

func listPendingReport(path string, out io.Writer) error {
	planned, err := report.Read(path)
	if err != nil {
		return err
	}

	pending := pendingEntries(planned.Entries)
	fmt.Fprintf(out, "Pending review: %d\n", len(pending))
	for _, entry := range pending {
		fmt.Fprintf(out, "\n%s\n", entry.SourcePath)
		fmt.Fprintf(out, "  destination: %s\n", entry.DestinationPath)
		fmt.Fprintf(out, "  confidence: %.2f\n", entry.Confidence)
		if len(entry.Evidence) > 0 {
			fmt.Fprintf(out, "  evidence: %s\n", strings.Join(entry.Evidence, ", "))
		}
		if len(entry.Warnings) > 0 {
			fmt.Fprintf(out, "  warnings: %s\n", strings.Join(entry.Warnings, "; "))
		}
		if entry.SkipReason != "" {
			fmt.Fprintf(out, "  reason: %s\n", entry.SkipReason)
		}
	}
	return nil
}

func pendingEntries(entries []report.Entry) []report.Entry {
	pending := []report.Entry{}
	for _, entry := range entries {
		status := report.NormalizeReviewStatus(entry.ReviewStatus)
		if entry.Skipped && status == "pending" {
			pending = append(pending, entry)
		}
	}
	sort.Slice(pending, func(i, j int) bool {
		return pending[i].SourcePath < pending[j].SourcePath
	})
	return pending
}

func updateReviewStatus(path string, updates []string, notes []string) error {
	if len(updates) == 0 && len(notes) == 0 {
		return fmt.Errorf("at least one --review-entry or --review-note is required")
	}
	planned, err := report.Read(path)
	if err != nil {
		return err
	}
	changed := 0
	for _, raw := range updates {
		key, value, ok := strings.Cut(raw, "=")
		if !ok || strings.TrimSpace(key) == "" {
			return fmt.Errorf("invalid --review-entry %q: use source=status", raw)
		}
		status := report.NormalizeReviewStatus(value)
		n, err := updateMatchingEntries(planned.Entries, key, func(entry *report.Entry) {
			entry.ReviewStatus = status
			if entry.Skipped && status == "accepted" {
				entry.SkipReason = ""
			}
		})
		if err != nil {
			return err
		}
		planned.Entries = n.entries
		changed += n.count
	}
	for _, raw := range notes {
		key, value, ok := strings.Cut(raw, "=")
		if !ok || strings.TrimSpace(key) == "" {
			return fmt.Errorf("invalid --review-note %q: use source=note", raw)
		}
		n, err := updateMatchingEntries(planned.Entries, key, func(entry *report.Entry) {
			entry.ReviewNote = value
		})
		if err != nil {
			return err
		}
		planned.Entries = n.entries
		changed += n.count
	}
	if err := report.Save(path, planned.Entries, true); err != nil {
		return err
	}
	fmt.Fprintf(os.Stdout, "Updated review entries: %d\n", changed)
	fmt.Fprintln(os.Stdout, formatSummary(report.BuildSummary(planned.Entries)))
	return nil
}

type updateResult struct {
	entries []report.Entry
	count   int
}

func updateMatchingEntries(entries []report.Entry, selector string, update func(*report.Entry)) (updateResult, error) {
	selector = strings.TrimSpace(selector)
	matches := []int{}
	for i, entry := range entries {
		if reportEntryMatches(entry, selector) {
			matches = append(matches, i)
		}
	}
	if len(matches) == 0 {
		return updateResult{}, fmt.Errorf("no report entry matches %q", selector)
	}
	if len(matches) > 1 {
		return updateResult{}, fmt.Errorf("multiple report entries match %q; use the full source path", selector)
	}
	update(&entries[matches[0]])
	return updateResult{entries: entries, count: 1}, nil
}

func reportEntryMatches(entry report.Entry, selector string) bool {
	return entry.SourcePath == selector ||
		entry.DestinationPath == selector ||
		entry.SuggestedName == selector ||
		filepath.Base(entry.SourcePath) == selector
}

func explainFile(path string, out io.Writer) error {
	return explainIsolated(context.Background(), path, out, 30*time.Second, false, 80, false)
}
func explainIsolated(ctx context.Context, path string, out io.Writer, timeout time.Duration, experimental bool, limit int, ascii bool) error {
	return explainNames(ctx, path, out, timeout, previews{m2: experimental}, limit, ascii)
}

// previews selects optional output. None of it changes a suggested name.
type previews struct {
	m2, unified, images, text bool
	fused                     bool
	goal                      naming.Goal
	engine                    []string // asked when Tesseract cannot read a picture
	vision                    *vision.Config
}

func explainNames(ctx context.Context, path string, out io.Writer, timeout time.Duration, show previews, limit int, ascii bool) error {
	if err := utils.CheckPath(path); err != nil {
		return err
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	worker := tools.Parser{Flag: "--internal-extract"}
	defer worker.Close()
	var parsed result
	if err := worker.Call(ctx, timeout, request{Path: abs, Images: show.images}, &parsed); err != nil {
		return err
	}
	if parsed.Image != nil {
		imaging.Describe(out, *parsed.Image)
	}
	var reading *evidence.Reading
	if show.text {
		found, err := readText(ctx, abs, show.engine, max(timeout, time.Minute))
		if err != nil {
			return err
		}
		if found.Reading.Outcome != "" {
			reading = &found.Reading
			parsed.Info.Facts = append(slices.Clone(parsed.Info.Facts), found.Facts...)
			if found.Analysis != nil && parsed.Image == nil {
				parsed.Image = found.Analysis
			}
			ocr.Describe(out, found.Reading)
		}
	}
	var seen evidence.Visual
	if show.vision != nil {
		model, err := show.vision.Open(ctx)
		if err != nil {
			return err
		}
		defer model.Close()
		eyes := model.Reader()
		defer eyes.Close()
		found, analysis, relevant := eyes.Look(ctx, abs)
		if relevant {
			// Asked for one picture, it looks even when a name exists. Ranking
			// keeps every stated name above the suggestion.
			seen = found
			parsed.Info.Facts = append(slices.Clone(parsed.Info.Facts), seen.NamingFacts()...)
			if analysis != nil && parsed.Image == nil {
				parsed.Image = analysis
			}
			vision.Describe(out, seen)
		}
	}
	if show.m2 {
		doc := naming.Client(parsed.Info)
		doc.Failed = parsed.Failed
		naming.Explain(out, doc, limit, ascii)
	}
	if show.unified {
		info, failed := withImage(parsed)
		naming.ExplainUnified(out, naming.FromClientReading(info, failed, reading), limit, ascii)
	}
	if show.fused {
		info, failed := withImage(parsed)
		s := naming.Seen{Input: naming.FromClientReading(info, failed, reading), Reading: reading, Picture: parsed.Image != nil && parsed.Image.Format != ""}
		if seen.Outcome != "" {
			s.Visual, s.Picture = &seen, true
		}
		r := naming.Fuse(s, naming.FuseOptions{Goal: show.goal, Limit: limit, ASCII: ascii, Mentions: vision.Mentions})
		naming.ExplainFused(out, r, naming.Escalate(s, r))
	}
	if parsed.Failed {
		if parsed.Image != nil || reading != nil || seen.Outcome != "" {
			return nil // described above, and the default client has no name for it
		}
		return errors.New("no extractor or extraction failed")
	}
	info := parsed.Info
	info.Path = path
	suggestion := analysis.GenerateFilename(info)
	ext := filepath.Ext(path)
	if info.SuggestedExtension != "" {
		ext = "." + info.SuggestedExtension
	}
	fmt.Fprintf(out, "privacy: local-only\nsource: %s\n", path)
	fmt.Fprintf(out, "detected_type: %s\n", info.DetectedType)
	if info.SuggestedExtension != "" {
		fmt.Fprintf(out, "suggested_extension: %s\n", info.SuggestedExtension)
	}
	fmt.Fprintf(out, "suggested_name: %s%s\n", suggestion.Filename, ext)
	fmt.Fprintf(out, "method: %s\n", suggestion.Method)
	fmt.Fprintf(out, "confidence: %.2f\n", suggestion.Confidence)
	if len(suggestion.Evidence) > 0 {
		fmt.Fprintf(out, "evidence: %s\n", strings.Join(suggestion.Evidence, ", "))
	}
	if len(info.Warnings) > 0 {
		fmt.Fprintf(out, "warnings: %s\n", strings.Join(info.Warnings, "; "))
	}
	samples := analysis.RankEvidence(info)
	if len(samples) > 0 {
		fmt.Fprintln(out, "top_evidence:")
		for i, sample := range samples {
			if i >= 5 {
				break
			}
			fmt.Fprintf(out, "- %s %.2f %s\n", sample.Source, sample.Score, trimExplain(sample.Text, 120))
		}
	}
	return nil
}

func readText(ctx context.Context, path string, engine []string, timeout time.Duration) (ocr.Result, error) {
	r, err := ocr.Config{Command: engine, Pages: 3, Timeout: timeout}.Open(ctx)
	if err != nil {
		return ocr.Result{}, err
	}
	defer r.Close()
	found, relevant := r.Read(ctx, path)
	if !relevant {
		return ocr.Result{}, nil
	}
	return found, nil
}

// withImage adds picture evidence for the unified preview. A decoded picture
// is complete even when the default client has no parser for its format.
func withImage(r result) (extractors.ExtractedFileInfo, bool) {
	info, failed := r.Info, r.Failed
	if r.Image == nil {
		return info, failed
	}
	info.Facts = append(slices.Clone(info.Facts), imaging.Facts(*r.Image)...)
	if r.Image.Status == evidence.ImageDecoded {
		failed = false
		if info.Observations != nil {
			o := *info.Observations
			o.Status = "weak"
			info.Observations = &o
		}
	}
	return info, failed
}

func trimExplain(s string, max int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) <= max {
		return s
	}
	return strings.TrimSpace(s[:max])
}

func formatSummary(summary report.Summary) string {
	return fmt.Sprintf(
		"summary: total=%d planned=%d copied=%d skipped=%d pending_review=%d warnings=%d ai_fallback=%d renamed=%d unsupported=%d failed=%d cancelled=%d privacy=%s external_files=%d services=%v",
		summary.TotalFiles,
		summary.PlannedCount,
		summary.CopiedCount,
		summary.SkippedCount,
		summary.PendingReviewCount,
		summary.WarningsCount,
		summary.AIFallbackCount, summary.Renamed, summary.Unsupported, summary.Failed, summary.Cancelled, summary.Privacy, summary.ExternalFiles, summary.External,
	)
}

func printRunSummary(summary report.Summary, quiet bool, jsonSummary bool) {
	if jsonSummary {
		fmt.Fprintln(os.Stdout, jsonLine("summary", summary))
		return
	}
	if !quiet {
		fmt.Fprintln(os.Stdout, formatSummary(summary))
	}
}

type operationSummary struct {
	Total   int `json:"total"`
	Applied int `json:"applied,omitempty"`
	Removed int `json:"removed,omitempty"`
	DryRun  int `json:"dry_run"`
	Skipped int `json:"skipped"`
}

func printOperationSummary(name string, summary operationSummary, quiet bool, jsonSummary bool) {
	if jsonSummary {
		fmt.Fprintln(os.Stdout, jsonLine(name, summary))
		return
	}
	if quiet {
		return
	}
	switch name {
	case "apply_summary":
		fmt.Fprintf(os.Stdout, "apply_summary: total=%d applied=%d dry_run=%d skipped=%d\n", summary.Total, summary.Applied, summary.DryRun, summary.Skipped)
	case "undo_summary":
		fmt.Fprintf(os.Stdout, "undo_summary: total=%d removed=%d dry_run=%d skipped=%d\n", summary.Total, summary.Removed, summary.DryRun, summary.Skipped)
	}
}

func jsonLine(kind string, payload any) string {
	out := map[string]any{"kind": kind, "summary": payload}
	b, err := json.Marshal(out)
	if err != nil {
		return fmt.Sprintf(`{"kind":%q,"error":%q}`, kind, err.Error())
	}
	return string(b)
}

func verifyCopy(entry report.Entry, path string) error {
	if entry.Status != "copied" || entry.SHA256 == "" || entry.Receipt == "" {
		return errors.New("missing verified copy receipt")
	}
	src, err := utils.Digest(context.Background(), entry.SourcePath)
	if err != nil || src != entry.SHA256 {
		return errors.New("original missing or changed")
	}
	dst, err := utils.Digest(context.Background(), path)
	if err != nil || dst != src {
		return errors.New("destination changed")
	}
	a, err := os.Lstat(entry.SourcePath)
	b, e := os.Lstat(path)
	if err != nil || e != nil || os.SameFile(a, b) || receipt(path) != entry.Receipt {
		return errors.New("destination identity changed")
	}
	return nil
}

// Recheck the exact object moved into a private directory before unlinking it.
func undoCopy(entry report.Entry) error {
	path := entry.DestinationPath
	dir, err := os.MkdirTemp(filepath.Dir(path), ".undo-*")
	if err != nil {
		return err
	}
	defer os.Remove(dir)
	held := filepath.Join(dir, "copy")
	if err = os.Rename(path, held); err != nil {
		return err
	}
	if err = verifyCopy(entry, held); err != nil {
		if os.Link(held, path) == nil {
			_ = os.Remove(held)
		}
		return fmt.Errorf("concurrent change, inspect %s: %w", dir, err)
	}
	return os.Remove(held)
}

func validateUndoDestination(path string) error {
	if err := utils.CheckPath(path); err != nil {
		return err
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	cwd, err = filepath.Abs(cwd)
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(cwd, abs)
	if err != nil {
		return err
	}
	if rel == "." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) || rel == ".." || filepath.IsAbs(rel) {
		return fmt.Errorf("destination is outside current workdir: %s", path)
	}
	info, err := os.Stat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if info.IsDir() {
		return fmt.Errorf("destination is a directory: %s", path)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("destination is not a regular file: %s", path)
	}
	return nil
}

func samePath(left, right string) bool {
	leftAbs, leftErr := filepath.Abs(left)
	rightAbs, rightErr := filepath.Abs(right)
	if leftErr != nil || rightErr != nil {
		return filepath.Clean(left) == filepath.Clean(right)
	}
	return filepath.Clean(leftAbs) == filepath.Clean(rightAbs)
}

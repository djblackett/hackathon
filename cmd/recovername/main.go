package main

import (
	"context"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/urfave/cli/v2"

	"github.com/djblackett/bootdev-hackathon/internal/app"
	"github.com/djblackett/bootdev-hackathon/internal/naming"
	"github.com/djblackett/bootdev-hackathon/internal/plan"
	"github.com/djblackett/bootdev-hackathon/internal/utils"
)

func main() {
	if err := runApp(os.Args); err != nil {
		log.Fatal(err)
	}
}

func runApp(args []string) error {
	cliApp := &cli.App{
		Name:  "recovername",
		Usage: "create safe rename plans for recovered files",
		Commands: []*cli.Command{
			{
				Name:      "scan",
				Usage:     "scan a directory and write rename-plan.json",
				ArgsUsage: "<directory>",
				Flags: []cli.Flag{
					&cli.StringFlag{
						Name:  "out",
						Value: "rename-plan.json",
						Usage: "path to write the JSON rename plan",
					},
					&cli.StringFlag{
						Name:  "review-out",
						Usage: "optional path to write a Markdown review of the rename plan",
					},
					&cli.StringFlag{
						Name:  "tika-url",
						Usage: "optional Apache Tika server URL",
					},
					&cli.BoolFlag{
						Name:  "no-tika",
						Usage: "disable Tika even when a URL is provided",
					},
					&cli.BoolFlag{
						Name:  "require-tika",
						Usage: "fail the scan when the configured Tika server is unavailable",
					},
					&cli.DurationFlag{
						Name:  "tika-timeout",
						Value: 30 * time.Second,
						Usage: "timeout for Tika health and extraction requests",
					},
					&cli.BoolFlag{
						Name:  "exiftool",
						Usage: "run ExifTool metadata extraction for image/media-like files when available",
					},
					&cli.DurationFlag{
						Name:  "exiftool-timeout",
						Value: 15 * time.Second,
						Usage: "timeout for ExifTool metadata extraction",
					},
					&cli.BoolFlag{
						Name:  "ffprobe",
						Usage: "run ffprobe metadata extraction for audio/video-like files when available",
					},
					&cli.DurationFlag{
						Name:  "ffprobe-timeout",
						Value: 15 * time.Second,
						Usage: "timeout for ffprobe metadata extraction",
					},
					&cli.BoolFlag{
						Name:  "validate",
						Usage: "run JHOVE validation when available",
					},
					&cli.DurationFlag{
						Name:  "jhove-timeout",
						Value: 30 * time.Second,
						Usage: "timeout for JHOVE validation",
					},
					&cli.BoolFlag{
						Name:  "ocr",
						Usage: "run Tesseract OCR for image-like files when available",
					},
					&cli.StringFlag{
						Name:  "ocr-lang",
						Value: "eng",
						Usage: "Tesseract OCR language",
					},
					&cli.DurationFlag{
						Name:  "ocr-timeout",
						Value: 60 * time.Second,
						Usage: "timeout for Tesseract OCR",
					},
					&cli.BoolFlag{
						Name:  "ocr-pdf",
						Usage: "run PDF page OCR with pdftoppm and Tesseract when PDFs have weak text evidence",
					},
					&cli.IntFlag{
						Name:  "ocr-pdf-pages",
						Value: 2,
						Usage: "maximum leading PDF pages to OCR",
					},
					&cli.DurationFlag{
						Name:  "ocr-pdf-timeout",
						Value: 90 * time.Second,
						Usage: "timeout for PDF rasterization and OCR",
					},
					&cli.BoolFlag{
						Name:  "siegfried",
						Usage: "run Siegfried format identification when sf is available",
					},
					&cli.DurationFlag{
						Name:  "siegfried-timeout",
						Value: 10 * time.Second,
						Usage: "timeout for Siegfried format identification",
					},
					&cli.BoolFlag{
						Name:  "hash",
						Value: true,
						Usage: "compute SHA-256 hashes",
					},
					&cli.IntFlag{
						Name:  "max-text-preview",
						Value: 2000,
						Usage: "maximum extracted text preview bytes stored in the plan",
					},
					&cli.BoolFlag{
						Name:  "no-timestamp",
						Usage: "omit generatedAt for byte-identical deterministic output",
					},
				},
				Action: func(c *cli.Context) error {
					root := c.Args().First()
					if root == "" {
						return fmt.Errorf("scan requires a directory")
					}
					cfg := app.ScanConfig{
						Root:             root,
						OutPath:          c.String("out"),
						TikaURL:          c.String("tika-url"),
						NoTika:           c.Bool("no-tika"),
						RequireTika:      c.Bool("require-tika"),
						TikaTimeout:      c.Duration("tika-timeout"),
						UseExifTool:      c.Bool("exiftool"),
						ExifToolTimeout:  c.Duration("exiftool-timeout"),
						UseFFProbe:       c.Bool("ffprobe"),
						FFProbeTimeout:   c.Duration("ffprobe-timeout"),
						Validate:         c.Bool("validate"),
						JHOVETimeout:     c.Duration("jhove-timeout"),
						UseOCR:           c.Bool("ocr"),
						OCRLang:          c.String("ocr-lang"),
						OCRTimeout:       c.Duration("ocr-timeout"),
						UsePDFOCR:        c.Bool("ocr-pdf"),
						PDFOCRPages:      c.Int("ocr-pdf-pages"),
						PDFOCRTimeout:    c.Duration("ocr-pdf-timeout"),
						UseSiegfried:     c.Bool("siegfried"),
						SiegfriedTimeout: c.Duration("siegfried-timeout"),
						Hash:             c.Bool("hash"),
						MaxTextPreview:   c.Int("max-text-preview"),
						NoTimestamp:      c.Bool("no-timestamp"),
					}
					trailingArgs := c.Args().Slice()[1:]
					reviewOut := c.String("review-out")
					if trailingReviewOut := trailingStringFlag(trailingArgs, "review-out"); trailingReviewOut != "" {
						reviewOut = trailingReviewOut
					}
					if err := applyTrailingScanFlags(trailingArgs, &cfg); err != nil {
						return err
					}
					p, err := app.Scan(context.Background(), cfg)
					if err != nil {
						return err
					}
					return plan.WriteReviewMarkdown(reviewOut, p)
				},
			},
			{
				Name:      "apply",
				Usage:     "copy files using a rename plan",
				ArgsUsage: "<rename-plan.json>",
				Flags: []cli.Flag{
					&cli.StringFlag{
						Name:  "output",
						Usage: "directory to copy planned files into",
					},
					&cli.BoolFlag{
						Name:  "dry-run",
						Usage: "preview copies without writing files",
					},
					&cli.BoolFlag{
						Name:  "include-low",
						Usage: "also copy low-confidence plan items",
					},
					&cli.BoolFlag{
						Name:  "include-none",
						Usage: "also copy no-confidence plan items",
					},
					&cli.BoolFlag{
						Name:  "skip-duplicates",
						Usage: "copy only the first item in each SHA-256 duplicate group",
					},
				},
				Action: func(c *cli.Context) error {
					planPath := c.Args().First()
					if planPath == "" {
						return fmt.Errorf("apply requires a rename plan path")
					}
					trailingArgs := c.Args().Slice()[1:]
					output := c.String("output")
					if trailingOutput := trailingStringFlag(trailingArgs, "output"); trailingOutput != "" {
						output = trailingOutput
					}
					dryRun := c.Bool("dry-run") || trailingBoolFlag(trailingArgs, "dry-run")
					summary, err := applyPlan(ApplyConfig{
						PlanPath:    planPath,
						Output:      output,
						DryRun:      dryRun,
						IncludeLow:  c.Bool("include-low") || trailingBoolFlag(trailingArgs, "include-low"),
						IncludeNone: c.Bool("include-none") || trailingBoolFlag(trailingArgs, "include-none"),
						SkipDupes:   c.Bool("skip-duplicates") || trailingBoolFlag(trailingArgs, "skip-duplicates"),
					})
					if err != nil {
						return err
					}
					log.Printf("[APPLY] total=%d copied=%d planned=%d skipped=%d dry_run=%t\n", summary.Total, summary.Copied, summary.Planned, summary.Skipped, dryRun)
					return nil
				},
			},
			{
				Name:      "list-review",
				Usage:     "print plan entries that need review",
				ArgsUsage: "<rename-plan.json>",
				Flags: []cli.Flag{
					&cli.BoolFlag{
						Name:  "all",
						Usage: "print every plan entry, not only review candidates",
					},
				},
				Action: func(c *cli.Context) error {
					planPath := c.Args().First()
					if planPath == "" {
						return fmt.Errorf("list-review requires a rename plan path")
					}
					p, err := plan.Read(planPath)
					if err != nil {
						return err
					}
					return listReview(p, os.Stdout, c.Bool("all") || trailingBoolFlag(c.Args().Slice()[1:], "all"))
				},
			},
			{
				Name:      "duplicates",
				Usage:     "print exact duplicate groups from a hashed rename plan",
				ArgsUsage: "<rename-plan.json>",
				Action: func(c *cli.Context) error {
					planPath := c.Args().First()
					if planPath == "" {
						return fmt.Errorf("duplicates requires a rename plan path")
					}
					p, err := plan.Read(planPath)
					if err != nil {
						return err
					}
					return listDuplicates(p, os.Stdout)
				},
			},
		},
	}
	return cliApp.Run(args)
}

type ApplyConfig struct {
	PlanPath    string
	Output      string
	DryRun      bool
	IncludeLow  bool
	IncludeNone bool
	SkipDupes   bool
}

type ApplySummary struct {
	Total   int
	Copied  int
	Planned int
	Skipped int
}

func applyPlan(cfg ApplyConfig) (ApplySummary, error) {
	if strings.TrimSpace(cfg.PlanPath) == "" {
		return ApplySummary{}, fmt.Errorf("plan path is required")
	}
	if strings.TrimSpace(cfg.Output) == "" {
		return ApplySummary{}, fmt.Errorf("output directory is required")
	}

	p, err := plan.Read(cfg.PlanPath)
	if err != nil {
		return ApplySummary{}, err
	}
	if strings.TrimSpace(p.Root) == "" {
		return ApplySummary{}, fmt.Errorf("plan root is required")
	}

	summary := ApplySummary{Total: len(p.Items)}
	reserved := map[string]struct{}{}
	seenHashes := map[string]struct{}{}
	for i, item := range p.Items {
		if !shouldApplyConfidence(item.Confidence, cfg.IncludeLow, cfg.IncludeNone) {
			summary.Skipped++
			continue
		}
		hash := strings.TrimSpace(item.Evidence.SHA256)
		if cfg.SkipDupes && hash != "" {
			if _, ok := seenHashes[hash]; ok {
				summary.Skipped++
				log.Printf("[SKIP-DUPLICATE] %s sha256=%s\n", item.OldPath, hash)
				continue
			}
			seenHashes[hash] = struct{}{}
		}
		if strings.TrimSpace(item.OldPath) == "" {
			return summary, fmt.Errorf("plan item %d has empty oldPath", i)
		}
		if strings.TrimSpace(item.SuggestedPath) == "" {
			return summary, fmt.Errorf("plan item %d has empty suggestedPath", i)
		}
		if _, err := os.Stat(item.OldPath); err != nil {
			return summary, fmt.Errorf("plan item %d source file could not be checked: %s: %w", i, item.OldPath, err)
		}

		destPath, err := applyDestinationPath(p.Root, item.SuggestedPath, cfg.Output)
		if err != nil {
			return summary, fmt.Errorf("plan item %d destination could not be built: %w", i, err)
		}
		if cfg.DryRun {
			destPath = utils.UniquePlannedPath(destPath, reserved)
			summary.Planned++
			log.Printf("[DRY] %s  ->  %s confidence=%s\n", item.OldPath, destPath, item.Confidence)
			continue
		}
		destPath = utils.UniquePath(destPath, reserved)
		if err := utils.CopyFileToPath(item.OldPath, destPath); err != nil {
			return summary, fmt.Errorf("plan item %d copy failed: %w", i, err)
		}
		summary.Copied++
		log.Printf("[COPY] %s  ->  %s confidence=%s\n", item.OldPath, destPath, item.Confidence)
	}
	return summary, nil
}

func listDuplicates(p plan.Plan, out io.Writer) error {
	groups := duplicateGroups(p)
	fmt.Fprintf(out, "Duplicate groups: %d\n", len(groups))
	for _, group := range groups {
		fmt.Fprintf(out, "\nsha256: %s\n", group.Hash)
		for _, item := range group.Items {
			fmt.Fprintf(out, "  %s -> %s\n", item.OldPath, item.SuggestedPath)
		}
	}
	return nil
}

type duplicateGroup struct {
	Hash  string
	Items []plan.Item
}

func duplicateGroups(p plan.Plan) []duplicateGroup {
	byHash := map[string][]plan.Item{}
	for _, item := range p.Items {
		hash := strings.TrimSpace(item.Evidence.SHA256)
		if hash == "" {
			continue
		}
		byHash[hash] = append(byHash[hash], item)
	}
	hashes := make([]string, 0, len(byHash))
	for hash, items := range byHash {
		if len(items) > 1 {
			hashes = append(hashes, hash)
		}
	}
	sort.Strings(hashes)
	groups := make([]duplicateGroup, 0, len(hashes))
	for _, hash := range hashes {
		groups = append(groups, duplicateGroup{Hash: hash, Items: byHash[hash]})
	}
	return groups
}

func listReview(p plan.Plan, out io.Writer, includeAll bool) error {
	items := reviewItems(p, includeAll)
	fmt.Fprintf(out, "Review entries: %d of %d\n", len(items), len(p.Items))
	for _, item := range items {
		fmt.Fprintf(out, "\n%s\n", item.OldPath)
		fmt.Fprintf(out, "  suggested: %s\n", item.SuggestedPath)
		fmt.Fprintf(out, "  confidence: %s score=%.2f\n", item.Confidence, item.Score)
		if len(item.Reasons) > 0 {
			fmt.Fprintf(out, "  reasons: %s\n", strings.Join(item.Reasons, "; "))
		}
		if ocr := plan.OCRSummary(item.Evidence); ocr != "" {
			fmt.Fprintf(out, "  ocr: %s\n", ocr)
		}
		if len(item.Warnings) > 0 {
			fmt.Fprintf(out, "  warnings: %s\n", strings.Join(item.Warnings, "; "))
		}
		if item.Conflict != nil {
			fmt.Fprintf(out, "  conflict: %s\n", item.Conflict.Reason)
		}
	}
	return nil
}

func reviewItems(p plan.Plan, includeAll bool) []plan.Item {
	items := []plan.Item{}
	for _, item := range p.Items {
		if includeAll || needsReview(item) {
			items = append(items, item)
		}
	}
	return items
}

func needsReview(item plan.Item) bool {
	switch item.Confidence {
	case naming.ConfidenceLow, naming.ConfidenceNone:
		return true
	}
	return len(item.Warnings) > 0 || item.Conflict != nil
}

func shouldApplyConfidence(confidence naming.Confidence, includeLow, includeNone bool) bool {
	switch confidence {
	case naming.ConfidenceHigh, naming.ConfidenceMedium:
		return true
	case naming.ConfidenceLow:
		return includeLow
	case naming.ConfidenceNone:
		return includeNone
	default:
		return false
	}
}

func applyDestinationPath(root, suggestedPath, output string) (string, error) {
	rel, err := filepath.Rel(root, suggestedPath)
	if err != nil {
		return "", err
	}
	if rel == "." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || rel == ".." || filepath.IsAbs(rel) {
		return "", fmt.Errorf("suggested path %q is outside plan root %q", suggestedPath, root)
	}
	return filepath.Join(output, rel), nil
}

func trailingStringFlag(args []string, name string) string {
	flag := "--" + name
	prefix := flag + "="
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == flag && i+1 < len(args):
			return args[i+1]
		case strings.HasPrefix(arg, prefix):
			return strings.TrimPrefix(arg, prefix)
		}
	}
	return ""
}

func trailingBoolFlag(args []string, name string) bool {
	flag := "--" + name
	for _, arg := range args {
		if arg == flag {
			return true
		}
	}
	return false
}

func applyTrailingScanFlags(args []string, cfg *app.ScanConfig) error {
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--out":
			i++
			if i >= len(args) {
				return fmt.Errorf("--out requires a value")
			}
			cfg.OutPath = args[i]
		case strings.HasPrefix(arg, "--out="):
			cfg.OutPath = strings.TrimPrefix(arg, "--out=")
		case arg == "--review-out":
			i++
			if i >= len(args) {
				return fmt.Errorf("--review-out requires a value")
			}
		case strings.HasPrefix(arg, "--review-out="):
		case arg == "--tika-url":
			i++
			if i >= len(args) {
				return fmt.Errorf("--tika-url requires a value")
			}
			cfg.TikaURL = args[i]
		case strings.HasPrefix(arg, "--tika-url="):
			cfg.TikaURL = strings.TrimPrefix(arg, "--tika-url=")
		case arg == "--tika-timeout":
			i++
			if i >= len(args) {
				return fmt.Errorf("--tika-timeout requires a value")
			}
			duration, err := time.ParseDuration(args[i])
			if err != nil {
				return err
			}
			cfg.TikaTimeout = duration
		case strings.HasPrefix(arg, "--tika-timeout="):
			duration, err := time.ParseDuration(strings.TrimPrefix(arg, "--tika-timeout="))
			if err != nil {
				return err
			}
			cfg.TikaTimeout = duration
		case arg == "--exiftool-timeout":
			i++
			if i >= len(args) {
				return fmt.Errorf("--exiftool-timeout requires a value")
			}
			duration, err := time.ParseDuration(args[i])
			if err != nil {
				return err
			}
			cfg.ExifToolTimeout = duration
		case strings.HasPrefix(arg, "--exiftool-timeout="):
			duration, err := time.ParseDuration(strings.TrimPrefix(arg, "--exiftool-timeout="))
			if err != nil {
				return err
			}
			cfg.ExifToolTimeout = duration
		case arg == "--ffprobe-timeout":
			i++
			if i >= len(args) {
				return fmt.Errorf("--ffprobe-timeout requires a value")
			}
			duration, err := time.ParseDuration(args[i])
			if err != nil {
				return err
			}
			cfg.FFProbeTimeout = duration
		case strings.HasPrefix(arg, "--ffprobe-timeout="):
			duration, err := time.ParseDuration(strings.TrimPrefix(arg, "--ffprobe-timeout="))
			if err != nil {
				return err
			}
			cfg.FFProbeTimeout = duration
		case arg == "--jhove-timeout":
			i++
			if i >= len(args) {
				return fmt.Errorf("--jhove-timeout requires a value")
			}
			duration, err := time.ParseDuration(args[i])
			if err != nil {
				return err
			}
			cfg.JHOVETimeout = duration
		case strings.HasPrefix(arg, "--jhove-timeout="):
			duration, err := time.ParseDuration(strings.TrimPrefix(arg, "--jhove-timeout="))
			if err != nil {
				return err
			}
			cfg.JHOVETimeout = duration
		case arg == "--ocr-lang":
			i++
			if i >= len(args) {
				return fmt.Errorf("--ocr-lang requires a value")
			}
			cfg.OCRLang = args[i]
		case strings.HasPrefix(arg, "--ocr-lang="):
			cfg.OCRLang = strings.TrimPrefix(arg, "--ocr-lang=")
		case arg == "--ocr-timeout":
			i++
			if i >= len(args) {
				return fmt.Errorf("--ocr-timeout requires a value")
			}
			duration, err := time.ParseDuration(args[i])
			if err != nil {
				return err
			}
			cfg.OCRTimeout = duration
		case strings.HasPrefix(arg, "--ocr-timeout="):
			duration, err := time.ParseDuration(strings.TrimPrefix(arg, "--ocr-timeout="))
			if err != nil {
				return err
			}
			cfg.OCRTimeout = duration
		case arg == "--ocr-pdf-pages":
			i++
			if i >= len(args) {
				return fmt.Errorf("--ocr-pdf-pages requires a value")
			}
			value, err := strconv.Atoi(args[i])
			if err != nil {
				return err
			}
			cfg.PDFOCRPages = value
		case strings.HasPrefix(arg, "--ocr-pdf-pages="):
			value, err := strconv.Atoi(strings.TrimPrefix(arg, "--ocr-pdf-pages="))
			if err != nil {
				return err
			}
			cfg.PDFOCRPages = value
		case arg == "--ocr-pdf-timeout":
			i++
			if i >= len(args) {
				return fmt.Errorf("--ocr-pdf-timeout requires a value")
			}
			duration, err := time.ParseDuration(args[i])
			if err != nil {
				return err
			}
			cfg.PDFOCRTimeout = duration
		case strings.HasPrefix(arg, "--ocr-pdf-timeout="):
			duration, err := time.ParseDuration(strings.TrimPrefix(arg, "--ocr-pdf-timeout="))
			if err != nil {
				return err
			}
			cfg.PDFOCRTimeout = duration
		case arg == "--siegfried-timeout":
			i++
			if i >= len(args) {
				return fmt.Errorf("--siegfried-timeout requires a value")
			}
			duration, err := time.ParseDuration(args[i])
			if err != nil {
				return err
			}
			cfg.SiegfriedTimeout = duration
		case strings.HasPrefix(arg, "--siegfried-timeout="):
			duration, err := time.ParseDuration(strings.TrimPrefix(arg, "--siegfried-timeout="))
			if err != nil {
				return err
			}
			cfg.SiegfriedTimeout = duration
		case arg == "--max-text-preview":
			i++
			if i >= len(args) {
				return fmt.Errorf("--max-text-preview requires a value")
			}
			value, err := strconv.Atoi(args[i])
			if err != nil {
				return err
			}
			cfg.MaxTextPreview = value
		case strings.HasPrefix(arg, "--max-text-preview="):
			value, err := strconv.Atoi(strings.TrimPrefix(arg, "--max-text-preview="))
			if err != nil {
				return err
			}
			cfg.MaxTextPreview = value
		case arg == "--no-tika":
			cfg.NoTika = true
		case arg == "--require-tika":
			cfg.RequireTika = true
		case arg == "--exiftool":
			cfg.UseExifTool = true
		case arg == "--ffprobe":
			cfg.UseFFProbe = true
		case arg == "--validate":
			cfg.Validate = true
		case arg == "--ocr":
			cfg.UseOCR = true
		case arg == "--ocr-pdf":
			cfg.UsePDFOCR = true
		case arg == "--siegfried":
			cfg.UseSiegfried = true
		case arg == "--no-timestamp":
			cfg.NoTimestamp = true
		case arg == "--hash":
			cfg.Hash = true
		case strings.HasPrefix(arg, "--hash="):
			value, err := strconv.ParseBool(strings.TrimPrefix(arg, "--hash="))
			if err != nil {
				return err
			}
			cfg.Hash = value
		case strings.HasPrefix(arg, "-"):
			return fmt.Errorf("unknown scan flag %s", arg)
		}
	}
	return nil
}

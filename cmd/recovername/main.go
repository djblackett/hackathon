package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/analyzecmd"
	"github.com/djblackett/bootdev-hackathon/internal/app"
	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"github.com/djblackett/bootdev-hackathon/internal/imaging"
	"github.com/djblackett/bootdev-hackathon/internal/naming"
	"github.com/djblackett/bootdev-hackathon/internal/ocr"
	"github.com/djblackett/bootdev-hackathon/internal/plan"
	"github.com/djblackett/bootdev-hackathon/internal/tika"
	"github.com/djblackett/bootdev-hackathon/internal/tools"
	"github.com/djblackett/bootdev-hackathon/internal/utils"
	"github.com/djblackett/bootdev-hackathon/internal/vision"
	"github.com/djblackett/bootdev-hackathon/internal/vlm"
	"github.com/urfave/cli/v2"
)

func main() {
	app.WorkerMain()
	if err := runApp(os.Args); err != nil {
		log.Print(err)
		os.Exit(analyzecmd.ExitCode(err))
	}
}

func runApp(args []string) error {
	cliApp := &cli.App{
		Name:  "recovername",
		Usage: "create safe rename plans for recovered files",
		Commands: []*cli.Command{
			analyzecmd.Command(),
			analyzecmd.RelateCommand(),
			analyzecmd.CombineCommand(),
			analyzecmd.CollectionsCommand(),
			analyzecmd.RecoverCommand(),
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
					&cli.BoolFlag{Name: "allow-external", Usage: "allow remote HTTPS Tika uploads of complete files"},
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
					&cli.BoolFlag{Name: "local-ocr", Usage: "read pictures and scanned pages when worthwhile, for list-review --unified-naming; suggested names do not change"},
					&cli.StringFlag{Name: "ocr-command", Usage: "with --local-ocr, ask this local engine program about pictures Tesseract cannot read"},
					&cli.BoolFlag{Name: "local-vision", Usage: "recognise pictures that nothing else names, for list-review --unified-naming; suggested names do not change"},
					&cli.StringFlag{Name: "vision-dir", Usage: "with --local-vision, folder with the worker, runtime and model"},
					&cli.StringFlag{Name: "vision-device", Usage: "with --local-vision, cpu, cuda or auto (default cpu)"},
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
						Usage: "deprecated; source verification always requires SHA-256",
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
					cfg := app.ScanConfig{IsolateNative: true, AllowExternal: c.Bool("allow-external"),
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
					if c.Bool("local-ocr") {
						cfg.LocalOCR = &ocr.Config{Command: ocr.SplitCommand(c.String("ocr-command")), Pages: 3, Timeout: time.Minute}
						if c.IsSet("ocr-lang") {
							cfg.LocalOCR.Languages = c.String("ocr-lang")
						}
					} else if c.IsSet("ocr-command") {
						return fmt.Errorf("--ocr-command requires --local-ocr")
					}
					if c.Bool("local-vision") {
						cfg.LocalVision = &vision.Config{Dir: c.String("vision-dir"), Device: c.String("vision-device")}
					} else if c.IsSet("vision-dir") || c.IsSet("vision-device") {
						return fmt.Errorf("--vision-dir and --vision-device require --local-vision")
					}
					trailingArgs := c.Args().Slice()[1:]
					reviewOut := c.String("review-out")
					if trailingReviewOut := trailingStringFlag(trailingArgs, "review-out"); trailingReviewOut != "" {
						reviewOut = trailingReviewOut
					}
					if err := applyTrailingScanFlags(trailingArgs, &cfg); err != nil {
						return err
					}
					ctx, stop := signal.NotifyContext(c.Context, os.Interrupt)
					defer stop()
					fmt.Fprintf(os.Stderr, "privacy: allow-external=%t\n", cfg.AllowExternal)
					p, err := app.Scan(ctx, cfg)
					fmt.Fprintf(os.Stderr, "external Tika files: %d, outcomes: %v\n", p.ExternalTikaFiles, p.Outcomes)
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
					&cli.BoolFlag{Name: "experimental-naming", Usage: "show M2 alternatives from saved local evidence"},
					&cli.BoolFlag{Name: "unified-naming", Usage: "show unified proposals and their evidence from saved local evidence"},
					&cli.BoolFlag{Name: "fused-naming", Usage: "show names fused from all saved local evidence, with what is still missing"},
					&cli.StringFlag{Name: "goal", Usage: "with --fused-naming: recovery (default), descriptive or specific"},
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
					goal, err := naming.ParseGoal(c.String("goal"))
					if err != nil {
						return err
					}
					show := previews{m2: c.Bool("experimental-naming"), unified: c.Bool("unified-naming"), fused: c.Bool("fused-naming"), goal: goal}
					return reviewNames(p, os.Stdout, show, c.Bool("all") || trailingBoolFlag(c.Args().Slice()[1:], "all"))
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
			{
				Name:      "images",
				Usage:     "describe pictures and group duplicates using local analysis only; writes nothing",
				ArgsUsage: "<file or directory>...",
				Flags: []cli.Flag{
					&cli.BoolFlag{Name: "json", Usage: "print the full report as JSON"},
					&cli.IntFlag{Name: "workers", Value: 4, Usage: "parallel parser processes (1-32), each limited to about 400 MB"},
					&cli.DurationFlag{Name: "timeout", Value: 30 * time.Second, Usage: "hard deadline per file"},
				},
				Action: func(c *cli.Context) error {
					if c.NArg() == 0 {
						return fmt.Errorf("images requires a file or directory")
					}
					ctx, stop := signal.NotifyContext(c.Context, os.Interrupt)
					defer stop()
					return listImages(ctx, os.Stdout, c.Args().Slice(), c.Int("workers"), c.Duration("timeout"), c.Bool("json"))
				},
			},
			{
				Name:      "ocr",
				Usage:     "read pictures and scanned PDFs locally where worthwhile and propose names; writes nothing",
				ArgsUsage: "<file or directory>...",
				Flags: []cli.Flag{
					&cli.BoolFlag{Name: "json", Usage: "print every decision, line and fact as JSON; treat as private"},
					&cli.StringFlag{Name: "lang", Usage: "Tesseract languages (default eng+fra, limited to those installed)"},
					&cli.StringFlag{Name: "ocr-command", Usage: "ask this local engine program about pictures Tesseract cannot read"},
					&cli.IntFlag{Name: "pages", Value: 3, Usage: "pages recognised per document (1-12)"},
					&cli.IntFlag{Name: "workers", Value: 4, Usage: "files read in parallel (1-32)"},
					&cli.DurationFlag{Name: "timeout", Value: time.Minute, Usage: "hard deadline per file"},
				},
				Action: func(c *cli.Context) error {
					if c.NArg() == 0 {
						return fmt.Errorf("ocr requires a file or directory")
					}
					ctx, stop := signal.NotifyContext(c.Context, os.Interrupt)
					defer stop()
					files, err := app.ReadText(ctx, c.Args().Slice(), ocr.Config{Languages: c.String("lang"), Command: ocr.SplitCommand(c.String("ocr-command")),
						Pages: c.Int("pages"), Timeout: c.Duration("timeout")}, c.Int("workers"))
					if err != nil {
						return err
					}
					return listReadings(os.Stdout, files, c.Bool("json"))
				},
			},
			{
				Name:      "vision",
				Usage:     "suggest what pictures show with an optional local model; writes nothing and downloads nothing",
				ArgsUsage: "<file or directory>...",
				Flags: []cli.Flag{
					&cli.BoolFlag{Name: "setup", Usage: "explain which files to install, and stop"},
					&cli.BoolFlag{Name: "json", Usage: "print every label and fact as JSON; treat as private"},
					&cli.StringFlag{Name: "vision-dir", Usage: "folder with the worker, runtime and model (default " + vision.DefaultDir() + ")"},
					&cli.StringFlag{Name: "model", Usage: "model file in that folder, when there are several"},
					&cli.StringFlag{Name: "device", Value: "cpu", Usage: "cpu, cuda, or auto to prefer the GPU and fall back"},
					&cli.StringFlag{Name: "cuda-libraries", Usage: "folder with CUDA libraries that the system lacks (default: cuda inside the vision folder)"},
					&cli.IntFlag{Name: "threads", Usage: "processor threads for the model (0 lets the runtime choose)"},
					&cli.IntFlag{Name: "batch", Value: 16, Usage: "pictures per model call at most (1-256)"},
					&cli.IntFlag{Name: "workers", Value: 4, Usage: "files decoded in parallel (1-32)"},
					&cli.DurationFlag{Name: "timeout", Value: time.Minute, Usage: "hard deadline per file and per batch"},
					&cli.BoolFlag{Name: "ocr", Usage: "read text first, and look only at pictures that it does not name"},
					&cli.BoolFlag{Name: "always", Usage: "look at every picture, even when other evidence names it"},
				},
				Action: func(c *cli.Context) error {
					if c.Bool("setup") {
						dir := c.String("vision-dir")
						if dir == "" {
							dir = vision.DefaultDir()
						}
						fmt.Fprint(os.Stdout, vision.Setup(dir))
						return nil
					}
					if c.NArg() == 0 {
						return fmt.Errorf("vision requires a file or directory")
					}
					ctx, stop := signal.NotifyContext(c.Context, os.Interrupt)
					defer stop()
					scan := app.VisionScan{Workers: c.Int("workers"), Always: c.Bool("always"), Vision: vision.Config{Dir: c.String("vision-dir"), Model: c.String("model"), Device: c.String("device"),
						CUDA: c.String("cuda-libraries"), Threads: c.Int("threads"), Batch: c.Int("batch"), Timeout: c.Duration("timeout")}}
					if c.Bool("ocr") {
						scan.OCR = &ocr.Config{Pages: 3, Timeout: c.Duration("timeout")}
					}
					r, err := app.Look(ctx, c.Args().Slice(), scan)
					if errors.Is(err, vision.ErrNotInstalled) {
						return fmt.Errorf("%w\nrun \"recovername vision --setup\" for instructions", err)
					}
					if err != nil {
						return err
					}
					return listVisuals(os.Stdout, r, c.Bool("json"))
				},
			},
			{
				Name:      "suggest",
				Usage:     "suggest names from all local evidence together, running recognition only where it could help; writes nothing",
				ArgsUsage: "<file or directory>...",
				Flags: []cli.Flag{
					&cli.StringFlag{Name: "goal", Value: string(naming.GoalRecovery), Usage: "recovery accepts a plain category, descriptive does not, specific also adds stated dates"},
					&cli.BoolFlag{Name: "ocr", Usage: "allow local text recognition"},
					&cli.BoolFlag{Name: "vision", Usage: "allow the optional local picture model (see \"recovername vision --setup\")"},
					&cli.BoolFlag{Name: "always", Usage: "run every allowed step on every picture, whatever is known already"},
					&cli.BoolFlag{Name: "json", Usage: "print evidence, names and unresolved cases as JSON; treat as private"},
					&cli.StringFlag{Name: "ocr-command", Usage: "with --ocr, ask this local engine program about pictures Tesseract cannot read"},
					&cli.StringFlag{Name: "vision-dir", Usage: "folder with the worker, runtime and model (default " + vision.DefaultDir() + ")"},
					&cli.StringFlag{Name: "device", Value: "cpu", Usage: "cpu, cuda, or auto to prefer the GPU and fall back"},
					&cli.IntFlag{Name: "batch", Value: 16, Usage: "pictures per model call at most (1-256)"},
					&cli.IntFlag{Name: "workers", Value: 4, Usage: "files handled in parallel (1-32)"},
					&cli.IntFlag{Name: "name-bytes", Value: 80, Usage: "name limit without extension (1-80 bytes)"},
					&cli.BoolFlag{Name: "ascii-names", Usage: "restrict names to ASCII"},
					&cli.DurationFlag{Name: "timeout", Value: time.Minute, Usage: "hard deadline per file and step"},
				},
				Action: func(c *cli.Context) error {
					if c.NArg() == 0 {
						return fmt.Errorf("suggest requires a file or directory")
					}
					goal, err := naming.ParseGoal(c.String("goal"))
					if err != nil {
						return err
					}
					if n := c.Int("name-bytes"); n < 1 || n > 80 {
						return errors.New("--name-bytes must be 1-80")
					}
					if c.String("ocr-command") != "" && !c.Bool("ocr") {
						return errors.New("--ocr-command requires --ocr")
					}
					if (c.IsSet("vision-dir") || c.IsSet("device") || c.IsSet("batch")) && !c.Bool("vision") {
						return errors.New("--vision-dir, --device and --batch require --vision")
					}
					ctx, stop := signal.NotifyContext(c.Context, os.Interrupt)
					defer stop()
					scan := app.SuggestScan{Goal: goal, Always: c.Bool("always"), Workers: c.Int("workers"), Limit: c.Int("name-bytes"), ASCII: c.Bool("ascii-names")}
					if c.Bool("ocr") {
						scan.OCR = &ocr.Config{Command: ocr.SplitCommand(c.String("ocr-command")), Pages: 3, Timeout: c.Duration("timeout")}
					}
					if c.Bool("vision") {
						scan.Vision = &vision.Config{Dir: c.String("vision-dir"), Device: c.String("device"), Batch: c.Int("batch"), Timeout: c.Duration("timeout")}
					}
					r, err := app.Suggest(ctx, c.Args().Slice(), scan)
					if errors.Is(err, vision.ErrNotInstalled) {
						return fmt.Errorf("%w\nrun \"recovername vision --setup\" for instructions", err)
					}
					if err != nil {
						return err
					}
					return listSuggestions(os.Stdout, r, c.Bool("json"))
				},
			},
			escalateCommand(),
			{
				Name:  "doctor",
				Usage: "check optional extractor tools and configured services",
				Flags: []cli.Flag{
					&cli.StringFlag{
						Name:  "tika-url",
						Usage: "optional Apache Tika server URL to check; defaults to TIKA_URL",
					},
					&cli.DurationFlag{
						Name:  "timeout",
						Value: 3 * time.Second,
						Usage: "timeout for version and service checks",
					},
					&cli.BoolFlag{
						Name:  "strict",
						Usage: "return an error when any optional tool check is missing or failing",
					},
				},
				Action: func(c *cli.Context) error {
					tikaURL := firstNonEmpty(c.String("tika-url"), os.Getenv("TIKA_URL"))
					summary := runDoctor(context.Background(), DoctorConfig{
						Out:     os.Stdout,
						TikaURL: tikaURL,
						Timeout: c.Duration("timeout"),
						Strict:  c.Bool("strict"),
					})
					if summary.StrictFailed {
						return fmt.Errorf("doctor found missing or failing optional checks")
					}
					return nil
				},
			},
		},
	}
	return cliApp.Run(args)
}

type DoctorConfig struct {
	Out     io.Writer
	TikaURL string
	Timeout time.Duration
	Strict  bool
}

type DoctorSummary struct {
	Total        int
	OK           int
	Missing      int
	Failed       int
	Skipped      int
	StrictFailed bool
}

type doctorTool struct {
	Name        string
	Command     string
	VersionArgs []string
	Enables     string
}

func runDoctor(ctx context.Context, cfg DoctorConfig) DoctorSummary {
	out := cfg.Out
	if out == nil {
		out = io.Discard
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 3 * time.Second
	}
	toolsToCheck := []doctorTool{
		{Name: "ExifTool", Command: "exiftool", VersionArgs: []string{"-ver"}, Enables: "--exiftool image/media metadata"},
		{Name: "ffprobe", Command: "ffprobe", VersionArgs: []string{"-version"}, Enables: "--ffprobe audio/video metadata"},
		{Name: "JHOVE", Command: "jhove", VersionArgs: []string{"-v"}, Enables: "--validate preservation validation"},
		{Name: "Tesseract", Command: "tesseract", VersionArgs: []string{"--version"}, Enables: "the ocr command, --local-ocr, --ocr and --ocr-pdf"},
		{Name: "Poppler pdftoppm", Command: "pdftoppm", VersionArgs: []string{"-v"}, Enables: "scanned PDFs in the ocr command, --local-ocr and --ocr-pdf"},
		{Name: "Siegfried", Command: "sf", VersionArgs: []string{"-version"}, Enables: "--siegfried format identification"},
	}

	fmt.Fprintln(out, "Recovername doctor")
	summary := DoctorSummary{Total: len(toolsToCheck)}
	for _, tool := range toolsToCheck {
		result := checkDoctorTool(ctx, cfg.Timeout, tool)
		writeDoctorResult(out, tool.Name, tool.Enables, result)
		switch result.Status {
		case "ok":
			summary.OK++
		case "missing":
			summary.Missing++
		default:
			summary.Failed++
		}
	}

	recognition := doctorResult{Status: "skipped", Detail: "optional and not installed; see recovername vision --setup"}
	if name, err := vision.Installed(""); err == nil {
		recognition = doctorResult{Status: "ok", Detail: name}
	} else if !errors.Is(err, vision.ErrNotInstalled) {
		recognition = doctorResult{Status: "failed", Detail: err.Error()}
	}
	writeDoctorResult(out, "Image recognition", "the vision command and --local-vision", recognition)
	summary.Total++
	switch recognition.Status {
	case "ok":
		summary.OK++
	case "skipped":
		summary.Skipped++
	default:
		summary.Failed++
	}

	describes := doctorResult{Status: "skipped", Detail: "optional and not installed; see recovername escalate --setup"}
	if name, device, err := (vlm.Config{Device: "cpu"}).Probe(ctx); err == nil {
		describes = doctorResult{Status: "ok", Detail: name + ", checked for the " + device}
	} else if !errors.Is(err, vlm.ErrNotInstalled) {
		describes = doctorResult{Status: "failed", Detail: err.Error()}
	}
	writeDoctorResult(out, "Picture descriptions", "analyze with the profiles balanced and deep, and escalate --look", describes)
	summary.Total++
	switch describes.Status {
	case "ok":
		summary.OK++
	case "skipped":
		summary.Skipped++
	default:
		summary.Failed++
	}

	tikaResult := checkDoctorTika(ctx, cfg.Timeout, cfg.TikaURL)
	writeDoctorResult(out, "Apache Tika", "broad document fallback via --tika-url", tikaResult)
	summary.Total++
	switch tikaResult.Status {
	case "ok":
		summary.OK++
	case "skipped":
		summary.Skipped++
	case "missing":
		summary.Missing++
	default:
		summary.Failed++
	}
	summary.StrictFailed = cfg.Strict && (summary.Missing > 0 || summary.Failed > 0)
	fmt.Fprintf(out, "Summary: ok=%d missing=%d failed=%d skipped=%d\n", summary.OK, summary.Missing, summary.Failed, summary.Skipped)
	return summary
}

type doctorResult struct {
	Status  string
	Path    string
	Version string
	Detail  string
}

func checkDoctorTool(ctx context.Context, timeout time.Duration, tool doctorTool) doctorResult {
	path, err := exec.LookPath(tool.Command)
	if err != nil {
		return doctorResult{Status: "missing", Detail: tool.Command + " not found on PATH"}
	}
	result := doctorResult{Status: "ok", Path: path}
	if len(tool.VersionArgs) == 0 {
		return result
	}
	version, err := tools.Run(ctx, timeout, tool.Command, tool.VersionArgs...)
	output := firstVersionLine(version.Stdout, version.Stderr)
	if output != "" {
		result.Version = output
	}
	if err != nil && output == "" {
		result.Detail = "version check failed: " + err.Error()
	}
	return result
}

func checkDoctorTika(ctx context.Context, timeout time.Duration, tikaURL string) doctorResult {
	if strings.TrimSpace(tikaURL) == "" {
		return doctorResult{Status: "skipped", Detail: "set --tika-url or TIKA_URL to check"}
	}
	client, err := tika.WithPolicy(tikaURL, false, timeout)
	if err != nil {
		return doctorResult{Status: "failed", Detail: err.Error()}
	}
	checkCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if err := client.Health(checkCtx); err != nil {
		return doctorResult{Status: "failed", Detail: "Tika unavailable"}
	}
	return doctorResult{Status: "ok", Detail: tikaURL}
}

func writeDoctorResult(out io.Writer, name, enables string, result doctorResult) {
	fmt.Fprintf(out, "- %s: %s", name, result.Status)
	if result.Path != "" {
		fmt.Fprintf(out, " path=%s", result.Path)
	}
	if result.Version != "" {
		fmt.Fprintf(out, " version=%q", result.Version)
	}
	if enables != "" {
		fmt.Fprintf(out, " enables=%q", enables)
	}
	if result.Detail != "" {
		fmt.Fprintf(out, " detail=%q", result.Detail)
	}
	fmt.Fprintln(out)
}

func firstVersionLine(outputs ...[]byte) string {
	for _, output := range outputs {
		for _, line := range strings.Split(string(output), "\n") {
			line = strings.TrimSpace(line)
			if line != "" {
				return line
			}
		}
	}
	return ""
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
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
		if item.Status == "cancelled" || item.Status == "failed" || item.Status == "unsupported" {
			summary.Skipped++
			continue
		}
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
		if err := utils.CheckPath(item.OldPath); err != nil {
			return summary, err
		}
		if _, err := os.Stat(item.OldPath); err != nil {
			return summary, fmt.Errorf("plan item %d source file could not be checked: %s: %w", i, item.OldPath, err)
		}

		destPath, err := applyDestinationPath(p.Root, item.SuggestedPath, cfg.Output)
		if err != nil {
			return summary, fmt.Errorf("plan item %d destination could not be built: %w", i, err)
		}
		if _, err := applyDestinationPath(p.Root, item.OldPath, cfg.Output); err != nil {
			return summary, err
		}
		if hash == "" {
			return summary, fmt.Errorf("missing source hash, regenerate plan")
		}
		if err := utils.CheckDestination(destPath); err != nil {
			return summary, err
		}
		if _, exists := reserved[destPath]; exists {
			return summary, fmt.Errorf("duplicate destination")
		}
		reserved[destPath] = struct{}{}
		if cfg.DryRun {
			if sum, err := utils.Digest(context.Background(), item.OldPath); err != nil || sum != hash {
				return summary, fmt.Errorf("changed or unreadable source")
			}
			summary.Planned++
			log.Printf("[DRY] %s  ->  %s confidence=%s\n", item.OldPath, destPath, item.Confidence)
			continue
		}
		if _, err := utils.Publish(context.Background(), item.OldPath, destPath, hash, false); err != nil {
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
	return reviewWithNames(p, out, false, includeAll)
}
func reviewWithNames(p plan.Plan, out io.Writer, experimental, includeAll bool) error {
	return reviewNames(p, out, previews{m2: experimental}, includeAll)
}

// previews selects optional naming output. Neither changes the plan.
type previews struct {
	m2, unified, fused bool
	goal               naming.Goal
}

func reviewNames(p plan.Plan, out io.Writer, show previews, includeAll bool) error {
	items := reviewItems(p, includeAll)
	fmt.Fprintf(out, "Review entries: %d of %d\n", len(items), len(p.Items))
	for _, item := range items {
		fmt.Fprintf(out, "\n%s\n", item.OldPath)
		fmt.Fprintf(out, "  suggested: %s\n", item.SuggestedPath)
		fmt.Fprintf(out, "  confidence: %s score=%.2f\n", item.Confidence, item.Score)
		if show.m2 {
			naming.Explain(out, naming.Recovery(item.Evidence), 80, false)
		}
		if show.unified {
			naming.ExplainUnified(out, naming.FromRecovery(item.Evidence), 80, false)
		}
		if show.fused {
			seen := naming.See(item.Evidence)
			r := naming.Fuse(seen, naming.FuseOptions{Goal: show.goal, Mentions: vision.Mentions})
			naming.ExplainFused(out, r, naming.Escalate(seen, r))
		}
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

func listImages(ctx context.Context, out io.Writer, roots []string, workers int, timeout time.Duration, asJSON bool) error {
	r, err := imaging.Scan(ctx, roots, imaging.Options{Workers: workers, Timeout: timeout})
	if err != nil {
		return err
	}
	if asJSON {
		enc := json.NewEncoder(out)
		enc.SetIndent("", " ")
		return enc.Encode(r)
	}
	for _, e := range r.Files {
		if e.Analysis.Status == evidence.ImageUnknown {
			continue
		}
		fmt.Fprintf(out, "%q", e.Path)
		if e.ExtensionMismatch {
			fmt.Fprintf(out, " suggest .%s", e.Extension)
		}
		fmt.Fprintln(out)
		imaging.Describe(out, e.Analysis)
	}
	for _, g := range r.Exact {
		fmt.Fprintf(out, "exact duplicates: %q\n", g)
	}
	for _, g := range r.Near {
		fmt.Fprintf(out, "near duplicates: %q\n", g)
	}
	fmt.Fprintf(out, "files=%d status=%v next=%v\n", r.Summary.Files, r.Summary.Status, r.Summary.Next)
	return nil
}

func listReadings(out io.Writer, files []evidence.FileEvidence, asJSON bool) error {
	if asJSON {
		enc := json.NewEncoder(out)
		enc.SetIndent("", " ")
		return enc.Encode(files)
	}
	outcomes := map[evidence.ReadOutcome]int{}
	for _, ev := range files {
		if ev.Reading == nil {
			outcomes["not applicable"]++
			continue
		}
		outcomes[ev.Reading.Outcome]++
		fmt.Fprintf(out, "%q\n", ev.Path)
		ocr.Describe(out, *ev.Reading)
		naming.ExplainUnified(out, naming.FromRecovery(ev), 80, false)
	}
	fmt.Fprintf(out, "files=%d ocr=%v\n", len(files), outcomes)
	return nil
}

func listVisuals(out io.Writer, r app.VisionReport, asJSON bool) error {
	if asJSON {
		enc := json.NewEncoder(out)
		enc.SetIndent("", " ")
		return enc.Encode(r)
	}
	outcomes := map[string]int{}
	for _, ev := range r.Files {
		if ev.Visual == nil {
			outcomes["not a picture"]++
			continue
		}
		result := string(ev.Visual.Outcome)
		if ev.Visual.Grade != "" {
			result = string(ev.Visual.Grade)
		}
		outcomes[result]++
		fmt.Fprintf(out, "%q\n", ev.Path)
		vision.Describe(out, *ev.Visual)
		naming.ExplainUnified(out, naming.FromRecovery(ev), 80, false)
	}
	fmt.Fprintf(out, "files=%d vision=%v device=%s runtime=%s\n", len(r.Files), outcomes, r.Device, r.Runtime)
	if r.Note != "" {
		fmt.Fprintf(out, "note: %s\n", r.Note)
	}
	return nil
}

func listSuggestions(out io.Writer, r app.SuggestReport, asJSON bool) error {
	if asJSON {
		enc := json.NewEncoder(out)
		enc.SetIndent("", " ")
		return enc.Encode(r)
	}
	levels, gaps := map[string]int{}, map[naming.Gap]int{}
	for _, f := range r.Files {
		fmt.Fprintf(out, "%q\n", f.Path)
		naming.ExplainFused(out, f.Name, f.Unresolved)
		levels[f.Name.LevelName]++
		if f.Unresolved != nil {
			gaps[f.Unresolved.Gap]++
		}
	}
	fmt.Fprintf(out, "files=%d goal=%s levels=%v ran=%v unresolved=%v\n", len(r.Files), r.Goal, levels, r.Ran, gaps)
	if r.Note != "" {
		fmt.Fprintf(out, "note: %s\n", r.Note)
	}
	return nil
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
		case arg == "--allow-external":
			cfg.AllowExternal = true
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
		case arg == "--local-ocr":
			if cfg.LocalOCR == nil {
				cfg.LocalOCR = &ocr.Config{Pages: 3, Timeout: time.Minute}
			}
		case strings.HasPrefix(arg, "--ocr-command="):
			if cfg.LocalOCR == nil {
				return fmt.Errorf("--ocr-command requires --local-ocr")
			}
			cfg.LocalOCR.Command = ocr.SplitCommand(strings.TrimPrefix(arg, "--ocr-command="))
		case arg == "--local-vision":
			if cfg.LocalVision == nil {
				cfg.LocalVision = &vision.Config{}
			}
		case strings.HasPrefix(arg, "--vision-dir="), strings.HasPrefix(arg, "--vision-device="):
			if cfg.LocalVision == nil {
				return fmt.Errorf("--vision-dir and --vision-device require --local-vision")
			}
			if dir, ok := strings.CutPrefix(arg, "--vision-dir="); ok {
				cfg.LocalVision.Dir = dir
			} else {
				cfg.LocalVision.Device = strings.TrimPrefix(arg, "--vision-device=")
			}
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

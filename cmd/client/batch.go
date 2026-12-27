package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/ai"
	"github.com/djblackett/bootdev-hackathon/internal/analysis"
	"github.com/djblackett/bootdev-hackathon/internal/config"
	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"github.com/djblackett/bootdev-hackathon/internal/extractors"
	"github.com/djblackett/bootdev-hackathon/internal/privacy"
	"github.com/djblackett/bootdev-hackathon/internal/report"
	"github.com/djblackett/bootdev-hackathon/internal/tika"
	"github.com/djblackett/bootdev-hackathon/internal/tools"
	"github.com/djblackett/bootdev-hackathon/internal/utils"
)

type options struct {
	input, output, strategy, model, reportPath, review, tikaURL string
	debug, dry, move, flatten, quiet, jsonSummary, local        bool
	threshold, minimum                                          float64
	limit, workers                                              int
	timeout                                                     time.Duration
	types                                                       map[string]struct{}
	cfg                                                         config.Config
	tika                                                        *tika.Client
	mode                                                        string
}

type result struct {
	Info        extractors.ExtractedFileInfo
	Unsupported bool
	Failed      bool
}

// Run parsers in a disposable process. The parent owns networking and publication.
type request struct {
	Path  string
	Types map[string]struct{}
}

func parserMain() {
	if len(os.Args) != 2 || os.Args[1] != "--internal-extract" {
		return
	}
	tools.WatchParserMemory()
	in, out := json.NewDecoder(os.Stdin), json.NewEncoder(os.Stdout)
	for {
		var req request
		if in.Decode(&req) != nil {
			os.Exit(0)
		}
		info, err := extractors.Filtered(req.Path, req.Types)
		if out.Encode(result{info, errors.Is(err, extractors.ErrUnsupported), err != nil}) != nil {
			os.Exit(2)
		}
	}
}

var words = regexp.MustCompile("[a-zA-Z]{3,}")
var code = regexp.MustCompile("(?i)^(invoice|po|isbn|ref|order|case|project|contract)[- #:]?[0-9]{3,}$")
var sensitiveEvidence = regexp.MustCompile(`(?i)([/\\]|gps|latitude|longitude|owner|serial|sourcefile|directory|filename|password|api[_ -]?key|token|@)`)

// Select semantic samples only. Never serialize raw metadata or recovery basenames.
func evidenceForAI(info extractors.ExtractedFileInfo, limit int) string {
	if limit < 1 {
		return ""
	}
	if info.DetectedType == "image" {
		if title := info.Metadata["Title"]; title != "" {
			info.TextSamples = []extractors.TextSample{{Source: "image-exif-title", Text: title}}
		}
	}
	for _, sample := range info.TextSamples {
		switch sample.Source {
		case "image-exif-title", "image-exif-description", "image-exif-imagedescription", "image-exif-objectname",
			"first-meaningful-line", "text-summary", "short-text-note", "markdown-heading", "email-subject", "pdf-first-text", "pdf-title", "html-title", "html-og-title", "html-h1", "office-title", "office-heading", "office-subject", "office-first-paragraph", "json-title-field", "yaml-title-field", "epub-title", "tika-title", "tika-subject", "tika-first-text", "xml-title", "csv-headers", "notebook-title", "opendocument-title", "musicxml-work-title", "rtf-heading":
		case "media-tags":
			if sample.Text != info.Metadata["title"] {
				continue
			}
		case "content":
			if info.DetectedType != "text" && info.DetectedType != "markdown" {
				continue
			}
		default:
			continue
		}
		value := strings.TrimSpace(sample.Text)
		if strings.ContainsAny(value, "0123456789") && !code.MatchString(value) {
			if !strings.ContainsAny(value, " \t\n") || strings.HasPrefix(strings.ToLower(value), "img_") {
				continue
			}
		}
		if len(value) > 4096 {
			continue
		}
		if (analysis.RandomEvidence(value) && !code.MatchString(value)) || sensitiveEvidence.MatchString(value) {
			continue
		}
		distinct := map[string]bool{}
		for _, token := range words.FindAllString(strings.ToLower(value), -1) {
			switch token {
			case "compressed", "compression", "exif", "metadata", "extension", "kilobytes", "megabytes", "bitmap", "kilohertz", "encoding", "file", "type", "image", "png", "gif", "jpeg", "jpg", "format", "dimensions", "size", "width", "height", "bytes", "text", "unknown", "recovered", "document", "data", "binary", "the", "and", "for", "name", "untitled", "created", "modified", "date", "time", "length", "video", "audio", "duration", "resolution", "camera", "model", "application", "pdf", "plain", "version", "color", "depth", "bits", "dpi", "pixel", "pixels", "rgb", "rgba", "true", "false":
				continue
			}
			if len(token) < 22 {
				distinct[token] = true
			}
		}
		if len(distinct) < 2 && !code.MatchString(value) {
			continue
		}
		evidence := "detected_type: " + info.DetectedType + "\ntext: " + strings.Join(strings.Fields(value), " ")
		if len(evidence) > limit {
			continue
		}
		return evidence
	}
	return ""
}

func batch(ctx context.Context, o options) error {
	start := time.Now()
	if math.IsNaN(o.threshold) || math.IsNaN(o.minimum) || o.threshold < 0 || o.threshold > 1 || o.minimum < 0 || o.minimum > 1 {
		return errors.New("confidence must be between zero and one")
	}
	if o.workers < 1 || o.workers > 32 || o.timeout <= 0 {
		return errors.New("workers must be 1-32 and parser-timeout positive")
	}
	o.mode = "local-only"
	if o.local {
		o.mode = "local-ollama"
	}
	if o.cfg.External {
		o.mode = "external-enabled"
		if o.cfg.Provider != "" {
			o.mode += " (" + o.cfg.Provider + ")"
		}
	}
	if o.local && o.cfg.External {
		o.mode = "local-ollama + external-enabled"
	}
	if o.tikaURL != "" {
		external, _ := privacy.Endpoint(o.tikaURL, o.cfg.External)
		if external {
			o.mode += " + remote-tika (full upload)"
		} else {
			o.mode += " + loopback-tika"
		}
	}
	if !o.quiet && !o.jsonSummary {
		fmt.Fprintln(os.Stderr, "privacy:", o.mode)
	}
	if o.tikaURL != "" {
		client, err := tika.WithPolicy(o.tikaURL, o.cfg.External, 20*time.Second)
		if err != nil {
			return err
		}
		o.tika = client
	}
	if _, err := os.Lstat(o.input); err != nil {
		return err
	}
	absolute, err := filepath.Abs(o.input)
	if err != nil {
		return err
	}
	o.input = absolute
	if err := utils.CheckPath(o.input); err != nil {
		return err
	}
	reserved := map[string]struct{}{}
	for _, p := range []string{o.reportPath, o.review} {
		if p == "" {
			continue
		}
		if err := utils.CheckDestination(p); err != nil {
			return err
		}
		abs, _ := filepath.Abs(p)
		if _, ok := reserved[abs]; ok {
			return errors.New("duplicate report path")
		}
		reserved[abs] = struct{}{}
	}
	entries := []report.Entry{}
	err = filepath.WalkDir(o.input, func(path string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() {
			return nil
		}
		e := report.Entry{SourcePath: path, Privacy: o.mode, DryRun: o.dry, Status: "cancelled"}
		if err != nil || !d.Type().IsRegular() {
			e.Status = "failed"
			e.Reason = "unreadable or non-regular input"
		}
		if runtime.GOOS == "windows" && !utils.ValidName(filepath.Base(path)) {
			e.Status = "failed"
			e.Reason = "unsafe Windows source name"
		}
		entries = append(entries, e)
		return nil
	})
	if err != nil {
		return err
	}
	var lock sync.Mutex
	jobs := make(chan int)
	var wg sync.WaitGroup
	for range o.workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			worker := tools.Parser{Flag: "--internal-extract"}
			defer worker.Close()
			for i := range jobs {
				e := &entries[i]
				if ctx.Err() != nil || e.Status == "failed" {
					continue
				}
				err := o.process(ctx, &worker, e, &lock, reserved)
				if err != nil {
					e.Status = "failed"
					e.Reason = err.Error()
					if ctx.Err() != nil {
						e.Status = "cancelled"
					}
				}
				if !o.quiet && !o.jsonSummary {
					fmt.Fprintf(os.Stderr, "[%s] %q -> %q\n", e.Status, e.SourcePath, e.DestinationPath)
				}
			}
		}()
	}
	for i := range entries {
		jobs <- i
	}
	close(jobs)
	wg.Wait()
	summary := report.BuildSummary(entries)
	summary.Privacy = o.mode
	summary.Duration = time.Since(start).Milliseconds()
	if err := report.WriteRun(o.reportPath, entries, summary, false); err != nil {
		return err
	}
	if err := writeReviewFromEntries(o.review, entries); err != nil {
		return err
	}
	printRunSummary(summary, o.quiet, o.jsonSummary)
	if err := ctx.Err(); err != nil {
		return err
	}
	if o.debug {
		var issues []error
		for _, e := range entries {
			if e.Status == "failed" {
				issues = append(issues, fmt.Errorf("%q: %s", e.SourcePath, e.Reason))
			}
		}
		return errors.Join(issues...)
	}
	return nil
}

func (o options) process(ctx context.Context, worker *tools.Parser, e *report.Entry, lock *sync.Mutex, reserved map[string]struct{}) error {
	path := e.SourcePath
	ctx = privacy.Audit(ctx, func(service string) {
		for _, s := range e.External {
			if s == service {
				return
			}
		}
		e.External = append(e.External, service)
	})
	sum, err := utils.Digest(ctx, path)
	if err != nil {
		return err
	}
	e.SHA256 = sum
	absolute, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	var r result
	err = worker.Call(ctx, o.timeout, request{absolute, o.types}, &r)
	if err != nil {
		return fmt.Errorf("parser stopped: %w", err)
	}
	e.Observations = r.Info.Observations
	if e.Observations != nil {
		e.Observations.Blocks = nil
		e.Observations.Properties = nil
	}
	if r.Unsupported && (r.Info.Path == "" || o.tika == nil) {
		e.Status = "unsupported"
		e.Reason = "no local extractor"
		if r.Info.Path == "" {
			e.Reason = "excluded by --types"
		}
		return nil
	}
	if r.Failed && (r.Info.Path == "" || o.tika == nil) {
		return errors.New("extraction failed")
	}
	if o.tika != nil {
		if err := utils.CheckPath(absolute); err != nil {
			return err
		}
		if r.Info.Path != absolute {
			return errors.New("unexpected parser path")
		}
	}
	info := extractors.Fallback(ctx, r.Info, o.tika)
	if r.Failed && !evidence.Meaningful(info.RawContent) && len(info.TextSamples) == 0 {
		if r.Unsupported {
			e.Status = "unsupported"
			e.Reason = "no useful fallback evidence"
			return nil
		}
		return errors.New("extraction failed")
	}
	info.Path = path
	s := analysis.GenerateFilename(info)
	e.Method, e.Confidence, e.Evidence, e.Reason, e.Warnings = s.Method, s.Confidence, s.Evidence, s.Reason, info.Warnings
	if o.strategy == "ai-only" || (o.strategy == "auto" && s.Confidence < o.threshold) {
		e.NeedsAI = true
		content := evidenceForAI(info, o.limit)
		switch {
		case content == "":
			e.Prevented = true
			e.Warnings = append(e.Warnings, "insufficient semantic evidence")
		case !o.local && o.cfg.Provider == "":
			e.Warnings = append(e.Warnings, "AI disabled")
		default:
			cfg := o.cfg
			cfg.Context = ctx
			client, err := newAIClient(cfg, o.local, o.model)
			var name string
			if err == nil {
				e.AIService = o.cfg.Provider
				if o.local {
					e.AIService = "ollama"
				}
				name, err = client.SuggestFilenameFromEvidence(content)
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err != nil || !ai.Valid(name) {
				e.AIError = true
				e.Warnings = append(e.Warnings, "AI unavailable or invalid result; retained local suggestion")
			} else {
				s.Filename = name
				e.Method = "ai-fallback"
				if o.strategy == "ai-only" {
					e.Method = "ai-only"
				}
				e.Evidence = []string{"selected-text"}
				e.Confidence = 0.65
				e.Reason = "AI suggestion, uncalibrated"
			}
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	base := utils.Sanitize(s.Filename)
	ext := filepath.Ext(path)
	if info.SuggestedExtension != "" {
		ext = "." + info.SuggestedExtension
	}
	if base == "" || !utils.ValidName(base+ext) {
		return errors.New("invalid filename")
	}
	e.SuggestedName = base + ext
	planned := filepath.Join(filepath.Dir(path), e.SuggestedName)
	if !o.move {
		planned, err = utils.DestinationPath(o.input, path, o.output, base, ext, o.flatten)
		if err != nil {
			return err
		}
	}
	if err = utils.CheckPath(filepath.Dir(planned)); err != nil {
		return err
	}
	planned, err = filepath.Abs(planned)
	if err != nil {
		return err
	}
	lock.Lock()
	e.DestinationPath = utils.UniquePath(planned, reserved)
	lock.Unlock()
	if e.Confidence <= 0.1 {
		e.Status = "unidentified"
	} else {
		e.Status = "planned"
	}
	if e.Status == "unidentified" && (o.minimum == 0 || o.move) && !o.dry {
		e.Skipped = true
		e.SkipReason = "no semantic identification"
		e.ReviewStatus = "pending"
		return nil
	}
	if !o.move && e.Confidence < o.minimum {
		e.Skipped = true
		e.SkipReason = fmt.Sprintf("confidence %.2f below copy threshold %.2f", e.Confidence, o.minimum)
		e.ReviewStatus = "pending"
		if e.Status != "unidentified" {
			e.Status = "skipped"
		}
		return nil
	}
	if o.dry {
		return nil
	}

	_, err = utils.Publish(ctx, path, e.DestinationPath, sum, o.move)
	if err != nil {
		return err
	}
	if o.move {
		e.Status = "renamed"
	} else {
		recordCopy(e)
	}
	return nil
}

func recordCopy(e *report.Entry) {
	e.Status = "copied"
	e.DryRun = false
	e.Skipped = false
	e.Receipt = receipt(e.DestinationPath)
}

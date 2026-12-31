package engine

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/djblackett/bootdev-hackathon/internal/app"
	"github.com/djblackett/bootdev-hackathon/internal/evidence"
)

// PartsRequest asks for the parts that survive in damaged files.
type PartsRequest struct {
	Roots   []string
	Kinds   []string // of app.Kinds; empty means the usual ones
	Every   bool     // also search files that seem healthy
	Workers int
}

// PreviewRecovery finds parts and writes nothing.
func (e *Engine) PreviewRecovery(ctx context.Context, q PartsRequest) (Task[app.Rescue], error) {
	roots, err := selected(q.Roots)
	if err != nil {
		return Task[app.Rescue]{}, err
	}
	s := app.RecoverScan{Kinds: q.Kinds, Every: q.Every, Workers: q.Workers}
	return e.recover(ctx, "preview-recovery", roots, s), nil
}

func (e *Engine) recover(ctx context.Context, kind string, roots []string, s app.RecoverScan) Task[app.Rescue] {
	return start(ctx, e, kind, []string{"search"}, app.StageRecover, func(ctx context.Context, j *Job) (out app.Rescue, err error) {
		s.Tell = j.progress
		err = j.step("search", func() error {
			if out, err = app.Recover(ctx, roots, s); err != nil {
				return err
			}
			return ctx.Err()
		})
		j.warn(out.Incomplete...)
		return out, err
	})
}

// Approval is a person's permission to write certain parts to one new folder.
// It is good for nothing else, and only as long as the sources keep the content
// that the preview showed.
type Approval struct {
	Destination string         `json:"destination"` // absolute; must not exist yet
	Kinds       []string       `json:"kinds"`       // of the preview
	Sources     []app.Approved `json:"sources"`
}

// Approve collects the chosen parts of a preview. Nothing is chosen by default.
func Approve(preview app.Rescue, destination string, choose func(source *app.RescueSource, part *app.Artifact) bool) (Approval, error) {
	a := Approval{Destination: destination, Kinds: preview.Kinds}
	if preview.Output != "" {
		return a, errors.New("this is the result of an export and not a preview")
	}
	for i := range preview.Sources {
		s := &preview.Sources[i]
		x := app.Approved{Path: s.Path, SHA256: s.SHA256}
		for k := range s.Artifacts {
			if p := &s.Artifacts[k]; p.State == app.ArtifactPlanned && choose(s, p) {
				x.Files = append(x.Files, p.File)
			}
		}
		if len(x.Files) > 0 {
			a.Sources = append(a.Sources, x)
		}
	}
	return a, a.valid()
}

func (a Approval) valid() error {
	if !filepath.IsAbs(a.Destination) {
		return SettingError{"destination", "must be the complete path of a new folder"}
	}
	if len(a.Sources) == 0 {
		return SettingError{"parts", "are needed: nothing was approved"}
	}
	return nil
}

// Export writes the approved parts to the approved folder, with a manifest
// that says where each comes from. Roots are the folders that were searched;
// the destination must lie outside them. Sources are read again and compared
// with their checksums before anything is written, nothing is replaced, and a
// cancelled export leaves only complete parts.
func (e *Engine) Export(ctx context.Context, roots []string, a Approval, workers int) (Task[app.Rescue], error) {
	if err := a.valid(); err != nil {
		return Task[app.Rescue]{}, err
	}
	roots, err := selected(roots)
	if err != nil {
		return Task[app.Rescue]{}, err
	}
	return e.recover(ctx, "export", roots, app.RecoverScan{Output: a.Destination, Kinds: a.Kinds, Workers: workers, Approved: slices.Clone(a.Sources)}), nil
}

// ArtifactRow is one part of one damaged file.
type ArtifactRow struct {
	Source string `json:"source"`
	app.Artifact
}

// ArtifactQuery chooses parts of a preview or an export.
type ArtifactQuery struct {
	Source       string               `json:"source,omitempty"` // path of one damaged file
	Text         string               `json:"text,omitempty"`   // in the name of the part or the source
	Kinds        []string             `json:"kinds,omitempty"`
	Completeness []app.Completeness   `json:"completeness,omitempty"`
	Integrity    []evidence.Integrity `json:"integrity,omitempty"`
	Window
}

// Artifacts returns one page of parts, those of one source together.
func Artifacts(r *app.Rescue, q ArtifactQuery) (Page[ArtifactRow], error) {
	text := strings.ToLower(q.Text)
	type at struct {
		s *app.RescueSource
		a *app.Artifact
	}
	var found []at
	for i := range r.Sources {
		s := &r.Sources[i]
		if q.Source != "" && q.Source != s.Path {
			continue
		}
		for k := range s.Artifacts {
			a := &s.Artifacts[k]
			if among(q.Kinds, a.Kind) && among(q.Completeness, a.Completeness) && among(q.Integrity, a.Integrity) &&
				(text == "" || strings.Contains(strings.ToLower(a.File+"\n"+a.Part+"\n"+s.Path), text)) {
				found = append(found, at{s, a})
			}
		}
	}
	slices.SortStableFunc(found, func(x, y at) int { return cmp.Compare(x.s.Path, y.s.Path) })
	return cutTo(found, q.Window, func(x at) ArtifactRow { return ArtifactRow{Source: x.s.Path, Artifact: *x.a} })
}

// Unwritten lists approved parts that an export could not write.
func Unwritten(r *app.Rescue) (out []string) {
	for _, s := range r.Sources {
		if len(s.Artifacts) == 0 {
			out = append(out, fmt.Sprintf("%s: %s", s.Path, s.Why))
		}
		for _, a := range s.Artifacts {
			if a.State == app.ArtifactFailed {
				out = append(out, fmt.Sprintf("%s: %s: %s", s.Path, a.File, a.Why))
			}
		}
	}
	return out
}

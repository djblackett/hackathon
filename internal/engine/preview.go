package engine

import (
	"context"
	"errors"
	"slices"
	"strings"
	"unicode"

	"github.com/djblackett/bootdev-hackathon/internal/app"
	"github.com/djblackett/bootdev-hackathon/internal/preview"
	"github.com/djblackett/bootdev-hackathon/internal/utils"
)

// Kinds of previews. All are made in a separate process from files that the
// catalog knows, and none holds anything that a browser could run: pictures are
// encoded anew, and text is only text.
//
// A page of a PDF is not among them yet. See docs/m8b-proposal.md.
const (
	ShowPicture = "picture"
	ShowText    = "text"
)

const (
	mostExcerpt = 64 << 10
	// digestUpTo is how large a file may be to be compared by content before a
	// preview. Larger ones are compared by size.
	digestUpTo = 256 << 20
)

// Text is the beginning of what can be read in a file. It is untrusted text and
// has to be shown as such, never as HTML.
type Text struct {
	Status  string `json:"status"` // text or none
	Why     string `json:"why,omitempty"`
	Text    string `json:"text,omitempty"`
	Partial bool   `json:"partial"` // there may be more
	Source  bool   `json:"source"`  // the text is code such as HTML, as it is stored
	Format  string `json:"format,omitempty"`
}

// unchanged makes sure that a preview shows the file that was analysed.
func (c *Catalog) unchanged(ctx context.Context, id string) (*FileRow, error) {
	f, err := c.path(id)
	if err != nil {
		return nil, err
	}
	if f.content == "" {
		return nil, errors.New("the file could not be read when it was analysed")
	}
	how := app.VerifyChecksum
	if f.Bytes > digestUpTo {
		how = app.VerifySize
	}
	if why := how.Look(ctx, f.Path, f.Bytes, f.content); why != "" {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New(why)
	}
	return f, nil
}

// Picture shows a picture, or what is left of a damaged one. Side is the
// longest side in pixels, so two pictures for a comparison side by side are
// asked for with the same one.
func (c *Catalog) Picture(ctx context.Context, id string, side int) (preview.Picture, error) {
	f, err := c.unchanged(ctx, id)
	if err != nil {
		return preview.Picture{}, err
	}
	r := preview.NewReader()
	defer r.Close()
	return r.Picture(ctx, f.Path, side)
}

// Text shows the beginning of a document as plain text.
func (c *Catalog) Text(ctx context.Context, id string) (Text, error) {
	f, err := c.unchanged(ctx, id)
	if err != nil {
		return Text{}, err
	}
	ev, err := app.Excerpt(ctx, f.Path, mostExcerpt)
	if err != nil {
		return Text{}, err
	}
	out := Text{Status: ShowText, Format: ev.DetectedMIME, Text: harmless(ev.TextPreview)}
	if strings.TrimSpace(out.Text) == "" {
		return Text{Status: "none", Format: out.Format, Why: "no text can be read without recognition"}, nil
	}
	out.Source = ev.Observations != nil && slices.Contains([]string{"html", "xml", "svg", "json", "source"}, ev.Observations.Format)
	out.Partial = len(ev.TextPreview) >= mostExcerpt || ev.Observations != nil && ev.Observations.Truncated
	return out, nil
}

// harmless keeps line breaks and tabs and drops other characters that show
// nothing or that make text look different from what it is.
func harmless(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return r
		}
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, strings.ToValidUTF8(s, "\uFFFD"))
}

// Surviving looks for parts in one damaged file. It writes nothing.
func (e *Engine) Surviving(ctx context.Context, c *Catalog, id string) (Task[app.Rescue], error) {
	f, err := c.path(id)
	if err != nil {
		return Task[app.Rescue]{}, err
	}
	if err := utils.CheckPath(f.Path); err != nil {
		return Task[app.Rescue]{}, err
	}
	return e.PreviewRecovery(ctx, PartsRequest{Roots: []string{f.Path}, Every: true, Workers: 1})
}

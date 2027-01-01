// Package imaging measures pictures locally and deterministically.
//
// It identifies formats, reads stored metadata, decodes within fixed budgets,
// recovers part of a truncated file and derives a few cautious categories. It
// uses no model and no network. Importing it registers WebP, TIFF and BMP with
// package image, so callers of image.Decode must check the format they get.
package imaging

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"io"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"github.com/djblackett/bootdev-hackathon/internal/imaging/pixel"
	"github.com/djblackett/bootdev-hackathon/internal/source"
)

// Version changes whenever a measurement or rule changes meaning.
const Version = "image-1"

// Limits bound the work done for one picture. They are checked before pixels
// are allocated. The parser process that hosts Analyze adds a hard deadline
// and a memory watchdog, because a decoder cannot be interrupted from Go.
type Limits struct {
	FileBytes   int64 // larger files are identified from a prefix only
	Pixels      int64
	DecodeBytes int64 // estimated decoder memory
	Side        int   // longest side of the measured copy, or 0 to measure nothing
}

var Defaults = Limits{FileBytes: 64 << 20, Pixels: 100_000_000, DecodeBytes: 192 << 20, Side: 1024}

const prefix = 1 << 20

func AnalyzeFile(ctx context.Context, path string, lim Limits) (evidence.ImageAnalysis, error) {
	a, _, err := InspectFile(ctx, path, lim)
	return a, err
}

// InspectFile also returns the decoded picture, or the readable part of a
// damaged one. The picture is nil when nothing could be decoded.
func InspectFile(ctx context.Context, path string, lim Limits) (evidence.ImageAnalysis, image.Image, error) {
	f, err := source.Open(path)
	if err != nil {
		return evidence.ImageAnalysis{}, nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return evidence.ImageAnalysis{}, nil, err
	}
	if !st.Mode().IsRegular() {
		return evidence.ImageAnalysis{}, nil, errors.New("not a regular file")
	}
	if st.Size() <= lim.FileBytes {
		b := make([]byte, st.Size())
		if _, err := io.ReadFull(f, b); err != nil {
			return evidence.ImageAnalysis{}, nil, err
		}
		a, m := inspect(ctx, b, lim)
		return a, m, nil
	}
	head := make([]byte, min(prefix, lim.FileBytes))
	if _, err := io.ReadFull(f, head); err != nil {
		return evidence.ImageAnalysis{}, nil, err
	}
	lim.Pixels = 0
	a := Analyze(ctx, head, lim)
	if a.Status == evidence.ImageLimited {
		a.Problem = "file exceeds the read limit"
	}
	return a, nil, nil
}

// Analyze reports on one picture held in memory. It never fails: problems are
// part of the result.
func Analyze(ctx context.Context, b []byte, lim Limits) evidence.ImageAnalysis {
	a, _ := inspect(ctx, b, lim)
	return a
}

func inspect(ctx context.Context, b []byte, lim Limits) (a evidence.ImageAnalysis, picture image.Image) {
	a = evidence.ImageAnalysis{Version: Version, Format: Sniff(b), Status: evidence.ImageUnknown, Next: "none"}
	if a.Format == "" {
		return a, nil
	}
	d := details{o: &evidence.ImageObserved{}}
	a.Observed = d.o
	defer func() {
		if recover() != nil {
			a.Status, a.Problem = evidence.ImageDamaged, "decoder failed on this input"
			d.o.Pixels = nil
			picture = nil
		}
		a.Embedded = d.fields
		a.Inferred = infer(a)
		a.Next = next(a)
	}()
	d.read(a.Format, b)

	data, format := b, a.Format
	switch a.Format {
	case "webp":
		if still, frames := webpFrame(b); frames > 0 {
			data, d.o.Frames = still, frames
		}
	case "ico":
		data, format, d.o.Width, d.o.Height, d.o.Frames = iconPicture(b)
	case "heif", "avif":
		d.o.Width, d.o.Height = itemSize(b)
	}
	d.o.Frames = max(1, d.o.Frames)
	d.shape()
	cfg, decode, err := prepare(ctx, format, data, lim)
	if cfg.Width > 0 && cfg.Height > 0 {
		d.o.Width, d.o.Height = cfg.Width, cfg.Height
		d.shape()
	}
	if err != nil {
		a.Problem = err.Error()
		switch err {
		case errNoDecoder:
			a.Status = evidence.ImageUnsupported
			if a.Format == "ico" {
				a.Problem = "icon entry is damaged or uncommon"
			}
		case errBudget:
			a.Status = evidence.ImageLimited
		default:
			a.Status = evidence.ImageDamaged
		}
		return a, nil
	}
	m, err := decode(bytes.NewReader(data))
	rows := 0
	a.Status = evidence.ImageDecoded
	if err != nil && ctx.Err() == nil {
		m, rows = salvage(format, data, cfg, decode)
		a.Status, a.Problem = evidence.ImagePartial, "truncated or damaged"
		if m == nil {
			a.Status = evidence.ImageDamaged
		}
	}
	if ctx.Err() != nil {
		a.Status, a.Problem = evidence.ImageDamaged, "cancelled"
		return a, nil
	}
	if m != nil {
		if d.o.Pixels = (&evidence.PixelMeasurements{}); lim.Side > 0 {
			d.o.Pixels = Measure(m, lim.Side)
		}
		d.o.Pixels.RecoveredRows = rows
	}
	return a, m
}

var (
	errNoDecoder = errors.New("no local decoder")
	errHeader    = errors.New("header cannot be read")
	errBudget    = errors.New("picture exceeds the decoding budget")
)

type decoder = func(io.Reader) (image.Image, error)

// prepare reads the header and checks the budget before any pixel is decoded.
func prepare(ctx context.Context, format string, data []byte, lim Limits) (image.Config, decoder, error) {
	c, ok := codecs[format]
	if !ok {
		return image.Config{}, nil, errNoDecoder
	}
	cfg, err := c.config(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return image.Config{}, nil, errHeader
	}
	layout := jpegLayout{}
	if format == "jpeg" {
		layout = segments(data, func(byte, []byte) {})
	}
	area := int64(cfg.Width) * int64(cfg.Height)
	if area > lim.Pixels || float64(area)*bytesPerPixel(format, cfg, layout) > float64(lim.DecodeBytes) {
		return cfg, nil, errBudget
	}
	return cfg, func(r io.Reader) (image.Image, error) {
		// Decoders read while they work, so this also stops a long decode.
		m, err := c.decode(cancellable{ctx, r})
		if err == nil && (m.Bounds().Dx() != cfg.Width || m.Bounds().Dy() != cfg.Height) {
			err = errors.New("size changed after the header")
		}
		return m, err
	}, nil
}

// Decode returns the first frame of an undamaged picture within the budget.
func Decode(b []byte, lim Limits) (image.Image, error) {
	format := Sniff(b)
	switch format {
	case "webp":
		if still, frames := webpFrame(b); frames > 0 {
			b = still
		}
	case "ico":
		b, format, _, _, _ = iconPicture(b)
	}
	_, decode, err := prepare(context.Background(), format, b, lim)
	if err != nil {
		return nil, err
	}
	return decode(bytes.NewReader(b))
}

type cancellable struct {
	ctx context.Context
	r   io.Reader
}

func (c cancellable) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}

// bytesPerPixel estimates decoder memory, including the coefficients that a
// progressive JPEG holds until its last scan.
func bytesPerPixel(format string, cfg image.Config, l jpegLayout) float64 {
	switch format {
	case "jpeg":
		if l.progressive {
			return 5 * l.samples
		}
		return l.samples
	case "gif":
		return 1
	case "webp", "tiff":
		return 8
	}
	r, _, _, _ := cfg.ColorModel.Convert(probe{}).RGBA()
	deep := r&0xff != r>>8
	switch {
	case deep:
		return 8
	case format == "png" && isGray(cfg):
		return 1
	}
	return 4
}

// probe has different high and low bytes, which 8-bit models cannot keep.
type probe struct{}

func (probe) RGBA() (r, g, b, a uint32) { return 0x1234, 0x1234, 0x1234, 0xffff }

func isGray(cfg image.Config) bool {
	r, g, b, _ := cfg.ColorModel.Convert(tint{}).RGBA()
	return r == g && g == b
}

type tint struct{}

func (tint) RGBA() (r, g, b, a uint32) { return 0xffff, 0, 0, 0xffff }

func (d *details) shape() {
	w, h := d.o.Width, d.o.Height
	if d.o.Orientation >= 5 {
		w, h = h, w
	}
	switch {
	case w == 0 || h == 0:
		d.o.Shape = ""
	case w > h:
		d.o.Shape = "landscape"
	case h > w:
		d.o.Shape = "portrait"
	default:
		d.o.Shape = "square"
	}
}

func share(n, total int) float64 {
	if total == 0 {
		return 0
	}
	return float64(n) / float64(total)
}

// Measure reduces a decoded picture and runs every pixel kernel on it.
func Measure(m image.Image, side int) *evidence.PixelMeasurements {
	r := pixel.Reduce(m, side)
	luma := pixel.Luma(r.RGB)
	hist := pixel.Histogram(luma)
	tone := pixel.Tone(hist)
	colours := pixel.Colours(r.RGB)
	edges := pixel.Edges(luma, r.W, r.H)
	tiles := pixel.Text(luma, r.W, r.H)
	light, extreme := 0, 0
	for v, n := range hist {
		if v >= 200 {
			light += int(n)
		}
		if v <= 40 || v >= 215 {
			extreme += int(n)
		}
	}
	p := &evidence.PixelMeasurements{
		Width: r.W, Height: r.H,
		TransparentShare: share(r.Transparent, m.Bounds().Dx()*m.Bounds().Dy()),
		ColourCells:      colours.Occupied(),
		ChromaticShare:   share(colours.Chromatic, colours.Total),
		Brightness:       tone.Mean, Deviation: tone.Deviation, Contrast: int(tone.High) - int(tone.Low),
		LightShare: share(light, len(luma)),
		EdgeShare:  share(edges.Strong, edges.Total),
		FlatShare:  share(edges.Flat, edges.Total),
		Sharpness:  pixel.Sharpness(luma, r.W, r.H),

		TextLikeShare: share(tiles.TextLike, tiles.Tiles),
	}
	for _, s := range pixel.Dominant(colours, 5) {
		p.Colours = append(p.Colours, evidence.ColourShare{Hex: fmt.Sprintf("#%02x%02x%02x", s.RGB[0], s.RGB[1], s.RGB[2]), Share: s.Share})
	}
	p.Blank = tone.Deviation < 2
	p.Grayscale = p.ChromaticShare < .005
	p.Bilevel = p.Grayscale && !p.Blank && share(extreme, len(luma)) >= .95
	// Plain pictures all hash alike, so a hash would invent similarity.
	if tone.Deviation >= 8 && min(r.W, r.H) >= 8 {
		p.PHash = fmt.Sprintf("%016x", pixel.PHash(luma, r.W, r.H))
		p.DHash = fmt.Sprintf("%016x", pixel.DHash(luma, r.W, r.H))
	}
	if tiles.TextLike > 0 {
		b := tiles.Box
		p.TextBox = &[4]float64{share(b[0], r.W), share(b[1], r.H), share(b[2], r.W), share(b[3], r.H)}
	}
	return p
}

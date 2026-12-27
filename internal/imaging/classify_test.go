package imaging

import (
	"testing"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
)

func picture(w, h int, p evidence.PixelMeasurements) evidence.ImageAnalysis {
	if p.Width == 0 {
		p.Width, p.Height = min(w, 1024), min(h, 1024)
	}
	return evidence.ImageAnalysis{Format: "png", Status: evidence.ImageDecoded, Observed: &evidence.ImageObserved{Width: w, Height: h, Pixels: &p}}
}

func category(a evidence.ImageAnalysis) string {
	for _, i := range infer(a) {
		if i.Kind == "category" {
			return i.Label
		}
	}
	return ""
}

var (
	camera = evidence.PixelMeasurements{ColourCells: 400, ChromaticShare: .6, Deviation: 55, LightShare: .1, EdgeShare: .3, FlatShare: .01, TextLikeShare: .1}
	window = evidence.PixelMeasurements{ColourCells: 60, ChromaticShare: .1, Deviation: 45, LightShare: .5, EdgeShare: .1, FlatShare: .85, TextLikeShare: .15}
	paper  = evidence.PixelMeasurements{ColourCells: 14, ChromaticShare: 0, Deviation: 50, LightShare: .85, EdgeShare: .2, FlatShare: .05, TextLikeShare: .5, Grayscale: true}
)

func TestCategories(t *testing.T) {
	clean := paper
	clean.FlatShare = .8
	for _, c := range []struct {
		name string
		a    evidence.ImageAnalysis
		want string
	}{
		{"photograph", picture(1200, 800, camera), "photographic"},
		{"window on a known display size", picture(1920, 1080, window), "screenshot"},
		{"phone screen", picture(1080, 2400, window), "screenshot"},
		{"same content at another size", picture(1500, 900, window), ""},
		{"photograph at a display size", picture(1920, 1080, camera), "photographic"},
		{"noisy page", picture(1240, 1754, paper), "scanned-document"},
		{"clean page", picture(1240, 1754, clean), "document-page"},
		{"text strip that is not a page", picture(1200, 300, paper), ""},
		{"thumbnail", picture(40, 30, camera), ""},
	} {
		if got := category(c.a); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// Properties alone are weak evidence, and stored exposure settings are strong.
func TestCategoriesExplainThemselves(t *testing.T) {
	a := picture(1200, 800, camera)
	weak := infer(a)[0]
	a.Observed.Exposure, a.Observed.CameraModel = true, "Example X100"
	strong := infer(a)[0]
	if len(weak.Basis) == 0 || weak.Producer == "" || strong.Score <= weak.Score || len(strong.Basis) <= len(weak.Basis) {
		t.Fatalf("%+v %+v", weak, strong)
	}
	// An edited or exported file keeps camera data long after it is a photo.
	a.Observed.Pixels.FlatShare, a.Observed.Pixels.ColourCells = .9, 20
	if got := category(a); got != "" {
		t.Errorf("camera data overruled the pixels: %q", got)
	}
}

func TestDamagedPicturesAreNotCategorised(t *testing.T) {
	a := picture(1240, 1754, paper)
	a.Status = evidence.ImagePartial
	if got := category(a); got != "" {
		t.Errorf("%q", got)
	}
}

func TestRouting(t *testing.T) {
	blank := evidence.PixelMeasurements{Blank: true}
	sign := window
	sign.FlatShare = .5
	for name, c := range map[string]struct {
		a    evidence.ImageAnalysis
		want string
	}{
		"scan": {picture(1240, 1754, paper), "ocr"}, "screen": {picture(1920, 1080, window), "ocr"}, "text on a plain ground": {picture(700, 500, sign), "ocr"},
		"icon": {picture(48, 48, sign), "semantic"}, "photograph": {picture(1200, 800, camera), "semantic"}, "blank": {picture(1200, 800, blank), "none"},
	} {
		if got := next(c.a); got != c.want {
			t.Errorf("%s: %s", name, got)
		}
	}
}

func TestTextRegionIsReportedSeparately(t *testing.T) {
	p := window
	p.TextBox = &[4]float64{.1, .2, .5, .6}
	for _, i := range infer(picture(1500, 900, p)) {
		if i.Kind == "region" && i.Label == "text-like" && *i.Region == *p.TextBox {
			return
		}
	}
	t.Fatal("no region")
}

func TestFactsUseOnlyStoredDescriptions(t *testing.T) {
	a := picture(1920, 1080, window)
	a.Inferred = infer(a)
	if got := Facts(a); len(got) != 0 {
		t.Fatalf("properties became facts: %+v", got)
	}
	a.Embedded = []evidence.ImageField{
		{Source: "xmp:title", Text: "Lighthouse at Cape Winter"}, {Source: "exif:ImageDescription", Text: "OLYMPUS DIGITAL CAMERA"}, {Source: "exif:XPTitle", Text: "dav"},
		{Source: "png:Title", Text: "5"}, {Source: "jpeg:comment", Text: "CREATOR: gd-jpeg v1.0 (using IJG JPEG v62), quality = 75"}, {Source: "gif:comment", Text: "A plausible sentence"},
		{Source: "png:Description", Text: "Created with GIMP"},
	}
	got := Facts(a)
	if len(got) != 1 || got[0].Text != "Lighthouse at Cape Winter" || got[0].Origin != evidence.OriginEmbedded || got[0].Role != evidence.RoleTitle {
		t.Fatalf("%+v", got)
	}
	a.Embedded = nil
	a.Observed.CameraMake, a.Observed.CameraModel, a.Observed.Captured = "Canon", "Canon EOS 80D", "2019-03-02T10:00:00"
	if got := Facts(a); len(got) != 1 || got[0].Role != evidence.RoleLabel || got[0].Text != "2019-03-02 Canon EOS 80D" {
		t.Fatalf("%+v", got)
	}
}

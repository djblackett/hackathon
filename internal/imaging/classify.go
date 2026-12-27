package imaging

import (
	"regexp"
	"strings"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
)

const producer = "pixel-rules/" + Version

// Common display sizes, long side first. A window or cropped capture will not
// match, which is accepted: a missed screenshot costs less than a wrong label.
var displays = map[[2]int]bool{
	{1280, 720}: true, {1280, 800}: true, {1280, 1024}: true, {1366, 768}: true, {1440, 900}: true, {1536, 864}: true, {1600, 900}: true, {1680, 1050}: true,
	{1920, 1080}: true, {1920, 1200}: true, {2256, 1504}: true, {2560, 1440}: true, {2560, 1600}: true, {2880, 1800}: true, {3024, 1964}: true, {3440, 1440}: true, {3840, 2160}: true,
	{1334, 750}: true, {1792, 828}: true, {2208, 1242}: true, {2340, 1080}: true, {2400, 1080}: true, {2436, 1125}: true, {2532, 1170}: true, {2556, 1179}: true,
	{2688, 1242}: true, {2778, 1284}: true, {2796, 1290}: true, {3088, 1440}: true, {3120, 1440}: true, {2048, 1536}: true, {2360, 1640}: true, {2388, 1668}: true, {2732, 2048}: true,
}

var captureTool = regexp.MustCompile(`(?i)screenshot|snipping|greenshot|sharex|flameshot|spectacle`)

// infer derives categories from observations. It needs several agreeing signs,
// reports them, and stays silent otherwise. Damaged pictures are skipped.
func infer(a evidence.ImageAnalysis) []evidence.Inference {
	if a.Status != evidence.ImageDecoded || a.Observed == nil || a.Observed.Pixels == nil {
		return nil
	}
	o, p := a.Observed, a.Observed.Pixels
	long, short := max(o.Width, o.Height), min(o.Width, o.Height)
	var out []evidence.Inference
	category := func(label string, score float64, basis ...string) {
		out = append(out, evidence.Inference{Producer: producer, Kind: "category", Label: label, Score: score, Basis: basis})
	}
	capture := captureTool.MatchString(o.Software)
	switch {
	case short < 64 || p.Blank:
	case p.FlatShare < .06 && p.ColourCells >= 150 && p.LightShare < .7:
		// Paintings and realistic renders look the same to these rules.
		if o.Exposure {
			category("photographic", .9, "continuous tone", "many colours", "stored exposure settings")
		} else {
			category("photographic", .6, "continuous tone", "many colours")
		}
	case !o.Exposure && p.FlatShare >= .4 && p.TextLikeShare >= .02 && (capture || displays[[2]int{long, short}]):
		basis := []string{"large flat areas", "text-like texture", "common display size"}
		if capture {
			basis[2] = "written by a capture tool"
		}
		category("screenshot", .7, basis...)
	case short >= 500 && long*100 >= short*125 && long*100 <= short*160 && p.LightShare >= .6 && p.ChromaticShare < .1 && p.TextLikeShare >= .12:
		if p.FlatShare < .3 {
			category("scanned-document", .6, "page proportions", "light ground", "text-like texture", "uneven background")
		} else {
			category("document-page", .6, "page proportions", "light ground", "text-like texture")
		}
	}
	if p.TextBox != nil && p.TextLikeShare >= .02 {
		out = append(out, evidence.Inference{Producer: producer, Kind: "region", Label: "text-like", Score: min(1, p.TextLikeShare), Basis: []string{"two-tone strokes"}, Region: p.TextBox})
	}
	return out
}

// next picks a follow-up by cost. It is a routing hint and never a result.
func next(a evidence.ImageAnalysis) string {
	switch a.Status {
	case evidence.ImageUnsupported:
		return "decoder"
	case evidence.ImageLimited:
		return "inspect"
	case evidence.ImagePartial, evidence.ImageDamaged:
		return "recover"
	case evidence.ImageUnknown:
		return "none"
	}
	p := a.Observed.Pixels
	if p == nil || p.Blank {
		return "none"
	}
	for _, i := range infer(a) {
		if i.Kind == "category" && (i.Label == "screenshot" || strings.HasSuffix(i.Label, "document") || i.Label == "document-page") {
			return "ocr"
		}
	}
	if min(a.Observed.Width, a.Observed.Height) >= 64 && p.TextLikeShare >= .05 && (p.FlatShare >= .3 || p.LightShare >= .6 && p.ChromaticShare < .1) {
		return "ocr"
	}
	return "semantic"
}

package ocr

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"golang.org/x/text/unicode/norm"
)

// trust is the lowest confidence at which a word is used as evidence. On the
// tuning pages, Tesseract words of three or more letters at .8 or above were
// right 98% of the time, and below .6 about half the time.
const trust = .8

// line is a recognised line in raster pixels.
type line struct {
	text           string
	x0, y0, x1, y1 float64
	height         float64 // estimated type size
	confidence     float64 // mean, weighted by length
	words, trusted int
	small          int // recognised articles and the like, which prove nothing
}

// trust is the share of a line's telling words that can be relied on.
func (l line) trust() float64 { return float64(l.trusted) / float64(max(1, l.words-l.small)) }

// trusted reports whether a word can support a name. A real word has at least
// three letters, one of them a vowel, and no stray symbols inside.
func trusted(word string, confidence float64) bool {
	if confidence < trust {
		return false
	}
	letters, vowels := 0, 0
	for _, r := range strings.TrimFunc(word, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		switch {
		case unicode.IsLetter(r):
			letters++
			if !unicode.Is(unicode.Latin, r) || isVowel(r) {
				vowels++
			}
		case r != '\'' && r != '’' && r != '-':
			return false
		}
	}
	return letters >= 3 && vowels > 0
}

func isVowel(r rune) bool {
	base, _ := utf8.DecodeRuneInString(norm.NFD.String(string(unicode.ToLower(r))))
	return strings.ContainsRune("aeiouyœæø", base)
}

// assemble groups tokens into lines in the engine's reading order.
func assemble(tokens []Token) []line {
	var out []line
	for i := 0; i < len(tokens); {
		l := line{x0: tokens[i].X0, y0: tokens[i].Y0, x1: tokens[i].X1, y1: tokens[i].Y1}
		var parts []string
		var heights []float64
		runes, weight := 0.0, 0.0
		n := tokens[i].Line
		for ; i < len(tokens) && tokens[i].Line == n; i++ {
			t := tokens[i]
			for _, w := range strings.Fields(t.Text) {
				parts = append(parts, w)
				l.words++
				if trusted(w, t.Confidence) {
					l.trusted++
				} else if t.Confidence >= trust && (english[strings.ToLower(w)] || french[strings.ToLower(w)]) {
					l.small++
				}
			}
			l.x0, l.y0, l.x1, l.y1 = min(l.x0, t.X0), min(l.y0, t.Y0), max(l.x1, t.X1), max(l.y1, t.Y1)
			if utf8.RuneCountInString(t.Text) >= 2 {
				heights = append(heights, (t.Y1-t.Y0)/extent(t.Text))
			}
			size := float64(utf8.RuneCountInString(t.Text))
			runes += size
			weight += size * t.Confidence
		}
		if len(parts) == 0 {
			continue
		}
		if l.height = (l.y1 - l.y0) / extent(strings.Join(parts, " ")); len(heights) > 0 {
			slices.Sort(heights)
			l.height = heights[len(heights)/2]
		}
		l.text, l.confidence = strings.Join(parts, " "), weight/max(1, runes)
		out = append(out, l)
	}
	return out
}

// extent is the share of the type size that these letters occupy. Without it,
// "progress" would look larger than "roses" in the same font.
func extent(text string) float64 {
	size := .52
	if strings.ContainsFunc(text, func(r rune) bool {
		return unicode.IsUpper(r) || unicode.IsDigit(r) || strings.ContainsRune("bdfhklt", r)
	}) {
		size = .73
	}
	if strings.ContainsAny(text, "gjpqyçQ,;()") {
		size += .2
	}
	return size
}

func count(lines []line) (words, trusted int) {
	for _, l := range lines {
		words += l.words
		trusted += l.trusted
	}
	return words, trusted
}

// bodyHeight is the usual letter height, weighted by words.
func bodyHeight(lines []line) float64 {
	var all []float64
	for _, l := range lines {
		for range l.trusted {
			all = append(all, l.height)
		}
	}
	if len(all) == 0 {
		return 0
	}
	slices.Sort(all)
	return all[len(all)/2]
}

const maxRegions = 400

func regions(lines []line, page int, back affine, out []evidence.TextRegion) []evidence.TextRegion {
	body := bodyHeight(lines)
	for _, l := range lines {
		if len(out) >= maxRegions {
			break
		}
		r := evidence.TextRegion{Page: page, Order: len(out) + 1, Text: evidence.Clip(l.text, 512), Box: back.box(l.x0, l.y0, l.x1, l.y1),
			Confidence: round(l.confidence), Trusted: round(l.trust())}
		if body > 0 {
			r.Prominence = round(l.height / body)
		}
		out = append(out, r)
	}
	return out
}

func round(v float64) float64 { return float64(int(v*100+.5)) / 100 }

// Common words separate English from French and real text from garbage.
var english = set("the of and to in is for with that on are this by be as at from was were or an it not have will has all your you we our no if can may must been their which any please")
var french = set("le la les de des du et en un une est pour que qui dans sur par au aux avec ce cette sont ou il elle nous vous votre notre pas plus ne se son sa ses être été leur si comme")

func set(s string) map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.Fields(s) {
		out[w] = true
	}
	return out
}

func plainWords(text string) []string {
	return strings.FieldsFunc(strings.ToLower(norm.NFC.String(text)), func(r rune) bool { return !unicode.IsLetter(r) })
}

// language needs a few common words before it commits.
func language(text string) string {
	en, fr := 0, 0
	for _, w := range plainWords(text) {
		if english[w] {
			en++
		}
		if french[w] {
			fr++
		}
	}
	switch {
	case en+fr < 4:
		return ""
	case en*4 < fr:
		return "fr"
	case fr*4 < en:
		return "en"
	}
	return "en+fr"
}

// plausible rejects a stored text layer whose characters do not match what the
// page shows: symbols in place of letters, or a shifted alphabet. It judges
// Latin text only and accepts anything too short to judge.
func plausible(text string) bool {
	letters, odd := 0, 0
	for _, r := range text {
		switch {
		case unicode.IsLetter(r):
			letters++
		case r == utf8.RuneError, unicode.IsControl(r) && !unicode.IsSpace(r), unicode.Is(unicode.Co, r), r > 0xa0 && r < 0xc0, unicode.Is(unicode.So, r):
			odd++
		}
	}
	if odd*5 > letters+odd {
		return false
	}
	words, common, silent := 0, 0, 0
	for _, w := range plainWords(text) {
		if english[w] || french[w] {
			common++
		}
		if utf8.RuneCountInString(w) < 3 {
			continue
		}
		if r, _ := utf8.DecodeRuneInString(w); !unicode.Is(unicode.Latin, r) {
			return true
		}
		words++
		if !strings.ContainsFunc(w, isVowel) {
			silent++
		}
	}
	return words < 20 || common*50 >= words || silent*5 < words
}

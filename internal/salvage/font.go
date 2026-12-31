package salvage

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
)

const maxCodes = 70_000 // entries of one letter table

// font turns codes into letters and widths. A code that nothing in the file
// explains has no letter.
type font struct {
	wide    bool // two bytes for each letter
	table   map[int]string
	one     *[256]rune // codes of one byte, 0 if unknown
	unicode bool       // the codes are UTF-16
	letters evidence.Letters
	widths  map[int]float64
	usual   float64 // width of the others
	key     int     // to judge the text of one font together
}

var lostFont = font{letters: evidence.LettersAssumed, one: plainCodes(), usual: 500}

// plainCodes are the codes that almost every encoding of Latin text shares.
// The two quotes differ, so they are left out.
func plainCodes() *[256]rune {
	var t [256]rune
	for c := ' '; c <= '~'; c++ {
		if c != '`' && c != '\'' {
			t[c] = c
		}
	}
	return &t
}

func (d *document) font(v any) *font {
	o := d.object(v)
	if o != nil {
		if f := d.fonts[o]; f != nil {
			return f
		}
	}
	t := d.dictOf(v)
	if t == nil {
		if o == nil {
			f := lostFont // its codes are its own, and so is its key
			if r, ok := v.(ref); ok {
				f.key = -r.num
			}
			return &f
		}
		return &lostFont
	}
	f := d.readFont(t)
	f.key = len(d.fonts) + 1
	if o == nil {
		o = &object{value: v} // a font written into the page itself
	}
	d.fonts[o] = f
	return f
}

var fourteen = regexp.MustCompile(`^(?:[A-Z]{6}\+)?(?:Helvetica|Times|Courier|Arial|TimesNewRoman|CourierNew)\b`)

func (d *document) readFont(t dict) *font {
	f := &font{usual: 500, letters: evidence.LettersStated, widths: map[int]float64{}}
	f.table = d.letterTable(t["ToUnicode"], f)
	encoding := d.get(t["Encoding"])
	if d.get(t["Subtype"]) == name("Type0") {
		f.wide = true
		d.wideWidths(t, f)
		n, _ := encoding.(name)
		f.unicode = f.table == nil && (strings.Contains(string(n), "UCS2") || strings.Contains(string(n), "UTF16"))
		return f
	}
	f.wide = false
	first, _ := integer(d.get(t["FirstChar"]))
	for i, w := range d.listOf(t["Widths"]) {
		if n, ok := d.get(w).(float64); ok && i < 256 {
			f.widths[first+i] = n
		}
	}
	if d.get(t["Subtype"]) == name("Type3") {
		// Widths of these fonts have a scale of their own.
		if m := d.listOf(t["FontMatrix"]); len(m) == 6 {
			if s, ok := d.get(m[0]).(float64); ok {
				for k := range f.widths {
					f.widths[k] *= s * 1000
				}
			}
		}
	}
	base, _ := encoding.(name)
	differences, _ := encoding.(dict)
	if differences != nil {
		base, _ = d.get(differences["BaseEncoding"]).(name)
	}
	family, _ := d.get(t["BaseFont"]).(name)
	flags, _ := integer(d.get(d.dictOf(t["FontDescriptor"])["Flags"]))
	pictorial := strings.Contains(string(family), "Symbol") || strings.Contains(string(family), "Dingbats") || strings.Contains(string(family), "Wingdings")
	switch {
	case base == "WinAnsiEncoding":
		f.one = pageCodes(charmap.Windows1252)
	case base == "MacRomanEncoding":
		f.one = pageCodes(charmap.Macintosh)
	case pictorial || d.get(t["Subtype"]) == name("Type3"):
		f.one = &[256]rune{}
	case base == "StandardEncoding", flags&4 == 0 && (flags&32 != 0 || fourteen.MatchString(string(family)) || differences != nil):
		f.one = standardCodes()
	default:
		// The font numbers its letters itself, and only the font program knows
		// how. The usual codes are tried, and judged by the words they give.
		f.one, f.letters = plainCodes(), evidence.LettersAssumed
	}
	if differences != nil {
		code := 0
		for _, x := range d.listOf(differences["Differences"]) {
			switch x := d.get(x).(type) {
			case float64:
				code = int(max(-1, min(x, 256)))
			case name:
				if code >= 0 && code < 256 {
					f.one[code] = glyph(string(x))
				}
				code++
			}
		}
	}
	if f.table != nil {
		f.letters = evidence.LettersStated
	}
	return f
}

func pageCodes(m *charmap.Charmap) *[256]rune {
	var t [256]rune
	for i := 32; i < 256; i++ {
		if r := m.DecodeByte(byte(i)); r != unicode.ReplacementChar && !unicode.IsControl(r) {
			t[i] = r
		}
	}
	return &t
}

// The upper half of Adobe's standard encoding, by octal code.
const standardUpper = `241¡ 242¢ 243£ 244⁄ 245¥ 246ƒ 247§ 250¤ 251' 252“ 253« 254‹ 255› 256ﬁ 257ﬂ 261– 262† 263‡ 264· 266¶ 267• 270‚ 271„ 272” 273» 274… 275‰ 277¿ 301` + "`" + ` 302´ 303ˆ 304˜ 305¯ 306˘ 307˙ 310¨ 312˚ 313¸ 315˝ 316˛ 317ˇ 320— 341Æ 343ª 350Ł 351Ø 352Œ 353º 361æ 365ı 370ł 371ø 372œ 373ß`

func standardCodes() *[256]rune {
	t := plainCodes()
	t['\''], t['`'] = '’', '‘'
	for w := range strings.FieldsSeq(standardUpper) {
		n, err := strconv.ParseUint(w[:3], 8, 8)
		if err == nil {
			t[n] = []rune(w[3:])[0]
		}
	}
	return t
}

// Names of letters that are not simply the letter.
const glyphNames = `space=20 exclam=21 quotedbl=22 numbersign=23 dollar=24 percent=25 ampersand=26 quotesingle=27 parenleft=28 parenright=29 asterisk=2a plus=2b comma=2c hyphen=2d minus=2212 period=2e slash=2f
 zero=30 one=31 two=32 three=33 four=34 five=35 six=36 seven=37 eight=38 nine=39 colon=3a semicolon=3b less=3c equal=3d greater=3e question=3f at=40 bracketleft=5b backslash=5c bracketright=5d
 asciicircum=5e underscore=5f grave=60 braceleft=7b bar=7c braceright=7d asciitilde=7e exclamdown=a1 cent=a2 sterling=a3 currency=a4 yen=a5 brokenbar=a6 section=a7 dieresis=a8 copyright=a9 ordfeminine=aa
 guillemotleft=ab logicalnot=ac registered=ae macron=af degree=b0 plusminus=b1 acute=b4 mu=b5 paragraph=b6 periodcentered=b7 cedilla=b8 ordmasculine=ba guillemotright=bb onequarter=bc onehalf=bd threequarters=be questiondown=bf
 multiply=d7 divide=f7 germandbls=df ae=e6 AE=c6 oe=153 OE=152 oslash=f8 Oslash=d8 eth=f0 Eth=d0 thorn=fe Thorn=de dotlessi=131 lslash=142 Lslash=141 dcroat=111 Dcroat=110
 quoteleft=2018 quoteright=2019 quotesinglbase=201a quotedblleft=201c quotedblright=201d quotedblbase=201e endash=2013 emdash=2014 bullet=2022 ellipsis=2026 dagger=2020 daggerdbl=2021 perthousand=2030
 guilsinglleft=2039 guilsinglright=203a fraction=2044 trademark=2122 florin=192 Euro=20ac nbspace=a0 nonbreakingspace=a0 sfthyphen=ad softhyphen=ad
 fi=fb01 fl=fb02 ff=fb00 ffi=fb03 ffl=fb04 circumflex=2c6 tilde=2dc caron=2c7 breve=2d8 dotaccent=2d9 ring=2da ogonek=2db hungarumlaut=2dd
 alpha=3b1 beta=3b2 gamma=3b3 delta=3b4 epsilon=3b5 lambda=3bb pi=3c0 sigma=3c3 tau=3c4 phi=3c6 omega=3c9 Delta=394 Omega=3a9 Sigma=3a3 lessequal=2264 greaterequal=2265 notequal=2260 infinity=221e`

var (
	glyphs = func() map[string]rune {
		out := map[string]rune{}
		for pair := range strings.FieldsSeq(glyphNames) {
			n, code, _ := strings.Cut(pair, "=")
			r, err := strconv.ParseUint(code, 16, 32)
			if err != nil {
				panic(pair)
			}
			out[n] = rune(r)
		}
		// Accented letters are named after both parts, such as eacute.
		for accent, mark := range map[string]rune{"grave": 0x300, "acute": 0x301, "circumflex": 0x302, "tilde": 0x303, "dieresis": 0x308, "ring": 0x30a, "caron": 0x30c, "cedilla": 0x327, "ogonek": 0x328, "macron": 0x304, "breve": 0x306, "dotaccent": 0x307, "hungarumlaut": 0x30b, "commaaccent": 0x326} {
			for c := 'A'; c <= 'z'; c++ {
				if r := compose(c, mark); r != 0 && unicode.IsLetter(c) {
					out[string(c)+accent] = r
				}
			}
		}
		return out
	}()
	uniName = regexp.MustCompile(`^(?:uni([0-9A-F]{4})|u([0-9A-F]{4,6}))$`)
)

// glyph gives the letter that a name stands for, or 0. Names such as g17 only
// count the letters of one font and mean nothing outside it.
func glyph(s string) rune {
	s, _, _ = strings.Cut(s, ".")
	if len(s) == 1 && unicode.IsLetter(rune(s[0])) {
		return rune(s[0])
	}
	if m := uniName.FindStringSubmatch(s); m != nil {
		n, err := strconv.ParseUint(m[1]+m[2], 16, 32)
		if err == nil && n <= unicode.MaxRune && unicode.IsPrint(rune(n)) {
			return rune(n)
		}
		return 0
	}
	return glyphs[s]
}

var tableWords = map[word]bool{"begincodespacerange": true, "beginbfchar": true, "beginbfrange": true}

// letterTable reads a ToUnicode table. A table that breaks off still explains
// the codes it reached.
func (d *document) letterTable(v any, f *font) map[int]string {
	o := d.object(v)
	if o == nil || !o.stream {
		return nil
	}
	b, _ := d.data(o)
	out := map[int]string{}
	p := d.parser(b, 0)
	var mode word
	var row []any
	written := 0 // also counts codes that are explained again
	for p.i < len(p.b) && written < maxCodes && d.nodes > 0 {
		v, ok := p.next(0)
		if !ok {
			continue // an odd byte. next has passed over it
		}
		if w, bare := v.(word); bare {
			if tableWords[w] {
				mode = w
			} else if strings.HasPrefix(string(w), "end") {
				mode = ""
			}
			row = nil
			continue
		}
		if mode == "" {
			continue
		}
		row = append(row, v)
		switch {
		case mode == "begincodespacerange" && len(row) == 2:
			row = nil
		case mode == "beginbfchar" && len(row) == 2:
			from, ok1 := row[0].(text)
			to, ok2 := row[1].(text)
			if ok1 && ok2 {
				out[number16(from)] = letters16(to)
				written++
			}
			row = nil
		case mode == "beginbfrange" && len(row) == 3:
			a, ok1 := row[0].(text)
			z, ok2 := row[1].(text)
			lo, hi := number16(a), number16(z)
			if ok1 && ok2 && lo >= 0 && hi-lo < 1<<16 {
				switch to := row[2].(type) {
				case text:
					last := []rune(letters16(to))
					for c := lo; c <= hi && len(last) > 0 && written < maxCodes; c++ {
						written++
						out[c] = string(last)
						last[len(last)-1]++
					}
				case list:
					for i, x := range to {
						written++
						if t, ok := x.(text); ok && lo+i <= hi {
							out[lo+i] = letters16(t)
						}
					}
				}
			}
			row = nil
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func number16(s text) int {
	n := 0
	for i := range min(len(s), 4) {
		n = n<<8 | int(s[i])
	}
	return n
}

func letters16(s text) string {
	if len(s) == 1 {
		return string(rune(s[0]))
	}
	var u []uint16
	for i := 0; i+1 < len(s) && i < 32; i += 2 {
		u = append(u, uint16(s[i])<<8|uint16(s[i+1]))
	}
	out := string(utf16.Decode(u))
	if strings.ContainsFunc(out, func(r rune) bool {
		return r != ' ' && r != '\n' && r != '\t' && r != '\r' && (unicode.IsControl(r) || r == unicode.ReplacementChar || unicode.Is(unicode.Co, r))
	}) {
		return "" // points nowhere, so it explains nothing
	}
	return out
}

func (d *document) wideWidths(t dict, f *font) {
	kids := d.listOf(t["DescendantFonts"])
	if len(kids) == 0 {
		return
	}
	k := d.dictOf(kids[0])
	f.usual = 1000
	if n, ok := d.get(k["DW"]).(float64); ok {
		f.usual = n
	}
	w := d.listOf(k["W"])
	written := 0
	for i := 0; i+1 < len(w) && written < maxCodes; {
		first, _ := integer(d.get(w[i]))
		switch x := d.get(w[i+1]).(type) {
		case list:
			for j, v := range x {
				if n, ok := d.get(v).(float64); ok && written < maxCodes {
					written++
					f.widths[first+j] = n
				}
			}
			i += 2
		case float64:
			if i+2 >= len(w) {
				return
			}
			n, _ := d.get(w[i+2]).(float64)
			for c := first; c <= int(x) && c-first < 1<<16 && written < maxCodes; c++ {
				written++
				f.widths[c] = n
			}
			i += 3
		default:
			return
		}
	}
}

// likelyWidth stands in for a width that the file no longer states, so that
// gaps between words can still be told from gaps between letters.
func likelyWidth(s string) float64 {
	r, _ := utf8.DecodeRuneInString(s)
	switch {
	case strings.ContainsRune("ijl'’‘|", r):
		return 230
	case strings.ContainsRune(" ftrI.,;:!()[]-/", r):
		return 290
	case strings.ContainsRune("mMW%@", r):
		return 860
	case unicode.IsUpper(r), r == 'w':
		return 690
	}
	return 520
}

// read calls do for each letter: its code, what it says and its width. An
// empty string means that nothing explains the code.
func (f *font) read(s text, do func(code int, says string, width float64)) {
	step := 1
	if f.wide {
		step = 2
	}
	for i := 0; i+step <= len(s); i += step {
		code := int(s[i])
		if step == 2 {
			code = code<<8 | int(s[i+1])
		}
		says := f.table[code]
		if says == "" && f.unicode {
			says = letters16(s[i : i+2])
		}
		if says == "" && f.one != nil && code < 256 && f.one[code] != 0 {
			says = string(f.one[code])
		}
		w, ok := f.widths[code]
		if !ok {
			if w = f.usual; !f.wide {
				w = likelyWidth(says)
			}
		}
		do(code, says, w)
	}
}

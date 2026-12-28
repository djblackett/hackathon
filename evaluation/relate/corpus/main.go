// Command corpus writes a folder of files whose relations are known, and the
// truth about them.
//
//	go run ./evaluation/relate/corpus <new folder>
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image/jpeg"
	"log"
	"os"
	"path/filepath"

	"github.com/djblackett/bootdev-hackathon/internal/parts/partstest"
)

// scenes is how often every case occurs, each time with other contents.
const scenes = 25

type relation struct {
	From     string `json:"from"`
	Type     string `json:"type"`
	To       string `json:"to,omitempty"`
	Strength string `json:"strength"`
}

type truth struct {
	Copies    [][]string        `json:"copies"`
	Relations []relation        `json:"relations"`
	Shared    [][]string        `json:"shared"`
	Empty     []string          `json:"empty"`
	Partly    map[string]string `json:"partly"`
	// Beyond are true relations that this version is documented not to find.
	Beyond []relation `json:"beyond"`
	// Traps are pairs that look related and are not.
	Traps [][2]string `json:"traps"`
}

type corpus struct {
	dir      string
	pictures map[string]int // digest to seed
	truth
}

func (c *corpus) put(name string, data []byte) string {
	p := filepath.Join(c.dir, "files", filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile(p, data, 0o600); err != nil {
		log.Fatal(err)
	}
	return name
}

func (c *corpus) is(from, kind, to, strength string) {
	c.Relations = append(c.Relations, relation{from, kind, to, strength})
}

func digest(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }

func (c *corpus) scene(n int) {
	e := partstest.E
	at := func(name string) string { return fmt.Sprintf("%s-%02d", name, n) }
	seed := 100 * (n + 1)
	picture := func(k int) []byte {
		b := partstest.JPEG(seed+k, "", nil)
		if was, ok := c.pictures[digest(b)]; ok && was != seed+k {
			log.Fatalf("pictures %d and %d are the same, so the truth would be wrong", was, seed+k)
		}
		c.pictures[digest(b)] = seed + k
		return b
	}
	text := func(s string) []byte {
		return []byte(fmt.Sprintf("%s in scene %d, long enough to be nobody else's text.\n", s, n))
	}

	// Exact copies: other name, other folder, wrong extension, none.
	p := picture(1)
	c.Copies = append(c.Copies, []string{c.put(at("a/holiday")+".jpg", p), c.put(at("b/recup.1/f")+".doc", p), c.put(at("b/recup.2/f"), p), c.put(at("c/copy of holiday")+".jpg", p)})
	// One name, other contents.
	c.Traps = append(c.Traps, [2]string{c.put(at("a/readme")+".txt", text("the first readme")), c.put(at("b/readme")+".txt", text("the other readme"))})
	// Documents with one title. The pictures in them differ as well.
	c.Traps = append(c.Traps, [2]string{
		c.put(at("d/report")+"-1.docx", partstest.Docx(at("Annual report")+" draft", e("image1.jpeg", picture(2)))),
		c.put(at("d/report")+"-2.docx", partstest.Docx(at("Annual report")+" final", e("image1.jpeg", picture(3))))})

	// One picture in several containers, and recovered on its own.
	logo := picture(4)
	alone := c.put(at("e/logo")+".jpg", logo)
	for _, x := range []struct {
		name string
		data []byte
	}{
		{at("e/minutes") + ".docx", partstest.Docx(at("Minutes"), e("image1.jpeg", logo))},
		{at("e/slides") + ".pptx", partstest.Pptx(at("Slides"), e("image7.jpeg", logo), e("image8.jpeg", logo))},
		{at("e/notes") + ".odt", partstest.Odt(at("Notes"), e("1000.jpg", logo))},
		{at("e/leaflet") + ".pdf", partstest.PDF(at("Leaflet"), [][]byte{picture(5), logo})},
		{at("e/backup") + ".zip", partstest.Zip(e("x/logo.jpg", logo), e("y/again.jpg", logo), e("z.txt", text("z")))},
		{at("e/backup") + ".tar", partstest.Tar(e("logo.jpg", logo))},
		{at("e/backup") + ".tgz", partstest.Gzip(partstest.Tar(e("logo.jpg", logo), e("w.txt", text("w"))))},
	} {
		c.is(c.put(x.name, x.data), "holds", alone, "proven")
	}
	// The same picture encoded again, and only in a document.
	var again bytes.Buffer
	if err := jpeg.Encode(&again, partstest.Picture(seed+4), &jpeg.Options{Quality: 60}); err != nil {
		log.Fatal(err)
	}
	c.Traps = append(c.Traps, [2]string{c.put(at("e/other")+".docx", partstest.Docx(at("Other"), e("image1.jpeg", again.Bytes()))), alone})

	// A part that no file holds on its own.
	stamp := picture(6)
	c.Shared = append(c.Shared, []string{c.put(at("f/one")+".docx", partstest.Docx(at("One"), e("image1.jpeg", stamp))), c.put(at("f/two")+".pdf", partstest.PDF(at("Two"), [][]byte{stamp}))})

	// A spreadsheet in an archive, a file in a gzip, an attachment in a PDF.
	sheet, long, memo := partstest.Xlsx(at("Figures")), text("a compressed text"), text("an attached memo")
	c.is(c.put(at("g/figures")+".zip", partstest.Zip(e("figures.xlsx", sheet))), "holds", c.put(at("g/f0001")+".xlsx", sheet), "proven")
	c.is(c.put(at("g/text")+".gz", partstest.Gzip(long)), "holds", c.put(at("g/f0002"), long), "proven")
	c.is(c.put(at("g/case")+".pdf", partstest.PDF(at("Case"), nil, e("memo.txt", memo))), "holds", c.put(at("g/f0003")+".txt", memo), "proven")

	// One level of nesting is opened, a second one is not.
	inner, deep := text("one level down"), text("two levels down")
	second := partstest.Zip(e("inner.txt", inner), e("third.zip", partstest.Zip(e("deep.txt", deep))))
	outer := c.put(at("h/outer")+".zip", partstest.Zip(e("second.zip", second)))
	c.is(outer, "holds", c.put(at("h/inner")+".txt", inner), "proven")
	c.Beyond = append(c.Beyond, relation{outer, "holds", c.put(at("h/deep")+".txt", deep), "proven"})
	c.Partly[outer] = "partial"

	// A thumbnail that recovery cut out of a photo.
	small := picture(7)
	c.is(c.put(at("i/photo")+".jpg", partstest.JPEG(seed+8, "", small)), "holds", c.put(at("i/t")+".jpg", small), "proven")

	// Sidecars: clear, saved again since, for two files, and for none.
	id := func(k string) string { return at("xmp.did:" + k) }
	xmp := func(k, instance string) []byte { return []byte(partstest.XMP(id(k), instance, "", "", "")) }
	photo := func(k int, name, instance string) []byte {
		return partstest.JPEG(seed+k, partstest.XMP(id(name), instance, "", "", ""), nil)
	}
	c.is(c.put(at("j/side")+".xmp", xmp("one", at("xmp.iid:one"))), "describes", c.put(at("j/f1")+".jpg", photo(10, "one", at("xmp.iid:one"))), "likely")
	c.is(c.put(at("j/old")+".xmp", xmp("two", at("xmp.iid:before"))), "describes", c.put(at("j/f2")+".jpg", photo(11, "two", at("xmp.iid:after"))), "possible")
	forged := [2]string{c.put(at("j/f3")+".jpg", photo(12, "three", "")), c.put(at("j/f4")+".jpg", photo(13, "three", ""))}
	c.Traps = append(c.Traps, forged)
	c.is(c.put(at("j/unclear")+".xmp", xmp("three", "")), "describes", "", "insufficient")
	c.put(at("j/widow")+".xmp", xmp("nobody", ""))
	c.is(c.put(at("j/export")+".jpg", partstest.JPEG(seed+14, partstest.XMP(id("four"), "", id("one"), at("xmp.iid:one"), ""), nil)), "derived-from", at("j/f1")+".jpg", "likely")

	// Checksum lists, one of them with a true name and a false checksum.
	listed, fake := text("a listed file"), text("a file with a false entry")
	c.is(c.put(at("k/sums")+".txt", fmt.Appendf(nil, "%s  original.txt\n%s  lost.txt\n", digest(listed), digest(text("lost")))), "lists", c.put(at("k/f1"), listed), "proven")
	c.Traps = append(c.Traps, [2]string{c.put(at("k/false")+".sha256", fmt.Appendf(nil, "%s  %s.txt\n", digest(text("another")), at("target"))), c.put(at("k/target")+".txt", fake)})

	// References by name: to one file, and to two.
	c.is(c.put(at("l/disc")+".cue", fmt.Appendf(nil, "FILE \"%s.wav\" WAVE\n  TRACK 01 AUDIO\n", at("disc"))), "mentions", c.put(at("l/disc")+".wav", text("sound")), "possible")
	c.is(c.put(at("l/show")+".ass", fmt.Appendf(nil, "[Script Info]\nVideo File: %s.mkv\n", at("show"))), "mentions", c.put(at("l/show")+".mkv", text("film")), "possible")
	c.put(at("m/one/take")+".wav", text("a take"))
	c.put(at("m/two/take")+".wav", text("another take"))
	c.is(c.put(at("m/unclear")+".cue", fmt.Appendf(nil, "FILE \"%s.wav\" WAVE\n  TRACK 01 AUDIO\n", at("take"))), "mentions", "", "insufficient")

	// A cached thumbnail names its source and its size.
	source := picture(20)
	c.is(c.put(at("n/thumb")+".png", partstest.PNGText(seed, "Thumb::URI", "file:///home/x/"+at("source")+".jpg", "Thumb::Size", fmt.Sprint(len(source)))), "preview-of", c.put(at("n/source")+".jpg", source), "likely")

	// Malformed and closed containers, each with a picture that exists here.
	c.Partly[c.put(at("o/cut")+".zip", partstest.Zip(e("logo.jpg", logo), e("x", text("x")))[:700])] = "damaged"
	c.Partly[c.put(at("o/noise")+".zip", append([]byte("PK\x03\x04"), text("no archive")...))] = "damaged"
	c.Partly[c.put(at("o/locked")+".zip", partstest.Locked(e("logo.jpg", logo), e("n", text("n"))))] = "encrypted"
	c.Partly[c.put(at("o/other")+".7z", append([]byte("7z\xbc\xaf\x27\x1c"), text("7z")...))] = "unsupported"

	// Small and empty files.
	tiny := fmt.Appendf(nil, "%d\n", n)
	c.Copies = append(c.Copies, []string{c.put(at("p/a"), tiny), c.put(at("p/b"), tiny)})
	c.Empty = append(c.Empty, c.put(at("p/empty"), nil))
}

func main() {
	if len(os.Args) != 2 {
		log.Fatal("a new folder is needed")
	}
	if err := os.Mkdir(os.Args[1], 0o700); err != nil {
		log.Fatal(err)
	}
	c := &corpus{dir: os.Args[1], pictures: map[string]int{}, truth: truth{Partly: map[string]string{}}}
	for n := range scenes {
		c.scene(n)
	}
	b, err := json.MarshalIndent(c.truth, "", " ")
	if err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(c.dir, "truth.json"), b, 0o600); err != nil {
		log.Fatal(err)
	}
}

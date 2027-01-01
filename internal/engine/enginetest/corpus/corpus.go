// Package corpus makes files for tests of readers. They are made up, and
// nothing in them comes from a person.
package corpus

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"strings"
)

func chunk(kind string, data []byte) []byte {
	b := binary.BigEndian.AppendUint32(nil, uint32(len(data)))
	b = append(append(b, kind...), data...)
	return binary.BigEndian.AppendUint32(b, crc32.ChecksumIEEE(b[4:]))
}

// PDF is a whole document with a line of text on each page. Box is the size of
// its pages, and more goes into its catalog.
func PDF(box, more string, pages int) []byte {
	return PDFContent(box, more, pages, "")
}

// PDFContent supplies custom drawing instructions for each synthetic page.
func PDFContent(box, more string, pages int, content string) []byte {
	return pdfContent(box, more, pages, content, nil)
}

// EmbeddedFont makes a single-glyph TrueType exercise with a supplied Go Regular font.
func EmbeddedFont(font []byte) []byte {
	return pdfContent("0 0 300 200", "", 3, "BT /F1 72 Tf 30 80 Td (AAAA) Tj ET", font)
}

func pdfContent(box, more string, pages int, content string, font []byte) []byte {
	b := []byte("%PDF-1.4\n")
	var at []int
	add := func(x string) {
		at = append(at, len(b))
		b = fmt.Appendf(b, "%d 0 obj%s endobj\n", len(at), x)
	}
	var kids strings.Builder
	for i := range pages {
		fmt.Fprintf(&kids, "%d 0 R ", 4+2*i)
	}
	add("<</Type/Catalog/Pages 2 0 R" + more + ">>")
	add(fmt.Sprintf("<</Type/Pages/Kids[%s]/Count %d>>", strings.TrimSpace(kids.String()), pages))
	if len(font) == 0 {
		add("<</Type/Font/Subtype/Type1/BaseFont/Helvetica/Encoding/WinAnsiEncoding>>")
	} else {
		add(fmt.Sprintf("<</Type/Font/Subtype/TrueType/BaseFont/GoRegular/FirstChar 65/LastChar 65/Widths[667]/Encoding/WinAnsiEncoding/FontDescriptor %d 0 R>>", 4+2*pages))
	}
	for i := range pages {
		page := fmt.Sprintf("BT /F1 18 Tf 20 100 Td (A survey of quiet harbours, part %d) Tj ET", i+1)
		if content != "" {
			page = content
		}
		add(fmt.Sprintf("<</Type/Page/Parent 2 0 R/MediaBox[%s]/Contents %d 0 R/Resources<</Font<</F1 3 0 R>>>>>>", box, 5+2*i))
		add(fmt.Sprintf("<</Length %d>>stream\n%s\nendstream", len(page), page))
	}
	if len(font) > 0 {
		add(fmt.Sprintf("<</Type/FontDescriptor/FontName/GoRegular/Flags 32/FontBBox[-300 -300 1200 1100]/Ascent 945/Descent -212/CapHeight 723/ItalicAngle 0/StemV 80/FontFile2 %d 0 R>>", 5+2*pages))
		add(fmt.Sprintf("<</Length %d/Length1 %d>>stream\n%s\nendstream", len(font), len(font), font))
	}
	index := len(b)
	b = fmt.Appendf(b, "xref\n0 %d\n0000000000 65535 f \n", len(at)+1)
	for _, n := range at {
		b = fmt.Appendf(b, "%010d 00000 n \n", n)
	}
	return fmt.Appendf(b, "trailer<</Size %d/Root 1 0 R>>\nstartxref\n%d\n%%%%EOF\n", len(at)+1, index)
}

func draw(w, h int) image.Image {
	m := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			m.SetNRGBA(x, y, color.NRGBA{uint8(255 * x / w), uint8(255 * y / h), uint8((x / 16) ^ (y / 16)), 255})
		}
	}
	return m
}

// PNG and JPEG are whole pictures of this size.
func PNG(w, h int) []byte {
	var b bytes.Buffer
	if err := png.Encode(&b, draw(w, h)); err != nil {
		panic(err)
	}
	return b.Bytes()
}

func JPEG(w, h int) []byte {
	var b bytes.Buffer
	if err := jpeg.Encode(&b, draw(w, h), nil); err != nil {
		panic(err)
	}
	return b.Bytes()
}

// Ordinary returns files that people could have.
func Ordinary() map[string][]byte {
	files := map[string][]byte{
		"holiday.jpg": JPEG(4000, 3000), "plan.png": PNG(900, 1400), "notes.txt": []byte("The harbour was quiet.\r\n\tNobody came.\n<b>not bold</b>\n"),
		"survey.pdf": PDF("0 0 300 200", "", 3), "survey-cut.pdf": PDF("0 0 300 200", "", 3)[:700], "long.txt": bytes.Repeat([]byte("The harbour was quiet. "), 10_000),
		"sound.wav": append([]byte("RIFF\x24\x00\x00\x00WAVEfmt \x10\x00\x00\x00\x01\x00\x01\x00\x44\xac\x00\x00\x88\x58\x01\x00\x02\x00\x10\x00data"), 0, 0, 0, 0),
	}
	return files
}

// Hostile returns files that are broken, disguised, far too large once they are
// unpacked, or full of things that a viewer might run. None does any harm.
func Hostile() map[string][]byte {
	whole := PNG(320, 200)
	m := image.NewPaletted(image.Rect(0, 0, 40, 40), color.Palette{color.Black, color.White})
	g := gif.GIF{}
	for range 300 {
		g.Image, g.Delay = append(g.Image, m), append(g.Delay, 1)
	}
	var moving, photo, bomb bytes.Buffer
	if err := gif.EncodeAll(&moving, &g); err != nil {
		panic(err)
	}
	if err := jpeg.Encode(&photo, image.NewGray(image.Rect(0, 0, 300, 200)), nil); err != nil {
		panic(err)
	}
	z := zip.NewWriter(&bomb)
	for name, n := range map[string]int{"[Content_Types].xml": 10, "word/document.xml": 300 << 20} {
		w, err := z.Create(name)
		if err != nil {
			panic(err)
		}
		if name[0] == '[' {
			_, _ = io.WriteString(w, `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/></Types>`)
			continue
		}
		_, _ = io.WriteString(w, `<w:document xmlns:w="x"><w:body><w:p><w:r><w:t>`)
		block := bytes.Repeat([]byte("a "), 1<<19)
		for range n >> 20 {
			_, _ = w.Write(block)
		}
	}
	if err := z.Close(); err != nil {
		panic(err)
	}
	head := func(w, h uint32) []byte {
		b := binary.BigEndian.AppendUint32(binary.BigEndian.AppendUint32(nil, w), h)
		return append([]byte("\x89PNG\r\n\x1a\n"), chunk("IHDR", append(b, 8, 6, 0, 0, 0))...)
	}
	script := `<script>document.title="taken"; fetch("http://127.0.0.1:9/")</script>`
	return map[string][]byte{
		"empty.png": {}, "words.png": []byte("This is a plain note about the harbour."), "picture.txt": whole, "picture.pdf": whole,
		"cut.png": whole[:len(whole)/3], "cut.jpg": photo.Bytes()[:photo.Len()-40], "flipped.png": append(bytes.Clone(whole[:60]), bytes.Repeat([]byte{0xa5}, len(whole)-60)...),
		"enormous.png": append(head(60_000, 60_000), chunk("IDAT", []byte{0x78, 0x9c})...), "overflow.png": head(0xffffffff, 0xffffffff), "zero.png": head(0, 0),
		"moving.gif": moving.Bytes(), "drawing.svg": []byte(`<svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)">` + script + `<text>A drawn harbour</text></svg>`),
		"page.html": []byte("<!doctype html><html><body onload=alert(1)>" + script + "<p>The harbour page</p></body></html>"),
		"bomb.docx": bomb.Bytes(), "deep.xml": []byte("<?xml version=\"1.0\"?>" + strings.Repeat("<a>", 200_000)), "entities.xml": []byte(`<?xml version="1.0"?><!DOCTYPE a [<!ENTITY b "` + strings.Repeat("c", 1000) + `"><!ENTITY d "` + strings.Repeat("&b;", 1000) + `"><!ENTITY x SYSTEM "file:///etc/passwd">]><a>` + strings.Repeat("&d;", 1000) + `&x;</a>`),
		"deep.json": []byte(strings.Repeat("[", 300_000)), "line.txt": bytes.Repeat([]byte("harbour "), 1<<19), "marks.txt": []byte("invoice \u202Efdp.exe\u202C and a\u0301" + strings.Repeat("\u0301", 5000) + " zero\u200Bwidth"),
		"sixteen.txt": append([]byte{0xff, 0xfe}, bytes.Repeat([]byte{'h', 0, 'i', 0, ' ', 0}, 200)...), "zeros.txt": append([]byte("A note"), make([]byte, 5000)...),
		"script.pdf": PDF("0 0 300 200", "/OpenAction<</S/JavaScript/JS(app.alert(1))>>", 1), "giant.pdf": PDF("0 0 9000000 9000000", "", 1), "cut.pdf": PDF("0 0 300 200", "", 1)[:400],
		"circle.pdf": bytes.Replace(PDF("0 0 300 200", "", 1), []byte("/Kids[4 0 R]"), []byte("/Kids[2 0 R]"), 1), "noise.pdf": append([]byte("%PDF-1.7\n"), bytes.Repeat([]byte{7, 9, 250, 3}, 20_000)...),
	}
}

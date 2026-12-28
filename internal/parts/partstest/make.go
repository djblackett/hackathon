// Package partstest builds small containers and pictures with known contents,
// for tests and for the evaluation.
package partstest

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"compress/zlib"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"strings"
)

// Entry is a component. The order of entries is kept.
type Entry struct {
	Name string
	Data []byte
}

func must(err error) {
	if err != nil {
		panic(err)
	}
}

func Zip(entries ...Entry) []byte {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for _, e := range entries {
		w, err := z.Create(e.Name)
		must(err)
		_, err = w.Write(e.Data)
		must(err)
	}
	must(z.Close())
	return b.Bytes()
}

// Locked returns a ZIP whose entries claim to be encrypted.
func Locked(entries ...Entry) []byte {
	b := Zip(entries...)
	for _, sign := range []struct {
		magic string
		flags int
	}{{"PK\x03\x04", 6}, {"PK\x01\x02", 8}} {
		for at := 0; ; {
			i := bytes.Index(b[at:], []byte(sign.magic))
			if i < 0 {
				break
			}
			at += i + 4
			b[at-4+sign.flags] |= 1
		}
	}
	return b
}

func Tar(entries ...Entry) []byte {
	var b bytes.Buffer
	w := tar.NewWriter(&b)
	for _, e := range entries {
		must(w.WriteHeader(&tar.Header{Name: e.Name, Mode: 0o600, Size: int64(len(e.Data)), Typeflag: tar.TypeReg}))
		_, err := w.Write(e.Data)
		must(err)
	}
	must(w.Close())
	return b.Bytes()
}

func Gzip(data []byte) []byte {
	var b bytes.Buffer
	w := gzip.NewWriter(&b)
	_, err := w.Write(data)
	must(err)
	must(w.Close())
	return b.Bytes()
}

// Docx, Pptx, Xlsx and Odt hold a line of text and pictures or other files in
// the places where the real programs put them.
func Docx(text string, media ...Entry) []byte {
	return office("word/document.xml", "word/", `<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body><w:p><w:r><w:t>`+text+`</w:t></w:r></w:p></w:body></w:document>`, media)
}

func Pptx(text string, media ...Entry) []byte {
	return office("ppt/presentation.xml", "ppt/", `<p:presentation xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main"><!-- `+text+` --></p:presentation>`, media)
}

func Xlsx(text string, media ...Entry) []byte {
	return office("xl/workbook.xml", "xl/", `<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><!-- `+text+` --></workbook>`, media)
}

func office(main, folder, body string, media []Entry) []byte {
	all := []Entry{{"[Content_Types].xml", []byte(`<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"/>`)}, {main, []byte(body)}, {folder + "theme/theme1.xml", []byte("<theme>the same in every document of this program</theme>")}}
	for _, m := range media {
		where := "media/"
		if strings.HasSuffix(m.Name, "x") { // docx, xlsx, pptx
			where = "embeddings/"
		}
		all = append(all, Entry{folder + where + m.Name, m.Data})
	}
	return Zip(all...)
}

func Odt(text string, media ...Entry) []byte {
	all := []Entry{{"mimetype", []byte("application/vnd.oasis.opendocument.text")}, {"content.xml", []byte("<office>" + text + "</office>")}}
	for _, m := range media {
		all = append(all, Entry{"Pictures/" + m.Name, m.Data})
	}
	return Zip(all...)
}

// PDF holds JPEG pictures as they are, and other files as attachments.
func PDF(text string, pictures [][]byte, attached ...Entry) []byte {
	var b bytes.Buffer
	b.WriteString("%PDF-1.7\n")
	var offsets []int
	object := func(dict string, stream []byte) {
		offsets = append(offsets, b.Len())
		fmt.Fprintf(&b, "%d 0 obj\n%s", len(offsets), dict)
		if stream != nil {
			b.WriteString("\nstream\n")
			b.Write(stream)
			b.WriteString("\nendstream")
		}
		b.WriteString("\nendobj\n")
	}
	page := "BT /F1 24 Tf 72 720 Td (" + text + ") Tj ET"
	object("<< /Type /Catalog /Pages 2 0 R >>", nil)
	object("<< /Type /Pages /Kids [3 0 R] /Count 1 >>", nil)
	object("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Contents 4 0 R /Resources << /Font << /F1 5 0 R >> >> >>", nil)
	object(fmt.Sprintf("<< /Length %d >>", len(page)), []byte(page))
	object("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>", nil)
	for i, p := range pictures {
		length := fmt.Sprint(len(p))
		if i%2 == 1 { // stated in another object
			object(length, nil)
			length = fmt.Sprintf("%d 0 R", len(offsets))
		}
		object(fmt.Sprintf("<< /Type /XObject /Subtype /Image /Width 8 /Height 8 /ColorSpace /DeviceRGB /BitsPerComponent 8 /Filter /DCTDecode /Length %s >>", length), p)
	}
	for _, a := range attached {
		var z bytes.Buffer
		w := zlib.NewWriter(&z)
		_, err := w.Write(a.Data)
		must(err)
		must(w.Close())
		object(fmt.Sprintf("<< /Type /EmbeddedFile /Filter /FlateDecode /Length %d >>", z.Len()), z.Bytes())
	}
	start := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(offsets)+1)
	for _, o := range offsets {
		fmt.Fprintf(&b, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offsets)+1, start)
	return b.Bytes()
}

// Picture is a small image that differs with its seed.
func Picture(seed int) image.Image {
	m := image.NewRGBA(image.Rect(0, 0, 48, 32))
	far := seed / 256 * 29 // the rest repeats after 256 seeds
	for y := range 32 {
		for x := range 48 {
			m.Set(x, y, color.RGBA{uint8(x*5 + seed*37 + far), uint8(y*7 + seed*11), uint8(x*y + seed*3), 255})
		}
	}
	return m
}

func PNG(seed int) []byte {
	var b bytes.Buffer
	must(png.Encode(&b, Picture(seed)))
	return b.Bytes()
}

// PNGText adds tEXt chunks behind the header, given as key and value in turn.
func PNGText(seed int, pairs ...string) []byte {
	b := PNG(seed)
	at := 8 + 8 + 13 + 4
	var extra []byte
	for i := 0; i+1 < len(pairs); i += 2 {
		body := append([]byte("tEXt"), pairs[i]+"\x00"+pairs[i+1]...)
		extra = binary.BigEndian.AppendUint32(extra, uint32(len(body)-4))
		extra = append(extra, body...)
		extra = binary.BigEndian.AppendUint32(extra, crc32.ChecksumIEEE(body))
	}
	return append(append(append([]byte{}, b[:at]...), extra...), b[at:]...)
}

// JPEG is a picture with an optional XMP packet and EXIF thumbnail.
func JPEG(seed int, xmp string, thumbnail []byte) []byte {
	var b bytes.Buffer
	must(jpeg.Encode(&b, Picture(seed), &jpeg.Options{Quality: 80}))
	out := []byte{0xff, 0xd8}
	segment := func(body []byte) {
		out = append(out, 0xff, 0xe1)
		out = binary.BigEndian.AppendUint16(out, uint16(len(body)+2))
		out = append(out, body...)
	}
	if thumbnail != nil {
		le := binary.LittleEndian
		t := []byte("II*\x00")
		t = le.AppendUint32(t, 8)  // first directory
		t = le.AppendUint16(t, 0)  // without entries
		t = le.AppendUint32(t, 14) // second directory
		t = le.AppendUint16(t, 2)
		for _, e := range [][2]uint32{{0x0201, 44}, {0x0202, uint32(len(thumbnail))}} {
			t = le.AppendUint16(t, uint16(e[0]))
			t = le.AppendUint16(t, 4)
			t = le.AppendUint32(t, 1)
			t = le.AppendUint32(t, e[1])
		}
		t = le.AppendUint32(t, 0)
		segment(append([]byte("Exif\x00\x00"), append(t, thumbnail...)...))
	}
	if xmp != "" {
		segment([]byte("http://ns.adobe.com/xap/1.0/\x00" + xmp))
	}
	return append(out, b.Bytes()[2:]...)
}

// XMP is a packet as photo programs write it. Empty values are left out.
func XMP(document, instance, fromDocument, fromInstance, raw string) string {
	var a, inner strings.Builder
	for _, p := range [][2]string{{"xmpMM:DocumentID", document}, {"xmpMM:InstanceID", instance}, {"crs:RawFileName", raw}} {
		if p[1] != "" {
			fmt.Fprintf(&a, " %s=%q", p[0], p[1])
		}
	}
	if fromDocument+fromInstance != "" {
		inner.WriteString(`<xmpMM:DerivedFrom rdf:parseType="Resource">`)
		if fromDocument != "" {
			inner.WriteString("<stRef:documentID>" + fromDocument + "</stRef:documentID>")
		}
		if fromInstance != "" {
			inner.WriteString("<stRef:instanceID>" + fromInstance + "</stRef:instanceID>")
		}
		inner.WriteString("</xmpMM:DerivedFrom>")
	}
	return `<?xpacket begin="" id="W5M0MpCehiHzreSzNTczkc9d"?><x:xmpmeta xmlns:x="adobe:ns:meta/"><rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#">` +
		`<rdf:Description rdf:about="" xmlns:xmpMM="http://ns.adobe.com/xap/1.0/mm/" xmlns:stRef="http://ns.adobe.com/xap/1.0/sType/ResourceRef#" xmlns:crs="http://ns.adobe.com/camera-raw-settings/1.0/"` + a.String() + `>` + inner.String() +
		`</rdf:Description></rdf:RDF></x:xmpmeta><?xpacket end="w"?>`
}

// E makes an Entry.
func E(name string, data []byte) Entry { return Entry{Name: name, Data: data} }

package salvage

import (
	"archive/zip"
	"bytes"
	"compress/flate"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"math/rand/v2"
	"strings"
	"testing"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
)

// box writes entries by hand, so that tests can state wrong things.
type box struct {
	bytes.Buffer
	index bytes.Buffer
	count int
}

type member struct {
	name       string
	data       string
	stored     bool // not compressed
	method     uint16
	late       bool // size and checksum follow the data
	encrypted  bool
	crc, usize *uint32
	csize      *uint32
	noTail     bool   // the late values are missing
	wide       bool   // sizes of 64 bits in an extra field
	raw        []byte // packed data as it is
}

func u32(n uint32) *uint32 { return &n }

func (b *box) add(m member) *box {
	raw := []byte(m.data)
	method := m.method
	if method == 0 && !m.stored {
		method = 8
		var z bytes.Buffer
		w, _ := flate.NewWriter(&z, 9)
		_, _ = w.Write(raw)
		_ = w.Close()
		raw = z.Bytes()
	}
	if m.raw != nil {
		raw = m.raw
	}
	crc, usize, csize := crc32.ChecksumIEEE([]byte(m.data)), uint32(len(m.data)), uint32(len(raw))
	for from, to := range map[*uint32]*uint32{m.crc: &crc, m.usize: &usize, m.csize: &csize} {
		if from != nil {
			*to = *from
		}
	}
	flags := uint16(0x800)
	head := []uint32{crc, csize, usize}
	var extra []byte
	switch {
	case m.late:
		flags, head = flags|8, []uint32{0, 0, 0}
	case m.wide:
		extra = binary.LittleEndian.AppendUint16(nil, 1)
		extra = binary.LittleEndian.AppendUint16(extra, 16)
		extra = binary.LittleEndian.AppendUint64(extra, uint64(usize))
		extra = binary.LittleEndian.AppendUint64(extra, uint64(csize))
		head[1], head[2] = 1<<32-1, 1<<32-1
	}
	if m.encrypted {
		flags |= 1
	}
	at := b.Len()
	fields := func(to *bytes.Buffer, v ...any) {
		for _, x := range v {
			_ = binary.Write(to, binary.LittleEndian, x)
		}
	}
	b.WriteString("PK\x03\x04")
	fields(&b.Buffer, uint16(20), flags, method, uint32(0), head, uint16(len(m.name)), uint16(len(extra)))
	b.WriteString(m.name)
	b.Write(extra)
	b.Write(raw)
	if m.late && !m.noTail {
		b.WriteString("PK\x07\x08")
		fields(&b.Buffer, crc, csize, usize)
	}
	b.index.WriteString("PK\x01\x02")
	fields(&b.index, uint16(20), uint16(20), flags, method, uint32(0), crc, csize, usize, uint16(len(m.name)), uint16(0), uint16(0), uint16(0), uint16(0), uint32(0), uint32(at))
	b.index.WriteString(m.name)
	b.count++
	return b
}

func (b *box) whole() []byte {
	out := bytes.Clone(b.Bytes())
	at := len(out)
	out = append(out, b.index.Bytes()...)
	out = append(out, "PK\x05\x06\x00\x00\x00\x00"...)
	out = binary.LittleEndian.AppendUint16(out, uint16(b.count))
	out = binary.LittleEndian.AppendUint16(out, uint16(b.count))
	out = binary.LittleEndian.AppendUint32(out, uint32(b.index.Len()))
	out = binary.LittleEndian.AppendUint32(out, uint32(at))
	return append(out, 0, 0)
}

func partsByID(r evidence.Recovered) map[string]evidence.RecoveredPart {
	out := map[string]evidence.RecoveredPart{}
	for _, p := range r.Parts {
		out[p.ID] = p
	}
	return out
}

func TestTheTestArchiveIsValid(t *testing.T) {
	b := new(box).add(member{name: "a.txt", data: prose}).add(member{name: "b.txt", data: prose, late: true}).whole()
	z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil || len(z.File) != 2 {
		t.Fatal(err)
	}
}

func TestEntriesWithoutADirectory(t *testing.T) {
	long := strings.Repeat(prose, 50)
	for _, c := range []struct {
		name  string
		m     member
		check evidence.Check
		whole bool
		bytes int
	}{
		{"compressed", member{data: long}, evidence.CheckSum, true, len(long)},
		{"stored", member{data: long, stored: true}, evidence.CheckSum, true, len(long)},
		{"values behind the data", member{data: long, late: true}, evidence.CheckSum, true, len(long)},
		{"stored, values behind the data", member{data: long, late: true, stored: true}, evidence.CheckSum, true, len(long)},
		{"sizes of 64 bits", member{data: long, wide: true}, evidence.CheckSum, true, len(long)},
		{"the late values are missing", member{data: long, late: true, noTail: true}, evidence.CheckNone, false, len(long)},
		{"another checksum", member{data: long, crc: u32(5)}, evidence.CheckFailed, false, len(long)},
		{"another checksum behind the data", member{data: long, crc: u32(5), late: true}, evidence.CheckFailed, false, len(long)},
		{"another size", member{data: long, usize: u32(7)}, evidence.CheckFailed, false, len(long)},
		{"another packed size, but the content agrees", member{data: long, csize: u32(1 << 30)}, evidence.CheckSum, true, len(long)},
		{"stored with a wrong size", member{data: long, stored: true, csize: u32(1 << 30), usize: u32(1 << 30)}, evidence.CheckNone, false, -1},
		{"unknown packing", member{data: long, method: 14}, evidence.CheckNone, false, -1},
		{"encrypted", member{data: long, encrypted: true}, evidence.CheckNone, false, -1},
	} {
		t.Run(c.name, func(t *testing.T) {
			c.m.name = "one.txt"
			b := new(box).add(member{name: "before.txt", data: prose}).add(c.m).add(member{name: "after.txt", data: prose})
			r := salvage(t, b.Bytes())
			got := partsByID(r)
			for _, n := range []string{"before.txt", "after.txt"} {
				if p := got[n]; p.Check != evidence.CheckSum || !p.Whole || p.Bytes != int64(len(prose)) {
					t.Errorf("%s: %+v", n, p)
				}
			}
			p := got["one.txt"]
			if p.Check != c.check || p.Whole != c.whole || c.bytes >= 0 && p.Bytes != int64(c.bytes) {
				t.Errorf("%+v", p)
			}
			if !p.Whole && len(p.Notes) == 0 {
				t.Errorf("nothing says why it is not whole: %+v", p)
			}
			if r.Outcome != evidence.RecoveredSome || r.Format != "zip" || len(r.Lost) == 0 {
				t.Errorf("%+v", r)
			}
		})
	}
}

func TestLastEntryBreaksOff(t *testing.T) {
	var long strings.Builder
	for i := range 4000 {
		fmt.Fprintf(&long, "line %d of the text\n", i*i)
	}
	for _, stored := range []bool{false, true} {
		b := new(box).add(member{name: "a.txt", data: prose}).add(member{name: "b.txt", data: long.String(), stored: stored})
		r := salvage(t, b.Bytes()[:b.Len()-500])
		got := partsByID(r)
		if p := got["b.txt"]; p.Whole || p.Check != evidence.CheckNone || len(p.Notes) == 0 {
			t.Errorf("stored %t: %+v", stored, p)
		}
		if !got["a.txt"].Whole {
			t.Errorf("%+v", got["a.txt"])
		}
	}
}

func TestNestedArchiveIsOneEntry(t *testing.T) {
	inner := new(box).add(member{name: "word/document.xml", data: prose}).whole()
	r := salvage(t, new(box).add(member{name: "inner.docx", data: string(inner), stored: true}).add(member{name: "after.txt", data: prose}).Bytes())
	if r.Format != "zip" || r.Count != 2 {
		t.Errorf("%s with %+v", r.Format, r.Parts)
	}
	// The outer entry breaks off. What stands inside it is not the outer archive's.
	b := new(box).add(member{name: "a.txt", data: prose}).add(member{name: "inner.docx", data: string(inner) + strings.Repeat("x", 500), stored: true})
	r = salvage(t, b.Bytes()[:b.Len()-400])
	p := partsByID(r)["word/document.xml"]
	if r.Format != "zip" || p.ID != "" && !strings.Contains(strings.Join(p.Notes, " "), "inside") {
		t.Errorf("%s with %+v", r.Format, r.Parts)
	}
}

func TestNamesThatOccurTwice(t *testing.T) {
	doc := func(s string) string {
		return `<w:document xmlns:w="w"><w:body><w:p><w:r><w:t>` + s + `</w:t></w:r></w:p></w:body></w:document>`
	}
	b := new(box).add(member{name: "word/document.xml", data: doc("First Version")}).add(member{name: "word/document.xml", data: doc("Second Version")})
	r := salvage(t, b.Bytes())
	if r.Count != 2 || len(r.Text) > 0 {
		t.Errorf("one of two versions was chosen: %+v", r)
	}
	if r.Parts[0].ID == r.Parts[1].ID {
		t.Errorf("two parts have one ID: %+v", r.Parts)
	}
	// What is left of the directory decides.
	full := b.whole()
	at := bytes.LastIndex(full, []byte("PK\x01\x02"))
	first := bytes.Index(full, []byte("PK\x01\x02"))
	r = salvage(t, append(bytes.Clone(full[:first]), full[at:len(full)-22]...))
	if words(r) != "Second Version" || !r.Parts[0].Old || r.Parts[1].Old {
		t.Errorf("%q %+v", words(r), r.Parts)
	}
}

func TestDirectoryNamesWhatIsLost(t *testing.T) {
	b := new(box).add(member{name: "a.txt", data: prose}).add(member{name: "b.txt", data: prose}).whole()
	r := salvage(t, b[40:])
	if r.Count != 1 || !strings.Contains(strings.Join(r.Lost, ";"), "1 entr") || !strings.Contains(strings.Join(r.Lost, ";"), "beginning") {
		t.Errorf("lost %q parts %+v", r.Lost, r.Parts)
	}
}

func TestStoredNamesAreShownAndNeverUsed(t *testing.T) {
	names := []string{"../../etc/passwd", "/etc/passwd", `C:\Windows\x.dll`, "a\x00b", "a\x1b[31mb", strings.Repeat("n", 5000)}
	b := new(box)
	for _, n := range names {
		b.add(member{name: n, data: prose})
	}
	r := salvage(t, b.add(member{name: "good.txt", data: prose}).Bytes())
	for _, p := range r.Parts {
		if strings.ContainsAny(p.ID, "\x00\x1b") || len(p.ID) > 600 {
			t.Errorf("%q", p.ID)
		}
	}
	if !partsByID(r)["good.txt"].Whole {
		t.Error("an odd name hides the entries behind it")
	}
}

const (
	contentTypes = `<Types xmlns="t"><Override PartName="/word/document.xml"/></Types>`
	coreTitle    = `<cp:coreProperties xmlns:cp="c" xmlns:dc="d"><dc:title>Harbour Safety Review</dc:title><dc:creator>Somebody</dc:creator></cp:coreProperties>`
)

func wordText(paragraphs ...string) string {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?><w:document xmlns:w="w"><w:body>`)
	for _, p := range paragraphs {
		style, text, found := strings.Cut(p, "|")
		if !found {
			style, text = "", p
		}
		b.WriteString(`<w:p>`)
		if style != "" {
			b.WriteString(`<w:pPr><w:pStyle w:val="` + style + `"/></w:pPr>`)
		}
		b.WriteString(`<w:r><w:rPr><w:sz w:val="24"/></w:rPr><w:t>` + text + `</w:t></w:r></w:p>`)
	}
	return b.String() + `</w:body></w:document>`
}

func rolesOf(r evidence.Recovered) string {
	var out []string
	for _, t := range r.Text {
		out = append(out, fmt.Sprintf("%s:%d:%s", t.Role, t.Page, t.Text))
	}
	return strings.Join(out, "\n")
}

func TestOfficeParts(t *testing.T) {
	styles := `<w:styles xmlns:w="w"><w:style w:styleId="berschrift1"><w:name w:val="heading 1"/></w:style></w:styles>`
	slide := func(title, body string) string {
		return `<p:sld xmlns:p="p" xmlns:a="a"><p:sp><p:nvSpPr><p:nvPr><p:ph type="ctrTitle"/></p:nvPr></p:nvSpPr><p:txBody><a:p><a:r><a:t>` + title + `</a:t></a:r></a:p></p:txBody></p:sp><p:sp><p:txBody><a:p><a:r><a:t>` + body + `</a:t></a:r></a:p></p:txBody></p:sp></p:sld>`
	}
	odf := func(body string) string {
		return `<office:document-content xmlns:office="o" xmlns:text="t" xmlns:table="b" xmlns:draw="d" xmlns:presentation="p" xmlns:style="s" xmlns:fo="f"><office:automatic-styles><style:style style:name="P1" style:parent-style-name="Title"/></office:automatic-styles><office:body>` + body + `</office:body></office:document-content>`
	}
	for _, c := range []struct {
		name, format, want string
		members            []member
	}{
		{"docx", "docx", "title:0:Harbour Safety Review\nheading:0:Closing the Pier\n:0:Text & more", []member{
			{name: "[Content_Types].xml", data: contentTypes}, {name: "word/document.xml", data: wordText("berschrift1|Closing the Pier", "Text &amp; more"), late: true}, {name: "word/styles.xml", data: styles}, {name: "docProps/core.xml", data: coreTitle}}},
		{"pptx by its stated order", "pptx", "heading:1:Shown First\n:1:Body A\nheading:2:Shown Second\n:2:Body B", []member{
			{name: "ppt/presentation.xml", data: `<p:presentation xmlns:p="p" xmlns:r="r"><p:sldIdLst><p:sldId id="256" r:id="rId8"/><p:sldId id="257" r:id="rId7"/></p:sldIdLst></p:presentation>`},
			{name: "ppt/_rels/presentation.xml.rels", data: `<Relationships><Relationship Id="rId7" Target="slides/slide1.xml"/><Relationship Id="rId8" Target="/ppt/slides/slide2.xml"/></Relationships>`},
			{name: "ppt/slides/slide1.xml", data: slide("Shown Second", "Body B")}, {name: "ppt/slides/slide2.xml", data: slide("Shown First", "Body A")}}},
		{"xlsx", "xlsx", "heading:1:Tide Tables\nheading:2:Notes\nheader:1:Date Height Station", []member{
			{name: "xl/workbook.xml", data: `<workbook xmlns:r="r"><sheets><sheet name="Tide Tables" sheetId="1" r:id="rId1"/><sheet name="Notes" sheetId="2" r:id="rId2"/></sheets></workbook>`},
			{name: "xl/worksheets/sheet1.xml", data: `<worksheet><sheetData><row r="1"><c t="s"><v>0</v></c><c t="s"><v>1</v></c><c t="inlineStr"><is><t>Station</t></is></c></row><row r="2"><c><v>5</v></c></row></sheetData></worksheet>`},
			{name: "xl/sharedStrings.xml", data: `<sst><si><t>Date</t></si><si><r><t>Hei</t></r><r><t>ght</t></r></si></sst>`}}},
		{"odt", "odt", "title:0:Harbour Safety Review\nheading:0:The Old Pier\nheading:0:First Part\n:0:Some words", []member{
			{name: "mimetype", data: "application/vnd.oasis.opendocument.text", stored: true}, {name: "content.xml", data: odf(`<office:text><text:p text:style-name="P1">The Old Pier</text:p><text:h>First<office:annotation><dc:creator>Somebody</dc:creator><text:p>a remark</text:p></office:annotation> Part</text:h><text:p>Some<text:s/>words</text:p></office:text>`)},
			{name: "meta.xml", data: `<office:document-meta xmlns:office="o" xmlns:dc="d"><office:meta><dc:title>Harbour Safety Review</dc:title></office:meta></office:document-meta>`}}},
		{"ods without its type", "ods", "heading:1:Tides\nheader:1:Date Height", []member{
			{name: "content.xml", data: odf(`<office:spreadsheet><table:table table:name="Tides"><table:table-row><table:table-cell><text:p>Date</text:p></table:table-cell><table:table-cell><text:p>Height</text:p></table:table-cell></table:table-row><table:table-row><table:table-cell><text:p>1</text:p></table:table-cell></table:table-row></table:table></office:spreadsheet>`)}}},
		{"odp", "odp", "heading:1:Shown First\n:1:Body", []member{
			{name: "mimetype", data: "application/vnd.oasis.opendocument.presentation", stored: true},
			{name: "content.xml", data: odf(`<office:presentation><draw:page draw:name="page1"><draw:frame presentation:class="title"><draw:text-box><text:p>Shown First</text:p></draw:text-box></draw:frame><draw:frame><draw:text-box><text:p>Body</text:p></draw:text-box></draw:frame></draw:page></office:presentation>`)}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			b := new(box)
			for _, m := range c.members {
				b.add(m)
			}
			r := salvage(t, b.Bytes())
			if r.Format != c.format {
				t.Errorf("format %q", r.Format)
			}
			if got := rolesOf(r); got != c.want {
				t.Errorf("got\n%s\nwant\n%s", got, c.want)
			}
			for _, x := range r.Text {
				if p := partsByID(r)[x.Part]; !p.Whole || p.Check != evidence.CheckSum {
					t.Errorf("text from a part that is not listed as whole: %+v", x)
				}
			}
		})
	}
}

func TestDocumentThatBreaksOffInItsText(t *testing.T) {
	var many []string
	for i := range 3000 {
		many = append(many, fmt.Sprintf("Paragraph %d says %d", i, i*i*7919))
	}
	b := new(box).add(member{name: "word/document.xml", data: wordText(append([]string{"Heading1|Closing the Pier"}, many...)...)})
	r := salvage(t, b.Bytes()[:b.Len()/2])
	if len(r.Text) < 100 || r.Text[0].Text != "Closing the Pier" || r.Text[0].Role != evidence.RoleHeading || !r.Text[0].Cut {
		t.Fatalf("%d lines, %+v", len(r.Text), r.Text[:min(2, len(r.Text))])
	}
	for i, x := range r.Text[1:] {
		if x.Text != many[i] {
			t.Fatalf("line %d is %q", i, x.Text) // an unfinished paragraph must not appear
		}
	}
	if len(r.Limits) == 0 {
		t.Error("nothing says that the text is incomplete")
	}
}

func TestTextThatContradictsItsChecksumIsNotUsed(t *testing.T) {
	r := salvage(t, new(box).add(member{name: "word/document.xml", data: wordText("Heading1|Closing the Pier"), crc: u32(9)}).Bytes())
	if len(r.Text) > 0 {
		t.Errorf("%+v", r.Text)
	}
}

func TestSharedStringsThatBreakOff(t *testing.T) {
	var s strings.Builder
	s.WriteString("<sst>")
	for i := range 20000 {
		fmt.Fprintf(&s, "<si><t>word %d %d</t></si>", i, i*i*31)
	}
	b := new(box).add(member{name: "xl/worksheets/sheet1.xml", data: `<worksheet><sheetData><row r="1"><c t="s"><v>0</v></c><c t="s"><v>19999</v></c><c t="s"><v>1</v></c></row></sheetData></worksheet>`})
	b.add(member{name: "xl/sharedStrings.xml", data: s.String()})
	r := salvage(t, b.Bytes()[:b.Len()-3000])
	if got := rolesOf(r); got != "header:1:word 0 0 word 1 31" {
		t.Errorf("%q", got)
	}
	if !strings.Contains(strings.Join(r.Limits, " "), "cells") {
		t.Errorf("the lost cell is not mentioned: %q", r.Limits)
	}
}

func TestArchiveOfDocumentsIsNoDocument(t *testing.T) {
	inner := new(box).add(member{name: "[Content_Types].xml", data: contentTypes}).add(member{name: "word/document.xml", data: wordText("Heading1|Closing the Pier")}).whole()
	b := new(box).add(member{name: "a.docx", data: string(inner), stored: true}).add(member{name: "b.docx", data: string(inner), stored: true}).Bytes()
	if r := salvage(t, b[45:]); r.Format != "zip" || len(r.Text) > 0 {
		t.Errorf("%s %+v", r.Format, r.Text)
	}
}

func hostileZIPs() map[string][]byte {
	zeros := strings.Repeat("\x00", 200<<20)
	bomb, many := new(box).add(member{name: "a", data: zeros}), new(box)
	for i := range 100_000 {
		many.add(member{name: fmt.Sprint(i), stored: true})
	}
	late := new(box)
	for range 2000 {
		late.add(member{name: "a", data: strings.Repeat("x", 20000), stored: true, late: true, noTail: true})
	}
	marks := strings.Repeat("PK\x07\x08", 1<<20)
	return map[string][]byte{
		"packed zeros":     bomb.Bytes(),
		"packed zeros xml": new(box).add(member{name: "word/document.xml", data: "<a>" + zeros}).Bytes(),
		"many entries":     many.Bytes(),
		"marks only":       bytes.Repeat([]byte("PK\x03\x04"), 1<<20),
		"index marks only": append(new(box).add(member{name: "a", data: "b"}).Bytes(), bytes.Repeat([]byte("PK\x01\x02"), 1<<20)...),
		"open ends":        late.Bytes(),
		"tail marks":       new(box).add(member{name: "a", data: marks, stored: true, late: true, noTail: true}).add(member{name: "b", data: marks, stored: true, late: true, noTail: true}).Bytes(),
		"deep xml":         new(box).add(member{name: "word/document.xml", data: strings.Repeat("<a>", 1<<20)}).Bytes(),
		"open xml":         new(box).add(member{name: "word/document.xml", data: "<w:document " + strings.Repeat("a='b' ", 1<<20)}).Bytes(),
		"large table":      new(box).add(member{name: "xl/worksheets/sheet1.xml", data: `<worksheet><row><c t="s"><v>9999999999</v></c><c t="s"><v>-1</v></c></row></worksheet>`}).add(member{name: "xl/sharedStrings.xml", data: "<sst>" + strings.Repeat("<si><t>a</t></si>", 1<<20)}).Bytes(),
		"extra field":      append([]byte("PK\x03\x04\x14\x00\x00\x00\x08\x00\x00\x00\x00\x00\x00\x00\x00\x00\xff\xff\xff\xff\xff\xff\xff\xff\x01\x00\x14\x00a\x01\x00\x10\x00"), bytes.Repeat([]byte{0xff}, 200)...),
	}
}

func TestHostileZIPsEndSoon(t *testing.T) {
	l := Defaults
	l.Time = 3 * time.Second
	for n, b := range hostileZIPs() {
		t.Run(n, func(t *testing.T) {
			t.Parallel()
			begin := time.Now()
			r := find(t.Context(), b, l)
			if took := time.Since(begin); took > l.Time+2*time.Second {
				t.Errorf("took %s", took)
			}
			sound(t, b, r)
			if len(r.Parts) > l.Listed {
				t.Errorf("%d parts", len(r.Parts))
			}
		})
	}
}

// Unpacking can run on over a damaged part and into the entries behind it.
func TestDamagedEntryHidesNoOther(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 9))
	var long strings.Builder
	for range 9000 {
		fmt.Fprintf(&long, "%d ", r.IntN(1000))
	}
	for _, late := range []bool{false, true} {
		b := new(box).add(member{name: "bad.txt", data: long.String(), late: late})
		end := b.Len()
		b.add(member{name: "one.txt", data: prose, late: late}).add(member{name: "two.txt", data: prose + prose, late: late})
		for at := 100; at < end-700; at += 131 {
			d := bytes.Clone(b.Bytes())
			clear(d[at : at+600])
			got := partsByID(salvage(t, d))
			if got["bad.txt"].Whole || !got["one.txt"].Whole || !got["two.txt"].Whole {
				t.Fatalf("late %t, damaged at %d: %+v", late, at, got)
			}
		}
	}
}

// The first entry holds a block that claims to be longer than the entry is.
func TestEntryThatSwallowsTheNext(t *testing.T) {
	for _, late := range []bool{false, true} {
		next := new(box).add(member{name: "one.txt", data: prose, late: late})
		n := uint16(10 + next.Len())
		if late {
			n += 16
		}
		raw := append([]byte{1, byte(n), byte(n >> 8), ^byte(n), ^byte(n >> 8)}, "0123456789"...)
		b := new(box).add(member{name: "bad.txt", data: "0123456789", raw: raw, late: late}).add(member{name: "one.txt", data: prose, late: late}).add(member{name: "two.txt", data: prose, late: late})
		got := partsByID(salvage(t, b.Bytes()))
		if got["bad.txt"].Whole || !got["one.txt"].Whole || !got["two.txt"].Whole {
			t.Errorf("late %t: %+v", late, got)
		}
	}
}

func TestCompleteArchiveIsNotDamaged(t *testing.T) {
	r := salvage(t, new(box).add(member{name: "word/document.xml", data: wordText("Heading1|Closing the Pier")}).whole())
	if r.Outcome != evidence.RecoveredNone || len(r.Text)+len(r.Parts) > 0 {
		t.Errorf("%+v", r)
	}
}

func TestFoldersAreNoParts(t *testing.T) {
	r := salvage(t, new(box).add(member{name: "a/", stored: true}).add(member{name: "a/b.txt", data: prose}).Bytes())
	if r.Count != 1 || r.Parts[0].ID != "a/b.txt" {
		t.Errorf("%+v", r.Parts)
	}
}

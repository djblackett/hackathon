package doctext

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/djblackett/bootdev-hackathon/internal/parts/partstest"
	"github.com/djblackett/bootdev-hackathon/internal/relate"
	"github.com/djblackett/bootdev-hackathon/internal/textprint"
)

func readStored(t *testing.T, data []byte) textprint.Document {
	t.Helper()
	p := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(p, data, 0o600); err != nil {
		t.Fatal(err)
	}
	l := Defaults
	l.Stored = true
	return Read(t.Context(), p, l)
}

func TestWordKeepsRevisionTimeAndSessions(t *testing.T) {
	d := readStored(t, docx("<w:p><w:r><w:t>Some text</w:t></w:r></w:p>",
		partstest.E("docProps/core.xml", []byte(`<cp:coreProperties xmlns:cp="c" xmlns:dcterms="d"><cp:revision>7</cp:revision><dcterms:modified>2024-03-05T10:00:00Z</dcterms:modified></cp:coreProperties>`)),
		partstest.E("word/settings.xml", []byte(`<w:settings `+ns+`><w:rsids><w:rsidRoot w:val="00A1"/><w:rsid w:val="00A1"/><w:rsid w:val="00B2"/></w:rsids></w:settings>`))))
	if s := d.Stored; s.Edits != 7 || s.Saved != 1709632800 || !slices.Equal(s.Marks, []string{"00A1", "00B2"}) || d.Outcome != relate.Whole {
		t.Errorf("%s %+v", d.Outcome, s)
	}
	// Without the wish nothing is read, and a broken entry costs nothing.
	if s := read(t, docx("<w:p/>", partstest.E("docProps/core.xml", []byte("<a><revision>7</revision></a>")))).Stored; s.Edits != 0 {
		t.Errorf("%+v", s)
	}
	if d := readStored(t, docx("<w:p><w:r><w:t>Some text</w:t></w:r></w:p>", partstest.E("docProps/core.xml", []byte("<a><revision>x</")))); d.Outcome != relate.Whole || d.Stored.Edits != 0 {
		t.Errorf("%s %+v", d.Outcome, d.Stored)
	}
}

func TestOpenDocumentKeepsRevisionAndTime(t *testing.T) {
	d := readStored(t, partstest.Zip(partstest.E("mimetype", []byte("application/vnd.oasis.opendocument.text")),
		partstest.E("content.xml", []byte(`<office:document-content `+ns+`><office:body><office:text><text:p>Words</text:p></office:text></office:body></office:document-content>`)),
		partstest.E("meta.xml", []byte(`<office:document-meta `+ns+` xmlns:meta="m" xmlns:dc="dc"><office:meta><dc:date>2024-03-05T10:00:00.5</dc:date><meta:editing-cycles>4</meta:editing-cycles></office:meta></office:document-meta>`))))
	if d.Format != "odt" || d.Stored.Edits != 4 || d.Stored.Saved != 1709632800 {
		t.Errorf("%s %s %+v", d.Format, d.Outcome, d.Stored)
	}
}

func TestPDFKeepsItsEarlierStates(t *testing.T) {
	first, err := os.ReadFile("testdata/survey.pdf")
	if err != nil {
		t.Fatal(err)
	}
	i := strings.LastIndex(string(first), "startxref")
	xref := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(string(first[i+len("startxref"):])), "%%EOF"))
	later := append(slices.Clone(first), []byte("xref\n0 0\ntrailer\n<< /Size 1 /Prev "+xref+" >>\n<x:xmpmeta><rdf:Description xmpMM:InstanceID=\"xmp.iid:0002-aaaa\"/><stEvt:instanceID>xmp.iid:0001-aaaa</stEvt:instanceID></x:xmpmeta>\nstartxref\n"+xref+"\n%%EOF\n")...)
	sum := sha256.Sum256(first)
	s := readStored(t, later).Stored
	if !slices.Contains(s.Earlier, hex.EncodeToString(sum[:])) || !slices.Equal(s.Marks, []string{"xmp.iid:0001-aaaa", "xmp.iid:0002-aaaa"}) {
		t.Errorf("%+v", s)
	}
	whole := sha256.Sum256(later)
	if slices.Contains(s.Earlier, hex.EncodeToString(whole[:])) {
		t.Error("the file is called an earlier state of itself")
	}
}

func TestWholePagesAreKeptOnRequest(t *testing.T) {
	text := []byte("Title of all\nfirst page\n1\fTitle of all\nsecond page\n2\fTitle of all\nthird page\n3")
	d := readStored(t, text)
	if len(d.PageTexts) != 3 || !strings.Contains(d.PageTexts[1], "Title of all") || !strings.Contains(d.PageTexts[1], "second page") {
		t.Errorf("%q", d.PageTexts)
	}
	if d := read(t, text); d.PageTexts != nil {
		t.Errorf("%q", d.PageTexts)
	}
}

func TestTheReaderHandsOutFactsOnlyOnRequest(t *testing.T) {
	p := filepath.Join(t.TempDir(), "file.txt")
	if err := os.WriteFile(p, []byte("Harbour Tools Ltd\nInvoice\nInvoice number: INV-2024-0117\n"+strings.Repeat("words of the text go on and on. ", 9)), 0o600); err != nil {
		t.Fatal(err)
	}
	r := NewReader()
	defer r.Close()
	text, facts, err := r.Read(t.Context(), p, Defaults, key, []byte(strings.Repeat("k", 32)))
	if err != nil || text.Words == 0 || facts == nil || len(facts.IDs) != 1 || facts.Kind != "invoice" {
		t.Errorf("%v %+v %+v", err, text, facts)
	}
	alone, err := r.Sign(t.Context(), p, Defaults, key)
	if err != nil || alone.Same != text.Same {
		t.Errorf("%v %+v", err, alone)
	}
	if _, facts, _ := r.Read(t.Context(), p, Defaults, key, nil); facts != nil {
		t.Errorf("%+v", facts)
	}
}

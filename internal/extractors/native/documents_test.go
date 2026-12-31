package native

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
)

type part struct{ name, text string }

func container(t *testing.T, parts ...part) []byte {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for _, p := range parts {
		w, err := z.Create(p.name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(p.text)); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func read(t *testing.T, b []byte) evidence.FileEvidence {
	t.Helper()
	path := filepath.Join(t.TempDir(), "f0001") // recovered files have no useful suffix
	if err := os.WriteFile(path, b, 0600); err != nil {
		t.Fatal(err)
	}
	p, err := Extractor{}.Extract(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	return p.Evidence
}

func openDocument(t *testing.T, kind, title, body string) []byte {
	return container(t,
		part{"mimetype", "application/vnd.oasis.opendocument." + kind},
		part{"meta.xml", `<office:document-meta xmlns:office="o" xmlns:dc="d"><office:meta><dc:title>` + title + `</dc:title></office:meta></office:document-meta>`},
		part{"content.xml", `<office:document-content xmlns:office="o" xmlns:text="t" xmlns:table="b" xmlns:draw="w" xmlns:presentation="p"><office:body>` + body + `</office:body></office:document-content>`})
}

func says(ev evidence.FileEvidence, role evidence.Role, text string) bool {
	return slices.ContainsFunc(ev.Facts, func(f evidence.Fact) bool {
		return f.Role == role && f.Text == text && f.Origin == evidence.OriginExtracted && !f.Partial
	})
}

func TestOpenDocumentFilesAreRead(t *testing.T) {
	for _, tc := range []struct {
		name, kind, body, mime string
		role                   evidence.Role
		want                   string
	}{
		{"text", "text", `<office:text><text:p>Draft of May</text:p><text:h>River <text:span>Water</text:span> Survey</text:h><text:p>We sampled nine sites.</text:p></office:text>`, "application/vnd.oasis.opendocument.text", evidence.RoleHeading, "River Water Survey"},
		{"sheet name", "spreadsheet", `<office:spreadsheet><table:table table:name="Harbour depths"><table:table-row><table:table-cell><text:p>Station</text:p></table:table-cell><table:table-cell><text:p>Depth</text:p></table:table-cell></table:table-row></table:table></office:spreadsheet>`, "application/vnd.oasis.opendocument.spreadsheet", evidence.RoleHeading, "Harbour depths"},
		{"columns", "spreadsheet", `<office:spreadsheet><table:table table:name="Sheet1"><table:table-row><table:table-cell><text:p>Station</text:p></table:table-cell><table:table-cell><text:p>Depth</text:p></table:table-cell></table:table-row></table:table></office:spreadsheet>`, "application/vnd.oasis.opendocument.spreadsheet", evidence.RoleHeader, "Station Depth"},
		{"slides", "presentation", `<office:presentation><draw:page><draw:frame><text:p>Spring meeting</text:p></draw:frame><draw:frame presentation:class="title"><text:p>Open Harbour Data</text:p></draw:frame></draw:page></office:presentation>`, "application/vnd.oasis.opendocument.presentation", evidence.RoleHeading, "Open Harbour Data"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ev := read(t, openDocument(t, tc.kind, "Stored Title", tc.body))
			if ev.DetectedMIME != tc.mime || len(ev.Errors) > 0 || ev.Observations.Status != "text" {
				t.Fatalf("%s %+v %v", ev.DetectedMIME, ev.Observations, ev.Errors)
			}
			if ev.Metadata["title"] != "Stored Title" {
				t.Errorf("metadata %v", ev.Metadata)
			}
			if !says(ev, tc.role, tc.want) {
				t.Errorf("no %s %q in %+v", tc.role, tc.want, ev.Facts)
			}
			if !strings.Contains(ev.TextPreview, tc.want) {
				t.Errorf("preview %q", ev.TextPreview)
			}
		})
	}
}

func TestEncryptedOpenDocumentIsNotDamaged(t *testing.T) {
	ev := read(t, container(t, part{"mimetype", "application/vnd.oasis.opendocument.text"},
		part{"META-INF/manifest.xml", `<manifest:manifest xmlns:manifest="m"><manifest:file-entry><manifest:encryption-data/></manifest:file-entry></manifest:manifest>`},
		part{"content.xml", "\x01\x02\x03"}))
	if ev.Observations.Status != "unsupported" || len(ev.Errors) > 0 || len(ev.Facts) > 0 {
		t.Fatalf("%+v %v %v", ev.Observations, ev.Errors, ev.Facts)
	}
}

// workbook has more cells than the reader takes in.
func workbook(t *testing.T, rows int) []byte {
	var cells, texts strings.Builder
	for i := range rows {
		fmt.Fprintf(&cells, `<row r="%d"><c t="s"><v>%d</v></c><c t="s"><v>%d</v></c></row>`, i+1, 2*i, 2*i+1)
		fmt.Fprintf(&texts, `<si><t>%s</t></si><si><t>%s</t></si>`, map[bool]string{true: "Vessel", false: fmt.Sprintf("name %d", i)}[i == 0], map[bool]string{true: "Tonnage", false: fmt.Sprintf("load of coal and timber %x", rand.Uint32())}[i == 0])
	}
	return container(t,
		part{"[Content_Types].xml", `<Types/>`},
		part{"xl/workbook.xml", `<workbook><sheets><sheet name="Port register"/></sheets></workbook>`},
		part{"xl/sharedStrings.xml", `<sst>` + texts.String() + `</sst>`},
		part{"xl/worksheets/sheet1.xml", `<worksheet><sheetData>` + cells.String() + `</sheetData></worksheet>`})
}

func TestLargeWorkbookIsReadInPart(t *testing.T) {
	ev := read(t, workbook(t, 60_000))
	o := ev.Observations
	if len(ev.Errors) > 0 || o.Status != "text" || o.Validation == "parse-error" {
		t.Fatalf("a healthy workbook counts as damaged: %+v %v", o, ev.Errors)
	}
	if !o.Truncated || o.Limit == "" {
		t.Errorf("the limit is not reported: %+v", o)
	}
	if !slices.Contains(ev.TextSignals, "Port register") || !slices.Contains(ev.TextSignals, "Vessel Tonnage") {
		var s []string
		for _, x := range ev.TextSignals {
			s = append(s, evidence.Clip(x, 80))
		}
		t.Errorf("signals %q", s)
	}
}

func TestManyEntriesAreNotDamage(t *testing.T) {
	parts := []part{{"word/document.xml", `<w:document xmlns:w="w"><w:body><w:p><w:r><w:t>Letters from the lighthouse</w:t></w:r></w:p></w:body></w:document>`}}
	for i := range 4000 {
		parts = append(parts, part{fmt.Sprintf("customXml/item%d.xml", i), strings.Repeat("<a/>", 1000)})
	}
	ev := read(t, container(t, parts...))
	if len(ev.Errors) > 0 || !strings.Contains(ev.TextPreview, "Letters from the lighthouse") {
		t.Fatalf("%+v %v %q", ev.Observations, ev.Errors, ev.TextPreview)
	}
}

// What went wrong is told apart: broken data, and data beyond a limit.
func TestCorruptPartIsCalledCorrupt(t *testing.T) {
	b := workbook(t, 50)
	i := bytes.Index(b, []byte("xl/sharedStrings.xml")) + 60
	for j := range 40 {
		b[i+j] ^= 0x5a
	}
	ev := read(t, b)
	if o := ev.Observations; o.Validation != "corrupt" || o.Limit != "" {
		t.Fatalf("%+v", o)
	}
}

func TestFileInsideIsNotTheSubject(t *testing.T) {
	inner := container(t, part{"xl/workbook.xml", `<workbook><sheets><sheet name="Quarterly costs"/></sheets></workbook>`},
		part{"docProps/core.xml", `<p xmlns:dc="d"><dc:title>Cost table</dc:title></p>`})
	// The healthy presentation keeps its own title.
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	add := func(h *zip.FileHeader, data []byte) {
		w, err := z.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	add(&zip.FileHeader{Name: "docProps/core.xml", Method: zip.Deflate}, []byte(`<p xmlns:dc="d"><dc:title>Harbour Strategy</dc:title></p>`))
	add(&zip.FileHeader{Name: "ppt/presentation.xml", Method: zip.Deflate}, []byte(`<p/>`))
	add(&zip.FileHeader{Name: "ppt/embeddings/Microsoft_Excel_Sheet1.xlsx", Method: zip.Store}, inner)
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	whole := b.Bytes()
	if ev := read(t, whole); ev.Metadata["title"] != "Harbour Strategy" || ev.Observations.Subtype != "pptx" {
		t.Fatalf("%v %+v", ev.Metadata, ev.Observations)
	}
	// Cut off behind the workbook, only its directory is left.
	cut := whole[:bytes.Index(whole, inner)+len(inner)]
	ev := read(t, cut)
	if ev.Metadata["title"] != "" || len(ev.TextSignals) > 0 || ev.TextPreview != "" || ev.Extension == ".xlsx" {
		t.Fatalf("the workbook inside passes for the file: %v %q %q %q", ev.Metadata, ev.TextSignals, ev.TextPreview, ev.Extension)
	}
	if ev.Observations.Status != "damaged" {
		t.Errorf("%+v", ev.Observations)
	}
	kept := slices.ContainsFunc(ev.Facts, func(f evidence.Fact) bool {
		return f.Text == "Cost table" && f.Origin == evidence.OriginComponent
	})
	if !kept {
		t.Errorf("the workbook's title is lost as evidence: %+v", ev.Facts)
	}
}

package filetype

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestRecoveredContent(t *testing.T) {
	cases := []struct{ content, kind, ext, enc string }{
		{"\xff\xfeA\x00B\x00C\x00", "text", "txt", "utf-16le"},
		{"\xfe\xff\x00A\x00B\x00C", "text", "txt", "utf-16be"},
		{"R\xe9sum\xe9 \x96 review", "text", "txt", "windows-1252"},
		{strings.Repeat("a", sampleSize-1) + "日本語", "text", "txt", "utf-8"},
		{"Hello, this is prose.", "text", "txt", "utf-8"},
		{"id,team\n01,Delta\n", "csv", "csv", "utf-8"},
		{"%PDF-", "unknown", "", ""},
		{"\x00\xff\x00", "unknown", "", ""},
		{"RIFF\x24\x00\x00\x00WAVEfmt ", "media", "wav", ""},
		{"RIFF\x24\x00\x00\x00WEBPVP8 ", "image", "webp", ""},
		{"II*\x00\x08\x00\x00\x00\x01\x00\x00\x00", "image", "tiff", ""},
		{"\xff\xfb\x90\x64" + strings.Repeat("\x00", 413), "media", "mp3", ""},
		{"\x00\x00\x00\x18ftypisom\x00\x00\x00\x00isommp42", "media", "mp4", ""},
	}
	b, _ := json.Marshal(map[string]string{"report": strings.Repeat("b", sampleSize*2)})
	cases = append(cases, struct{ content, kind, ext, enc string }{string(b), "json", "json", "utf-8"})
	for _, tc := range cases {
		path := writeTestFile(t, "report.csv", tc.content)
		got := DetectRecovered(path)
		if got.Type != tc.kind || got.CanonicalExtension != tc.ext || got.Encoding != tc.enc {
			t.Errorf("%x: %+v", tc.content[:min(12, len(tc.content))], got)
		}
	}
}
func TestTextBoundary(t *testing.T) {
	for i := 1; i < 4; i++ {
		b := []byte("field🪐")
		decoded, enc := Decode(b[:len(b)-i], true)
		if enc != "utf-8" || string(decoded) != "field" || !utf8.Valid(decoded) {
			t.Fatalf("split=%d %q %s", i, decoded, enc)
		}
	}
}
func TestAmbiguousZip(t *testing.T) {
	path := writeZipFile(t, "file.docx", map[string]string{"word/document.xml": "<x/>", "xl/workbook.xml": "<x/>"})
	if got := Detect(path); got.Type != "archive" || got.Subtype != "zip" {
		t.Fatalf("%+v", got)
	}
}
func BenchmarkDetectLargeText(b *testing.B) {
	path := b.TempDir() + "/input"
	if err := os.WriteFile(path, []byte(strings.Repeat("International survey\n", 500000)), 0600); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if Detect(path).Type != "text" {
			b.Fatal("misidentified")
		}
	}
}

func TestDamagedOLEDirectoryIsOnlyAHint(t *testing.T) {
	data := make([]byte, 1024)
	copy(data, "\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1")
	copy(data[28:], []byte{254, 255, 9, 0})
	root := data[512:]
	root[66], root[76] = 5, 1
	child := root[128:]
	name := "PowerPoint Document"
	for i, c := range name {
		child[i*2] = byte(c)
	}
	child[64], child[66] = byte(2*(len(name)+1)), 2
	d := DetectRecovered(writeTestFile(t, "record.xls", string(data)))
	if d.Subtype != "ppt" || d.Warning == "" || d.Basis != "partial-signature" {
		t.Fatalf("%+v", d)
	}
	child[66] = 1
	if d := DetectRecovered(writeTestFile(t, "folder", string(data))); d.Subtype != "" {
		t.Fatalf("storage misread as stream: %+v", d)
	}
}

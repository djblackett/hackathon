package corpus

import (
	"archive/zip"
	"bytes"
	"fmt"
	"math/rand/v2"
	"strings"
)

var (
	places   = strings.Fields("Harbour Orchard Quarry Station Meadow Lighthouse Library Bakery Foundry Glasshouse Reservoir Windmill")
	subjects = strings.Fields("Maintenance Inventory Drainage Planting Lighting Insurance Training Transport Heating Visitor Roofing Archive")
	verbs    = strings.Fields("inspected repaired measured recorded replaced painted cleaned tested delivered planned reviewed stored")
	things   = strings.Fields("pumps windows cables ladders benches pipes shelves engines gates maps barrels lamps signals boxes tools beams")
	when     = strings.Fields("Monday Tuesday Wednesday Thursday Friday January February March April June July August September October")
)

// body is made-up prose. The same seed gives the same words.
func body(r *rand.Rand, paragraphs int) []string {
	pick := func(from []string) string { return from[r.IntN(len(from))] }
	out := make([]string, paragraphs)
	for i := range out {
		var b strings.Builder
		for range 5 {
			fmt.Fprintf(&b, "On %s the crew %s %d %s near the %s and %s the %s. ", pick(when), pick(verbs), 2+r.IntN(90), pick(things), strings.ToLower(pick(places)), pick(verbs), pick(things))
		}
		out[i] = strings.TrimSpace(b.String())
	}
	return out
}

// Word is a small Word file with a heading and paragraphs.
func Word(title string, paragraphs ...string) ([]byte, error) {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	var doc strings.Builder
	doc.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?><w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body><w:p><w:pPr><w:pStyle w:val="Title"/></w:pPr><w:r><w:t>` + title + `</w:t></w:r></w:p>`)
	for _, p := range paragraphs {
		doc.WriteString(`<w:p><w:r><w:t>` + p + `</w:t></w:r></w:p>`)
	}
	doc.WriteString(`</w:body></w:document>`)
	for _, part := range [][2]string{
		{"[Content_Types].xml", `<?xml version="1.0" encoding="UTF-8"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/></Types>`},
		{"_rels/.rels", `<?xml version="1.0" encoding="UTF-8"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/></Relationships>`},
		{"word/document.xml", doc.String()},
	} {
		w, err := z.Create(part[0])
		if err != nil {
			return nil, err
		}
		if _, err := w.Write([]byte(part[1])); err != nil {
			return nil, err
		}
	}
	err := z.Close()
	return b.Bytes(), err
}

// Collection returns sets of ordinary made-up files, 16 in each, as a recovered
// folder could hold them: three versions of a document, copies, the same text in
// other formats, names without or with a wrong extension, pictures, a damaged
// file and one of an unknown format. The same number gives the same files.
func Collection(sets int) (map[string][]byte, error) {
	out := map[string][]byte{}
	for n := range sets {
		r := rand.New(rand.NewPCG(uint64(n), 42))
		place, subject := places[n%len(places)], subjects[n/len(places)%len(subjects)]
		title := place + " " + subject + " Report"
		if n >= len(places)*len(subjects) {
			title += fmt.Sprintf(" %d", n/(len(places)*len(subjects))+1)
		}
		dir := fmt.Sprintf("set-%04d/", n)
		text := body(r, 12)
		var versions [][]byte
		for v := range 3 {
			now := append([]string{fmt.Sprintf("Version %d.0", v+1)}, text...)
			now[2+v] = body(rand.New(rand.NewPCG(uint64(n), uint64(100+v))), 1)[0]
			if v > 0 {
				now = append(now, fmt.Sprintf("This version replaces version %d.0.", v))
			}
			b, err := Word(title, now...)
			if err != nil {
				return nil, err
			}
			versions = append(versions, b)
		}
		other := body(r, 8)
		picture := PNG(300+n%50, 200+n%40)
		html := "<!doctype html><html><head><title>" + place + " Visitor Guide</title></head><body><h1>" + place + " Visitor Guide</h1><p>" + strings.Join(other, "</p><p>") + "</p></body></html>"
		for name, b := range map[string][]byte{
			"versions/f0001.docx": versions[0], "versions/f0002.docx": versions[1], "versions/old/f0003.docx": versions[2],
			"f0004": versions[2], "copies/Document (1).docx": versions[2], // copies, one without an extension
			"guide.html": []byte(html), "guide.txt": []byte(place + " Visitor Guide\n\n" + strings.Join(other, "\n\n") + "\n"),
			"notes.pdf":    PDF("0 0 300 200", "", 2+n%3),                                           // in part equal for other sets
			"IMG_0001.png": picture, "IMG_0001 copy.png": picture, "photo.txt": JPEG(400+n%60, 300), // a picture that is called text
			"cut.docx": versions[1][:len(versions[1])*2/3], "cut.png": picture[:len(picture)/2],
			"table.csv": fmt.Appendf(nil, "%s,%s,Delivered,Price\n%d,%d,yes,%d\n", place, subject, n, n+1, n*3),
			"list.json": fmt.Appendf(nil, `{"title":%q,"items":[%d,%d]}`, place+" "+things[n%len(things)]+" list", n, n*n),
			"raw.xyz":   append([]byte{0, 1, 2, 0xfe, byte(n), byte(n >> 8)}, bytes.Repeat([]byte{0x91, 7, 0xc3, byte(n)}, 300)...),
		} {
			out[dir+name] = b
		}
	}
	return out, nil
}

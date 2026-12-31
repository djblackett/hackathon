package salvage

import (
	"bytes"
	"cmp"
	"encoding/xml"
	"fmt"
	"math"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
)

const (
	maxDeep    = 256     // nesting of XML elements
	maxStrings = 200_000 // shared strings that are kept
	maxCells   = 64      // of the first row of a table
	maxSheets  = 64
)

// reading collects the text of one document from its surviving entries.
type reading struct {
	*archive
	parts   map[string]*entry
	text    []evidence.RecoveredText
	written int
}

// document says what kind of document the entries belong to, and reads its
// titles and text.
func (a *archive) document(r *evidence.Recovered) []evidence.RecoveredText {
	d := &reading{archive: a, parts: map[string]*entry{}}
	for _, e := range a.entries {
		if !e.inside && !e.old && !e.rival && !e.locked {
			d.parts[e.name] = e
		}
		if e.rival {
			r.Outdated = true
		}
	}
	r.Format = d.kind()
	switch r.Format {
	case "docx":
		d.stored("docProps/core.xml")
		d.word()
	case "pptx":
		d.stored("docProps/core.xml")
		d.slides()
	case "xlsx":
		d.stored("docProps/core.xml")
		d.sheets()
	case "odt", "ods", "odp":
		if d.sealed() {
			r.Outcome, r.Why = evidence.RecoveredLocked, "its contents are encrypted"
			return nil
		}
		d.stored("meta.xml")
		d.openDocument(r.Format)
	}
	return d.text
}

var openDocumentTypes = map[string]string{"text": "odt", "spreadsheet": "ods", "presentation": "odp"}

// kind needs every entry to fit. An archive that holds documents is an archive,
// also when its own first header is lost.
func (d *reading) kind() string {
	if e := d.parts["mimetype"]; e != nil {
		t := strings.TrimSpace(string(d.content(e)))
		if t == "application/epub+zip" {
			return "epub"
		}
		if rest, ok := strings.CutPrefix(t, "application/vnd.oasis.opendocument."); ok && openDocumentTypes[rest] != "" {
			return openDocumentTypes[rest]
		}
	}
	found := ""
	for _, e := range d.entries {
		if e.inside {
			continue
		}
		top, rest, nested := strings.Cut(e.name, "/")
		this := map[string]string{"word": "docx", "xl": "xlsx", "ppt": "pptx"}[top]
		switch {
		case this != "" && nested && rest != "":
			if found != "" && found != this {
				return "zip"
			}
			found = this
		case slices.Contains([]string{"[Content_Types].xml", "_rels", "docProps", "customXml", "docMetadata", "customUI", "userCustomization", "[trash]", "_xmlsignatures", "package", "visio"}, top):
		default:
			found = "zip"
		}
		if found == "zip" {
			break
		}
	}
	if found == "" {
		return "zip"
	}
	if found != "zip" {
		return found
	}
	kind := ""
	if e := d.parts["content.xml"]; e != nil {
		d.walk(e, func(p *place, t xml.Token) bool {
			if s, ok := t.(xml.StartElement); ok && p.parent() == "body" {
				kind = openDocumentTypes[s.Name.Local]
				return false
			}
			return p.depth() < 8
		})
	}
	return cmp.Or(kind, "zip")
}

// sealed reports an OpenDocument file whose entries are encrypted one by one.
func (d *reading) sealed() bool {
	e := d.parts["META-INF/manifest.xml"]
	return e != nil && bytes.Contains(d.content(e), []byte("encryption-data"))
}

func (d *reading) add(e *entry, role evidence.Role, page int, size float64, text string) {
	text = strings.Join(strings.Fields(text), " ")
	if text == "" {
		return
	}
	if d.written += len(text); d.written > d.limit.Text {
		d.limitNote(fmt.Sprintf("only the first %d KB of text are kept", d.limit.Text>>10))
		return
	}
	if e.used == "" {
		e.used = "text"
	}
	if e.cut {
		d.limitNote("the text breaks off where " + e.id + " does")
	}
	d.text = append(d.text, evidence.RecoveredText{Text: evidence.Clip(text, 4096), Part: e.id, Role: role, Page: page, Size: size, Letters: evidence.LettersStated, Cut: e.cut})
}

// ---- reading XML that may break off

type place struct{ names []string }

func (p *place) depth() int { return len(p.names) }
func (p *place) parent() string {
	if len(p.names) < 2 {
		return ""
	}
	return p.names[len(p.names)-2]
}

// walk visits the tokens of an entry up to its end, the first mistake or a
// limit. Elements that aren't closed are never reported as closed.
func (d *reading) walk(e *entry, visit func(*place, xml.Token) bool) {
	b := d.content(e)
	x := xml.NewDecoder(bytes.NewReader(b))
	p := &place{}
	for i := 0; ; i++ {
		if i%1024 == 0 && d.over() {
			return
		}
		t, err := x.RawToken()
		if err != nil {
			return
		}
		switch t := t.(type) {
		case xml.StartElement:
			if p.names = append(p.names, t.Name.Local); len(p.names) > maxDeep {
				d.limitNote(e.id + " is nested too deeply and was not read further")
				return
			}
			if !visit(p, t) {
				return
			}
		case xml.EndElement:
			if len(p.names) == 0 || p.names[len(p.names)-1] != t.Name.Local {
				return
			}
			if !visit(p, t) {
				return
			}
			p.names = p.names[:len(p.names)-1]
		case xml.CharData:
			if !visit(p, t) {
				return
			}
		}
	}
}

func attribute(e xml.StartElement, n string) string {
	for _, a := range e.Attr {
		if a.Name.Local == n {
			return a.Value
		}
	}
	return ""
}

func attributeOf(e xml.StartElement, space, n string) string {
	for _, a := range e.Attr {
		if a.Name.Local == n && a.Name.Space == space {
			return a.Value
		}
	}
	return ""
}

func amount(s, unit string) float64 {
	f, err := strconv.ParseFloat(strings.TrimSuffix(s, unit), 64)
	if err != nil || math.IsNaN(f) || f < 0 || f > 1000 {
		return 0
	}
	return f
}

// stored reads the title that the document states about itself.
func (d *reading) stored(name string) {
	e := d.parts[name]
	if e == nil {
		return
	}
	var text strings.Builder
	d.walk(e, func(p *place, t xml.Token) bool {
		switch t := t.(type) {
		case xml.StartElement:
			text.Reset()
		case xml.CharData:
			text.Write(t)
		case xml.EndElement:
			if t.Name.Local == "title" && p.depth() <= 3 {
				e.used = "properties"
				d.add(e, evidence.RoleTitle, 0, 0, evidence.Clip(text.String(), 512))
				return false
			}
		}
		return true
	})
}

// ---- Word

// word reads the paragraphs in their order.
func (d *reading) word() {
	e := d.parts["word/document.xml"]
	if e == nil {
		return
	}
	headings := map[string]bool{"Title": true}
	for i := 1; i < 10; i++ {
		headings[fmt.Sprintf("Heading%d", i)] = true
	}
	if s := d.parts["word/styles.xml"]; s != nil {
		id := ""
		d.walk(s, func(p *place, t xml.Token) bool {
			if x, ok := t.(xml.StartElement); ok {
				switch {
				case x.Name.Local == "style":
					id = attribute(x, "styleId")
				case x.Name.Local == "name" && p.parent() == "style":
					n := strings.ToLower(attribute(x, "val"))
					headings[id] = n == "title" || strings.HasPrefix(n, "heading ")
				}
			}
			return true
		})
	}
	type paragraph struct {
		text strings.Builder
		role evidence.Role
		size float64
	}
	var open []*paragraph // a text box holds paragraphs inside a paragraph
	gone := 0             // inside removed text or a duplicate for older programs
	d.walk(e, func(p *place, t xml.Token) bool {
		var now *paragraph
		if len(open) > 0 {
			now = open[len(open)-1]
		}
		switch t := t.(type) {
		case xml.StartElement:
			switch n := t.Name.Local; {
			case n == "p" && t.Name.Space == "w":
				open = append(open, &paragraph{})
			case n == "del" || n == "moveFrom" || n == "Fallback" || n == "instrText":
				gone++
			case now == nil:
			case n == "pStyle" && headings[attribute(t, "val")]:
				now.role = evidence.RoleHeading
			case n == "sz" && p.parent() == "rPr" && gone == 0:
				now.size = max(now.size, amount(attribute(t, "val"), "")/2)
			case n == "tab" || n == "br" || n == "cr":
				now.text.WriteByte(' ')
			}
		case xml.EndElement:
			switch n := t.Name.Local; {
			case n == "p" && t.Name.Space == "w" && now != nil:
				d.add(e, now.role, 0, now.size, now.text.String())
				open = open[:len(open)-1]
			case n == "del" || n == "moveFrom" || n == "Fallback" || n == "instrText":
				gone--
			}
		case xml.CharData:
			if now != nil && gone == 0 && p.depth() > 0 && p.names[p.depth()-1] == "t" {
				now.text.Write(t)
			}
		}
		return d.written <= d.limit.Text
	})
}

// ---- PowerPoint

// relations reads which entry each id of a part stands for.
func (d *reading) relations(of string) map[string]string {
	out := map[string]string{}
	dir, base := path.Split(of)
	if e := d.parts[dir+"_rels/"+base+".rels"]; e != nil {
		d.walk(e, func(p *place, t xml.Token) bool {
			if x, ok := t.(xml.StartElement); ok && x.Name.Local == "Relationship" {
				to := attribute(x, "Target")
				if !strings.HasPrefix(to, "/") {
					to = path.Join("/", dir, to)
				}
				out[attribute(x, "Id")] = strings.TrimPrefix(path.Clean(to), "/")
			}
			return true
		})
	}
	return out
}

func trailing(name string) int {
	s := strings.TrimSuffix(path.Base(name), ".xml")
	n, _ := strconv.Atoi(s[len(strings.TrimRight(s, "0123456789")):])
	return n
}

// ordered lists the entries of one kind in the order that the main part states.
// Without it their numbers decide, and stated is false.
func (d *reading) ordered(main, element, prefix string) (out []string, titles []string, stated bool) {
	if e := d.parts[main]; e != nil {
		to := d.relations(main)
		stated = true
		d.walk(e, func(p *place, t xml.Token) bool {
			if x, ok := t.(xml.StartElement); ok && x.Name.Local == element {
				target := to[attributeOf(x, "r", "id")]
				stated = stated && target != ""
				out, titles = append(out, target), append(titles, attribute(x, "name"))
			}
			return len(out) < 10_000
		})
		if stated && len(out) > 0 && !e.cut {
			return out, titles, true
		}
	}
	var found []string
	for n := range d.parts {
		if rest, ok := strings.CutPrefix(n, prefix); ok && !strings.Contains(rest, "/") && strings.HasSuffix(rest, ".xml") {
			found = append(found, n)
		}
	}
	slices.SortFunc(found, func(a, b string) int {
		return cmp.Or(cmp.Compare(trailing(a), trailing(b)), cmp.Compare(a, b))
	})
	return found, titles, false
}

func (d *reading) slides() {
	names, _, stated := d.ordered("ppt/presentation.xml", "sldId", "ppt/slides/slide")
	if !stated && len(names) > 0 {
		d.limitNote("the order of the slides is lost, so their numbers in the file are used")
	}
	for i, n := range names {
		page := i + 1
		if !stated {
			page = trailing(n)
		}
		if e := d.parts[n]; e != nil {
			d.slide(e, page)
		}
	}
}

func (d *reading) slide(e *entry, page int) {
	var text strings.Builder
	role, size, inside := evidence.Role(""), 0.0, false
	var title []string
	d.walk(e, func(p *place, t xml.Token) bool {
		switch t := t.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "sp":
				role = ""
			case "ph":
				if k := attribute(t, "type"); k == "title" || k == "ctrTitle" {
					role = evidence.RoleHeading
				}
			case "p":
				if t.Name.Space == "a" {
					inside, size = true, 0
					text.Reset()
				}
			case "rPr":
				if v, err := strconv.Atoi(attribute(t, "sz")); err == nil && v > 0 && v <= 40_000 {
					size = max(size, float64(v)/100)
				}
			case "br", "tab":
				text.WriteByte(' ')
			}
		case xml.EndElement:
			switch {
			case t.Name.Local == "p" && t.Name.Space == "a" && inside:
				if inside = false; role == evidence.RoleHeading {
					title = append(title, text.String())
				} else {
					d.add(e, "", page, size, text.String())
				}
			case t.Name.Local == "sp":
				d.add(e, role, page, size, strings.Join(title, " "))
				title = nil
			}
		case xml.CharData:
			if inside && p.names[p.depth()-1] == "t" {
				text.Write(t)
			}
		}
		return d.written <= d.limit.Text
	})
}

// ---- Excel

func (d *reading) sheets() {
	files, titles, stated := d.ordered("xl/workbook.xml", "sheet", "xl/worksheets/sheet")
	if e := d.parts["xl/workbook.xml"]; e != nil {
		for i, t := range titles[:min(len(titles), maxSheets)] {
			d.add(e, evidence.RoleHeading, i+1, 0, t)
		}
	}
	if !stated && len(files) > 0 {
		d.limitNote("the order of the sheets is lost, so their numbers in the file are used")
	}
	for i, n := range files[:min(len(files), maxSheets)] {
		e := d.parts[n]
		if e == nil {
			continue
		}
		if !stated {
			i = trailing(n) - 1
		}
		d.firstRow(e, i+1)
		return // the others are rarely about something else, and cost time
	}
}

type cellText struct {
	text   string
	shared int // index, or -1
}

// firstRow reads the first row that holds anything, which mostly names the
// columns.
func (d *reading) firstRow(e *entry, page int) {
	var cells []cellText
	kind := ""
	var text strings.Builder
	d.walk(e, func(p *place, t xml.Token) bool {
		switch t := t.(type) {
		case xml.StartElement:
			if t.Name.Local == "c" {
				kind = attribute(t, "t")
				text.Reset()
			}
		case xml.CharData:
			if n := p.names; len(n) > 0 && (n[len(n)-1] == "v" || n[len(n)-1] == "t") {
				text.Write(t)
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "c":
				s := strings.TrimSpace(text.String())
				switch {
				case s == "" || len(cells) >= maxCells:
				case kind == "s":
					if n, err := strconv.Atoi(s); err == nil && n >= 0 {
						cells = append(cells, cellText{shared: n})
					}
				default:
					cells = append(cells, cellText{text: s, shared: -1})
				}
			case "row":
				return len(cells) == 0
			}
		}
		return true
	})
	want := map[int]string{}
	for _, c := range cells {
		if c.shared >= 0 {
			want[c.shared] = ""
		}
	}
	d.shared(want)
	var row []string
	missing := 0
	for _, c := range cells {
		if c.shared >= 0 {
			c.text = want[c.shared]
		}
		if c.text == "" {
			missing++
			continue
		}
		row = append(row, c.text)
	}
	if missing > 0 {
		d.limitNote(fmt.Sprintf("%d cells of the first row can't be read, because the list of texts is damaged", missing))
	}
	d.add(e, evidence.RoleHeader, page, 0, strings.Join(row, " "))
}

// shared fills in the wanted texts of the list that all sheets share.
func (d *reading) shared(want map[int]string) {
	e := d.parts["xl/sharedStrings.xml"]
	if e == nil || len(want) == 0 {
		return
	}
	i, left := 0, len(want)
	var text strings.Builder
	d.walk(e, func(p *place, t xml.Token) bool {
		switch t := t.(type) {
		case xml.StartElement:
			if t.Name.Local == "si" {
				text.Reset()
			}
		case xml.CharData:
			if p.depth() > 0 && p.names[p.depth()-1] == "t" && text.Len() < 4096 && !slices.Contains(p.names, "rPh") {
				text.Write(t)
			}
		case xml.EndElement:
			if t.Name.Local == "si" {
				if _, ok := want[i]; ok {
					want[i] = evidence.Clip(text.String(), 4096)
					left--
				}
				i++
			}
		}
		return left > 0 && i < maxStrings
	})
}

// ---- OpenDocument

func (d *reading) openDocument(format string) {
	e := d.parts["content.xml"]
	if e == nil {
		return
	}
	type style struct {
		title bool
		size  float64
	}
	styles := map[string]style{"Title": {title: true}}
	name, page, row, cells := "", 0, 0, []string{}
	frameTitle, inNote := false, 0
	type paragraph struct {
		text strings.Builder
		role evidence.Role
		size float64
	}
	var open []*paragraph
	d.walk(e, func(p *place, t xml.Token) bool {
		var now *paragraph
		if len(open) > 0 {
			now = open[len(open)-1]
		}
		switch t := t.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "style":
				name = attribute(t, "name")
				styles[name] = style{title: attribute(t, "parent-style-name") == "Title"}
			case "text-properties":
				if s, ok := styles[name]; ok && p.parent() == "style" {
					s.size = amount(attribute(t, "font-size"), "pt")
					styles[name] = s
				}
			case "page":
				page++
			case "table":
				if format == "ods" {
					page, row = page+1, 0
					if page <= maxSheets {
						d.add(e, evidence.RoleHeading, page, 0, attribute(t, "name"))
					}
				}
			case "frame":
				frameTitle = attribute(t, "class") == "title"
			case "notes", "tracked-changes", "annotation":
				inNote++
			case "h", "p":
				s := styles[attribute(t, "style-name")]
				x := &paragraph{size: s.size}
				if t.Name.Local == "h" || s.title || frameTitle {
					x.role = evidence.RoleHeading
				}
				open = append(open, x)
			case "s", "tab", "line-break":
				if now != nil {
					now.text.WriteByte(' ')
				}
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "notes", "tracked-changes", "annotation":
				inNote--
			case "frame":
				frameTitle = false
			case "h", "p":
				if now == nil {
					break
				}
				open = open[:len(open)-1]
				switch {
				case inNote > 0:
				case format == "ods":
					if s := strings.TrimSpace(now.text.String()); s != "" && row == 0 && len(cells) < maxCells && page == 1 {
						cells = append(cells, s)
					}
				default:
					d.add(e, now.role, page, now.size, now.text.String())
				}
			case "table-row":
				if format == "ods" && len(cells) > 0 {
					d.add(e, evidence.RoleHeader, page, 0, strings.Join(cells, " "))
					cells = nil
					row++
				}
			}
		case xml.CharData:
			if now != nil && inNote == 0 {
				now.text.Write(t)
			}
		}
		return d.written <= d.limit.Text
	})
}

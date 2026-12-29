package doctext

import (
	"encoding/xml"
	"errors"
	"io"
	"path"
	"slices"
	"strconv"
	"strings"
)

func attr(e xml.StartElement, name string) string {
	for _, a := range e.Attr {
		if a.Name.Local == name {
			return a.Value
		}
	}
	return ""
}

// walk calls visit for every token of an entry.
func (e *entries) walk(name string, visit func(d *xml.Decoder, t xml.Token) error) error {
	r, err := e.open(name)
	if err != nil {
		return err
	}
	defer r.Close()
	d := xml.NewDecoder(r)
	d.Strict = false
	for {
		t, err := d.Token()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if err := visit(d, t); err != nil {
			return err
		}
	}
}

func flat(b []byte) string { return strings.ReplaceAll(string(b), "\n", " ") }

// paragraphs reads w:p or a:p elements. Nested ones, as in text boxes, come out
// where they stand.
func (e *entries) paragraphs(name string, add func(text string, heading bool) error) error {
	type open struct {
		text    strings.Builder
		heading bool
	}
	var stack []*open
	inText := false
	return e.walk(name, func(d *xml.Decoder, t xml.Token) error {
		switch t := t.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "Fallback", "del", "moveFrom", "instrText", "delText": // a second form of the same, or text no longer there
				return d.Skip()
			case "p":
				stack = append(stack, &open{})
			case "t":
				inText = len(stack) > 0
			case "tab", "ptab":
				if len(stack) > 0 {
					stack[len(stack)-1].text.WriteByte(' ')
				}
			case "br", "cr":
				if len(stack) > 0 {
					stack[len(stack)-1].text.WriteByte(' ')
				}
			case "noBreakHyphen":
				if len(stack) > 0 {
					stack[len(stack)-1].text.WriteByte('-')
				}
			case "pStyle":
				if v := strings.ToLower(attr(t, "val")); len(stack) > 0 && (strings.HasPrefix(v, "heading") || v == "title") {
					stack[len(stack)-1].heading = true
				}
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "t":
				inText = false
			case "p":
				if n := len(stack); n > 0 {
					p := stack[n-1]
					stack = stack[:n-1]
					return add(p.text.String(), p.heading)
				}
			}
		case xml.CharData:
			if inText && len(stack) > 0 {
				stack[len(stack)-1].text.WriteString(flat(t))
			}
		}
		return nil
	})
}

func (s *sink) docx(e *entries) error {
	if err := e.paragraphs("word/document.xml", s.add); err != nil {
		return err
	}
	for _, notes := range []string{"word/footnotes.xml", "word/endnotes.xml"} {
		if e.files[notes] == nil {
			continue
		}
		if err := e.paragraphs(notes, s.add); err != nil {
			return err
		}
	}
	for _, name := range e.numbered("word/header", "word/footer") {
		if err := e.paragraphs(name, func(text string, _ bool) error { s.running(text); return nil }); err != nil {
			return err
		}
	}
	return nil
}

// numbered lists entries such as word/header2.xml in order.
func (e *entries) numbered(prefixes ...string) (out []string) {
	for _, prefix := range prefixes {
		var found []int
		for name := range e.files {
			if rest, ok := strings.CutPrefix(name, prefix); ok {
				if n, err := strconv.Atoi(strings.TrimSuffix(rest, ".xml")); err == nil && strings.HasSuffix(rest, ".xml") {
					found = append(found, n)
				}
			}
		}
		slices.Sort(found)
		for _, n := range found {
			if name := prefix + strconv.Itoa(n) + ".xml"; e.files[name] != nil {
				out = append(out, name)
			}
		}
	}
	return out
}

// listed follows the references of an index to its parts, in its own order.
func (e *entries) listed(index, element string) (out []string, err error) {
	dir, base := path.Split(index)
	targets := map[string]string{}
	err = e.walk(dir+"_rels/"+base+".rels", func(_ *xml.Decoder, t xml.Token) error {
		if t, ok := t.(xml.StartElement); ok && t.Name.Local == "Relationship" {
			if to := attr(t, "Target"); strings.HasPrefix(to, "/") {
				targets[attr(t, "Id")] = to[1:]
			} else {
				targets[attr(t, "Id")] = path.Join(dir, to)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	err = e.walk(index, func(_ *xml.Decoder, t xml.Token) error {
		if t, ok := t.(xml.StartElement); ok && t.Name.Local == element {
			for _, a := range t.Attr {
				if a.Name.Local == "id" && a.Name.Space != "" && targets[a.Value] != "" {
					out = append(out, targets[a.Value])
				}
			}
		}
		return nil
	})
	return out, err
}

func (s *sink) pptx(e *entries) error {
	slides, err := e.listed("ppt/presentation.xml", "sldId")
	if err != nil || len(slides) == 0 {
		slides = e.numbered("ppt/slides/slide")
	}
	for i, name := range slides {
		s.doc.Pages = i + 1
		if err := e.paragraphs(name, s.add); err != nil {
			return err
		}
	}
	return nil
}

func (s *sink) xlsx(e *entries) error {
	var shared []string
	if e.files["xl/sharedStrings.xml"] != nil {
		var b strings.Builder
		in := false
		var bytes int64
		err := e.walk("xl/sharedStrings.xml", func(d *xml.Decoder, t xml.Token) error {
			switch t := t.(type) {
			case xml.StartElement:
				switch t.Name.Local {
				case "rPh": // how to pronounce it
					return d.Skip()
				case "si":
					b.Reset()
				}
				in = t.Name.Local == "t"
			case xml.EndElement:
				in = false
				if t.Name.Local == "si" {
					if bytes += int64(b.Len()); bytes > 2*s.left {
						return errFull
					}
					shared = append(shared, b.String())
				}
			case xml.CharData:
				if in {
					b.WriteString(flat(t))
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	sheets, err := e.listed("xl/workbook.xml", "sheet")
	if err != nil || len(sheets) == 0 {
		sheets = e.numbered("xl/worksheets/sheet")
	}
	for i, name := range sheets {
		if !strings.Contains(name, "worksheets/") {
			continue // a chart
		}
		s.doc.Pages = i + 1
		var row []string
		var value strings.Builder
		kind, in := "", false
		err := e.walk(name, func(_ *xml.Decoder, t xml.Token) error {
			switch t := t.(type) {
			case xml.StartElement:
				switch t.Name.Local {
				case "row":
					row = row[:0]
				case "c":
					kind = attr(t, "t")
					value.Reset()
				case "v", "t":
					in = true
				}
			case xml.EndElement:
				switch t.Name.Local {
				case "v", "t":
					in = false
				case "c":
					row = append(row, cell(value.String(), kind, shared))
				case "row":
					return s.add(strings.Join(row, " "), false)
				}
			case xml.CharData:
				if in {
					value.WriteString(flat(t))
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func cell(v, kind string, shared []string) string {
	switch kind {
	case "s":
		if i, err := strconv.Atoi(v); err == nil && i >= 0 && i < len(shared) {
			return shared[i]
		}
		return ""
	case "b":
		return map[string]string{"1": "TRUE", "0": "FALSE"}[v]
	case "", "n":
		// Programs store 0.1 as 0.10000000000000001.
		if f, err := strconv.ParseFloat(v, 64); err == nil && strings.ContainsAny(v, ".eE") {
			return strconv.FormatFloat(rounded(f), 'f', -1, 64)
		}
	}
	return v
}

func rounded(f float64) float64 {
	r, _ := strconv.ParseFloat(strconv.FormatFloat(f, 'g', 15, 64), 64)
	return r
}

// opendocument reads ODT, ODS and ODP.
func (s *sink) opendocument(e *entries) error {
	var notes []string
	var read func(d *xml.Decoder, start xml.StartElement, b *strings.Builder) error
	// read collects one paragraph, up to its end.
	read = func(d *xml.Decoder, start xml.StartElement, b *strings.Builder) error {
		for {
			t, err := d.Token()
			if err != nil {
				return err
			}
			switch t := t.(type) {
			case xml.StartElement:
				switch t.Name.Local {
				case "s":
					n, _ := strconv.Atoi(attr(t, "c"))
					b.WriteString(strings.Repeat(" ", min(max(n, 1), 8)))
					err = d.Skip()
				case "tab", "line-break":
					b.WriteByte(' ')
					err = d.Skip()
				case "annotation", "annotation-end", "note-citation", "image", "object", "tracked-changes":
					err = d.Skip()
				case "note-body":
					var note strings.Builder
					err = read(d, t, &note)
					notes = append(notes, note.String())
				case "p", "h":
					b.WriteByte(' ')
					err = read(d, t, b)
					b.WriteByte(' ')
				default:
					err = read(d, t, b)
				}
				if err != nil {
					return err
				}
			case xml.EndElement:
				return nil
			case xml.CharData:
				b.WriteString(flat(t))
			}
		}
	}
	var row *strings.Builder
	err := e.walk("content.xml", func(d *xml.Decoder, t xml.Token) error {
		switch t := t.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "tracked-changes", "annotation", "notes", "automatic-styles", "font-face-decls", "scripts":
				return d.Skip()
			case "page":
				s.doc.Pages++
			case "table":
				if s.doc.Format == "ods" {
					s.doc.Pages++
				}
			case "table-row":
				if s.doc.Format == "ods" {
					row = &strings.Builder{}
				}
			case "p", "h":
				var b strings.Builder
				if err := read(d, t, &b); err != nil {
					return err
				}
				if row != nil {
					row.WriteString(b.String() + " ")
					return nil
				}
				return s.add(b.String(), t.Name.Local == "h")
			}
		case xml.EndElement:
			if t.Name.Local == "table-row" && row != nil {
				text := row.String()
				row = nil
				return s.add(text, false)
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	for _, n := range notes {
		if err := s.add(n, false); err != nil {
			return err
		}
	}
	if e.files["styles.xml"] == nil {
		return nil
	}
	margin := false
	err = e.walk("styles.xml", func(d *xml.Decoder, t xml.Token) error {
		switch t := t.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "header", "footer":
				margin = true
			case "p", "h":
				if margin {
					var b strings.Builder
					if err := read(d, t, &b); err != nil {
						return err
					}
					s.running(b.String())
				}
			}
		case xml.EndElement:
			if t.Name.Local == "header" || t.Name.Local == "footer" {
				margin = false
			}
		}
		return nil
	})
	if errors.Is(err, errFull) || errors.Is(err, errLocked) {
		return err
	}
	return nil // the text itself was read
}

func (s *sink) epub(e *entries) error {
	var root string
	if err := e.walk("META-INF/container.xml", func(_ *xml.Decoder, t xml.Token) error {
		if t, ok := t.(xml.StartElement); ok && t.Name.Local == "rootfile" && root == "" {
			root = attr(t, "full-path")
		}
		return nil
	}); err != nil {
		return err
	}
	items, spine := map[string]string{}, []string{}
	if err := e.walk(root, func(_ *xml.Decoder, t xml.Token) error {
		if t, ok := t.(xml.StartElement); ok {
			switch t.Name.Local {
			case "item":
				if attr(t, "properties") != "nav" {
					items[attr(t, "id")] = path.Join(path.Dir(root), attr(t, "href"))
				}
			case "itemref":
				spine = append(spine, attr(t, "idref"))
			}
		}
		return nil
	}); err != nil {
		return err
	}
	for i, id := range spine {
		if items[id] == "" {
			continue
		}
		s.doc.Pages = i + 1
		b, err := e.read(items[id])
		if err != nil {
			return err
		}
		if err := s.html(string(b)); err != nil {
			return err
		}
	}
	return nil
}

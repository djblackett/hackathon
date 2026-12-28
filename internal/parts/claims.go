package parts

import (
	"bytes"
	"encoding/xml"
	"io"
	"net/url"
	"regexp"
	"strings"

	"github.com/djblackett/bootdev-hackathon/internal/filetype"
	"github.com/djblackett/bootdev-hackathon/internal/relate"
)

// maxText is as much of a text file as is searched for statements.
const maxText = 1 << 20

var (
	listGNU  = regexp.MustCompile(`^\\?([0-9a-fA-F]{64}) [ *](.+)$`)
	listBSD  = regexp.MustCompile(`^SHA256 \((.+)\) = ([0-9a-fA-F]{64})$`)
	cueFile  = regexp.MustCompile(`(?i)^FILE\s+(?:"([^"]+)"|(\S+))\s+(?:WAVE|MP3|AIFF|FLAC|BINARY|MOTOROLA)$`)
	cueTrack = regexp.MustCompile(`(?i)^TRACK\s+\d{1,2}\s+\S+$`)
	assFile  = regexp.MustCompile(`(?i)^(?:Video|Audio) File:\s*(.+)$`)
)

// text looks for statements about other files in the few formats that hold
// them in a checkable form. A checksum list has to be one from the first line
// to the last, so that a text which quotes one is not taken for it.
func (x *looker) text(r io.ReaderAt, size int64) {
	b := make([]byte, min(size, maxText))
	n, _ := r.ReadAt(b, 0)
	raw, encoding := filetype.Decode(b[:n], size > maxText)
	if encoding == "" {
		return
	}
	s := strings.TrimPrefix(string(raw), "\ufeff")
	if head := s[:min(len(s), 4096)]; strings.HasPrefix(strings.TrimSpace(s), "<") && (strings.Contains(head, "<x:xmpmeta") || strings.Contains(head, "<rdf:RDF")) {
		p := readXMP([]byte(s))
		if c := (relate.Claim{Type: relate.Describes, At: "XMP", Document: p.document, Instance: p.instance, Name: baseName(p.raw)}); c.Document+c.Instance+c.Name != "" {
			x.out.Kind, x.out.Usual = "xmp", "xmp"
			x.out.Claims = []relate.Claim{c}
		}
		return
	}
	lines := strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
	var list, cue, ass []relate.Claim
	isList, tracks, isASS, section := true, false, strings.TrimSpace(lines[0]) == "[Script Info]", ""
	for i, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" || i%1024 == 0 && x.ctx.Err() != nil {
			continue
		}
		if isList && !strings.HasPrefix(line, "#") {
			hash, name := "", ""
			if m := listGNU.FindStringSubmatch(line); m != nil {
				hash, name = m[1], m[2]
			} else if m := listBSD.FindStringSubmatch(line); m != nil {
				hash, name = m[2], m[1]
			}
			if isList = hash != ""; isList {
				list = append(list, relate.Claim{Type: relate.Lists, At: place(i), Content: strings.ToLower(hash), Name: baseName(name)})
			}
		}
		if m := cueFile.FindStringSubmatch(line); m != nil {
			cue = append(cue, relate.Claim{Type: relate.Mentions, At: place(i), Name: baseName(m[1] + m[2])})
		}
		tracks = tracks || cueTrack.MatchString(line)
		if strings.HasPrefix(line, "[") {
			section = line
		}
		if isASS && (section == "[Script Info]" || section == "[Aegisub Project Garbage]") {
			// A leading question mark is a path variable or a made-up source.
			if m := assFile.FindStringSubmatch(line); m != nil && !strings.HasPrefix(m[1], "?") {
				ass = append(ass, relate.Claim{Type: relate.Mentions, At: place(i), Name: baseName(m[1])})
			}
		}
	}
	switch {
	case isList && len(list) > 0:
		x.out.Kind, x.out.Claims = "checksums", list
	case tracks && len(cue) > 0:
		x.out.Kind, x.out.Usual, x.out.Claims = "cue", "cue", cue
	case len(ass) > 0:
		x.out.Kind, x.out.Usual, x.out.Claims = "ass", "ass", ass
	default:
		return
	}
	if len(x.out.Claims) > x.limit.Entries {
		x.out.Claims = x.out.Claims[:x.limit.Entries]
		x.stop = "only the first statements about other files were read"
	} else if size > maxText {
		x.stop = "only the first " + megabytes(maxText) + " of text was read"
	}
}

func uriName(uri string) string {
	u, err := url.Parse(uri)
	if err != nil || u.Scheme != "file" {
		return ""
	}
	return baseName(u.Path)
}

type packet struct{ document, instance, fromDocument, fromInstance, raw string }

const (
	nsMM  = "http://ns.adobe.com/xap/1.0/mm/"
	nsRef = "http://ns.adobe.com/xap/1.0/sType/ResourceRef#"
	nsRaw = "http://ns.adobe.com/camera-raw-settings/1.0/"
)

// readXMP takes the ids of the file itself and of its stated source. Ids of
// ingredients and earlier versions have the same names further down, so the
// place in the tree decides.
func readXMP(b []byte) (p packet) {
	d := xml.NewDecoder(bytes.NewReader(b[:min(len(b), maxText)]))
	d.Strict = false
	var stack []xml.Name
	set := func(to *string, value string) {
		if value = strings.TrimSpace(value); *to == "" && len(value) >= 8 && len(value) <= 256 {
			*to = value
		}
	}
	// under returns the property that encloses a value, if any.
	under := func(names []xml.Name) (outer string) {
		for _, n := range names {
			if n.Space == nsMM {
				return n.Local
			}
		}
		return ""
	}
	take := func(outer string, n xml.Name, value string) {
		switch {
		case outer == "" && n.Space == nsMM && n.Local == "DocumentID":
			set(&p.document, value)
		case outer == "" && n.Space == nsMM && n.Local == "InstanceID":
			set(&p.instance, value)
		case outer == "" && n.Space == nsMM && n.Local == "DerivedFrom", outer == "" && n.Space == nsRaw && n.Local == "RawFileName":
			if value = strings.TrimSpace(value); p.raw == "" && len(value) <= 1024 {
				p.raw = value
			}
		case outer == "DerivedFrom" && n.Space == nsRef && n.Local == "documentID":
			set(&p.fromDocument, value)
		case outer == "DerivedFrom" && n.Space == nsRef && n.Local == "instanceID":
			set(&p.fromInstance, value)
		}
	}
	for range 50000 {
		token, err := d.Token()
		if err != nil {
			return p
		}
		switch t := token.(type) {
		case xml.StartElement:
			if len(stack) > 64 {
				return p
			}
			stack = append(stack, t.Name)
			for _, a := range t.Attr {
				take(under(stack), a.Name, a.Value)
			}
		case xml.EndElement:
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		case xml.CharData:
			if n := len(stack); n > 0 && len(bytes.TrimSpace(t)) > 0 {
				take(under(stack[:n-1]), stack[n-1], string(t))
			}
		}
	}
	return p
}

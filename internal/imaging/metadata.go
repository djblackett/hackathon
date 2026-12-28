package imaging

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"encoding/xml"
	"io"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"golang.org/x/text/encoding/charmap"
	xunicode "golang.org/x/text/encoding/unicode"
)

const (
	maxFieldBytes = 512
	maxFields     = 24
	maxBlock      = 256 << 10 // per embedded metadata block
)

type details struct {
	o      *evidence.ImageObserved
	fields []evidence.ImageField
	packet []byte // the first XMP packet, for Embedded
	tiff   []byte // the first EXIF block, for Embedded
}

// text accepts UTF-8, falling back to Windows-1252 as older cameras and
// editors wrote it. Control characters are dropped.
func text(b []byte) string {
	b = bytes.TrimRight(b[:min(len(b), 4*maxFieldBytes)], "\x00 ")
	if !utf8.Valid(b) {
		b, _ = charmap.Windows1252.NewDecoder().Bytes(b)
	}
	s := strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return ' '
		}
		if unicode.IsControl(r) || r == utf8.RuneError {
			return -1
		}
		return r
	}, string(b))
	return evidence.Clip(strings.Join(strings.Fields(s), " "), maxFieldBytes)
}

func (d *details) add(source string, value []byte) {
	s := text(value)
	if s == "" || len(d.fields) >= maxFields {
		return
	}
	for _, f := range d.fields {
		if f.Source == source {
			return
		}
	}
	d.fields = append(d.fields, evidence.ImageField{Source: source, Text: s})
}

func set(dst *string, value []byte) {
	if *dst == "" {
		*dst = text(value)
	}
}

// read collects stored metadata. Coordinates, names of people, serial numbers
// and thumbnails are deliberately not copied.
func (d *details) read(format string, b []byte) {
	switch format {
	case "jpeg":
		segments(b, func(m byte, body []byte) {
			switch {
			case m == 0xe1 && bytes.HasPrefix(body, []byte("Exif\x00\x00")):
				d.exif(body[6:])
			case m == 0xe1 && bytes.HasPrefix(body, []byte("http://ns.adobe.com/xap/1.0/\x00")):
				d.xmp(body[29:])
			case m == 0xed && bytes.HasPrefix(body, []byte("Photoshop 3.0\x00")):
				d.iptc(body[14:])
			case m == 0xfe:
				d.add("jpeg:comment", body)
			}
		})
	case "png":
		pngChunks(b, func(id string, body []byte) bool {
			switch id {
			case "eXIf":
				d.exif(body)
			case "tEXt", "zTXt", "iTXt":
				d.pngText(id, body)
			}
			return true
		})
	case "webp":
		if len(b) > 12 {
			chunks(b[12:], func(id string, body []byte) {
				switch id {
				case "EXIF":
					d.exif(bytes.TrimPrefix(body, []byte("Exif\x00\x00")))
				case "XMP ":
					d.xmp(body)
				}
			})
		}
	case "tiff":
		d.exif(b)
	case "heif", "avif":
		// Item locations need a full box parser. The payloads are recognisable.
		head := b[:min(len(b), 4<<20)]
		for _, order := range []string{"II*\x00", "MM\x00*"} {
			if i := bytes.Index(head, []byte(order)); i >= 0 {
				d.exif(head[i:])
				break
			}
		}
		if i := bytes.Index(head, []byte("<x:xmpmeta")); i >= 0 {
			d.xmp(head[i:])
		}
	case "gif":
		gifBlocks(b, d)
	}
}

func pngChunks(b []byte, visit func(id string, body []byte) bool) {
	for b = b[min(8, len(b)):]; len(b) >= 8; {
		n := int(binary.BigEndian.Uint32(b))
		id, body := string(b[4:8]), b[8:]
		if n < 0 || n > len(body) {
			visit(id, body)
			return
		}
		if !visit(id, body[:n]) || id == "IEND" {
			return
		}
		b = body[min(n+4, len(body)):]
	}
}

func inflate(b []byte) []byte {
	r, err := zlib.NewReader(bytes.NewReader(b))
	if err != nil {
		return nil
	}
	defer r.Close()
	out, _ := io.ReadAll(io.LimitReader(r, maxBlock))
	return out
}

func (d *details) pngText(id string, body []byte) {
	key, value, ok := bytes.Cut(body, []byte{0})
	if !ok || len(key) == 0 || len(key) > 79 {
		return
	}
	switch id {
	case "zTXt":
		if len(value) < 1 {
			return
		}
		value = inflate(value[1:])
	case "iTXt":
		if len(value) < 2 {
			return
		}
		compressed := value[0] == 1
		value = value[2:]
		for range 2 { // language and translated keyword
			if _, value, ok = bytes.Cut(value, []byte{0}); !ok {
				return
			}
		}
		if compressed {
			value = inflate(value)
		}
	}
	switch name := string(key); name {
	case "Title", "Description", "Comment":
		d.add("png:"+name, value)
	case "Software":
		set(&d.o.Software, value)
	case "Creation Time":
		d.captured(string(value))
	case "XML:com.adobe.xmp":
		d.xmp(value)
	}
}

func (d *details) captured(s string) {
	if d.o.Captured != "" {
		return
	}
	s = strings.TrimSpace(strings.TrimRight(s, "\x00"))
	for _, layout := range []string{"2006:01:02 15:04:05", time.RFC3339, "2006-01-02T15:04:05"} {
		if t, err := time.Parse(layout, s); err == nil && t.Year() > 1970 {
			d.o.Captured = t.Format("2006-01-02T15:04:05")
			return
		}
	}
}

// exif reads a TIFF directory structure with fixed bounds.
func (d *details) exif(b []byte) {
	if d.tiff == nil {
		d.tiff = b
	}
	if len(b) < 8 {
		return
	}
	var order binary.ByteOrder = binary.LittleEndian
	if b[0] == 'M' {
		order = binary.BigEndian
	} else if b[0] != 'I' {
		return
	}
	var walk func(offset uint32, depth int)
	walk = func(offset uint32, depth int) {
		if uint64(offset)+2 > uint64(len(b)) || depth > 1 {
			return
		}
		n := min(int(order.Uint16(b[offset:])), 256)
		for i := range n {
			at := uint64(offset) + 2 + 12*uint64(i)
			if at+12 > uint64(len(b)) {
				return
			}
			e := b[at : at+12]
			tag, kind, count := order.Uint16(e), order.Uint16(e[2:]), uint64(order.Uint32(e[4:]))
			value := e[8:12]
			if kind == 1 || kind == 2 || kind == 7 { // bytes and text
				if count > 4 {
					start := uint64(order.Uint32(e[8:]))
					if start >= uint64(len(b)) {
						continue
					}
					value = b[start:min(start+count, uint64(len(b)))]
				} else {
					value = value[:count]
				}
			}
			switch tag {
			case 0x010e:
				d.add("exif:ImageDescription", value)
			case 0x010f:
				set(&d.o.CameraMake, value)
			case 0x0110:
				set(&d.o.CameraModel, value)
			case 0x0112:
				if v := order.Uint16(e[8:]); v >= 1 && v <= 8 && d.o.Orientation == 0 {
					d.o.Orientation = int(v)
				}
			case 0x0131:
				set(&d.o.Software, value)
			case 0x9003:
				d.captured(string(value))
			case 0x829a, 0x829d, 0x8827:
				d.o.Exposure = true
			case 0x8825:
				d.o.HasLocation = true
			case 0x9c9b, 0x9c9f: // Windows title and subject
				wide, err := xunicode.UTF16(xunicode.LittleEndian, xunicode.IgnoreBOM).NewDecoder().Bytes(value[:min(len(value), 4*maxFieldBytes)&^1])
				if err == nil {
					d.add(map[uint16]string{0x9c9b: "exif:XPTitle", 0x9c9f: "exif:XPSubject"}[tag], wide)
				}
			case 0x8769:
				walk(order.Uint32(e[8:]), depth+1)
			}
		}
	}
	walk(order.Uint32(b[4:]), 0)
}

func (d *details) xmp(b []byte) {
	if d.packet == nil {
		d.packet = b
	}
	dec := xml.NewDecoder(bytes.NewReader(b[:min(len(b), maxBlock)]))
	dec.Strict = false
	want := func(n xml.Name) string {
		switch {
		case strings.Contains(n.Space, "purl.org/dc/elements") && (n.Local == "title" || n.Local == "description"):
			return "xmp:" + n.Local
		case strings.Contains(n.Space, "photoshop") && n.Local == "Headline":
			return "xmp:headline"
		}
		return ""
	}
	inside := ""
	for range 20000 {
		token, err := dec.Token()
		if err != nil {
			return
		}
		switch t := token.(type) {
		case xml.StartElement:
			if s := want(t.Name); s != "" {
				inside = s
			}
			for _, a := range t.Attr {
				if s := want(a.Name); s != "" {
					d.add(s, []byte(a.Value))
				}
			}
		case xml.EndElement:
			if want(t.Name) != "" {
				inside = ""
			}
		case xml.CharData:
			if inside != "" {
				d.add(inside, t) // the first language is the default
			}
		}
	}
}

// iptc reads the caption fields older photo software stored.
func (d *details) iptc(b []byte) {
	for len(b) >= 12 && string(b[:4]) == "8BIM" {
		id := binary.BigEndian.Uint16(b[4:])
		name := int(b[6]) + 1
		at := 6 + name + name&1
		if at+4 > len(b) {
			return
		}
		n := int(binary.BigEndian.Uint32(b[at:]))
		body := b[at+4:]
		if n < 0 || n > len(body) {
			return
		}
		b = body[min(n+n&1, len(body)):]
		if id != 0x0404 {
			continue
		}
		for rec := body[:n]; len(rec) >= 5 && rec[0] == 0x1c; {
			size := int(binary.BigEndian.Uint16(rec[3:]))
			if size > len(rec)-5 {
				return
			}
			if source := map[byte]string{5: "iptc:title", 105: "iptc:headline", 120: "iptc:caption"}[rec[2]]; rec[1] == 2 && source != "" {
				d.add(source, rec[5:5+size])
			}
			rec = rec[5+size:]
		}
	}
}

// gifBlocks counts frames and reads the first comment.
func gifBlocks(b []byte, d *details) {
	if len(b) < 13 {
		return
	}
	i := 13
	if b[10]&0x80 != 0 {
		i += 3 << (b[10]&7 + 1)
	}
	body := func() (out []byte) {
		for i < len(b) && b[i] != 0 {
			end := min(i+1+int(b[i]), len(b))
			if len(out) < maxFieldBytes {
				out = append(out, b[i+1:end]...)
			}
			i = end
		}
		i++
		return out
	}
	for i+1 < len(b) {
		switch b[i] {
		case 0x21:
			label := b[i+1]
			i += 2
			if data := body(); label == 0xfe {
				d.add("gif:comment", data)
			}
		case 0x2c:
			if i+10 > len(b) {
				return
			}
			d.o.Frames++
			packed := b[i+9]
			i += 11 // descriptor and code size
			if packed&0x80 != 0 {
				i += 3 << (packed&7 + 1)
			}
			body()
		default:
			return
		}
	}
}

// Descriptions written by devices and software for every picture.
var stock = regexp.MustCompile(`(?i)^(?:.{0,12}digital (?:still )?camera|sony dsc|sdr|hdr|edf|dav|cof|vsco|jpeg|image|picture|photo|untitled|default|screenshot|sample|test|my great logo|created (?:with|by|using)\b.*|.*\b(?:gd-jpeg|exif_|lavc|imagemagick|handmade software|file written by|photoshop|illustrator|processed by|generated by|optimi[sz]ed by)\b.*|charset=.*|[\w.-]{1,4})$`)

// cameraName joins make and model, which many cameras already combine.
func cameraName(o *evidence.ImageObserved) string {
	if strings.HasPrefix(strings.ToLower(o.CameraModel), strings.ToLower(o.CameraMake)) {
		return o.CameraModel
	}
	return strings.TrimSpace(o.CameraMake + " " + o.CameraModel)
}

// Facts returns the parts of an analysis that may contribute to a name.
//
// Only descriptive text stored in the file qualifies. Measurements, colours,
// hashes and inferred categories say what kind of picture this is and never
// which one, so they stay out. Camera and date form a generic label.
func Facts(a evidence.ImageAnalysis) []evidence.Fact {
	var out []evidence.Fact
	for _, f := range a.Embedded {
		reliability := 0.0
		switch f.Source {
		case "xmp:title", "iptc:title", "iptc:headline", "xmp:headline", "png:Title", "exif:XPTitle":
			reliability = 1
		case "xmp:description", "iptc:caption", "png:Description", "exif:ImageDescription", "exif:XPSubject":
			reliability = .75
		default: // comments are nearly always written by software
			continue
		}
		if stock.MatchString(f.Text) || !evidence.Meaningful(f.Text) {
			continue
		}
		out = append(out, evidence.Fact{Producer: "image:" + f.Source, Role: evidence.RoleTitle, Origin: evidence.OriginEmbedded, Text: f.Text, Reliability: reliability})
	}
	if o := a.Observed; o != nil && (o.CameraModel != "" || o.CameraMake != "") {
		day, _, _ := strings.Cut(o.Captured, "T")
		out = append(out, evidence.Fact{Producer: "image:camera", Role: evidence.RoleLabel, Origin: evidence.OriginEmbedded, Reliability: 1, Text: strings.TrimSpace(day + " " + cameraName(o))})
	}
	return out
}

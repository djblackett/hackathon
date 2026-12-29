package doctext

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"io"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ledongthuc/pdf"

	"github.com/djblackett/bootdev-hackathon/internal/textprint"
)

const (
	mostMarks   = 4096
	mostEarlier = 16
	mostPacket  = 1 << 20
)

// moment reads the times that Office and OpenDocument files hold.
func moment(s string) int64 {
	for _, layout := range []string{time.RFC3339, "2006-01-02T15:04:05"} {
		if t, err := time.Parse(layout, strings.TrimSpace(s)); err == nil && t.Year() > 1980 {
			return t.Unix()
		}
	}
	return 0
}

// stored reads what a container keeps about its own history. Nothing of it is
// needed for the text, so whatever cannot be read is left out.
func (s *sink) stored(e *entries) {
	out := &s.doc.Stored
	inside := ""
	for _, name := range []string{"docProps/core.xml", "meta.xml"} {
		if e.files[name] == nil {
			continue
		}
		var found textprint.Stored
		err := e.walk(name, func(_ *xml.Decoder, t xml.Token) error {
			switch t := t.(type) {
			case xml.StartElement:
				inside = t.Name.Local
			case xml.EndElement:
				inside = ""
			case xml.CharData:
				switch inside {
				case "revision", "editing-cycles":
					found.Edits, _ = strconv.Atoi(strings.TrimSpace(string(t)))
				case "modified", "date":
					found.Saved = moment(string(t))
				}
			}
			return nil
		})
		if err == nil {
			out.Edits, out.Saved = max(found.Edits, 0), found.Saved
		}
	}
	if e.files["word/settings.xml"] == nil {
		return
	}
	var marks []string
	if e.walk("word/settings.xml", func(_ *xml.Decoder, t xml.Token) error {
		if t, ok := t.(xml.StartElement); ok && t.Name.Local == "rsid" && len(marks) < mostMarks {
			marks = append(marks, attr(t, "val"))
		}
		return nil
	}) == nil {
		out.Marks = tidyMarks(marks)
	}
}

func tidyMarks(m []string) []string {
	slices.Sort(m)
	return slices.DeleteFunc(slices.Compact(m), func(s string) bool { return s == "" })
}

var (
	instance = regexp.MustCompile(`(?:xmpMM:InstanceID|stEvt:instanceID)(?:="|>)\s*([A-Za-z0-9:.-]{8,100})`)
	endMark  = []byte("%%EOF")
	xmpMark  = []byte("<x:xmpmeta")
)

// storedPDF finds the states of a PDF before each later save. Programs append
// to a PDF, so an earlier state is an exact beginning of the file.
func (s *sink) storedPDF(f *os.File, size int64, r *pdf.Reader) {
	out := &s.doc.Stored
	func() {
		defer func() { _ = recover() }() // the library panics on damaged objects
		if v := strings.TrimPrefix(r.Trailer().Key("Info").Key("ModDate").RawString(), "D:"); len(v) >= 14 {
			if t, err := time.Parse("20060102150405", v[:14]); err == nil && t.Year() > 1980 {
				zone := 0
				if z := strings.ReplaceAll(v[14:], "'", ""); len(z) >= 3 && (z[0] == '+' || z[0] == '-') {
					h, _ := strconv.Atoi(z[1:3])
					if zone = h * 3600; z[0] == '-' {
						zone = -zone
					}
				}
				out.Saved = t.Unix() - int64(zone)
			}
		}
	}()
	var cuts []int64
	var marks []string
	const step = 1 << 20
	buf := make([]byte, step+64)
	for at := int64(0); at < size && s.ctx.Err() == nil; at += step {
		n, _ := f.ReadAt(buf, at)
		b := buf[:n]
		for i := 0; ; {
			j := bytes.Index(b[i:], endMark)
			if j < 0 || i+j >= step {
				break
			}
			i += j + len(endMark)
			end := at + int64(i)
			ends := []int64{end}
			for k := i; k < min(i+2, len(b)) && (b[k] == '\r' || b[k] == '\n'); k++ {
				ends = append(ends, at+int64(k)+1)
			}
			if len(cuts) < 3*mostEarlier {
				cuts = append(cuts, ends...)
			}
		}
		if j := bytes.Index(b, xmpMark); j >= 0 && j < step && len(marks) < mostMarks {
			packet := make([]byte, min(mostPacket, size-at-int64(j)))
			n, _ := f.ReadAt(packet, at+int64(j))
			packet = packet[:n]
			if e := bytes.Index(packet, []byte("</x:xmpmeta>")); e >= 0 {
				packet = packet[:e]
			}
			for _, m := range instance.FindAllSubmatch(packet, mostMarks) {
				marks = append(marks, string(m[1]))
			}
		}
	}
	out.Marks = tidyMarks(marks)
	h := sha256.New()
	in := io.NewSectionReader(f, 0, size)
	done := int64(0)
	for _, c := range cuts {
		if c >= size || c <= done || s.ctx.Err() != nil {
			continue
		}
		if _, err := io.CopyN(h, in, c-done); err != nil {
			return
		}
		done = c
		out.Earlier = append(out.Earlier, hex.EncodeToString(h.Sum(nil)))
	}
}

package filetype

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/richardlehane/mscfb"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/unicode"

	"github.com/djblackett/bootdev-hackathon/internal/source"
)

func validPDFHeader(b []byte) bool {
	return len(b) >= 8 && string(b[:5]) == "%PDF-" && (b[5] == '1' || b[5] == '2') && b[6] == '.' && b[7] >= '0' && b[7] <= '9'
}
func signature(b []byte) (string, string) {
	if len(b) < 12 {
		return "", ""
	}
	switch {
	case bytes.HasPrefix(b, []byte("\xff\xd8\xff")) && b[3] >= 0xc0:
		return "image", "jpg"
	case bytes.HasPrefix(b, []byte("\x89PNG\r\n\x1a\n")) && len(b) >= 24 && string(b[12:16]) == "IHDR":
		return "image", "png"
	case string(b[:6]) == "GIF87a" || string(b[:6]) == "GIF89a":
		return "image", "gif"
	case string(b[:4]) == "II*\x00" && binary.LittleEndian.Uint32(b[4:]) >= 8 || string(b[:4]) == "MM\x00*" && binary.BigEndian.Uint32(b[4:]) >= 8:
		return "image", "tiff"
	case string(b[:4]) == "RIFF" && binary.LittleEndian.Uint32(b[4:]) >= 4:
		switch string(b[8:12]) {
		case "WAVE":
			return "media", "wav"
		case "AVI ":
			return "media", "avi"
		case "WEBP":
			return "image", "webp"
		}
	case string(b[:4]) == "fLaC" && len(b) >= 42 && b[4]&127 == 0 && string(b[5:8]) == "\x00\x00\x22":
		return "media", "flac"
	case string(b[4:8]) == "ftyp" && binary.BigEndian.Uint32(b) >= 12 && binary.BigEndian.Uint32(b) <= uint32(len(b)):
		switch string(b[8:12]) {
		case "qt  ":
			return "media", "mov"
		case "M4A ":
			return "media", "m4a"
		case "isom", "iso2", "mp41", "mp42", "avc1", "M4V ":
			return "media", "mp4"
		case "avif":
			return "image", "avif"
		}
	case string(b[:4]) == "\x1a\x45\xdf\xa3" && bytes.Contains(b, []byte("matroska")):
		return "media", "mkv"
	case string(b[:3]) == "ID3" && b[3] >= 2 && b[3] <= 4:
		n := 10
		for _, v := range b[6:10] {
			if v >= 128 {
				return "", ""
			}
			n = (n-10)*128 + int(v) + 10
		}
		if n < len(b) {
			b = b[n:]
		} else {
			return "", ""
		}
	}
	if len(b) >= 4 && b[0] == 255 && b[1]&0xe6 == 0xe2 && b[1]&0x18 != 8 && b[2]>>4 != 0 && b[2]>>4 != 15 && b[2]&12 != 12 {
		return "media", "mp3"
	}
	return "", ""
}

func legacySubtype(f source.File) (sub string, damaged bool) {
	defer func() {
		if recover() != nil {
			sub = ""
			damaged = true
		}
	}()
	st, err := f.Stat()
	if err != nil || st.Size() > 64<<20 {
		return "", false
	}
	r, err := mscfb.New(f)
	if err != nil {
		return partialDirectory(f), true
	}
	for _, entry := range r.File {
		if len(entry.Path) > 0 {
			continue
		}
		kind := streamKind(entry.Name)
		if kind == "" {
			continue
		}
		if sub != "" && sub != kind {
			return "", false
		}
		sub = kind
	}
	return sub, false
}

// An unreadable FAT can leave the first directory sector intact. Only
// recognize an exact root child stream. Never follow chains or read bodies.
func partialDirectory(f source.File) string {
	var header [512]byte
	if _, err := f.ReadAt(header[:], 0); err != nil {
		return ""
	}
	le := binary.LittleEndian
	shift := le.Uint16(header[30:])
	if le.Uint16(header[28:]) != 0xfffe || (shift != 9 && shift != 12) {
		return ""
	}
	start := int64(le.Uint32(header[48:])) + 1
	var dir [4096]byte
	size := 1 << shift
	if _, err := f.ReadAt(dir[:size], start<<shift); err != nil || dir[66] != 5 {
		return ""
	}
	index := le.Uint32(dir[76:])
	if index == 0 || index >= uint32(size/128) {
		return ""
	}
	entry := dir[index*128:][:128]
	n := le.Uint16(entry[64:])
	if entry[66] != 2 || n < 4 || n > 64 || n%2 != 0 || le.Uint16(entry[n-2:]) != 0 {
		return ""
	}
	var name strings.Builder
	for pos := 0; pos < int(n)-2; pos += 2 {
		c := le.Uint16(entry[pos:])
		if c > 127 {
			return ""
		}
		name.WriteByte(byte(c))
	}
	return streamKind(name.String())
}

func streamKind(name string) string {
	switch name {
	case "WordDocument":
		return "doc"
	case "Workbook", "Book":
		return "xls"
	case "PowerPoint Document":
		return "ppt"
	}
	return ""
}

// Decode accepts only BOM-marked UTF-16 and conservative Western text as
// alternatives to UTF-8. A sample may end inside one encoded character.
func Decode(b []byte, partial bool) ([]byte, string) {
	if len(b) >= 2 && (string(b[:2]) == "\xff\xfe" || string(b[:2]) == "\xfe\xff") {
		if partial && len(b)%2 == 1 {
			b = b[:len(b)-1]
		}
		order, name := unicode.LittleEndian, "utf-16le"
		if b[0] == 0xfe {
			order, name = unicode.BigEndian, "utf-16be"
		}
		decoded, err := unicode.UTF16(order, unicode.ExpectBOM).NewDecoder().Bytes(b)
		if err == nil && !mostlyBinary(decoded) {
			return decoded, name
		}
		return b, ""
	}
	b = bytes.TrimPrefix(b, []byte("\xef\xbb\xbf"))
	if mostlyBinary(b) {
		return b, ""
	}
	if partial {
		for i := len(b) - 1; i >= 0 && i >= len(b)-3; i-- {
			if utf8.RuneStart(b[i]) {
				if !utf8.FullRune(b[i:]) {
					b = b[:i]
				}
				break
			}
		}
	}
	if utf8.Valid(b) {
		return b, "utf-8"
	}
	if len(b) >= 6 && (bytes.ContainsAny(b, " \t\n") || bytes.HasPrefix(b, []byte("{\\rtf"))) {
		decoded, err := charmap.Windows1252.NewDecoder().Bytes(b)
		if err == nil && !bytes.Contains(decoded, []byte("�")) {
			return decoded, "windows-1252"
		}
	}
	return b, ""
}

func ReadText(path string, limit int) (string, string, bool, error) {
	f, err := source.Open(path)
	if err != nil {
		return "", "", false, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, int64(limit)+1))
	truncated := len(b) > limit
	data, enc := Decode(b[:min(limit, len(b))], truncated)
	if enc == "" {
		if err == nil {
			err = errors.New("unrecognized text encoding")
		}
		return "", "", truncated, err
	}
	return strings.ReplaceAll(strings.ReplaceAll(string(data), "\r\n", "\n"), "\r", "\n"), enc, truncated, err
}

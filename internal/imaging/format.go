package imaging

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"math"
	"strings"

	"golang.org/x/image/bmp"
	"golang.org/x/image/tiff"
	"golang.org/x/image/webp"
)

// codec is one local decoder. Formats without one are identified only.
type codec struct {
	config func(io.Reader) (image.Config, error)
	decode func(io.Reader) (image.Image, error)
}

var codecs = map[string]codec{
	"jpeg": {jpeg.DecodeConfig, jpeg.Decode},
	"png":  {png.DecodeConfig, png.Decode},
	"gif":  {gif.DecodeConfig, gif.Decode},
	"webp": {webp.DecodeConfig, decodeWebP},
	"tiff": {tiff.DecodeConfig, tiff.Decode},
	"bmp":  {bmp.DecodeConfig, bmp.Decode},
}

// Sniff identifies a picture from its first bytes. It checks more than the
// magic number where that is short enough to occur by chance.
func Sniff(b []byte) string {
	le, be := binary.LittleEndian, binary.BigEndian
	has := func(prefix string) bool { return bytes.HasPrefix(b, []byte(prefix)) }
	switch {
	case has("\xff\xd8\xff"):
		return "jpeg"
	case has("\x89PNG\r\n\x1a\n"):
		return "png"
	case has("GIF87a"), has("GIF89a"):
		return "gif"
	case has("RIFF") && len(b) >= 12 && string(b[8:12]) == "WEBP":
		return "webp"
	case len(b) >= 8 && (has("II*\x00") && le.Uint32(b[4:]) >= 8 || has("MM\x00*") && be.Uint32(b[4:]) >= 8):
		return "tiff"
	case has("BM") && len(b) >= 30 && le.Uint32(b[6:]) == 0:
		size, offset, planes, depth := le.Uint32(b[14:]), le.Uint32(b[10:]), le.Uint16(b[26:]), le.Uint16(b[28:])
		if size >= 40 && size <= 124 && offset >= 14+size && planes == 1 && depth <= 32 {
			return "bmp"
		}
	case has("\x00\x00\x01\x00") && len(b) >= 22:
		n := int(le.Uint16(b[4:]))
		if n > 0 && n <= 256 && b[9] == 0 && le.Uint32(b[14:]) >= 40 && le.Uint32(b[18:]) >= uint32(6+16*n) {
			return "ico"
		}
	case len(b) >= 16 && string(b[4:8]) == "ftyp":
		size := min(int(be.Uint32(b)), len(b), 256)
		format := ""
		for i := 8; i+4 <= size; i += 4 {
			switch string(b[i : i+4]) {
			case "avif", "avis":
				return "avif"
			case "heic", "heix", "hevc", "hevx", "heim", "heis":
				format = "heif"
			}
		}
		if format == "" && strings.HasPrefix(string(b[8:12]), "mif") {
			format = "heif"
		}
		return format
	}
	return ""
}

// Extension is the usual suffix for a format.
func Extension(format string) string {
	switch format {
	case "jpeg":
		return "jpg"
	case "heif":
		return "heic"
	}
	return format
}

// chunks walks RIFF chunks. A clipped final chunk is passed as it is.
func chunks(b []byte, visit func(id string, body []byte)) {
	for len(b) >= 8 {
		n := int(binary.LittleEndian.Uint32(b[4:]))
		body := b[8:]
		if n < 0 || n >= len(body) {
			visit(string(b[:4]), body)
			return
		}
		visit(string(b[:4]), body[:n])
		b = body[min(n+n&1, len(body)):]
	}
}

func chunk(id string, body []byte) []byte {
	out := binary.LittleEndian.AppendUint32([]byte(id), uint32(len(body)))
	out = append(out, body...)
	if len(body)&1 == 1 {
		out = append(out, 0)
	}
	return out
}

// decodeWebP expands lossy WebP to the full range that image.YCbCr implies.
// The library returns luma as stored, 16-235, which would read as grey.
func decodeWebP(r io.Reader) (image.Image, error) {
	m, err := webp.Decode(r)
	if err != nil {
		return m, err
	}
	var planes *image.YCbCr
	switch m := m.(type) {
	case *image.YCbCr:
		planes = m
	case *image.NYCbCrA:
		planes = &m.YCbCr
	default:
		return m, nil
	}
	for i, v := range planes.Y {
		planes.Y[i] = fullLuma[v]
	}
	for _, plane := range [][]uint8{planes.Cb, planes.Cr} {
		for i, v := range plane {
			plane[i] = fullChroma[v]
		}
	}
	return m, nil
}

var fullLuma, fullChroma = func() (luma, chroma [256]uint8) {
	for i := range 256 {
		luma[i] = uint8(min(255, max(0, math.Round(float64(i-16)*255/219))))
		chroma[i] = uint8(min(255, max(0, math.Round(128+float64(i-128)*255/224))))
	}
	return
}()

// webpFrame rewraps the first frame of an animation as a still picture.
func webpFrame(b []byte) (still []byte, frames int) {
	if len(b) < 12 {
		return nil, 0
	}
	chunks(b[12:], func(id string, body []byte) {
		if id != "ANMF" || len(body) < 16 {
			return
		}
		if frames++; frames > 1 {
			return
		}
		header := make([]byte, 10)
		copy(header[4:], body[6:12]) // width and height, each minus one
		var parts []byte
		chunks(body[16:], func(id string, part []byte) {
			if id == "ALPH" {
				header[0] = 1 << 4
			}
			if id == "ALPH" || id == "VP8 " || id == "VP8L" {
				parts = append(parts, chunk(id, part)...)
			}
		})
		still = chunk("RIFF", append(append([]byte("WEBP"), chunk("VP8X", header)...), parts...))
	})
	return still, frames
}

// iconPicture extracts the largest entry. Bitmap entries lack a file header
// and state twice their height, because a mask follows the pixels.
func iconPicture(b []byte) (data []byte, format string, w, h, entries int) {
	le := binary.LittleEndian
	entries = int(le.Uint16(b[4:]))
	for i := range entries {
		if 6+16*(i+1) > len(b) {
			break
		}
		e := b[6+16*i:][:16]
		ew, eh := int(e[0]), int(e[1])
		if ew == 0 {
			ew = 256
		}
		if eh == 0 {
			eh = 256
		}
		if ew*eh <= w*h {
			continue
		}
		w, h = ew, eh
		size, offset := uint64(le.Uint32(e[8:])), uint64(le.Uint32(e[12:]))
		if offset >= uint64(len(b)) {
			data = nil
			continue
		}
		data = b[offset:min(offset+size, uint64(len(b)))]
	}
	if Sniff(data) == "png" {
		return data, "png", w, h, entries
	}
	if len(data) < 40 {
		return nil, "", w, h, entries
	}
	header, depth, used := le.Uint32(data), le.Uint16(data[14:]), le.Uint32(data[32:])
	if header != 40 || depth > 32 || used > 256 {
		return nil, "", w, h, entries
	}
	if depth <= 8 && used == 0 {
		used = 1 << depth
	}
	out := le.AppendUint32([]byte("BM"), uint32(14+len(data)))
	out = le.AppendUint32(append(out, 0, 0, 0, 0), 14+header+4*used)
	out = append(out, data...)
	le.PutUint32(out[14+8:], le.Uint32(data[8:])/2)
	return out, "bmp", w, h, entries
}

// itemSize returns the largest picture described in a HEIF or AVIF header.
// Tiled pictures describe each tile as well as the whole grid.
func itemSize(b []byte) (w, h int) {
	b = b[:min(len(b), 1<<20)]
	for {
		i := bytes.Index(b, []byte("ispe\x00\x00\x00\x00"))
		if i < 0 || len(b) < i+16 {
			return w, h
		}
		ew, eh := int(binary.BigEndian.Uint32(b[i+8:])), int(binary.BigEndian.Uint32(b[i+12:]))
		if ew < 1<<20 && eh < 1<<20 && ew*eh > w*h {
			w, h = ew, eh
		}
		b = b[i+16:]
	}
}

// jpegLayout is what the marker segments say before any entropy decoding.
type jpegLayout struct {
	progressive bool
	samples     float64 // stored samples per pixel, after chroma subsampling
	scans       []int   // offset of every scan header
	ended       bool
}

// segments walks JPEG markers and passes each metadata segment to visit.
func segments(b []byte, visit func(marker byte, body []byte)) jpegLayout {
	l := jpegLayout{samples: 3}
	for i := 2; i+4 <= len(b); {
		if b[i] != 0xff {
			i++ // entropy-coded data
			continue
		}
		m := b[i+1]
		switch {
		case m == 0xff:
			i++
			continue
		case m == 0, m == 1, m >= 0xd0 && m <= 0xd7:
			i += 2
			continue
		case m == 0xd9:
			l.ended = true
			return l
		}
		n := int(binary.BigEndian.Uint16(b[i+2:]))
		if n < 2 {
			return l
		}
		body := b[i+4 : min(max(i+4, i+2+n), len(b))]
		switch {
		case m == 0xda:
			l.scans = append(l.scans, i)
		case m >= 0xc0 && m <= 0xcf && m != 0xc4 && m != 0xc8 && m != 0xcc:
			l.progressive = m == 0xc2
			if len(body) >= 6 && len(body) >= 6+3*int(body[5]) && body[5] > 0 {
				sum, wide, high := 0, 1, 1
				for c := range int(body[5]) {
					ch, cv := int(body[7+3*c]>>4), int(body[7+3*c]&15)
					sum += ch * cv
					wide, high = max(wide, ch), max(high, cv)
				}
				l.samples = float64(sum) / float64(wide*high)
			}
		case m >= 0xe0 && m <= 0xef, m == 0xfe:
			visit(m, body)
		}
		i += 2 + n
	}
	l.ended = l.ended || bytes.HasSuffix(b, []byte("\xff\xd9"))
	return l
}

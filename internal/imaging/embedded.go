package imaging

import (
	"bytes"
	"encoding/binary"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
)

// Embedded returns what a picture stores besides its pixels: the XMP packet,
// and the thumbnail that cameras put into EXIF. Neither is decoded. Nothing of
// it reaches an analysis or a name.
func Embedded(format string, b []byte) (xmp, thumbnail []byte) {
	d := details{o: &evidence.ImageObserved{}}
	d.read(format, b)
	return d.packet[:min(len(d.packet), maxBlock)], exifThumbnail(d.tiff)
}

// exifThumbnail finds the JPEG that the second directory points to.
func exifThumbnail(b []byte) []byte {
	if len(b) < 8 {
		return nil
	}
	var order binary.ByteOrder = binary.LittleEndian
	if b[0] == 'M' {
		order = binary.BigEndian
	} else if b[0] != 'I' {
		return nil
	}
	entries := func(at uint64) (n, end uint64) {
		if at+2 > uint64(len(b)) {
			return 0, 0
		}
		n = uint64(order.Uint16(b[at:]))
		end = at + 2 + 12*n
		if end+4 > uint64(len(b)) {
			return 0, 0
		}
		return n, end
	}
	_, end := entries(uint64(order.Uint32(b[4:])))
	if end == 0 {
		return nil
	}
	second := uint64(order.Uint32(b[end:]))
	if second == 0 {
		return nil
	}
	n, _ := entries(second)
	var offset, size uint64
	for i := range n {
		e := b[second+2+12*i:]
		switch order.Uint16(e) {
		case 0x0201:
			offset = uint64(order.Uint32(e[8:]))
		case 0x0202:
			size = uint64(order.Uint32(e[8:]))
		}
	}
	if offset == 0 || size == 0 || offset+size > uint64(len(b)) || Sniff(b[offset:offset+size]) != "jpeg" {
		return nil
	}
	return b[offset : offset+size]
}

// PNGText returns uncompressed text stored under the given keys.
func PNGText(b []byte, keys ...string) map[string]string {
	out := map[string]string{}
	pngChunks(b, func(id string, body []byte) bool {
		if id == "tEXt" {
			if key, value, ok := bytes.Cut(body, []byte{0}); ok {
				for _, k := range keys {
					if string(key) == k && out[k] == "" {
						out[k] = text(value)
					}
				}
			}
		}
		return true
	})
	return out
}

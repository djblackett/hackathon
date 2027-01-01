package imaging

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"image"
	"io"
	"slices"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"github.com/djblackett/bootdev-hackathon/internal/source"
)

// Opened is a decoded picture with what is needed to compare it.
type Opened struct {
	evidence.ImageAnalysis
	Picture image.Image // nil when nothing could be decoded; of a damaged file, the readable rows
	Profile string      // see Profile
}

// Open decodes a picture without measuring it.
func Open(ctx context.Context, path string, lim Limits) (Opened, error) {
	b, err := read(path, lim.FileBytes)
	if err != nil {
		return Opened{}, err
	}
	if int64(len(b)) > lim.FileBytes {
		format := Sniff(b)
		if format == "" {
			return Opened{ImageAnalysis: evidence.ImageAnalysis{Status: evidence.ImageUnknown}}, nil
		}
		return Opened{ImageAnalysis: evidence.ImageAnalysis{Format: format, Status: evidence.ImageLimited, Problem: "file exceeds the read limit"}}, nil
	}
	lim.Side = 0
	a, m := inspect(ctx, b, lim)
	return Opened{a, m, Profile(a.Format, b)}, nil
}

// read returns at most one byte more than limit.
func read(path string, limit int64) ([]byte, error) {
	f, err := source.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() {
		return nil, errors.New("not a regular file")
	}
	b := make([]byte, min(st.Size(), limit+1))
	_, err = io.ReadFull(f, b)
	return b, err
}

// Need estimates the memory for reading a picture, in bytes, from its header.
// It covers the file, the decoded pixels in the layout that the decoder uses,
// the coefficients of a progressive JPEG, and two more decodes, because repairs
// compare two and leave a third to be collected. It is 0 for files that will not be decoded.
func Need(path string, lim Limits) int64 {
	st, err := source.Stat(path)
	if err != nil || st.Size() > lim.FileBytes {
		return 0
	}
	for _, n := range []int64{prefix, lim.FileBytes} {
		b, err := read(path, n)
		if err != nil {
			return 0
		}
		need, err := needOf(b, lim)
		if err == nil {
			return st.Size() + need
		}
		if st.Size() <= n || !errors.Is(err, errHeader) {
			return 0
		}
	}
	return 0
}

func needOf(b []byte, lim Limits) (n int64, err error) {
	defer func() {
		if recover() != nil {
			n, err = 0, errHeader
		}
	}()
	format, data := Sniff(b), b
	switch format {
	case "webp":
		if still, frames := webpFrame(b); frames > 0 {
			data = still
		}
	case "ico":
		data, format, _, _, _ = iconPicture(b)
		if format == "" {
			return 0, errHeader // its entry can be past the part that was read
		}
	}
	cfg, _, err := prepare(context.Background(), format, data, lim)
	if err != nil {
		return 0, err
	}
	layout := jpegLayout{}
	if format == "jpeg" {
		layout = segments(data, func(byte, []byte) {})
	}
	return int64(3 * float64(cfg.Width) * float64(cfg.Height) * bytesPerPixel(format, cfg, layout)), nil
}

// Profile identifies how a file says that its colours are to be read: by an
// embedded colour profile or, in a PNG, by its colour chunks. It is empty when
// the file says nothing. The decoders ignore all of this.
func Profile(format string, b []byte) string {
	h := sha256.New()
	found := false
	add := func(kind string, body []byte) {
		found = true
		h.Write([]byte(kind))
		h.Write(binary.BigEndian.AppendUint32(nil, uint32(len(body))))
		h.Write(body)
	}
	switch format {
	case "jpeg":
		segments(b, func(m byte, body []byte) {
			if id := []byte("ICC_PROFILE\x00"); m == 0xe2 && bytes.HasPrefix(body, id) && len(body) > len(id)+2 {
				add("icc", body[len(id)+2:]) // without the numbering of the segments
			}
			if m == 0xee && bytes.HasPrefix(body, []byte("Adobe")) && len(body) >= 12 && body[11] != 1 {
				add("adobe", body[11:12]) // colours are not stored as usual
			}
		})
	case "png":
		pngChunks(b, func(id string, body []byte) bool {
			switch id {
			case "iCCP":
				if _, rest, ok := bytes.Cut(body, []byte{0}); ok && len(rest) > 1 {
					add("icc", inflate(rest[1:]))
				}
			case "gAMA", "cHRM", "sRGB", "cICP":
				add(id, body)
			}
			return id != "IDAT"
		})
	case "webp":
		if len(b) > 12 {
			chunks(b[12:], func(id string, body []byte) {
				if id == "ICCP" {
					add("icc", body)
				}
			})
		}
	case "tiff":
		if p := tiffProfile(b); p != nil {
			add("icc", p)
		}
	}
	if !found {
		return ""
	}
	return hex.EncodeToString(h.Sum(nil)[:8])
}

// tiffProfile finds the colour profile of the first picture in a TIFF.
func tiffProfile(b []byte) []byte {
	if len(b) < 8 {
		return nil
	}
	var order binary.ByteOrder = binary.LittleEndian
	if b[0] == 'M' {
		order = binary.BigEndian
	}
	at := uint64(order.Uint32(b[4:]))
	if at+2 > uint64(len(b)) {
		return nil
	}
	entries := b[at+2:]
	for range order.Uint16(b[at:]) {
		if len(entries) < 12 {
			return nil
		}
		if order.Uint16(entries) == 34675 {
			n, from := uint64(order.Uint32(entries[4:])), uint64(order.Uint32(entries[8:]))
			if from+n > uint64(len(b)) || n > maxBlock*16 {
				return nil
			}
			return slices.Clone(b[from : from+n])
		}
		entries = entries[12:]
	}
	return nil
}

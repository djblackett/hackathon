package imaging

import (
	"bytes"
	"compress/lzw"
	"compress/zlib"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
	"io"
)

// Recovery reuses the ordinary decoders. Damaged input is completed with
// filler, and only rows that do not depend on the filler are kept.

type filler struct {
	value byte
	left  int
}

func (f *filler) Read(p []byte) (int, error) {
	if f.left <= 0 {
		return 0, io.EOF
	}
	p = p[:min(len(p), f.left)]
	for i := range p {
		p[i] = f.value
	}
	f.left -= len(p)
	return len(p), nil
}

type counter struct {
	r io.Reader
	n int
}

func (c *counter) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += n
	return n, err
}

// salvage returns the readable part of a damaged picture and how many of its
// rows are genuine. Zero rows means that the extent is not known.
func salvage(format string, b []byte, cfg image.Config, decode func(io.Reader) (image.Image, error)) (image.Image, int) {
	switch format {
	case "png":
		return salvagePNG(b)
	case "jpeg":
		l := segments(b, func(byte, []byte) {})
		if len(l.scans) == 0 {
			return nil, 0
		}
		if l.progressive {
			// Each finished scan refines the whole picture. Drop the broken one.
			for i := len(l.scans) - 1; i > 0 && i >= len(l.scans)-3; i-- {
				if m, err := decode(io.MultiReader(bytes.NewReader(b[:l.scans[i]]), bytes.NewReader([]byte("\xff\xd9")))); err == nil {
					return m, 0
				}
			}
		}
		end, fill := []byte("\xff\xd9"), cfg.Width*cfg.Height/2+64<<10
		if m, rows := pad(bytes.TrimSuffix(b, []byte{0xff}), fill, end, decode); m != nil {
			return m, rows
		}
		// Something inside the data is invalid. Keep what the decoder had read
		// before it stopped, less one read-ahead buffer.
		c := &counter{r: bytes.NewReader(b)}
		_, _ = decode(c)
		if cut := c.n - 4096; cut > l.scans[0]+64 {
			return pad(bytes.TrimSuffix(b[:cut], []byte{0xff}), fill, end, decode)
		}
	case "gif":
		return salvageGIF(b, cfg)
	case "webp":
		if len(b) < 12 {
			return nil, 0
		}
		missing := int64(binary.LittleEndian.Uint32(b[4:])) + 8 - int64(len(b))
		if missing <= 0 || missing > Defaults.FileBytes {
			return nil, 0
		}
		return pad(b, int(missing), nil, decode)
	case "bmp":
		return pad(b, 4*cfg.Width*cfg.Height+4*cfg.Height, nil, decode)
	}
	return nil, 0
}

// pad decodes with two different fillers and keeps the rows on which they
// agree. A filler can also be invalid for the stream, so several are tried.
func pad(b []byte, n int, end []byte, decode func(io.Reader) (image.Image, error)) (image.Image, int) {
	var first image.Image
	for _, value := range []byte{0, 0x55, 0xaa, 0x33, 0x0f} {
		m, err := decode(io.MultiReader(bytes.NewReader(b), &filler{value, n}, bytes.NewReader(end)))
		if err != nil {
			continue
		}
		if first == nil {
			first = m
			continue
		}
		return agree(first, m)
	}
	return first, 0
}

// agree crops to the rows both decodes share. Bitmaps store the last row
// first, so either end can be the genuine one.
func agree(a, b image.Image) (image.Image, int) {
	r := a.Bounds()
	top, bottom := r.Min.Y, r.Max.Y
	for top < r.Max.Y && sameRow(a, b, top) {
		top++
	}
	for bottom > top && sameRow(a, b, bottom-1) {
		bottom--
	}
	above, below := top-r.Min.Y, r.Max.Y-bottom
	if above == 0 && below == 0 {
		return nil, 0
	}
	keep := image.Rect(r.Min.X, r.Min.Y, r.Max.X, top)
	if below > above {
		keep = image.Rect(r.Min.X, bottom, r.Max.X, r.Max.Y)
	}
	return crop(a, keep), keep.Dy()
}

func crop(m image.Image, r image.Rectangle) image.Image {
	if s, ok := m.(interface {
		SubImage(image.Rectangle) image.Image
	}); ok {
		return s.SubImage(r)
	}
	return m
}

func sameRow(a, b image.Image, y int) bool {
	r := a.Bounds()
	switch a := a.(type) {
	case *image.YCbCr:
		b, ok := b.(*image.YCbCr)
		if !ok {
			return false
		}
		i, c := a.YOffset(r.Min.X, y), a.COffset(r.Min.X, y)
		end := a.COffset(r.Max.X-1, y) + 1
		return bytes.Equal(a.Y[i:i+r.Dx()], b.Y[i:i+r.Dx()]) && bytes.Equal(a.Cb[c:end], b.Cb[c:end]) && bytes.Equal(a.Cr[c:end], b.Cr[c:end])
	case *image.Gray:
		b, ok := b.(*image.Gray)
		i := a.PixOffset(r.Min.X, y)
		return ok && bytes.Equal(a.Pix[i:i+r.Dx()], b.Pix[i:i+r.Dx()])
	}
	for x := r.Min.X; x < r.Max.X; x++ {
		if a.At(x, y) != b.At(x, y) {
			return false
		}
	}
	return true
}

// salvagePNG inflates whatever pixel data survives, fills the rest with zeros
// and rebuilds a valid file. Checksums are ignored.
func salvagePNG(b []byte) (image.Image, int) {
	var header, palette, alpha []byte
	var parts []io.Reader
	pngChunks(b, func(id string, body []byte) bool {
		switch id {
		case "IHDR":
			header = body
		case "PLTE":
			palette = body
		case "tRNS":
			alpha = body
		case "IDAT":
			parts = append(parts, bytes.NewReader(body))
		}
		return true
	})
	if len(header) != 13 || len(parts) == 0 {
		return nil, 0
	}
	w, h := int(binary.BigEndian.Uint32(header)), int(binary.BigEndian.Uint32(header[4:]))
	channels := map[byte]int{0: 1, 2: 3, 3: 1, 4: 2, 6: 4}[header[9]]
	depth := int(header[8])
	stride := func(w int) int { return 1 + (w*channels*depth+7)/8 }
	size := h * stride(w)
	if header[12] == 1 {
		size = 0
		for _, p := range [7][4]int{{0, 0, 8, 8}, {4, 0, 8, 8}, {0, 4, 4, 8}, {2, 0, 4, 4}, {0, 2, 2, 4}, {1, 0, 2, 2}, {0, 1, 1, 2}} {
			if pw, ph := (w-p[0]+p[2]-1)/p[2], (h-p[1]+p[3]-1)/p[3]; pw > 0 && ph > 0 {
				size += ph * stride(pw)
			}
		}
	}
	if size <= 0 || size > 96<<20 {
		return nil, 0
	}
	r, err := zlib.NewReader(io.MultiReader(parts...))
	if err != nil {
		return nil, 0
	}
	defer r.Close()
	raw := make([]byte, size)
	n, _ := io.ReadFull(r, raw)
	rows := n / stride(w)
	for y := range rows {
		// Corrupt data can inflate for a while. An invalid filter shows it.
		if header[12] == 0 && raw[y*stride(w)] > 4 {
			rows = y
			clear(raw[y*stride(w):])
			break
		}
	}
	if header[12] == 1 {
		rows = 0 // interlacing spreads what survived over the whole picture
	}
	if n == 0 || header[12] == 0 && rows == 0 {
		return nil, 0
	}
	out := bytes.NewBufferString("\x89PNG\r\n\x1a\n")
	write := func(id string, body []byte) {
		sum := crc32.NewIEEE()
		sum.Write([]byte(id))
		sum.Write(body)
		out.Write(binary.BigEndian.AppendUint32(nil, uint32(len(body))))
		out.WriteString(id)
		out.Write(body)
		out.Write(binary.BigEndian.AppendUint32(nil, sum.Sum32()))
	}
	write("IHDR", header)
	if palette != nil {
		write("PLTE", palette)
	}
	if alpha != nil {
		write("tRNS", alpha)
	}
	var packed bytes.Buffer
	zw, _ := zlib.NewWriterLevel(&packed, zlib.BestSpeed)
	zw.Write(raw)
	zw.Close()
	write("IDAT", packed.Bytes())
	write("IEND", nil)
	m, err := png.Decode(out)
	if err != nil {
		return nil, 0
	}
	if rows > 0 && rows < h {
		m = crop(m, image.Rect(0, 0, w, rows))
	}
	return m, rows
}

// salvageGIF unpacks the first frame as far as its data allows.
func salvageGIF(b []byte, cfg image.Config) (image.Image, int) {
	if len(b) < 13 {
		return nil, 0
	}
	palette, _ := cfg.ColorModel.(color.Palette)
	i := 13
	if b[10]&0x80 != 0 {
		i += 3 << (b[10]&7 + 1)
	}
	for i+3 < len(b) && b[i] == 0x21 { // extensions
		for i += 2; i < len(b) && b[i] != 0; {
			i += 1 + int(b[i])
		}
		i++
	}
	if i+11 > len(b) || b[i] != 0x2c {
		return nil, 0
	}
	le := binary.LittleEndian
	w, h, packed := int(le.Uint16(b[i+5:])), int(le.Uint16(b[i+7:])), b[i+9]
	i += 10
	if packed&0x80 != 0 {
		n := 1 << (packed&7 + 1)
		if i+3*n >= len(b) {
			return nil, 0
		}
		palette = nil
		for ; n > 0; n-- {
			palette = append(palette, color.RGBA{b[i], b[i+1], b[i+2], 255})
			i += 3
		}
	}
	width := int(b[i])
	if width < 2 || width > 8 || w <= 0 || h <= 0 || w > cfg.Width || h > cfg.Height || len(palette) == 0 {
		return nil, 0
	}
	var data []byte
	for i++; i < len(b) && b[i] != 0; {
		end := min(i+1+int(b[i]), len(b))
		data = append(data, b[i+1:end]...)
		i = end
	}
	r := lzw.NewReader(bytes.NewReader(data), lzw.LSB, width)
	defer r.Close()
	m := image.NewPaletted(image.Rect(0, 0, w, h), palette)
	n, _ := io.ReadFull(r, m.Pix)
	for j, v := range m.Pix[:n] {
		if int(v) >= len(palette) {
			n = j
			break
		}
	}
	rows := n / w
	if packed&0x40 == 0 {
		if rows == 0 {
			return nil, 0
		}
		return crop(m, image.Rect(0, 0, w, rows)), rows
	}
	// The first pass holds every eighth row. Once it is complete, repeat each
	// surviving row over the gap below it for a coarse but whole picture.
	if rows < (h+7)/8 {
		return nil, 0
	}
	out, have, from := image.NewPaletted(m.Rect, palette), make([]bool, h), 0
	for _, pass := range [4][2]int{{0, 8}, {4, 8}, {2, 4}, {1, 2}} {
		for y := pass[0]; y < h && from < rows; y += pass[1] {
			copy(out.Pix[y*w:][:w], m.Pix[from*w:])
			have[y] = true
			from++
		}
	}
	for y := 1; y < h; y++ {
		if !have[y] {
			copy(out.Pix[y*w:][:w], out.Pix[(y-1)*w:])
		}
	}
	return out, 0
}

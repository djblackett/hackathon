package parts

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"hash/crc32"
	"io"
	"os"

	"github.com/djblackett/bootdev-hackathon/internal/relate"
	"github.com/djblackett/bootdev-hackathon/internal/utils"
)

// ShapeVersion names the structural checks.
const ShapeVersion = "shape-2"

// shape walks the structure of a file without decoding anything. It reads
// through fixed buffers, so no number stored in the file decides how much is
// allocated. What follows the end of a format is not looked at.
func shape(f io.ReaderAt, size int64) relate.End {
	head := make([]byte, 16)
	n, _ := f.ReadAt(head[:min(size, 16)], 0)
	head = head[:n]
	switch {
	case bytes.HasPrefix(head, []byte("\xff\xd8\xff")):
		return inPicture(jpegEnd(walk(f, size, 2)))
	case bytes.HasPrefix(head, []byte("\x89PNG\r\n\x1a\n")):
		return inPicture(pngEnd(walk(f, size, 8)))
	case bytes.HasPrefix(head, []byte("GIF87a")), bytes.HasPrefix(head, []byte("GIF89a")):
		return inPicture(gifEnd(walk(f, size, 6)))
	case bytes.HasPrefix(head, []byte("PK\x03\x04")):
		return zipEnd(f, size)
	case bytes.HasPrefix(head, []byte("%PDF-")):
		return pdfEnd(f, size)
	case len(head) >= 8 && string(head[:4]) == "RIFF":
		if int64(binary.LittleEndian.Uint32(head[4:]))+8 > size {
			return broken("shorter than the size it states", 0)
		}
		return whole(0)
	case len(head) >= 8 && string(head[4:8]) == "ftyp":
		return boxesEnd(f, size)
	}
	return relate.End{State: relate.EndUnchecked}
}

func whole(header int64) relate.End { return relate.End{State: relate.EndWhole, Header: header} }

func broken(why string, header int64) relate.End {
	return relate.End{State: relate.EndBroken, Why: why, Header: header}
}

// inPicture marks a picture that breaks off before its data begins.
func inPicture(e relate.End) relate.End {
	if e.State == relate.EndBroken && e.Header == 0 {
		e.Header = -1
	}
	return e
}

// walker reads forwards and remembers where it is and whether it ran out.
type walker struct {
	r   *bufio.Reader
	at  int64
	out bool
}

func walk(f io.ReaderAt, size, from int64) *walker {
	return &walker{r: bufio.NewReaderSize(io.NewSectionReader(f, from, size-from), 1<<16), at: from}
}

func (w *walker) byte() byte {
	b, err := w.r.ReadByte()
	if err != nil {
		w.out = true
		return 0
	}
	w.at++
	return b
}

func (w *walker) take(b []byte) {
	n, err := io.ReadFull(w.r, b)
	w.at += int64(n)
	w.out = w.out || err != nil
}

func (w *walker) skip(n int64) {
	for n > 0 && !w.out {
		m, err := w.r.Discard(int(min(n, 1<<20)))
		w.at, n = w.at+int64(m), n-int64(m)
		w.out = err != nil && n > 0
	}
}

func jpegEnd(w *walker) relate.End {
	const missing = "no end-of-image marker"
	var header int64
	marker := byte(0) // one already read after entropy data
	for {
		if marker == 0 {
			if b := w.byte(); w.out {
				return broken(missing, header)
			} else if b != 0xff {
				return broken("the structure breaks off before an end-of-image marker", header)
			}
			for marker = w.byte(); marker == 0xff; marker = w.byte() {
			}
		}
		m := marker
		marker = 0
		switch {
		case w.out:
			return broken(missing, header)
		case m == 0xd9:
			return whole(header)
		case m == 0x01 || m >= 0xd0 && m <= 0xd7:
			continue
		}
		var length [2]byte
		w.take(length[:])
		n := int64(binary.BigEndian.Uint16(length[:]))
		if w.out || n < 2 {
			return broken(missing, header)
		}
		w.skip(n - 2)
		if m != 0xda {
			continue
		}
		if header == 0 {
			header = w.at
		}
		// Entropy data ends at the next marker that is not a stuffed byte or a
		// restart.
		for marker == 0 && !w.out {
			if w.byte() != 0xff {
				continue
			}
			b := w.byte()
			for b == 0xff {
				b = w.byte()
			}
			if b != 0 && (b < 0xd0 || b > 0xd7) {
				marker = b
			}
		}
		if w.out {
			return broken(missing, header)
		}
	}
}

func (w *walker) copy(to io.Writer, n int64) {
	m, err := io.CopyN(to, w.r, n)
	w.at += m
	w.out = w.out || err != nil
}

func letters(b []byte) bool {
	for _, c := range b {
		if (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') {
			return false
		}
	}
	return true
}

func pngEnd(w *walker) relate.End {
	const missing = "no IEND chunk"
	var header int64
	for {
		var chunk [8]byte
		w.take(chunk[:])
		if w.out || !letters(chunk[4:]) {
			return broken(missing, header)
		}
		kind := string(chunk[4:])
		if kind == "IDAT" && header == 0 {
			header = w.at
		}
		sum := crc32.NewIEEE()
		sum.Write(chunk[4:])
		w.copy(sum, int64(binary.BigEndian.Uint32(chunk[:4])))
		var stated [4]byte
		w.take(stated[:])
		if w.out {
			return broken(missing, header)
		}
		if binary.BigEndian.Uint32(stated[:]) != sum.Sum32() {
			return broken("a chunk whose checksum does not fit", header)
		}
		if kind == "IEND" {
			return whole(header)
		}
	}
}

func gifEnd(w *walker) relate.End {
	const missing = "no GIF trailer"
	var header int64
	table := func(flags byte) {
		if flags&0x80 != 0 {
			w.skip(3 << (flags&7 + 1))
		}
	}
	blocks := func() {
		for n := w.byte(); n != 0 && !w.out; n = w.byte() {
			w.skip(int64(n))
		}
	}
	var screen [7]byte
	w.take(screen[:])
	table(screen[4])
	for {
		switch b := w.byte(); {
		case w.out:
			return broken(missing, header)
		case b == 0x3b:
			return whole(header)
		case b == 0x21:
			w.byte()
			blocks()
		case b == 0x2c:
			var picture [9]byte
			w.take(picture[:])
			table(picture[8])
			w.byte() // minimum code size
			if header == 0 {
				header = w.at
			}
			blocks()
		default:
			return broken(missing, header)
		}
	}
}

// filled is the length without the zeros at the end.
func filled(f io.ReaderAt, size int64) int64 {
	n, err := utils.Filled(context.Background(), f, size)
	if err != nil {
		return size
	}
	return n
}

func window(f io.ReaderAt, from, to int64) []byte {
	b := make([]byte, to-from)
	n, _ := f.ReadAt(b, from)
	return b[:n]
}

// zipEnd looks for the record that closes the directory of a ZIP. It ends with
// zeros itself, so the search reaches a little past the last other byte.
func zipEnd(f io.ReaderAt, size int64) relate.End {
	end := filled(f, size)
	from := max(end-65557, 0)
	b := window(f, from, min(size, end+22))
	for i := len(b) - 22; i >= 0; i-- {
		if string(b[i:i+4]) != "PK\x05\x06" {
			continue
		}
		length := int64(binary.LittleEndian.Uint32(b[i+12:]))
		start := int64(binary.LittleEndian.Uint32(b[i+16:]))
		big := length == 0xffffffff || start == 0xffffffff
		if (big || start+length <= from+int64(i)) && i+22+int(binary.LittleEndian.Uint16(b[i+20:])) <= len(b) {
			return whole(0)
		}
	}
	return broken("no directory at the end of the archive", 0)
}

func pdfEnd(f io.ReaderAt, size int64) relate.End {
	end := filled(f, size)
	if !bytes.Contains(window(f, max(end-1024, 0), end), []byte("%%EOF")) {
		return broken("no %%EOF at the end", 0)
	}
	// A linearized PDF has a second %%EOF near its start and states its length.
	head := window(f, 0, min(size, 1024))
	if i := bytes.Index(head, []byte("/Linearized")); i >= 0 {
		if j := bytes.Index(head[i:], []byte("/L ")); j >= 0 {
			var n int64
			for _, c := range bytes.TrimLeft(head[i+j+3:], " ") {
				if c < '0' || c > '9' || n > 1<<50 {
					break
				}
				n = n*10 + int64(c-'0')
			}
			if n > size {
				return broken("shorter than the size it states", 0)
			}
		}
	}
	return whole(0)
}

// boxesEnd follows the outer boxes of MP4 and related formats.
func boxesEnd(f io.ReaderAt, size int64) relate.End {
	var box [16]byte
	for at := int64(0); at < size; {
		n, _ := f.ReadAt(box[:min(size-at, 16)], at)
		if n < 8 {
			if filled(f, size) <= at {
				break
			}
			return broken("a box is cut short", 0)
		}
		length := uint64(binary.BigEndian.Uint32(box[:4]))
		if length == 0 {
			break // the box reaches to the end, or zeros follow
		}
		if length == 1 && n == 16 {
			length = binary.BigEndian.Uint64(box[8:])
		}
		if length < 8 || length > uint64(size-at) {
			return broken("a box is cut short", 0)
		}
		at += int64(length)
	}
	return whole(0)
}

// Shape checks the structure of a file. A file that cannot be opened has none
// to check.
func Shape(path string) relate.End {
	unchecked := relate.End{State: relate.EndUnchecked, Header: -1, Why: "the file could not be read"}
	if utils.CheckPath(path) != nil {
		return unchecked
	}
	before, err := os.Lstat(path)
	if err != nil || !before.Mode().IsRegular() {
		return unchecked
	}
	f, err := os.Open(path)
	if err != nil {
		return unchecked
	}
	defer f.Close()
	if st, err := f.Stat(); err != nil || !os.SameFile(before, st) {
		return unchecked
	}
	return shape(f, before.Size())
}

// Picture reports whether a picture in memory reaches the end that its format
// requires, and where its data starts, after tables and descriptions.
func Picture(b []byte) (data int64, complete bool) {
	end := shape(bytes.NewReader(b), int64(len(b)))
	return end.Header, end.State == relate.EndWhole
}

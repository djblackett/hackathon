package filetype

import (
	"bytes"
	"encoding/binary"
	"io"

	"github.com/djblackett/bootdev-hackathon/internal/source"
)

// InnerDirectory warns that a file only seems to be readable: what ordinary
// parsers find in it describes a file inside.
const InnerDirectory = "the directory at its end belongs to a file inside it"

// borrowedDirectory reports a ZIP-based file that lost its own directory right
// behind an embedded archive. Ordinary parsers look for a directory from the
// end, so they take the embedded file for the whole. It reads the last bytes
// only, and no number in them decides how much.
func borrowedDirectory(f source.File) bool {
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Size() < 30+22 {
		return false
	}
	head := make([]byte, 4)
	tail := make([]byte, min(st.Size(), 22+1<<16))
	if _, err := f.ReadAt(head, 0); err != nil || string(head) != "PK\x03\x04" {
		return false
	}
	if _, err := f.ReadAt(tail, st.Size()-int64(len(tail))); err != nil && err != io.EOF {
		return false
	}
	at := bytes.LastIndex(tail[:len(tail)-18], []byte("PK\x05\x06"))
	if at < 0 {
		return false
	}
	size, offset := int64(binary.LittleEndian.Uint32(tail[at+12:])), int64(binary.LittleEndian.Uint32(tail[at+16:]))
	return offset != 1<<32-1 && size != 1<<32-1 && st.Size()-int64(len(tail))+int64(at)-size-offset > 0
}

package relate

import "math/bits"

// Picture is what is known about the decoded pixels of a file. It holds no
// picture, only hashes and counts, so it may be kept in a journal.
type Picture struct {
	Scheme  string  `json:"scheme"`
	Outcome Outcome `json:"outcome"` // Whole, Partly for a damaged file, or why there is nothing
	Why     string  `json:"why,omitempty"`
	Format  string  `json:"format,omitempty"`
	// Width and Height are those of the picture as it is shown, and Turned is
	// the stored orientation, 1 to 8.
	Width  int `json:"width,omitempty"`
	Height int `json:"height,omitempty"`
	Turned int `json:"turned,omitempty"`
	Frames int `json:"frames,omitempty"`
	// Pixels is a SHA-256 over every decoded pixel at full size, see
	// picprint.Digest. It is empty unless the whole picture was decoded.
	Pixels string `json:"pixels,omitempty"`
	// Profile identifies the stored colour profile, which decoding ignores.
	Profile string `json:"profile,omitempty"`
	// Known is the part that was read, as shares of the size: left, top, right
	// and bottom. Only a damaged picture has less than all of it.
	Known [4]float32 `json:"known"`
	// Looks are hashes of the picture in its eight positions, see Turn. Strips
	// are hashes of the first quarter, half and three quarters of its stored
	// rows, as far as they were read.
	Looks  *[8]Look `json:"looks,omitempty"`
	Strips []Look   `json:"strips,omitempty"`
	// Page is set for dark strokes on a light ground, and Drawn for large areas
	// of exactly one colour, which no camera makes.
	Page  bool `json:"page,omitempty"`
	Drawn bool `json:"drawn,omitempty"`
	// Marks are places with a detail around them. They describe the picture
	// closely, so they are never written anywhere.
	Marks []Mark `json:"-"`
}

// Look is a pair of perceptual hashes.
type Look struct {
	P uint64 `json:"p"`
	D uint64 `json:"d"`
}

func (a Look) far(b Look) (p, d int) {
	return bits.OnesCount64(a.P ^ b.P), bits.OnesCount64(a.D ^ b.D)
}

// Raster is a picture averaged down to a square, whatever its shape. It only
// exists in memory while pictures are compared.
type Raster struct {
	Luma   []uint8 // RasterSide squared
	Cb, Cr []uint8 // ChromaSide squared
}

const (
	RasterSide = 256
	ChromaSide = 32
	// RasterBytes is what one raster takes.
	RasterBytes = RasterSide*RasterSide + 2*ChromaSide*ChromaSide + 128
)

// Plane is the brightness of a view of a picture.
type Plane struct {
	W, H int
	Luma []uint8
}

// View is a region of a picture as it is shown, in shares of its size, and the
// position in which it is wanted.
type View struct {
	Left, Top, Right, Bottom float64
	Turn                     Turn
}

// Turn is one of the eight positions of a picture, numbered as in EXIF: what
// has to be done to the stored pixels to show the picture.
type Turn uint8

// Mark is a place in a picture. X and Y are in units of 1/65536 of the longer
// side, and Key describes the detail around it at the size of Level.
type Mark struct {
	Key   uint32
	X, Y  uint16
	Level uint8
	// Weak are the positions of the bits in Key that a small change flips first.
	Weak [4]uint8
}

// MarkBytes is what a mark takes in memory, with its place in the index.
const MarkBytes = 16 + 12

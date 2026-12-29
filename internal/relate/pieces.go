package relate

// Pieces is a file cut into chunks by its own bytes, see package chunk.
type Pieces struct {
	Chunks []Piece
	Zeros  []Run // long runs of zeros
}

// Piece is one chunk. Sum is the first half of its SHA-256.
type Piece struct {
	Sum   [16]byte
	Bytes int32
	// Telling is false for blank and repetitive pieces.
	Telling bool
}

// Run is a stretch of zeros.
type Run struct{ At, Bytes int64 }

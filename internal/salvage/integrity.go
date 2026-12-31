package salvage

import (
	"bytes"
	"errors"
	"image/jpeg"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
)

// largest is how many pixels a picture may have to be decoded as a check. A
// progressive one takes up to 16 bytes for each.
const largest = 12_000_000

// integrity says what the checks of a part amount to.
func integrity(p evidence.RecoveredPart) evidence.Integrity {
	switch {
	case p.Check == evidence.CheckFailed:
		return evidence.IntegrityCorrupt
	case !p.Whole:
		return evidence.IntegrityPartly
	case p.Check == evidence.CheckSum:
		return evidence.IntegritySum
	case p.Check == evidence.CheckStructure:
		return evidence.IntegrityStructure
	}
	return evidence.IntegrityUnverified
}

// decodable decodes a picture only to see whether that is possible. Damage can
// go unnoticed: overwritten data often decodes to wrong pixels.
func (w *work) decodable(b []byte) (yes, tried bool) {
	c, err := jpeg.DecodeConfig(bytes.NewReader(b))
	size := int64(c.Width) * int64(c.Height)
	if w.limit.Pixels == 0 || err == nil && (size > largest || w.pixels+size > w.limit.Pixels) || w.over() {
		return false, false
	}
	w.pixels += size
	if err == nil {
		_, err = jpeg.Decode(bytes.NewReader(b))
	}
	var rare jpeg.UnsupportedError
	if errors.As(err, &rare) {
		return false, false // a valid kind that this decoder doesn't know
	}
	return err == nil, true
}

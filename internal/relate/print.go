package relate

import (
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
)

// Text is what is known about the words of a document. It holds no words: every
// value is a hash made with a secret key, see package textprint. Whoever has the
// key can still test a guess, so a signature is private and never reported.
type Text struct {
	Scheme string `json:"scheme"` // all rules and settings; others cannot be compared
	Key    string `json:"key"`    // which key was used, not the key

	Format  string  `json:"format,omitempty"` // docx, pdf and so on
	Class   string  `json:"class,omitempty"`  // prose, slides or table
	Outcome Outcome `json:"outcome"`
	Why     string  `json:"why,omitempty"`
	// Recognised text was read from a picture and holds errors.
	Recognised bool `json:"recognised,omitempty"`

	Words      int `json:"words"`
	Blocks     int `json:"blocks,omitempty"` // paragraphs, rows, or lines of a PDF
	Headings   int `json:"headings,omitempty"`
	Pages      int `json:"pages,omitempty"`
	Characters int `json:"characters,omitempty"`

	Strict string `json:"strict,omitempty"` // of all characters, apart from white space
	Same   string `json:"same,omitempty"`   // of all words in order

	// Prints are hashes of short word sequences, ascending. Above level 0 only
	// one in 2^Level is kept, always the smallest, so that two texts keep the
	// same ones. At says where each first occurs, as a fraction of the text.
	Level  uint8    `json:"level,omitempty"`
	Prints []uint64 `json:"-"`
	At     []uint16 `json:"-"`

	// Details are numbers, dates, ids and names with the words before them,
	// ascending by slot and sampled like Prints.
	DetailLevel uint8    `json:"detailLevel,omitempty"`
	Details     []Detail `json:"-"`

	Running []uint64 `json:"running,omitempty"` // lines repeated on every page, which Same leaves out
}

// Detail is one value at one place.
type Detail struct{ Slot, Value uint64 }

// Outcomes of reading text, besides those for looking inside a file.
const (
	Garbled Outcome = "garbled"   // the stored text is not what the document shows
	Short   Outcome = "too-short" // too few words to compare
)

type plainText Text

type packedText struct {
	plainText
	Prints  string `json:"prints,omitempty"`
	Details string `json:"details,omitempty"`
}

// MarshalJSON packs the hashes. As decimal numbers they would need twice the
// space.
func (t Text) MarshalJSON() ([]byte, error) {
	b := make([]byte, 0, 10*len(t.Prints))
	for i, p := range t.Prints {
		b = binary.LittleEndian.AppendUint64(b, p)
		b = binary.LittleEndian.AppendUint16(b, t.At[i])
	}
	d := make([]byte, 0, 16*len(t.Details))
	for _, x := range t.Details {
		d = binary.LittleEndian.AppendUint64(d, x.Slot)
		d = binary.LittleEndian.AppendUint64(d, x.Value)
	}
	return json.Marshal(packedText{plainText(t), base64.StdEncoding.EncodeToString(b), base64.StdEncoding.EncodeToString(d)})
}

func (t *Text) UnmarshalJSON(data []byte) error {
	var p packedText
	if err := json.Unmarshal(data, &p); err != nil {
		return err
	}
	b, err := base64.StdEncoding.DecodeString(p.Prints)
	if err != nil {
		return err
	}
	d, err := base64.StdEncoding.DecodeString(p.Details)
	if err != nil {
		return err
	}
	if len(b)%10 != 0 || len(d)%16 != 0 {
		return errors.New("a damaged signature")
	}
	*t = Text(p.plainText)
	if n := len(b) / 10; n > 0 {
		t.Prints, t.At = make([]uint64, n), make([]uint16, n)
	}
	for i := range t.Prints {
		t.Prints[i], t.At[i] = binary.LittleEndian.Uint64(b[10*i:]), binary.LittleEndian.Uint16(b[10*i+8:])
	}
	if n := len(d) / 16; n > 0 {
		t.Details = make([]Detail, n)
	}
	for i := range t.Details {
		t.Details[i] = Detail{binary.LittleEndian.Uint64(d[16*i:]), binary.LittleEndian.Uint64(d[16*i+8:])}
	}
	return nil
}

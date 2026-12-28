package evidence

// ImageAnalysis is what local analysis established about one picture.
//
// Observed and Embedded are read directly from the file. Inferred holds every
// guess, from a pixel heuristic today to OCR, object, scene, embedding or
// vision-language producers later. Consumers must never treat an Inference as
// an observation, and only a Fact can contribute to a name.
type ImageAnalysis struct {
	Version  string         `json:"version"`
	Format   string         `json:"format,omitempty"` // from content, never the extension
	Status   ImageStatus    `json:"status"`
	Problem  string         `json:"problem,omitempty"`
	Observed *ImageObserved `json:"observed,omitempty"`
	Embedded []ImageField   `json:"embedded,omitempty"`
	Inferred []Inference    `json:"inferred,omitempty"`
	// Next suggests the cheapest useful follow-up: ocr, semantic, recover,
	// decoder, inspect or none.
	Next string `json:"next"`
}

type ImageStatus string

const (
	ImageDecoded     ImageStatus = "decoded"     // every pixel was read
	ImagePartial     ImageStatus = "partial"     // damaged, some pixels recovered
	ImageLimited     ImageStatus = "limited"     // too large to decode safely
	ImageUnsupported ImageStatus = "unsupported" // recognised, no local decoder
	ImageDamaged     ImageStatus = "damaged"     // recognised, nothing recovered
	ImageUnknown     ImageStatus = "unknown"     // not a recognised picture
)

// ImageObserved holds values read or computed directly from the file.
type ImageObserved struct {
	Width       int    `json:"width"`
	Height      int    `json:"height"`
	Orientation int    `json:"orientation,omitempty"` // EXIF 1-8
	Shape       string `json:"shape,omitempty"`       // as displayed: landscape, portrait or square
	Frames      int    `json:"frames,omitempty"`
	Captured    string `json:"captured,omitempty"`
	CameraMake  string `json:"cameraMake,omitempty"`
	CameraModel string `json:"cameraModel,omitempty"`
	Software    string `json:"software,omitempty"`
	Exposure    bool   `json:"exposure,omitempty"`    // exposure settings are stored
	HasLocation bool   `json:"hasLocation,omitempty"` // coordinates are never copied

	Pixels *PixelMeasurements `json:"pixels,omitempty"`
}

// PixelMeasurements come from a copy reduced to at most 1024 pixels a side.
// Shares are fractions of the pixels that were analysed.
type PixelMeasurements struct {
	Width            int           `json:"width"` // size of the reduced copy
	Height           int           `json:"height"`
	RecoveredRows    int           `json:"recoveredRows,omitempty"` // of a damaged picture, when known
	TransparentShare float64       `json:"transparentShare"`
	Colours          []ColourShare `json:"colours,omitempty"`
	ColourCells      int           `json:"colourCells"` // of 4096
	ChromaticShare   float64       `json:"chromaticShare"`
	Grayscale        bool          `json:"grayscale"`
	Bilevel          bool          `json:"bilevel"`
	Blank            bool          `json:"blank"`
	Brightness       float64       `json:"brightness"` // mean, 0-255
	Deviation        float64       `json:"deviation"`
	Contrast         int           `json:"contrast"` // 5th to 95th percentile
	LightShare       float64       `json:"lightShare"`
	EdgeShare        float64       `json:"edgeShare"`
	FlatShare        float64       `json:"flatShare"`
	Sharpness        float64       `json:"sharpness"`
	TextLikeShare    float64       `json:"textLikeShare"`
	TextBox          *[4]float64   `json:"textBox,omitempty"` // left, top, right, bottom fractions
	PHash            string        `json:"phash,omitempty"`   // empty when too plain to compare
	DHash            string        `json:"dhash,omitempty"`
}

type ColourShare struct {
	Hex   string  `json:"hex"`
	Share float64 `json:"share"`
}

// ImageField is text stored inside the file, with its exact location.
type ImageField struct {
	Source string `json:"source"`
	Text   string `json:"text"`
}

// Inference is one uncertain statement about a picture.
type Inference struct {
	Producer string `json:"producer"` // component and version
	Kind     string `json:"kind"`     // one of the Infer constants
	Label    string `json:"label"`
	// Score uses the producer's own scale and is never a probability.
	Score float64  `json:"score,omitempty"`
	Basis []string `json:"basis,omitempty"`
	// Region is left, top, right, bottom as fractions of the stored picture.
	Region *[4]float64 `json:"region,omitempty"`
	Page   int         `json:"page,omitempty"` // of a document, from 1
}

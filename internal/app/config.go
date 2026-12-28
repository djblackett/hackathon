package app

import (
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/ocr"
	"github.com/djblackett/bootdev-hackathon/internal/tika"
	"github.com/djblackett/bootdev-hackathon/internal/vision"
)

type ScanConfig struct {
	IsolateNative    bool
	Root             string
	OutPath          string
	TikaURL          string
	TikaClient       *tika.Client
	AllowExternal    bool
	NoTika           bool
	RequireTika      bool
	TikaTimeout      time.Duration
	UseExifTool      bool
	ExifToolTimeout  time.Duration
	UseFFProbe       bool
	FFProbeTimeout   time.Duration
	Validate         bool
	JHOVETimeout     time.Duration
	UseOCR           bool
	OCRLang          string
	OCRTimeout       time.Duration
	UsePDFOCR        bool
	PDFOCRPages      int
	PDFOCRTimeout    time.Duration
	LocalOCR         *ocr.Config    // routed recognition, off when nil
	LocalVision      *vision.Config // picture recognition, off when nil
	UseSiegfried     bool
	SiegfriedTimeout time.Duration
	Hash             bool
	MaxTextPreview   int
	NoTimestamp      bool
}

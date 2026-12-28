package ocr

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"strings"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"github.com/djblackett/bootdev-hackathon/internal/extractors"
	"github.com/djblackett/bootdev-hackathon/internal/imaging"
	"github.com/djblackett/bootdev-hackathon/internal/tools"
)

const workerFlag = "--internal-ocr"

// job asks a worker process for one prepared raster.
type job struct {
	Path string `json:"path,omitempty"`
	Page []byte `json:"page,omitempty"` // a rendered page, instead of Path
	// Scene lowers the bar for engines that can read signs and labels.
	Scene bool `json:"scene,omitempty"`
	Try   int  `json:"try,omitempty"`   // 0 is the first choice, later ones are retries
	Force bool `json:"force,omitempty"` // read even when screening says no
	Plain bool `json:"plain,omitempty"` // leave the picture as it is
	Once  bool `json:"once,omitempty"`  // the page direction is already known
}

type answer struct {
	Kind     string                  `json:"kind"` // image, pdf or empty
	Problem  string                  `json:"problem,omitempty"`
	Analysis *evidence.ImageAnalysis `json:"analysis,omitempty"`
	Survey   *extractors.PDFSurvey   `json:"survey,omitempty"`

	Skip     string   `json:"skip,omitempty"`
	Presence Presence `json:"presence"`
	Tries    int      `json:"tries"` // how many recipes exist
	Recipe   []string `json:"recipe,omitempty"`
	Raster   Raster   `json:"raster"`
	Back     affine   `json:"back"`
}

// WorkerMain turns the process into a picture preparer when asked to. Call it
// first in main. The parent can kill it without losing the batch.
func WorkerMain() {
	if len(os.Args) != 2 || os.Args[1] != workerFlag {
		return
	}
	tools.WatchParserMemory()
	in, out := json.NewDecoder(os.Stdin), json.NewEncoder(os.Stdout)
	for {
		var j job
		if in.Decode(&j) != nil {
			os.Exit(0)
		}
		if out.Encode(prepare(j)) != nil {
			os.Exit(2)
		}
	}
}

func prepare(j job) answer {
	if len(j.Page) > 0 {
		r, err := parsePGM(j.Page)
		if err != nil {
			return answer{Problem: err.Error()}
		}
		a := answer{Kind: "image"}
		a.fill(newSheet(r), true, j)
		return a
	}
	if isPDF(j.Path) {
		s, err := extractors.SurveyPDF(j.Path, readable)
		a := answer{Kind: "pdf", Survey: &s}
		if err != nil {
			a.Problem = err.Error()
		}
		return a
	}
	found, picture, err := imaging.InspectFile(context.Background(), j.Path, imaging.Defaults)
	if err != nil {
		return answer{Problem: "file could not be read"}
	}
	if found.Format == "" {
		return answer{}
	}
	a := answer{Kind: "image", Analysis: &found}
	if picture == nil {
		a.Skip = map[evidence.ImageStatus]string{evidence.ImageUnsupported: "no local decoder for this format", evidence.ImageLimited: "picture exceeds the decoding budget"}[found.Status]
		if a.Skip == "" {
			a.Skip = "damaged picture with nothing recovered"
		}
		return a
	}
	s := newSheet(grayscale(picture, maxSide)).orient(found.Observed.Orientation)
	p := found.Observed.Pixels
	a.fill(s, p != nil && p.FlatShare >= .3, j)
	return a
}

func isPDF(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	head := make([]byte, 1024)
	n, _ := io.ReadFull(f, head)
	return strings.Contains(string(head[:n]), "%PDF-")
}

// Shapes needed before an engine runs. On the tuning photographs, Tesseract
// never read a useful word below 37 shapes. A scene engine did from 11.
const (
	sceneShapes   = 10
	graphicShapes = 8 // drawings and screens, where few letters are still legible
	photoShapes   = 30
	denseShapes   = 60 // enough text to judge slope and direction
)

// recipe lists the changes for one attempt. Each responds to a measurement.
type recipe struct {
	turn      int // clockwise quarter turns
	despeckle bool
	flatten   bool
	factor    float64
}

func (a *answer) fill(s sheet, graphic bool, j job) {
	if j.Plain && j.Force {
		a.Tries, a.Raster, a.Back = 1, s.Raster, s.back
		return
	}
	small := sheet{Raster: shrink(s.Raster, 1024)}
	along, across := screen(small.Raster), screen(small.turn(1).Raster)
	base := recipe{factor: 1}
	a.Presence = along
	// Letters line up across the page, so rows on the other axis mean that the
	// page lies on its side.
	if across.Shapes >= 20 && across.Shapes > 2*along.Shapes {
		base.turn, a.Presence = 1, across
	}
	least := photoShapes
	if j.Scene {
		least = sceneShapes
	} else if graphic {
		least = graphicShapes
	}
	if a.Presence.Shapes < least && !j.Force {
		a.Skip = fmt.Sprintf("no text found by screening (%d letter-like shapes, %d needed)", a.Presence.Shapes, least)
		return
	}
	if j.Plain {
		a.Tries, a.Raster, a.Back = 1, s.Raster, s.back
		return
	}
	dense := a.Presence.Shapes >= denseShapes
	base.despeckle = s.speckled()
	uneven := a.Presence.Shapes >= 2*denseShapes && s.uneven()
	base.flatten = uneven && !j.Scene
	letters := a.Presence.Height * float64(max(s.W, s.H))
	switch long := float64(max(s.W, s.H)); {
	// Enlarging raised word F1 on tuning pages from .81 to .86 below this
	// letter height and changed nothing above it.
	case !j.Scene && letters > 0 && letters < 11:
		base.factor = min(2.5, 22/letters)
	case long > 2600 && letters*2600/long >= 18:
		base.factor = 2600 / long
	}
	if j.Scene && float64(max(s.W, s.H))*base.factor > 2000 {
		base.factor = 2000 / float64(max(s.W, s.H))
	}
	recipes := []recipe{base}
	if dense && !j.Once {
		other := base
		other.turn += 2
		recipes = append(recipes, other)
	}
	a.Tries = len(recipes)
	if j.Try >= len(recipes) {
		a.Skip = "no further preparation to try"
		return
	}
	a.apply(s, recipes[j.Try], dense)
}

func (a *answer) apply(s sheet, r recipe, dense bool) {
	if r.turn&3 != 0 {
		s = s.turn(r.turn)
		a.Recipe = append(a.Recipe, fmt.Sprintf("turn %d", 90*(r.turn&3)))
	}
	if r.despeckle {
		s.Raster = s.despeckle()
		a.Recipe = append(a.Recipe, "despeckle")
	}
	if r.flatten {
		s.Raster = s.flatten()
		a.Recipe = append(a.Recipe, "flatten")
	}
	if r.factor < .95 {
		s = s.scale(r.factor)
		a.Recipe = append(a.Recipe, fmt.Sprintf("shrink %.2f", r.factor))
	}
	if dense {
		if d := s.skew(); d != 0 {
			s = s.rotate(d)
			a.Recipe = append(a.Recipe, fmt.Sprintf("straighten %.1f", d))
		}
	}
	if r.factor > 1.05 {
		s = s.scale(r.factor)
		a.Recipe = append(a.Recipe, fmt.Sprintf("enlarge %.2f", r.factor))
	}
	a.Raster, a.Back = s.Raster, s.back
	for i, v := range a.Back {
		a.Back[i] = math.Round(v*1e9) / 1e9
	}
}

// readable reports whether a page's stored text can be used as it is.
func readable(text string) bool {
	return len(strings.Fields(text)) >= 12 && evidence.Meaningful(text) && plausible(text)
}

package extractors

import (
	"errors"
	"strings"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"github.com/djblackett/bootdev-hackathon/internal/source"
	"github.com/ledongthuc/pdf"
)

// PDFPage says what one page offers without rendering it.
type PDFPage struct {
	Text    string `json:"text,omitempty"` // bounded, in layout order
	Picture bool   `json:"picture,omitempty"`
	Failed  bool   `json:"failed,omitempty"`
}

type PDFSurvey struct {
	Pages   int       `json:"pages"`
	Leading []PDFPage `json:"leading"` // from page 1, possibly fewer than Pages
}

const (
	surveyPages = 40
	surveyText  = 4 << 10
	surveyTime  = 5 * time.Second
)

// SurveyPDF looks further into a document than ExtractInfo does. It stops at
// the first page that enough returns true for, after at least three pages, or
// at fixed page and time limits.
func SurveyPDF(path string, enough func(text string) bool) (s PDFSurvey, err error) {
	defer func() {
		if recover() != nil {
			err = errors.New("invalid PDF")
		}
	}()
	f, err := source.Open(path)
	if err != nil {
		return s, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return s, err
	}
	if st.Size() > 64<<20 {
		return s, errors.New("PDF exceeds local budget")
	}
	r, err := pdf.NewReader(f, st.Size())
	if err != nil {
		return s, errors.New("PDF damaged, protected or unsupported")
	}
	if s.Pages = r.NumPage(); s.Pages <= 0 {
		return s, errors.New("invalid page count")
	}
	start, found := time.Now(), false
	for i := 1; i <= min(s.Pages, surveyPages) && time.Since(start) < surveyTime; i++ {
		page := r.Page(i)
		text, _, failed := pageText(page, i)
		text = strings.TrimSpace(evidence.Clip(text, surveyText))
		s.Leading = append(s.Leading, PDFPage{Text: text, Picture: hasPicture(page), Failed: failed})
		if found = found || enough(text); found && i >= 3 {
			break
		}
	}
	return s, nil
}

func hasPicture(page pdf.Page) (found bool) {
	defer func() {
		if recover() != nil {
			found = false
		}
	}()
	objects := page.Resources().Key("XObject")
	for i, name := range objects.Keys() {
		if i >= 64 {
			break
		}
		// Scanners sometimes wrap the picture in a form.
		o := objects.Key(name)
		if o.Key("Subtype").Name() == "Image" {
			return true
		}
		inner := o.Key("Resources").Key("XObject")
		for j, k := range inner.Keys() {
			if j < 16 && inner.Key(k).Key("Subtype").Name() == "Image" {
				return true
			}
		}
	}
	return false
}

// PageHasPicture says whether a page shows a stored picture.
func PageHasPicture(page pdf.Page) bool { return hasPicture(page) }

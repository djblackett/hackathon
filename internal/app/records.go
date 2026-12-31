package app

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"github.com/djblackett/bootdev-hackathon/internal/utils"
)

// Reports can describe a hundred thousand files, and a person looks at one
// after the other. So a report is read once from end to end, only the place of
// each file is remembered, and its details are read again when asked for.

type span struct{ from, to int64 }

// records remembers where the files of a report are.
type records struct {
	path string
	size int64
	time time.Time
	at   map[string]span // by id
}

// ErrReportChanged means that a report was replaced since it was opened.
var ErrReportChanged = errors.New("the report changed since it was opened")

// eachRecord reads one object with a list named files. Head gets all other
// fields, and record every item of the list, both in the order of the report.
func eachRecord(path string, head func(key string, value json.RawMessage) error, record func(text json.RawMessage, at span) error) (r records, err error) {
	if err := utils.CheckPath(path); err != nil {
		return r, err
	}
	f, err := os.Open(path)
	if err != nil {
		return r, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return r, err
	}
	r = records{path: path, size: st.Size(), time: st.ModTime(), at: map[string]span{}}
	d := json.NewDecoder(bufio.NewReaderSize(f, 1<<16))
	want := func(t json.Delim) error {
		if have, err := d.Token(); err != nil || have != t {
			return errors.New("it does not have the form of a report")
		}
		return nil
	}
	if err := want('{'); err != nil {
		return r, err
	}
	for d.More() {
		t, err := d.Token()
		if err != nil {
			return r, err
		}
		key, _ := t.(string)
		if key != "files" {
			var value json.RawMessage
			if err := d.Decode(&value); err != nil {
				return r, err
			}
			if err := head(key, value); err != nil {
				return r, err
			}
			continue
		}
		if err := want('['); err != nil {
			return r, err
		}
		for d.More() {
			at := span{from: d.InputOffset()}
			var text json.RawMessage
			if err := d.Decode(&text); err != nil {
				return r, err
			}
			at.to = d.InputOffset()
			if err := record(text, at); err != nil {
				return r, err
			}
		}
		if err := want(']'); err != nil {
			return r, err
		}
	}
	if err := want('}'); err != nil {
		return r, err
	}
	if _, err := d.Token(); err != io.EOF {
		return r, errors.New("something follows its end")
	}
	return r, nil
}

// text returns one file of the report as it was written.
func (r *records) text(id string) ([]byte, error) {
	at, ok := r.at[id]
	if !ok {
		return nil, fmt.Errorf("the report has no file %q", id)
	}
	f, err := os.Open(r.path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if st, err := f.Stat(); err != nil || st.Size() != r.size || !st.ModTime().Equal(r.time) {
		return nil, ErrReportChanged
	}
	b := make([]byte, at.to-at.from)
	if _, err := f.ReadAt(b, at.from); err != nil {
		return nil, err
	}
	return bytes.TrimLeft(b, ", \t\r\n"), nil
}

// AnalysisIndex is a report of analyze without its files, which are read on
// demand.
type AnalysisIndex struct {
	Head Analysis // without Files
	records
}

// IndexAnalysis reads a report of analyze and gives every file once.
func IndexAnalysis(path string, each func(*Analyzed)) (*AnalysisIndex, error) {
	x := &AnalysisIndex{}
	head := map[string]json.RawMessage{}
	r, err := eachRecord(path, func(key string, value json.RawMessage) error {
		head[key] = value
		return nil
	}, func(text json.RawMessage, at span) error {
		if string(head["schema"]) != `"`+AnalysisSchema+`"` {
			return errors.New("another form")
		}
		var f Analyzed
		if err := json.Unmarshal(text, &f); err != nil {
			return err
		}
		each(&f)
		if x.at == nil {
			x.at = map[string]span{}
		}
		x.at[f.ID] = at
		return nil
	})
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		return nil, fmt.Errorf("%q is not a report of analyze in the form %s: %w", path, AnalysisSchema, err)
	}
	b, err := json.Marshal(head)
	if err == nil {
		err = json.Unmarshal(b, &x.Head)
	}
	if err != nil || x.Head.Schema != AnalysisSchema {
		return nil, fmt.Errorf("%q is not a report of analyze in the form %s", path, AnalysisSchema)
	}
	r.at = x.at
	x.records = r
	return x, nil
}

// File reads the complete entry of one file.
func (x *AnalysisIndex) File(id string) (f Analyzed, err error) {
	b, err := x.text(id)
	if err == nil {
		err = json.Unmarshal(b, &f)
	}
	return f, err
}

// CombinedIndex is a report of combine whose files are read on demand.
type CombinedIndex struct {
	Head   CombinedHead
	offers []*evidence.Borrowed
	records
}

// IndexCombined reads a report of combine in either form and gives every file
// once.
func IndexCombined(path string, each func(*CombinedFile)) (*CombinedIndex, error) {
	x := &CombinedIndex{}
	at := map[string]span{}
	r, err := eachRecord(path, func(key string, value json.RawMessage) error {
		switch key {
		case "schema":
			return json.Unmarshal(value, &x.Head.Schema)
		case "complete":
			return json.Unmarshal(value, &x.Head.Complete)
		case "incomplete":
			return json.Unmarshal(value, &x.Head.Incomplete)
		case "summary":
			return json.Unmarshal(value, &x.Head.Gains)
		case "offers":
			return json.Unmarshal(value, &x.offers)
		}
		return nil
	}, func(text json.RawMessage, s span) error {
		f, err := x.decode(text)
		if err != nil {
			return err
		}
		each(&f)
		at[f.ID] = s
		return nil
	})
	if err == nil && x.Head.Schema != CombinationSchema && x.Head.Schema != CompactSchema {
		err = errors.New("another form")
	}
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		return nil, fmt.Errorf("%q is not a report of combine in the form %s or %s: %w", path, CombinationSchema, CompactSchema, err)
	}
	r.at = at
	x.records = r
	return x, nil
}

func (x *CombinedIndex) decode(text []byte) (f CombinedFile, err error) {
	switch x.Head.Schema {
	case CombinationSchema:
		err = json.Unmarshal(text, &f)
		return f, err
	case CompactSchema:
	default: // which every report states first
		return f, errors.New("another form")
	}
	var c CompactedFile
	if err := json.Unmarshal(text, &c); err != nil {
		return f, err
	}
	f = c.CombinedFile
	f.Borrowed = nil
	for _, n := range c.Borrowed {
		if n < 0 || n >= len(x.offers) || x.offers[n] == nil {
			return f, errors.New("an offer is missing")
		}
		f.Borrowed = append(f.Borrowed, x.offers[n])
	}
	return f, nil
}

// File reads the complete entry of one file. It returns false for a file that
// has no relation worth telling.
func (x *CombinedIndex) File(id string) (f CombinedFile, ok bool, err error) {
	if _, ok := x.at[id]; !ok {
		return f, false, nil
	}
	b, err := x.text(id)
	if err == nil {
		f, err = x.decode(b)
	}
	return f, err == nil, err
}

// Command names prints the unified preview's best name for every file in a
// report from "recovername ocr --json" or "recovername vision --json". It
// reads standard input and is used for evaluation only.
package main

import (
	"encoding/json"
	"io"
	"log"
	"os"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"github.com/djblackett/bootdev-hackathon/internal/naming"
)

type row struct {
	Path   string `json:"path"`
	Name   string `json:"name,omitempty"`
	Class  string `json:"class,omitempty"`
	Action string `json:"action"`
	Source string `json:"source,omitempty"`
	Pool   int    `json:"pool"`
	Looked bool   `json:"looked"`          // the image model ran
	Seen   string `json:"seen,omitempty"`  // its description
	Grade  string `json:"grade,omitempty"` // and grade
	Words  int    `json:"words"`           // reliable words from recognition
}

func main() {
	raw, err := io.ReadAll(os.Stdin)
	if err != nil {
		log.Fatal(err)
	}
	var files []evidence.FileEvidence
	if json.Unmarshal(raw, &files) != nil {
		var r struct{ Files []evidence.FileEvidence }
		if err := json.Unmarshal(raw, &r); err != nil {
			log.Fatal(err)
		}
		files = r.Files
	}
	var out []row
	for _, ev := range files {
		r := naming.Unify(naming.FromRecovery(ev), 80, false)
		w := row{Path: ev.Path, Action: r.Action, Pool: len(r.Pool)}
		if len(r.Pool) > 0 {
			w.Name, w.Class, w.Source = r.Pool[0].Base, string(r.Pool[0].Class), r.Pool[0].Support[0].Producer
		}
		if v := ev.Visual; v != nil {
			w.Looked, w.Seen, w.Grade = v.Device != "", v.Description, string(v.Grade)
		}
		if ev.Reading != nil {
			w.Words = ev.Reading.Trusted
		}
		out = append(out, w)
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", " ")
	if err := enc.Encode(out); err != nil {
		log.Fatal(err)
	}
}

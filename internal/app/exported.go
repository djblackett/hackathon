package app

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"

	"github.com/djblackett/bootdev-hackathon/internal/utils"
)

// Exported marks a file that recover took out of another one, so that it does
// not pass for a separate find. It rests on the manifest beside the file, which
// anyone could have written. It is therefore only shown and changes no name,
// relation or strength.
type Exported struct {
	Source       string `json:"source"` // its path at that time
	SourceSHA256 string `json:"sourceSha256"`
	Part         string `json:"part,omitempty"`
	Kind         string `json:"kind"`
}

const manifestLimit = 32 << 20

type exports map[string]map[string]Exported // folder, then file name

func (e exports) find(path, digest string) *Exported {
	dir := filepath.Dir(path)
	known, ok := e[dir]
	if !ok {
		known = readManifest(filepath.Join(dir, ManifestName))
		e[dir] = known
	}
	if x, ok := known[filepath.Base(path)+"\n"+digest]; ok && digest != "" {
		return &x
	}
	return nil
}

func readManifest(path string) map[string]Exported {
	if st, err := os.Lstat(path); err != nil || !st.Mode().IsRegular() || st.Size() > manifestLimit {
		return nil
	}
	var m Manifest
	if utils.ReadUnchanged(context.Background(), path, func(r io.Reader) error {
		return json.NewDecoder(io.LimitReader(r, manifestLimit)).Decode(&m)
	}) != nil || m.Schema != ManifestSchema {
		return nil
	}
	out := map[string]Exported{}
	for _, a := range m.Source.Artifacts {
		if a.State == ArtifactWritten {
			out[a.File+"\n"+a.SHA256] = Exported{m.Source.Path, m.Source.SHA256, a.Part, a.Kind}
		}
	}
	return out
}

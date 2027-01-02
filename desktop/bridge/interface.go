package bridge

//lint:file-ignore ST1005 a person reads these errors in the window

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"

	"github.com/djblackett/bootdev-hackathon/internal/engine"
	"github.com/djblackett/bootdev-hackathon/internal/utils"
)

// Interface is how a person likes the window to look. It says nothing about
// files: no name, path, search or decision is in it. Whatever can't be read or
// makes no sense is replaced by the usual value, one by one, so it never keeps
// the program from starting.
type Interface struct {
	Appearance string               `json:"appearance"` // system, light or dark
	Zoom       float64              `json:"zoom"`
	Inspector  int                  `json:"inspector"` // width of the details, in percent
	Views      map[string]ViewStyle `json:"views"`
}

// ViewStyle is how one list is shown.
type ViewStyle struct {
	Sort       string         `json:"sort,omitempty"`
	Descending bool           `json:"descending,omitempty"`
	Everything bool           `json:"everything,omitempty"` // also collections that other views show
	Widths     map[string]int `json:"widths,omitempty"`     // of columns, in pixels
}

const (
	interfaceFile   = "interface.json"
	interfaceSchema = "interface-1"
	interfaceNote   = "How the window looks. It holds nothing about your files, and can be deleted."
	mostInterface   = 64 << 10 // bytes
)

type keptInterface struct {
	Schema string `json:"schema"`
	Note   string `json:"note"`
	Interface
}

// viewSorts are the orders that each list offers, the usual one first.
var viewSorts = map[string][]engine.Sort{
	"files":       {engine.ByPath, engine.ByName, engine.ByType, engine.BySize, engine.ByStrength, engine.ByCare, engine.ByCopies},
	"duplicates":  {engine.ByExtra, engine.ByPath, engine.ByFiles, engine.BySize, engine.ByTotal, engine.ByNamed},
	"versions":    {engine.ByFirm, engine.ByName, engine.ByPath, engine.ByFiles, engine.ByStated, engine.ByConflict},
	"collections": {engine.ByFirm, engine.ByName, engine.ByKind, engine.ByFiles, engine.ByDoubt, engine.ByDecision},
}

func usualInterface() Interface {
	out := Interface{Appearance: "system", Zoom: 1, Inspector: 46, Views: map[string]ViewStyle{}}
	for view, sorts := range viewSorts {
		out.Views[view] = ViewStyle{Sort: string(sorts[0]), Descending: view != "files"}
	}
	return out
}

// sensible replaces what no window could have stored.
func (i Interface) sensible() Interface {
	out := usualInterface()
	if slices.Contains([]string{"system", "light", "dark"}, i.Appearance) {
		out.Appearance = i.Appearance
	}
	if i.Zoom >= 0.5 && i.Zoom <= 3 {
		out.Zoom = i.Zoom
	}
	if i.Inspector >= 20 && i.Inspector <= 80 {
		out.Inspector = i.Inspector
	}
	for view, sorts := range viewSorts {
		v, ok := i.Views[view]
		if !ok {
			continue
		}
		new := out.Views[view]
		if slices.Contains(sorts, engine.Sort(v.Sort)) {
			new.Sort, new.Descending = v.Sort, v.Descending
		}
		new.Everything = v.Everything && view == "collections"
		for column, width := range v.Widths {
			if len(column) <= 20 && len(new.Widths) < 20 && width >= 40 && width <= 2000 {
				if new.Widths == nil {
					new.Widths = map[string]int{}
				}
				new.Widths[column] = width
			}
		}
		out.Views[view] = new
	}
	return out
}

var errLater = errors.New("A later version of File review wrote the settings of the window. They stay as they are.")

// LoadInterface reads the settings of a folder. It always returns something
// usable. Later means that a newer program wrote them.
func LoadInterface(dir string) (_ Interface, later bool) {
	path := filepath.Join(dir, interfaceFile)
	st, err := os.Lstat(path)
	if err != nil || !st.Mode().IsRegular() || st.Size() > mostInterface {
		return usualInterface(), false
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return usualInterface(), false
	}
	var head struct{ Schema string }
	if json.Unmarshal(b, &head) != nil {
		return usualInterface(), false // damaged, and replaced by the next change
	}
	if head.Schema != interfaceSchema {
		return usualInterface(), head.Schema != ""
	}
	var kept keptInterface
	_ = json.Unmarshal(b, &kept) // a field of another kind is left out, and the others count
	return kept.sensible(), false
}

// Interface returns the settings of the window.
func (d *Desk) Interface() Interface {
	i, _ := LoadInterface(d.library.Dir)
	return i
}

// KeepInterface stores the settings of the window and returns what was stored.
func (d *Desk) KeepInterface(i Interface) (Interface, error) {
	if _, later := LoadInterface(d.library.Dir); later {
		return i, errLater
	}
	return d.keepInterface(i.sensible())
}

// ResetInterface goes back to the usual settings of the window. Analyses, their
// list and their results stay.
func (d *Desk) ResetInterface() (Interface, error) { return d.keepInterface(usualInterface()) }

func (d *Desk) keepInterface(i Interface) (Interface, error) {
	d.styling.Lock()
	defer d.styling.Unlock()
	if d.ask.Appearance != nil {
		d.ask.Appearance(i.Appearance) // also if it can't be stored
	}
	dir := d.library.Dir
	path := filepath.Join(dir, interfaceFile)
	if utils.CheckPath(path) != nil || os.MkdirAll(dir, 0o700) != nil ||
		utils.PrivateJSON(path, keptInterface{interfaceSchema, interfaceNote, i}, true) != nil {
		return i, errors.New("The settings of the window could not be stored. They count until it is closed.")
	}
	return i, nil
}

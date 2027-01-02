package bridge

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/djblackett/bootdev-hackathon/internal/engine"
	"github.com/djblackett/bootdev-hackathon/internal/engine/enginetest"
)

func stored(t *testing.T, dir, text string) Interface {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, interfaceFile), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	i, _ := LoadInterface(dir)
	return i
}

func TestTheWindowKeepsItsLook(t *testing.T) {
	x := desk(t, 1)
	if got := x.Interface(); !reflect.DeepEqual(got, usualInterface()) {
		t.Fatal("first start", got)
	}
	if _, err := os.Stat(filepath.Join(x.base, interfaceFile)); err == nil {
		t.Fatal("reading wrote the settings")
	}
	i := x.Interface()
	i.Appearance, i.Zoom, i.Inspector = "dark", 1.5, 60
	i.Views["collections"] = ViewStyle{Sort: "files", Descending: true, Everything: true, Widths: map[string]int{"Title": 320, "Files": 3}}
	i.Views["/home/me/secret"] = ViewStyle{Sort: "path"}
	got, err := x.KeepInterface(i)
	if err != nil {
		t.Fatal(err)
	}
	x.open(t) // another start
	if again := x.Home().Interface; !reflect.DeepEqual(got, again) || again.Appearance != "dark" || again.Zoom != 1.5 || again.Inspector != 60 {
		t.Fatal(again, got)
	}
	if v := got.Views["collections"]; v.Sort != "files" || !v.Everything || !reflect.DeepEqual(v.Widths, map[string]int{"Title": 320}) {
		t.Fatal(v)
	}
	b, _ := os.ReadFile(filepath.Join(x.base, interfaceFile))
	if strings.Contains(string(b), "secret") || strings.Contains(string(b), x.source) {
		t.Fatal("a path got into the settings")
	}
	if got, err := x.ResetInterface(); err != nil || !reflect.DeepEqual(got, usualInterface()) || !reflect.DeepEqual(x.Interface(), got) {
		t.Fatal(got, err)
	}
	if !reflect.DeepEqual(x.looks, []string{"dark", "system"}) {
		t.Fatal("the frame of the window heard", x.looks)
	}
}

func TestSpoiledSettingsKeepNobodyOut(t *testing.T) {
	x := desk(t, 1)
	if err := os.MkdirAll(x.base, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"", "{", "null", "[]", "\x00\xff", `"x"`, strings.Repeat("[", 50_000), strings.Repeat(" ", mostInterface+1), `{"schema":"interface-1","views":{"files":null},"zoom":1e300,"inspector":-4,"appearance":"<script>"}`} {
		if got := stored(t, x.base, text); !reflect.DeepEqual(got, usualInterface()) {
			t.Errorf("%.30q: %v", text, got)
		}
		if _, err := x.KeepInterface(x.Interface()); err != nil {
			t.Errorf("%.30q can't be replaced: %v", text, err)
		}
	}
	// One wrong value doesn't spoil the others.
	if got := stored(t, x.base, `{"schema":"interface-1","zoom":"large","appearance":"dark","views":{"versions":{"sort":"later","descending":false}}}`); got.Appearance != "dark" || got.Zoom != 1 || got.Views["versions"].Sort != "strength" || !got.Views["versions"].Descending {
		t.Error(got)
	}
	// What a later version wrote is not lost by using this one, unless a person asks.
	later := `{"schema":"interface-2","appearance":{"mode":"dark"}}`
	if got := stored(t, x.base, later); !reflect.DeepEqual(got, usualInterface()) {
		t.Error(got)
	}
	if _, err := x.KeepInterface(usualInterface()); err != errLater {
		t.Error(err)
	}
	if b, _ := os.ReadFile(filepath.Join(x.base, interfaceFile)); string(b) != later {
		t.Error("the settings of a later version were changed")
	}
	if _, err := x.ResetInterface(); err != nil {
		t.Error(err)
	}
	if runtime.GOOS != "windows" {
		path := filepath.Join(x.base, interfaceFile)
		other := filepath.Join(x.base, "other")
		if os.WriteFile(other, []byte("mine"), 0o600) != nil || os.Remove(path) != nil || os.Symlink(other, path) != nil {
			t.Fatal("no link")
		}
		if _, err := x.KeepInterface(usualInterface()); err == nil {
			t.Error("a link was followed")
		}
		if b, _ := os.ReadFile(other); string(b) != "mine" {
			t.Error("the target of a link was changed")
		}
	}
}

// Every order that the settings can hold is one that the engine knows.
func TestTheEngineKnowsEveryOrder(t *testing.T) {
	r, s, _, _ := full(t, enginetest.Options{Files: 300})
	w := engine.Window{Limit: 5}
	for view, sorts := range viewSorts {
		for _, by := range sorts {
			var err error
			switch view {
			case "files":
				_, err = r.Files(s, engine.FileQuery{Sort: by, Window: w})
			case "duplicates":
				_, err = r.Duplicates(s, engine.CopyQuery{Sort: by, Window: w})
			case "versions":
				_, err = r.Families(s, engine.FamilyQuery{Sort: by, Window: w})
			case "collections":
				_, err = r.Collections(s, engine.CollectionQuery{Sort: by}, w)
			}
			if err != nil {
				t.Error(view, by, err)
			}
		}
	}
}

func TestTheDemoIsOfferedOnlyIfItIsThere(t *testing.T) {
	x := desk(t, 1)
	if x.Home().Demo {
		t.Error("a demo was offered without one")
	}
	if s, err := x.ChooseDemo(); s != nil || err != nil {
		t.Error(s, err)
	}
	for _, missing := range []string{filepath.Join(x.source, "none"), "Demo", `\\server\share\Demo`} {
		x.demo = missing
		x.open(t)
		if x.Home().Demo {
			t.Error(missing)
		}
	}
	x.demo = x.source
	x.open(t)
	if !x.Home().Demo {
		t.Fatal("the demo is not offered")
	}
	s, err := x.ChooseDemo()
	if err != nil || len(s.Roots) != 1 || s.Roots[0].Path != x.source || !s.Place.Usual {
		t.Fatal(s, err)
	}
	if x.Home().Job != 0 {
		t.Error("choosing the demo started something")
	}
}

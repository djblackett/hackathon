// Fixture writes a complete review folder about files that don't exist, for
// tests of the desktop program. With -answer it opens such folders with the
// bridge of that program and answers the calls of ui/explore.mjs, which come and
// go as lines of JSON. It opens no port. With -snapshot and -changes it says what
// happened to folders, for native/check.ps1. With -sources it writes real files
// instead, good and hostile ones, and scans them.
package main

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"time"

	"github.com/djblackett/bootdev-hackathon/desktop/bridge"
	"github.com/djblackett/bootdev-hackathon/internal/engine"
	"github.com/djblackett/bootdev-hackathon/internal/engine/enginetest"
	"github.com/djblackett/bootdev-hackathon/internal/engine/enginetest/corpus"
)

func main() {
	engine.WorkerMain()
	out := flag.String("out", "", "a new folder for the review")
	files := flag.Int("files", 10_000, "files in it")
	equal := flag.Int("equal", 0, "size of one large group of copies (default a hundredth of the files)")
	hub := flag.Int("hub", 0, "relations of one file (default a hundredth of the files)")
	family := flag.Int("family", 0, "size of one large family of versions, and its collection (default a hundredth of the files, and none below 20,000)")
	sources := flag.String("sources", "", "a new folder for files to scan")
	library := flag.String("library", "", "with -answer: where new analyses are kept")
	choose := flag.String("choose", "", "with -answer: folders that the dialogs return in turn, separated as in PATH; an empty one cancels")
	demo := flag.String("demo", "", "with -answer: the folder with made-up files beside the program")
	corpusOnly := flag.Bool("files-only", false, "with -sources: write the files and don't scan them")
	collection := flag.Int("collection", 0, "with -sources: copies of the made-up documents, for a larger folder")
	measure := flag.String("time", "", "analyse this folder without a window into -out, and print the times")
	poll := flag.Duration("poll", 0, "with -time: ask for the progress this often, and stop nothing")
	answers := flag.Bool("answer", false, "answer calls about the folders that follow")
	snapshot := flag.String("snapshot", "", "write what the folder that follows holds into this file, once it is at rest")
	changes := flag.String("changes", "", "compare the folder that follows with this file, and bring the file up to date")
	flag.Parse()
	if *snapshot != "" || *changes != "" {
		if err := watch(*snapshot, *changes, flag.Arg(0)); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if *answers {
		if err := answer(flag.Args(), *library, *demo, filepath.SplitList(*choose), os.Stdin, os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if *measure != "" {
		if err := timed(*measure, *out, *poll); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if *sources != "" {
		if err := scan(*sources, *out, *corpusOnly, *collection); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if *equal == 0 {
		*equal = *files / 100
	}
	if *hub == 0 {
		*hub = *files / 100
	}
	if *family == 0 && *files >= 20_000 {
		*family = *files / 100
	}
	if err := write(*out, enginetest.Options{Files: *files, Equal: *equal, Hub: *hub, Family: *family}); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// scan writes files and has the engine analyse them, without optional parts.
func scan(sources, out string, only bool, more int) error {
	sources, err := filepath.Abs(sources)
	if err != nil {
		return err
	}
	if out, err = filepath.Abs(out); err != nil {
		return err
	}
	if err := os.Mkdir(sources, 0o700); err != nil {
		return err
	}
	all := corpus.Hostile()
	maps.Copy(all, corpus.Ordinary())
	if more > 0 { // sets of ordinary files, and the odd ones in a folder of their own
		odd := all
		if all, err = corpus.Collection(more); err != nil {
			return err
		}
		for name, b := range odd {
			all["odd files/"+name] = b
		}
		all["large/readings.csv"] = bytes.Repeat([]byte("2024-03-01,harbour,17,2.5,ok\n"), 1<<19)
	} else {
		all["poster.jpg"] = corpus.JPEG(9900, 10_000) // nearly as large as is decoded at all
		for i := range 40 {                           // to walk through quickly
			all[fmt.Sprintf("roll/shot-%02d.jpg", i)] = corpus.JPEG(1600+i, 1200)
		}
	}
	for name, b := range all {
		path := filepath.Join(sources, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(path, b, 0o600); err != nil {
			return err
		}
	}
	if only {
		fmt.Printf("{\"made\":{\"Files\":%d}}\n", len(all))
		return nil
	}
	job, err := engine.New(engine.Models{}).Scan(context.Background(), engine.Request{Workspace: engine.At(out), Roots: []string{sources}, Config: engine.Defaults()})
	if err != nil {
		return err
	}
	if _, err := job.Result(); err != nil {
		return err
	}
	fmt.Printf("{\"made\":{\"Files\":%d}}\n", len(all))
	return nil
}

// watch prints one line for each difference, and nothing if there is none.
func watch(snapshot, changes, dir string) error {
	var now enginetest.Snapshot
	var out []enginetest.Change
	var err error
	if snapshot != "" {
		now, out, err = enginetest.Settled(dir)
	} else {
		var old enginetest.Snapshot
		b, err := os.ReadFile(changes)
		if err != nil {
			return err
		}
		if err := json.Unmarshal(b, &old); err != nil {
			return err
		}
		if now, err = enginetest.Take(dir); err != nil {
			return err
		}
		out = old.Compare(now)
	}
	if err != nil {
		return err
	}
	for _, c := range out {
		fmt.Println(c)
	}
	b, err := json.Marshal(now)
	if err != nil {
		return err
	}
	return os.WriteFile(cmp.Or(snapshot, changes), b, 0o600)
}

func write(dir string, o enginetest.Options) error {
	if err := os.Mkdir(dir, 0o700); err != nil {
		return err // also refuses a folder that exists
	}
	begin := time.Now()
	made, err := enginetest.Write(context.Background(), dir, o)
	if err != nil {
		return err
	}
	size, err := enginetest.Size(dir)
	if err != nil {
		return err
	}
	b, err := json.Marshal(map[string]any{"made": made, "bytes": size, "seconds": time.Since(begin).Seconds()})
	fmt.Println(string(b))
	return err
}

// outside does what the system does to a window.
type outside struct {
	desk *bridge.Desk
	quit chan struct{}
}

// PressClose says whether the window would have closed.
func (o *outside) PressClose() bool { return bridge.MayClose(o.desk) }

// HasQuit says whether the program would have ended.
func (o *outside) HasQuit() bool {
	select {
	case <-o.quit:
		return true
	default:
		return false
	}
}

// answer calls the methods of the bridge by name, as Wails does. Each opening
// takes the next folder.
func answer(dirs []string, library, demo string, choose []string, in io.Reader, out io.Writer) error {
	n := 0
	review := bridge.New(func() (string, error) {
		if len(dirs) == 0 {
			return "", errors.New("no folders")
		}
		n++
		return dirs[(n-1)%len(dirs)], nil
	})
	next := func() (string, error) {
		if len(choose) == 0 {
			return "", nil
		}
		dir := choose[0]
		choose = choose[1:]
		return dir, nil
	}
	quit := make(chan struct{})
	var once sync.Once
	desk := bridge.NewDesk(review, engine.New(engine.Models{}), engine.Library{Dir: library}, bridge.Dialogs{Source: next, Place: next, Demo: demo, Quit: func() { once.Do(func() { close(quit) }) }})
	defer desk.ServiceShutdown()
	services := []reflect.Value{reflect.ValueOf(review), reflect.ValueOf(desk), reflect.ValueOf(&outside{desk, quit})}
	lines := bufio.NewScanner(in)
	lines.Buffer(nil, 1<<20)
	var turn sync.Mutex // one answer at a time, in any order
	reply := json.NewEncoder(out)
	var wrong error
	for lines.Scan() {
		var call struct {
			ID   int
			Name string
			Args []json.RawMessage
		}
		if err := json.Unmarshal(lines.Bytes(), &call); err != nil {
			return err
		}
		var f reflect.Value
		for _, s := range services {
			if f = s.MethodByName(call.Name); f.IsValid() {
				break
			}
		}
		if !f.IsValid() || f.Type().NumIn() != len(call.Args) {
			return fmt.Errorf("no method %q with %d values", call.Name, len(call.Args))
		}
		var values []reflect.Value
		for i, a := range call.Args {
			v := reflect.New(f.Type().In(i))
			if err := json.Unmarshal(a, v.Interface()); err != nil {
				return err
			}
			values = append(values, v.Elem())
		}
		go func() { // calls overlap in the window too
			said := map[string]any{"ID": call.ID}
			for _, v := range f.Call(values) {
				if err, ok := v.Interface().(error); ok {
					said["error"] = err.Error()
				} else if v.Type() != reflect.TypeFor[error]() {
					said["value"] = v.Interface()
				}
			}
			turn.Lock()
			defer turn.Unlock()
			wrong = errors.Join(wrong, reply.Encode(said))
		}()
	}
	turn.Lock()
	defer turn.Unlock()
	return errors.Join(wrong, lines.Err())
}

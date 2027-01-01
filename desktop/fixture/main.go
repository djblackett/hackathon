// Fixture writes a complete review folder about files that don't exist, for
// tests of the desktop program. With -answer it opens such folders with the
// bridge of that program and answers the calls of ui/explore.mjs, which come and
// go as lines of JSON. It opens no port.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"reflect"
	"time"

	"github.com/djblackett/bootdev-hackathon/desktop/bridge"
	"github.com/djblackett/bootdev-hackathon/internal/engine/enginetest"
)

func main() {
	out := flag.String("out", "", "a new folder for the review")
	files := flag.Int("files", 10_000, "files in it")
	equal := flag.Int("equal", 0, "size of one large group of copies (default a hundredth of the files)")
	hub := flag.Int("hub", 0, "relations of one file (default a hundredth of the files)")
	answers := flag.Bool("answer", false, "answer calls about the folders that follow")
	flag.Parse()
	if *answers {
		if err := answer(flag.Args(), os.Stdin, os.Stdout); err != nil {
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
	if err := write(*out, enginetest.Options{Files: *files, Equal: *equal, Hub: *hub}); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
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

// answer calls the methods of the bridge by name, as Wails does. Each opening
// takes the next folder.
func answer(dirs []string, in io.Reader, out io.Writer) error {
	n := 0
	service := reflect.ValueOf(bridge.New(func() (string, error) {
		if len(dirs) == 0 {
			return "", errors.New("no folders")
		}
		n++
		return dirs[(n-1)%len(dirs)], nil
	}))
	lines := bufio.NewScanner(in)
	lines.Buffer(nil, 1<<20)
	for lines.Scan() {
		var call struct {
			Name string
			Args []json.RawMessage
		}
		if err := json.Unmarshal(lines.Bytes(), &call); err != nil {
			return err
		}
		f := service.MethodByName(call.Name)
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
		reply := map[string]any{}
		for _, v := range f.Call(values) {
			if err, ok := v.Interface().(error); ok {
				reply["error"] = err.Error()
			} else if v.Type() != reflect.TypeFor[error]() {
				reply["value"] = v.Interface()
			}
		}
		if err := json.NewEncoder(out).Encode(reply); err != nil {
			return err
		}
	}
	return lines.Err()
}

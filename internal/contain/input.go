//go:build windows || (linux && amd64 && !cgo)

package contain

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/djblackett/bootdev-hackathon/internal/source"
)

const (
	maxInput = 64 << 20
	// badStart is the exit status of a worker that could not restrict itself.
	badStart = 125
)

var errRefused = errors.New("a verified single local input is required")

// Inspect rejects unsupported paths before catalog comparison. The broker
// repeats the check on the handle that it reads the input from.
func Inspect(path string) (os.FileInfo, error) {
	f, err := openSource(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return f.Stat()
}

// load copies a source into memory that only this process can write to, and
// compares it there. Nothing that happens to the file afterwards matters.
func load(ctx context.Context, r Request, name string) (*input, error) {
	want, err := hex.DecodeString(r.SHA256)
	if err != nil || len(want) != sha256.Size {
		return nil, errRefused
	}
	f, err := openSource(r.Source)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.Size() > maxInput {
		return nil, errRefused
	}
	return fill(st.Size(), name, func(b []byte) error {
		for done := 0; done < len(b); {
			if err := ctx.Err(); err != nil {
				return err
			}
			n, err := io.ReadFull(f, b[done:min(done+1<<20, len(b))])
			if done += n; err != nil {
				return errRefused // shorter than it was
			}
		}
		var more [1]byte
		if n, err := f.Read(more[:]); n != 0 || err != io.EOF {
			return errRefused
		}
		if sha256.Sum256(b) != [sha256.Size]byte(want) {
			return errRefused
		}
		return nil
	})
}

func seal(data []byte, name string) (*input, error) {
	return fill(int64(len(data)), name, func(b []byte) error { copy(b, data); return nil })
}

// The restrictions come before everything that this program does by itself.
func init() {
	where := os.Getenv(inputEnv)
	if where == "" || len(os.Args) < 2 || !strings.HasPrefix(os.Args[1], workerPrefix) {
		return
	}
	os.Unsetenv(inputEnv)
	if err := receive(where); err != nil {
		os.Exit(badStart)
	}
	if os.Args[1] == checkFlag {
		f, err := source.Open("check")
		if err != nil {
			os.Exit(badStart)
		}
		if _, err = io.Copy(os.Stdout, f); err != nil {
			os.Exit(badStart)
		}
		os.Exit(0)
	}
}

func receive(where string) error {
	part := strings.SplitN(where, ":", 3)
	if len(part) != 3 {
		return errors.New("no input")
	}
	at, err := strconv.ParseUint(part[0], 10, 64)
	size, err2 := strconv.ParseInt(part[1], 10, 64)
	if err != nil || err2 != nil || size < 0 || size > maxInput {
		return errors.New("no input")
	}
	data, err := view(uintptr(at), int(size))
	if err != nil {
		return err
	}
	source.Hold(part[2], data)
	return restrict()
}

// program is what runs as the reader of pictures and text.
func program() (string, error) {
	if reader == "" {
		return os.Executable()
	}
	return beside(reader)
}

// missing says why there is no such program.
func missing() string {
	if _, err := program(); err != nil {
		return reader + " is missing beside the program"
	}
	return ""
}

func beside(name string) (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	path := filepath.Join(filepath.Dir(exe), name)
	st, err := os.Lstat(path)
	if err == nil && !st.Mode().IsRegular() {
		err = errRefused
	}
	return path, err
}

// encode writes the message for a worker.
func encode(message any) ([]byte, error) {
	if message == nil {
		return nil, nil
	}
	return json.Marshal(message)
}

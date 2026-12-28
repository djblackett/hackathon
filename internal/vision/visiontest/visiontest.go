// Package visiontest stands in for the optional recognition program in tests
// of other packages.
package visiontest

import (
	"bufio"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"math"
	"os"
)

const flag = "--test-vision"

// Command makes every picture show the same thing. It must be one of the
// descriptions in golden, the path of internal/vision/testdata/golden.json.
// The test binary has to call Main first.
func Command(exe, golden, description string) []string {
	return []string{exe, flag, golden, description}
}

// Main turns the test binary into the program when asked to.
func Main() {
	if len(os.Args) != 4 || os.Args[1] != flag {
		return
	}
	raw, err := os.ReadFile(os.Args[2])
	if err != nil {
		os.Exit(1)
	}
	var golden []struct {
		Description string
		Vector      []byte
	}
	if json.Unmarshal(raw, &golden) != nil {
		os.Exit(1)
	}
	vector := ""
	for _, g := range golden {
		if g.Description == os.Args[3] {
			var b []byte
			for _, x := range g.Vector {
				b = binary.LittleEndian.AppendUint32(b, math.Float32bits(float32(int8(x))))
			}
			vector = base64.StdEncoding.EncodeToString(b)
		}
	}
	if vector == "" {
		os.Exit(1)
	}
	in, out := json.NewDecoder(bufio.NewReader(os.Stdin)), json.NewEncoder(os.Stdout)
	for {
		var m struct{ Pictures [][]byte }
		if in.Decode(&m) != nil {
			os.Exit(0)
		}
		vectors := make([]string, len(m.Pictures))
		for i := range vectors {
			vectors[i] = vector
		}
		_ = out.Encode(map[string]any{"runtime": "test", "device": "cpu", "vectors": vectors})
	}
}

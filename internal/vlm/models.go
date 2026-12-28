package vlm

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// ErrNotInstalled means that a part of the optional setup is missing.
var ErrNotInstalled = errors.New("no local vision-language model is installed")

// File is one part of a model, pinned by content.
type File struct {
	Name   string
	Bytes  int64
	SHA256 string
	URL    string
}

// Model is a model this version was measured with. Others are refused: the
// question, the limits and the memory figures would not be known to fit.
type Model struct {
	Name     string
	Licence  string
	Weights  File
	Eyes     File // the image encoder, called "mmproj" by llama.cpp
	Side     int  // longest side of the picture, chosen by measurement
	Tokens   int  // least number of tokens per picture, 0 for the runtime's choice
	Thinks   bool // has a mode for thinking first, which must be turned off
	Measured string
	Unfit    string // why only the evaluation may use it
}

const (
	hf     = "https://huggingface.co/"
	ollama = "https://registry.ollama.ai/v2/library/"
)

// Models lists the accepted models, best first.
var Models = []Model{
	{
		Name: "qwen3.5-2b", Licence: "Apache-2.0", Side: 384, Thinks: true, Measured: "about 0.5 s per picture on a 6 GB card",
		Weights: File{"Qwen3.5-2B-Q4_K_M.gguf", 1280835840, "aaf42c8b7c3cab2bf3d69c355048d4a0ee9973d48f16c731c0520ee914699223", hf + "unsloth/Qwen3.5-2B-GGUF/resolve/f6d5376be1edb4d416d56da11e5397a961aca8ae/Qwen3.5-2B-Q4_K_M.gguf"},
		Eyes:    File{"mmproj-BF16.gguf", 671372992, "f17196c0d8fc756bc65be60075bd4a359917eee8a438505639511727c585d3c2", hf + "unsloth/Qwen3.5-2B-GGUF/resolve/f6d5376be1edb4d416d56da11e5397a961aca8ae/mmproj-BF16.gguf"},
	},
	{
		Name: "qwen3.5-4b", Licence: "Apache-2.0", Side: 384, Thinks: true, Measured: "no better on photos, better on charts, about 1 s per picture",
		Weights: File{"model.gguf", 2648593216, "a9d0a3e1d8c91732a3812becd31f8d4a8ff57414903f226306069f0437e2ac50", ollama + "qwen3.5/blobs/sha256:a9d0a3e1d8c91732a3812becd31f8d4a8ff57414903f226306069f0437e2ac50"},
		Eyes:    File{"mmproj.gguf", 675569120, "e56a899b1540860385465756dd308c84417410b94dbc1c380adffd20a921ca60", ollama + "qwen3.5/blobs/sha256:e56a899b1540860385465756dd308c84417410b94dbc1c380adffd20a921ca60"},
	},
	{
		Name: "gemma-4-e2b", Licence: "Apache-2.0", Side: 384, Thinks: true,
		Unfit:   "it recognised less in test pictures than smaller models at the same speed",
		Weights: File{"gemma-4-E2B-it-Q4_0.gguf", 2841481184, "8e30dff3ac4c8434c49a7036fa15564bdbb6044e42bf04550bf1a096ad7e6a52", hf + "ggml-org/gemma-4-E2B-it-GGUF/resolve/2a8538c2e2d4687953a86c422c7c623cfd022880/gemma-4-E2B-it-Q4_0.gguf"},
		Eyes:    File{"mmproj-gemma-4-E2B-it-Q8_0.gguf", 557368096, "042cc2561806cd3b5cb5efb25cab76911e3100c43cc09d854904f921924b1429", hf + "ggml-org/gemma-4-E2B-it-GGUF/resolve/2a8538c2e2d4687953a86c422c7c623cfd022880/mmproj-gemma-4-E2B-it-Q8_0.gguf"},
	},
	{
		Name: "smolvlm2-2.2b", Licence: "Apache-2.0", Side: 384,
		Unfit:   "it followed commands and captions printed in test pictures",
		Weights: File{"SmolVLM2-2.2B-Instruct-Q4_K_M.gguf", 1112602656, "0cf76814555b8665149075b74ab6b5c1d428ea1d3d01c1918c12012e8d7c9f58", hf + "ggml-org/SmolVLM2-2.2B-Instruct-GGUF/resolve/1bc3c9f74ceafd4c8d4411cc9cf188bba3798f91/SmolVLM2-2.2B-Instruct-Q4_K_M.gguf"},
		Eyes:    File{"mmproj-SmolVLM2-2.2B-Instruct-Q8_0.gguf", 592523200, "ae07ea1facd07dd3230c4483b63e8cda96c6944ad2481f33d531f79e892dd024", hf + "ggml-org/SmolVLM2-2.2B-Instruct-GGUF/resolve/1bc3c9f74ceafd4c8d4411cc9cf188bba3798f91/mmproj-SmolVLM2-2.2B-Instruct-Q8_0.gguf"},
	},
}

// DefaultDir is where the optional parts are looked for.
func DefaultDir() string {
	base, err := os.UserConfigDir()
	if err != nil {
		return "vlm"
	}
	return filepath.Join(base, "ai-file-renamer", "vlm")
}

func program() string {
	if runtime.GOOS == "windows" {
		return "llama-server.exe"
	}
	return "llama-server"
}

func find(name string, evaluation bool) (Model, error) {
	var names []string
	for _, m := range Models {
		if m.Unfit != "" && !evaluation {
			if m.Name == name {
				return Model{}, fmt.Errorf("%s is not offered: %s", name, m.Unfit)
			}
			continue
		}
		if name == "" || m.Name == name {
			return m, nil
		}
		names = append(names, m.Name)
	}
	return Model{}, fmt.Errorf("%q is not a model this version was measured with; choose %s", name, strings.Join(names, " or "))
}

// locate checks presence and size. Opening the model also checks the contents.
func (m Model) locate(dir string) (weights, eyes string, err error) {
	at := func(f File) (string, error) {
		path := filepath.Join(dir, m.Name, f.Name)
		st, err := os.Stat(path)
		if err != nil || !st.Mode().IsRegular() {
			return "", fmt.Errorf("%w: %s is missing", ErrNotInstalled, path)
		}
		if st.Size() != f.Bytes {
			return "", fmt.Errorf("%s has %d bytes instead of %d; the download may be incomplete", path, st.Size(), f.Bytes)
		}
		return path, nil
	}
	if weights, err = at(m.Weights); err == nil {
		eyes, err = at(m.Eyes)
	}
	return weights, eyes, err
}

func (m Model) megabytes() int { return int((m.Weights.Bytes + m.Eyes.Bytes) >> 20) }

// Setup explains the installation. The program downloads nothing itself.
func Setup(dir string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Looking at pictures with a local vision-language model is optional. Put these into %s:\n", dir)
	fmt.Fprintf(&b, "  1. %s: a llama.cpp build with its libraries (MIT licence), from https://github.com/ggml-org/llama.cpp/releases\n", filepath.Join(dir, "runtime"))
	fmt.Fprintf(&b, "     or a link to the lib/ollama folder of an installed Ollama 0.40 or later\n")
	lead := "  2."
	for _, m := range Models {
		if m.Unfit != "" {
			continue
		}
		fmt.Fprintf(&b, "%s %s (%d MB, %s; %s), two files:\n", lead, filepath.Join(dir, m.Name), m.megabytes(), m.Licence, m.Measured)
		for _, f := range []File{m.Weights, m.Eyes} {
			fmt.Fprintf(&b, "       %s from %s\n         SHA-256 %s\n", f.Name, f.URL, f.SHA256)
		}
		lead = "  or"
	}
	return b.String()
}

package vlm

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// environment tells the runtime where its libraries are. Ollama keeps the
// parts for each kind of graphics card in folders of their own, which
// llama-server does not search.
func environment(dir, folder string) []string {
	paths := []string{folder}
	// Compiled GPU code. Without a lasting place, every start takes over a minute.
	env := []string{"CUDA_CACHE_PATH=" + filepath.Join(dir, "gpu-cache"), "CUDA_CACHE_MAXSIZE=1073741824"}
	for _, name := range []string{"cuda_v13", "cuda_v12", "vulkan"} {
		found, _ := filepath.Glob(filepath.Join(folder, name, "*ggml-*"))
		if len(found) > 0 {
			paths = append(paths, filepath.Join(folder, name))
			env = append(env, "GGML_BACKEND_PATH="+found[0])
			break
		}
	}
	switch runtime.GOOS {
	case "linux":
		env = append(env, "LD_LIBRARY_PATH="+strings.Join(append(paths, "/usr/lib/wsl/lib"), ":"))
	case "windows":
		env = append(env, "PATH="+strings.Join(append(paths, os.Getenv("PATH")), ";"))
	}
	return env
}

// verify hashes a file. An altered model must never reach a native library.
func verify(ctx context.Context, path, want string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha256.New()
	buf := make([]byte, 4<<20)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, err := f.Read(buf)
		h.Write(buf[:n])
		if err == io.EOF {
			break
		} else if err != nil {
			return err
		}
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != want {
		return fmt.Errorf("%s does not match its expected SHA-256; download it again", path)
	}
	return nil
}

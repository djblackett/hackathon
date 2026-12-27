//go:build rustffi && cgo

package main

/*
#cgo LDFLAGS: ${SRCDIR}/../rust/target/release/libimgx.a -lm -ldl -lpthread
#include <stddef.h>
#include <stdint.h>
int64_t imgx_noop(int64_t v);
int64_t imgx_analyze(const uint8_t *data, size_t len, uint8_t *out, size_t cap);
int64_t imgx_measure_rgba(const uint8_t *pix, size_t w, size_t h, uint8_t *out, size_t cap);
*/
import "C"

import (
	"encoding/json"
	"errors"
	"image"
	"os"
	"unsafe"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
)

// Go memory is only borrowed for the duration of a call and holds no pointers,
// which satisfies the cgo passing rules without copying.
func parse(n C.int64_t, out []byte) {
	if n < 0 {
		check(errors.New("rust library failed"))
	}
	var p evidence.PixelMeasurements
	check(json.Unmarshal(out[:n], &p))
}

func native(rows map[string]any, n int, path string, pix *image.NRGBA) {
	out := make([]byte, 4096)
	ptr := func(b []byte) *C.uint8_t { return (*C.uint8_t)(unsafe.Pointer(&b[0])) }
	rows["rust library through cgo"] = timed(n, func() {
		b, err := os.ReadFile(path)
		check(err)
		parse(C.imgx_analyze(ptr(b), C.size_t(len(b)), ptr(out), C.size_t(len(out))), out)
	})
	rows["pixels only: shared with rust library"] = timed(n, func() {
		parse(C.imgx_measure_rgba(ptr(pix.Pix), C.size_t(pix.Rect.Dx()), C.size_t(pix.Rect.Dy()), ptr(out), C.size_t(len(out))), out)
	})
}

func nativeNoop(report map[string]any, n int) {
	const calls = 100000
	t := timed(n, func() {
		for i := range calls {
			C.imgx_noop(C.int64_t(i))
		}
	})
	report["one empty cgo call, ns"] = t["median_us"] * 1000 / calls
}

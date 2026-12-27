//go:build !rustffi || !cgo

package main

import "image"

func native(map[string]any, int, string, *image.NRGBA) {}
func nativeNoop(map[string]any, int)                   {}

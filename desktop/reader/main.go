// Command reader makes previews in contained mode, as ReviewReader.exe beside
// the desktop program. It is a program of its own because it may not use the
// window system, and the toolkit of the window asks for it before main runs.
package main

import "github.com/djblackett/bootdev-hackathon/internal/engine"

func main() { engine.ReaderMain() }

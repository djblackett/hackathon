//go:build measure && !server

package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

func clock() float64 { return float64(time.Now().UnixNano()) / 1e6 }

// processes lists this program and all below it. Pss counts a shared page in
// parts, so the sum over processes is right; Rss counts it each time.
func processes() (out []map[string]any) {
	todo := []string{strconv.Itoa(os.Getpid())}
	for len(todo) > 0 {
		pid := todo[0]
		todo = todo[1:]
		tasks, _ := filepath.Glob("/proc/" + pid + "/task/*/children")
		for _, t := range tasks {
			b, _ := os.ReadFile(t)
			todo = append(todo, strings.Fields(string(b))...)
		}
		name, _ := os.ReadFile("/proc/" + pid + "/comm")
		x := map[string]any{"name": strings.TrimSpace(string(name))}
		b, _ := os.ReadFile("/proc/" + pid + "/smaps_rollup")
		private := 0.0
		for _, l := range strings.Split(string(b), "\n") {
			f := strings.Fields(l)
			if len(f) < 2 {
				continue
			}
			n, _ := strconv.ParseFloat(f[1], 64)
			switch f[0] {
			case "Pss:", "Rss:", "Pss_Anon:", "Pss_File:", "Pss_Shmem:":
				x[strings.ToLower(strings.TrimSuffix(f[0], ":"))] = n / 1024
			case "Private_Clean:", "Private_Dirty:":
				private += n / 1024
			}
		}
		x["private"] = private
		out = append(out, x)
	}
	return out
}

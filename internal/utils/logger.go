package utils

import (
	"io"
	"log"
	"os"
	"sync"
)

var lg *log.Logger
var loggerOnce sync.Once

func promptLogger() *log.Logger {
	loggerOnce.Do(func() {
		f, err := os.OpenFile("rename.log", os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
		if err != nil {
			lg = log.New(io.Discard, "", log.LstdFlags)
			return
		}
		lg = log.New(f, "", log.LstdFlags)
	})
	return lg
}

func LogPrompt(file, prompt, response string) {
	promptLogger().Printf("FILE: %s\nPROMPT:\n%s\nRESPONSE:\n%s\n---\n", file, prompt, response)
}

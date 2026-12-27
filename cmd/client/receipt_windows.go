package main

import (
	"fmt"
	"os"
	"syscall"
)

func receipt(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	var id syscall.ByHandleFileInformation
	if syscall.GetFileInformationByHandle(syscall.Handle(f.Fd()), &id) != nil {
		return ""
	}
	return fmt.Sprintf("%d:%d:%d:%d", id.VolumeSerialNumber, id.FileIndexHigh, id.FileIndexLow, id.LastWriteTime.Nanoseconds())
}

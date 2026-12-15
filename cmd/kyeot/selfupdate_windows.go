//go:build windows

package main

import (
	"errors"
	"os"
)

func folderSafe(string) string {
	return "곁 서버는 맥과 리눅스에서만 앱으로 올릴 수 있어요"
}

func execSelf(string) error { return errors.New("not supported on windows") }

func inodeOf(os.FileInfo) uint64 { return 0 }

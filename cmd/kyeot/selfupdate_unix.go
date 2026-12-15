//go:build !windows

package main

import (
	"os"
	"syscall"
)

// folderSafe: only a folder this account owns and nobody else can write, so the checked file is the one that runs.
func folderSafe(dir string) string {
	fi, err := os.Stat(dir)
	if err != nil {
		return "kyeot 가 있는 폴더를 읽지 못했어요"
	}
	if st, ok := fi.Sys().(*syscall.Stat_t); !ok || int(st.Uid) != os.Getuid() {
		return "kyeot 가 있는 폴더의 주인이 이 계정이 아니라 앱에서는 올리지 않아요"
	}
	if fi.Mode().Perm()&0o022 != 0 {
		return "kyeot 가 있는 폴더를 다른 사용자도 쓸 수 있어 앱에서는 올리지 않아요"
	}
	return ""
}

// execSelf replaces this process with path, same arguments and environment, same PID.
func execSelf(path string) error {
	return syscall.Exec(path, os.Args, os.Environ())
}

func inodeOf(fi os.FileInfo) uint64 {
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		return uint64(st.Ino)
	}
	return 0
}

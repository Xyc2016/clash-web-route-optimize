package main

import (
	"context"
	"net"
	"os"
	"path/filepath"

	"github.com/Microsoft/go-winio"
	"golang.org/x/sys/windows"
)

func defaults(home string) (string, string) {
	dir := os.Getenv("APPDATA")
	if dir == "" {
		dir = filepath.Join(home, "AppData", "Roaming")
	}
	return `\\.\pipe\verge-mihomo`, filepath.Join(dir, "io.github.clash-verge-rev.clash-verge-rev", "profiles.yaml")
}

func dialController(ctx context.Context) (net.Conn, error) { return winio.DialPipeContext(ctx, socket) }

func lockFile(f *os.File, nowait bool) error {
	flags := uint32(windows.LOCKFILE_EXCLUSIVE_LOCK)
	if nowait {
		flags |= windows.LOCKFILE_FAIL_IMMEDIATELY
	}
	return windows.LockFileEx(windows.Handle(f.Fd()), flags, 0, 1, 0, &windows.Overlapped{})
}

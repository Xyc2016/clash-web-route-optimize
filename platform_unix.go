//go:build !windows

package main

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"syscall"
)

func defaults(home string) (string, string) {
	return "/tmp/verge/verge-mihomo.sock", filepath.Join(home, "Library/Application Support/io.github.clash-verge-rev.clash-verge-rev/profiles.yaml")
}

func dialController(ctx context.Context) (net.Conn, error) {
	return (&net.Dialer{}).DialContext(ctx, "unix", socket)
}

func lockFile(f *os.File, nowait bool) error {
	flags := syscall.LOCK_EX
	if nowait {
		flags |= syscall.LOCK_NB
	}
	return syscall.Flock(int(f.Fd()), flags)
}

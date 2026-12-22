//go:build !windows

package main

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestVergeUnixDefaults(t *testing.T) {
	sock, file := defaults("/Users/demo")
	if sock != "/tmp/verge/verge-mihomo.sock" || file != "/Users/demo/Library/Application Support/io.github.clash-verge-rev.clash-verge-rev/profiles.yaml" {
		t.Fatal(sock, file)
	}
	// macOS limits socket path length, so use a short temporary directory.
	dir, err := os.MkdirTemp("/tmp", "route-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(dir)
	original := socket
	defer func() { socket = original }()
	socket = filepath.Join(dir, "core.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	conn, err := dialController(ctx)
	if err != nil {
		t.Fatal(err)
	}
	conn.Close()
}

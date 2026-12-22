package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDaemonLogRotation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "daemon.log")
	w := daemonLog(path)
	for _, v := range []string{"first", "second", "third"} {
		if _, err := w.Write([]byte(v)); err != nil {
			t.Fatal(err)
		}
		if v != "third" {
			if err := os.Truncate(path, 8<<20); err != nil {
				t.Fatal(err)
			}
		}
	}
	for file, want := range map[string]string{path: "third", path + ".1": "second"} {
		f, err := os.Open(file)
		if err != nil {
			t.Fatal(err)
		}
		b := make([]byte, len(want))
		_, err = f.Read(b)
		f.Close()
		if err != nil || string(b) != want {
			t.Fatalf("%s: got %q, %v", file, b, err)
		}
	}
}

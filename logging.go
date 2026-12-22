package main

import (
	"errors"
	"log"
	"os"
	"path/filepath"
)

// The standard logger serializes writes. Keep the previous file across rotations.
type daemonLog string

func (name daemonLog) Write(b []byte) (int, error) {
	path := string(name)
	if info, err := os.Stat(path); err == nil && info.Size()+int64(len(b)) > 8<<20 {
		if err = os.Rename(path, path+".1"); err != nil {
			return 0, err
		}
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return 0, err
	}
	n, err := f.Write(b)
	return n, errors.Join(err, f.Close())
}

func startLog(count int) {
	w := daemonLog(filepath.Join(stateDir, "daemon.log"))
	if _, err := w.Write(nil); err != nil {
		log.Fatal(err)
	}
	log.SetOutput(w)
	log.SetFlags(log.LstdFlags | log.Lmicroseconds)
	log.Printf("daemon started pid=%d groups=%d health=1m optimize=20m", os.Getpid(), count)
}

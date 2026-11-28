package main

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// The log is kept to about a mebibyte plus one older file, which covers weeks
// of sweeps.
const logLimit = 1 << 20

func (b *Bank) logf(format string, args ...any) {
	line := time.Now().Format("2006-01-02 15:04:05") + " " + fmt.Sprintf(format, args...)
	fmt.Fprintln(os.Stderr, "[testbank] "+line)
	if err := os.MkdirAll(filepath.Dir(b.cfg.Log), 0o755); err != nil {
		return
	}
	if fi, err := os.Stat(b.cfg.Log); err == nil && fi.Size() > logLimit {
		os.Rename(b.cfg.Log, b.cfg.Log+".1")
	}
	f, err := os.OpenFile(b.cfg.Log, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintln(f, line)
}

func tail(path string, n int) []string {
	f, err := os.Open(path)
	if err != nil {
		return []string{}
	}
	defer f.Close()
	lines := make([]string, 0, n)
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if len(lines) == n {
			lines = lines[1:]
		}
		lines = append(lines, sc.Text())
	}
	return lines
}

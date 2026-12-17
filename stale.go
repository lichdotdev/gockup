package gockup

import (
	"errors"
	"fmt"
	"hash/fnv"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	// staleCheckInterval bounds how often the source tree is walked.
	staleCheckInterval = 2 * time.Second
	// settleDelay lets an editor or agent finish writing a batch of files before rebuilding.
	settleDelay = 500 * time.Millisecond
)

// sourceWatch rebuilds the binary when the Go module it was built from
// changes, so a long-running preview or MCP server never runs stale code.
type sourceWatch struct {
	root    string // module root, walked for changes; "" for none
	mainDir string // package main, rebuilt
	// extra are more paths whose change calls for a build: the installed
	// design systems' sources and the list of them.
	extra []string
	// rebuild, when set, builds instead of go build in mainDir.
	rebuild func() (string, error)
	since   time.Time

	mu     sync.Mutex
	status string
}

// newSourceWatch finds the module containing file, the caller's main.go; it
// returns nil when there is none, e.g. under -trimpath, which turns it off.
func newSourceWatch(file string, start time.Time) *sourceWatch {
	for dir := filepath.Dir(file); filepath.IsAbs(dir); dir = filepath.Dir(dir) {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return &sourceWatch{root: dir, mainDir: filepath.Dir(file), since: start}
		}
		if filepath.Dir(dir) == dir {
			break
		}
	}
	return nil
}

// Status is a message for the user while the binary is out of date, or "".
func (w *sourceWatch) Status() string {
	if w == nil {
		return ""
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.status
}

func (w *sourceWatch) setStatus(s string) {
	if w == nil {
		return
	}
	w.mu.Lock()
	w.status = s
	w.mu.Unlock()
}

// run polls the source forever and hands every successful rebuild to ready,
// which is expected to replace the process with it.
func (w *sourceWatch) run(ready func(bin string)) {
	for range time.Tick(staleCheckInterval) {
		if !w.changed() {
			continue
		}
		time.Sleep(settleDelay)
		w.since = time.Now()
		if !canRestart {
			w.setStatus("Go source changed: restart gockup to pick it up.")
			continue
		}
		w.setStatus("Go source changed: rebuilding…")
		bin, err := w.build()
		if err != nil {
			w.setStatus(err.Error())
			continue
		}
		w.setStatus("Rebuilt: restarting…")
		ready(bin)
	}
}

func (w *sourceWatch) changed() bool {
	for _, root := range append([]string{w.root}, w.extra...) {
		if root != "" && changedSince(root, w.since) {
			return true
		}
	}
	return false
}

func (w *sourceWatch) build() (string, error) {
	if w.rebuild != nil {
		return w.rebuild()
	}
	return w.goBuild()
}

func (w *sourceWatch) goBuild() (string, error) {
	goBin, err := goCommand()
	if err != nil {
		return "", errors.New("Go source changed but the go command is not on PATH: restart gockup by hand.")
	}
	h := fnv.New64a()
	h.Write([]byte(w.mainDir))
	dir := filepath.Join(os.TempDir(), fmt.Sprintf("gockup-%x", h.Sum64()))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	bin := filepath.Join(dir, "gockup")
	// build beside the target and rename, so a failed build never clobbers the last good binary
	cmd := exec.Command(goBin, "build", "-o", bin+".new", ".")
	cmd.Dir = w.mainDir
	if out, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("Rebuild failed, still running the previous build:\n%s", strings.TrimSpace(string(out)))
	}
	return bin, os.Rename(bin+".new", bin)
}

func changedSince(root string, t time.Time) bool {
	changed := false
	filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		name := d.Name()
		if d.IsDir() {
			if path != root && (strings.HasPrefix(name, ".") || name == "vendor" || name == "testdata") {
				return filepath.SkipDir
			}
			return nil
		}
		if path != root && filepath.Ext(name) != ".go" && name != "go.mod" && name != "go.sum" {
			return nil
		}
		if info, err := d.Info(); err == nil && info.ModTime().After(t) {
			changed = true
			return filepath.SkipAll
		}
		return nil
	})
	return changed
}

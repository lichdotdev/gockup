package gockup

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeAt(t *testing.T, path, body string, mod time.Time) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, mod, mod); err != nil {
		t.Fatal(err)
	}
}

func TestSourceWatchFindsModuleAndChanges(t *testing.T) {
	root := t.TempDir()
	start := time.Now()
	old, later := start.Add(-time.Hour), start.Add(time.Hour)
	writeAt(t, filepath.Join(root, "go.mod"), "", old)
	writeAt(t, filepath.Join(root, "cmd", "app", "main.go"), "", old)
	// edits that must not count: hidden dirs, testdata, mockups and other non-Go files
	writeAt(t, filepath.Join(root, ".git", "x.go"), "", later)
	writeAt(t, filepath.Join(root, "testdata", "x.go"), "", later)
	writeAt(t, filepath.Join(root, "examples", "a.gockup"), "", later)

	w := newSourceWatch(filepath.Join(root, "cmd", "app", "main.go"), start)
	if w == nil || w.root != root || w.mainDir != filepath.Join(root, "cmd", "app") {
		t.Fatalf("watch = %+v", w)
	}
	if changedSince(w.root, w.since) {
		t.Fatal("changed before any source edit")
	}
	writeAt(t, filepath.Join(root, "dsl", "dsl.go"), "", later)
	if !changedSince(w.root, w.since) {
		t.Fatal("source edit not detected")
	}
	if newSourceWatch("main.go", start) != nil {
		t.Error("relative (-trimpath) paths should turn the watch off")
	}
	var off *sourceWatch
	if off.Status() != "" {
		t.Error("nil watch must have no status")
	}
}

func TestBuild(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("no go command")
	}
	t.Setenv("TMPDIR", t.TempDir()) // keep the build dir out of the real temp dir
	root := t.TempDir()
	now := time.Now()
	writeAt(t, filepath.Join(root, "go.mod"), "module example.com/m\n\ngo 1.24\n", now)
	main := filepath.Join(root, "main.go")
	writeAt(t, main, "package main\n\nfunc main() { println(\"v1\") }\n", now)
	w := newSourceWatch(main, now)

	bin, err := w.build()
	if err != nil {
		t.Fatal(err)
	}
	if out, _ := exec.Command(bin).CombinedOutput(); strings.TrimSpace(string(out)) != "v1" {
		t.Fatalf("built binary printed %q", out)
	}

	writeAt(t, main, "package main\n\nfunc main() { syntax error }\n", now)
	_, err = w.build()
	if err == nil || !strings.Contains(err.Error(), "Rebuild failed") || !strings.Contains(err.Error(), "main.go") {
		t.Fatalf("build error = %v", err)
	}
	if out, _ := exec.Command(bin).CombinedOutput(); strings.TrimSpace(string(out)) != "v1" {
		t.Errorf("failed build clobbered the last good binary: %q", out)
	}
}

func TestMCPReportsSourceStatus(t *testing.T) {
	r := NewRegistry()
	r.src = &sourceWatch{status: "Go source changed: rebuilding…", root: t.TempDir()}
	resps := mcpCall(t, r, t.TempDir(), call("list_mockups", nil), call("read_mockup", map[string]any{"file": "nope.gockup"}))
	for i, resp := range resps {
		items := resp["result"].(map[string]any)["content"].([]any)
		last := items[len(items)-1].(map[string]any)["text"].(string)
		if last != "warning (gockup): Go source changed: rebuilding…" {
			t.Errorf("response %d: %q", i, last)
		}
	}
}

func TestMCPAnswersReplayedRequestFirst(t *testing.T) {
	f := filepath.Join(t.TempDir(), "replay.json")
	if err := os.WriteFile(f, []byte(`{"jsonrpc":"2.0","id":"replayed","method":"ping"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(replayEnv, f)
	resps := mcpCall(t, NewRegistry(), t.TempDir(), `{"jsonrpc":"2.0","id":"next","method":"ping"}`)
	if len(resps) != 2 || resps[0]["id"] != "replayed" || resps[1]["id"] != "next" {
		t.Fatalf("responses = %v", resps)
	}
	if _, err := os.Stat(f); !os.IsNotExist(err) {
		t.Error("replay file not removed")
	}
	if os.Getenv(replayEnv) != "" {
		t.Error("replay env leaked to a later restart")
	}
}

package gockup

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestNewer(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"v0.5.0", "v0.4.0", true}, {"v0.10.0", "v0.9.9", true}, {"v1.0.0", "v0.99.0", true}, {"v0.4.1", "v0.4.0", true},
		{"v0.4.0", "v0.4.0", false}, {"v0.4.0", "v0.5.0", false},
		{"v0.5.0", "v0.5.0-rc.1", true}, {"v0.5.0-rc.1", "v0.5.0", false},
		{"", "v0.4.0", false}, {"v0.5.0", "(devel)", false}, {"latest", "v0.4.0", false},
	} {
		if got := newer(c.a, c.b); got != c.want {
			t.Errorf("newer(%q, %q) = %v", c.a, c.b, got)
		}
	}
}

func TestNewsOf(t *testing.T) {
	got := newsOf("\n### Added\n\n- **Journeys**: name a way\n  through your `mockup`.\n- **Find it.** It is there.\n- `goto=back`, for **Cancel**.\n\nNot a change.\n")
	want := []news{{"Journeys", "Name a way through your mockup."}, {"Find it", "It is there."}, {"", "goto=back, for Cancel."}}
	if !slices.Equal(got, want) {
		t.Errorf("news = %q", got)
	}
}

// gockupThatSays is a program that answers version as a gockup would.
func gockupThatSays(version string) string { return "#!/bin/sh\necho " + version + "\n" }

func tarOf(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	w := tar.NewWriter(gz)
	for name, body := range files {
		if err := w.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(body))
	}
	if err := errors.Join(w.Close(), gz.Close()); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func zipOf(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for name, body := range files {
		h := &zip.FileHeader{Name: name}
		h.SetMode(0o755)
		f, err := w.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		f.Write([]byte(body))
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// releasing is GitHub with v0.5.0 out, its file for goos being archive.
func releasing(t *testing.T, goos string, archive []byte) updater {
	t.Helper()
	name := "gockup_" + goos + "_amd64.tar.gz"
	if goos == "windows" {
		name = "gockup_" + goos + "_amd64.zip"
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/latest", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"tag_name": "v0.5.0", "body": "- **Updates**: it updates itself."}`)
	})
	mux.HandleFunc("/files/v0.5.0/checksums.txt", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, "0000  other.zip\n%x  %s\n", sha256.Sum256(archive), name)
	})
	mux.HandleFunc("/files/v0.5.0/"+name, func(w http.ResponseWriter, _ *http.Request) { w.Write(archive) })
	s := httptest.NewServer(mux)
	t.Cleanup(s.Close)
	return updater{api: s.URL + "/latest", files: s.URL + "/files", goos: goos, goarch: "amd64"}
}

func needsShell(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the gockup of these tests is a shell script")
	}
}

func writeProgram(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestUpdateReplacesTheBinary(t *testing.T) {
	needsShell(t)
	for _, c := range []struct {
		goos, bin string
		archive   []byte
	}{
		{"linux", "gockup", tarOf(t, map[string]string{"./gockup": gockupThatSays("v0.5.0"), "./README.md": "read me"})},
		{"windows", "gockup.exe", zipOf(t, map[string]string{"gockup.exe": gockupThatSays("v0.5.0"), "LICENSE": "MIT"})},
		{"darwin", "gockup.app/Contents/MacOS/gockup", tarOf(t, map[string]string{"./gockup.app/Contents/MacOS/gockup": gockupThatSays("v0.5.0"), "./gockup.app/Contents/Info.plist": "0.5.0"})},
	} {
		t.Run(c.goos, func(t *testing.T) {
			dir := t.TempDir()
			bin := filepath.Join(dir, filepath.FromSlash(c.bin))
			writeProgram(t, bin, gockupThatSays("v0.4.0"))
			var done, total int64
			if err := releasing(t, c.goos, c.archive).update(context.Background(), bin, "v0.5.0", func(d, n int64) { done, total = d, n }); err != nil {
				t.Fatal(err)
			}
			if got, _ := os.ReadFile(bin); string(got) != gockupThatSays("v0.5.0") {
				t.Errorf("the binary is %q", got)
			}
			if done != int64(len(c.archive)) || total != done {
				t.Errorf("progress ended at %d of %d, the file has %d", done, total, len(c.archive))
			}
			if left, _ := os.ReadDir(dir); len(left) != 1 {
				t.Errorf("left beside it: %v", left)
			}
		})
	}
}

func TestAnUpdateThatFailsLeavesTheBinary(t *testing.T) {
	needsShell(t)
	good := tarOf(t, map[string]string{"gockup": gockupThatSays("v0.5.0")})
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	for name, c := range map[string]struct {
		ctx     context.Context
		archive []byte
		change  func(u *updater)
		want    string
	}{
		"another version":  {archive: tarOf(t, map[string]string{"gockup": gockupThatSays("v0.3.0")}), want: "is gockup v0.3.0"},
		"does not start":   {archive: tarOf(t, map[string]string{"gockup": "#!/bin/sh\nexit 1\n"}), want: "does not start here"},
		"a file out of it": {archive: tarOf(t, map[string]string{"../gockup": "x"}), want: "a file out of it"},
		"no file":          {archive: good, change: func(u *updater) { u.goarch = "riscv64" }, want: "the release has no gockup_linux_riscv64"},
		"no release":       {archive: good, change: func(u *updater) { u.files += "/none" }, want: "404"},
		"cancelled":        {ctx: cancelled, archive: good, want: "canceled"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			bin := filepath.Join(dir, "gockup")
			writeProgram(t, bin, gockupThatSays("v0.4.0"))
			u := releasing(t, "linux", c.archive)
			if c.change != nil {
				c.change(&u)
			}
			ctx := c.ctx
			if ctx == nil {
				ctx = context.Background()
			}
			err := u.update(ctx, bin, "v0.5.0", func(int64, int64) {})
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("err = %v, want %q", err, c.want)
			}
			if got, _ := os.ReadFile(bin); string(got) != gockupThatSays("v0.4.0") {
				t.Errorf("the binary is %q", got)
			}
			if left, _ := os.ReadDir(dir); len(left) != 1 {
				t.Errorf("left beside it: %v", left)
			}
		})
	}
}

func TestAnUpdateWithAnotherChecksumIsRefused(t *testing.T) {
	needsShell(t)
	archive := tarOf(t, map[string]string{"gockup": gockupThatSays("v0.5.0")})
	real := releasing(t, "linux", archive)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "checksums.txt") {
			fmt.Fprintf(w, "%x  gockup_linux_amd64.tar.gz\n", sha256.Sum256([]byte("another")))
			return
		}
		w.Write(archive)
	}))
	defer s.Close()
	real.files = s.URL
	bin := filepath.Join(t.TempDir(), "gockup")
	writeProgram(t, bin, gockupThatSays("v0.4.0"))
	if err := real.update(context.Background(), bin, "v0.5.0", func(int64, int64) {}); err == nil || !strings.Contains(err.Error(), "checksum differs") {
		t.Errorf("err = %v", err)
	}
	if got, _ := os.ReadFile(bin); string(got) != gockupThatSays("v0.4.0") {
		t.Errorf("the binary is %q", got)
	}
}

func updateStudio(t *testing.T, kind installKind) *studio {
	a := newStudio(single(NewRegistry()), testDB(t), func() {})
	a.updates.version = "v0.4.0"
	a.updates.install = installation{kind: kind}
	return a
}

// until waits for what runs off the window's turn.
func until(t *testing.T, a *studio, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		a.mu.Lock()
		done := ok()
		a.mu.Unlock()
		if done {
			return
		}
	}
	t.Fatalf("not in 10s: %s", what)
}

func TestLookingForAnUpdate(t *testing.T) {
	a := updateStudio(t, installOwn)
	a.updates.from = releasing(t, "linux", nil)
	a.look()
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.updateOut() || a.updates.failed != "" {
		t.Fatalf("latest %q, failed %q", a.updates.latest.Version, a.updates.failed)
	}
	if src := a.homeScreen(); !strings.Contains(src, "gockup 0.5.0 is out") || !strings.Contains(src, "Update and restart") {
		t.Error("the projects page does not tell")
	}
	a.act("update-close")
	if strings.Contains(a.homeScreen(), "0.5.0") {
		t.Error("the notice stays after Not now")
	}
	a.act("update-open")
	if src := a.settingsScreen(); !strings.Contains(src, "gockup 0.5.0 is out") || !strings.Contains(src, "It updates itself.") {
		t.Error("the page does not tell, or not what is new")
	}
	// the next window knows without asking again
	b := newStudio(a.sys, a.db, func() {})
	if b.updates.latest != a.updates.latest || b.updates.looked.IsZero() {
		t.Errorf("kept %+v, looked %v", b.updates.latest, b.updates.looked)
	}
}

func TestALookThatFailsSaysSo(t *testing.T) {
	a := updateStudio(t, installOwn)
	a.updates.from.api = releasing(t, "linux", nil).files + "/none"
	a.look()
	a.mu.Lock()
	defer a.mu.Unlock()
	a.act("update-open")
	if !strings.Contains(a.updates.failed, "404") || !strings.Contains(a.settingsScreen(), "Could not look") {
		t.Errorf("failed = %q", a.updates.failed)
	}
}

func TestTheLookByItselfCanBeTurnedOff(t *testing.T) {
	a := updateStudio(t, installOwn)
	a.act("update-open")
	if !strings.Contains(a.settingsScreen(), "SwitchOn") {
		t.Error("off before it was turned off")
	}
	a.act("update-auto")
	if v, _ := a.db.Setting(updateLookSetting); v != "off" || !strings.Contains(a.settingsScreen(), "SwitchOff") {
		t.Errorf("setting %q", v)
	}
	a.act("update-auto")
	if !strings.Contains(a.settingsScreen(), "SwitchOn") {
		t.Error("does not turn back on")
	}
}

func TestUpdatingFromTheWindow(t *testing.T) {
	needsShell(t)
	a := updateStudio(t, installOwn)
	a.updates.from = releasing(t, "linux", tarOf(t, map[string]string{"gockup": gockupThatSays("v0.5.0")}))
	a.updates.bin = filepath.Join(t.TempDir(), "gockup")
	writeProgram(t, a.updates.bin, gockupThatSays("v0.4.0"))
	restarted := make(chan []string, 1)
	a.updates.restart = func(bin string, env []string) error {
		restarted <- append(env, bin)
		return nil
	}
	a.look()
	a.mu.Lock()
	a.act("update-start")
	a.act("update-start")
	a.mu.Unlock()
	select {
	case env := <-restarted:
		if env[len(env)-1] != a.updates.bin || !slices.ContainsFunc(env, func(e string) bool { return strings.HasPrefix(e, appStateEnv+"=") }) {
			t.Error("restarted into another binary, or without where the window was")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("not restarted in 10s")
	}
	if got, _ := os.ReadFile(a.updates.bin); string(got) != gockupThatSays("v0.5.0") {
		t.Errorf("the binary is %q", got)
	}
}

func TestAnUpdateThatFailsSaysSoAndCanBeTriedAgain(t *testing.T) {
	needsShell(t)
	a := updateStudio(t, installOwn)
	a.updates.from = releasing(t, "linux", tarOf(t, map[string]string{"gockup": gockupThatSays("v0.3.0")}))
	a.updates.bin = filepath.Join(t.TempDir(), "gockup")
	writeProgram(t, a.updates.bin, gockupThatSays("v0.4.0"))
	a.updates.restart = func(string, []string) error { t.Error("restarted"); return nil }
	a.look()
	a.mu.Lock()
	a.act("update-start")
	a.mu.Unlock()
	until(t, a, "the update failing", func() bool { return a.updates.failed != "" })
	a.mu.Lock()
	defer a.mu.Unlock()
	if src := a.settingsScreen(); !strings.Contains(src, "Not updated") || !strings.Contains(src, "Update and restart") {
		t.Errorf("failed %q; the page does not say it, or offers no other try", a.updates.failed)
	}
}

func TestAPackagedGockupIsUpdatedByItsPackageManager(t *testing.T) {
	a := updateStudio(t, installPackaged)
	a.updates.install.by, a.updates.install.command = "the AUR", "yay -S gockup-bin"
	a.updates.latest = release{"v0.5.0", ""}
	a.updates.restart = func(string, []string) error { t.Error("restarted"); return nil }
	a.act("update-start")
	if a.updates.cancel != nil {
		t.Error("it began to update itself")
	}
	a.act("update-open")
	if src := a.settingsScreen(); !strings.Contains(src, "yay -S gockup-bin") || strings.Contains(src, "Update and restart") {
		t.Error("the page does not give the command, or offers to update")
	}
}

func TestABuildFromSourceIsNotUpdated(t *testing.T) {
	a := updateStudio(t, installSource)
	a.updates.latest = release{"v0.5.0", ""}
	if strings.Contains(a.homeScreen(), "0.5.0") {
		t.Error("the projects page tells of a release")
	}
	a.act("update-open")
	if !strings.Contains(a.settingsScreen(), "Built from source") {
		t.Error("the page does not say it is built from source")
	}
}

package gockup

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestParseGoMod(t *testing.T) {
	m := parseGoMod(`module example.com/ds // the adapter
go 1.27.0
replace example.com/one => ../one
replace (
	gioui.org => github.com/lichdotdev/gio v0.0.0-1
	example.com/two v1.0.0 => ./two
)
`, "/src/ds")
	want := map[string]string{
		"example.com/one":        "/src/one",
		"gioui.org":              "github.com/lichdotdev/gio v0.0.0-1",
		"example.com/two v1.0.0": "/src/ds/two",
	}
	if m.module != "example.com/ds" || m.goVersion != "1.27.0" || len(m.replaces) != len(want) {
		t.Fatalf("parsed %+v", m)
	}
	for k, v := range want {
		if m.replaces[k] != v {
			t.Errorf("replace %s => %q, want %q", k, m.replaces[k], v)
		}
	}
}

func writeModule(t *testing.T, dir, goMod string, files map[string]string) {
	t.Helper()
	files["go.mod"] = goMod
	for name, src := range files {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestBuildGoMod(t *testing.T) {
	root := t.TempDir()
	writeModule(t, filepath.Join(root, "one"), "module example.com/one\n\nreplace (\n\tgioui.org => example.com/fork v1\n\t"+modulePath+" => ../gockup\n)\n", map[string]string{})
	writeModule(t, filepath.Join(root, "two"), "module example.com/two\n\nreplace gioui.org => example.com/fork v2\n", map[string]string{})
	b := &dsBuild{adapters: []adapter{
		{installed: installed{Name: "one"}, module: "example.com/one", root: filepath.Join(root, "one")},
	}}
	writeModule(t, filepath.Join(root, "gockup"), "module "+modulePath+"\n\ngo 1.27.0\n\nreplace gioui.org => example.com/fork v0\n", map[string]string{})
	b.gockup.dir = filepath.Join(root, "gockup")
	got, err := b.goMod()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"go 1.27.0",
		modulePath + " v0.0.0",
		"example.com/one v0.0.0",
		"gioui.org => example.com/fork v1", // the design system's fork wins over gockup's
		modulePath + " => " + b.gockup.dir, // not the adapter's ../gockup
		"example.com/one => " + filepath.Join(root, "one"),
	} {
		if !strings.Contains(got, want) {
			t.Errorf("go.mod lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "fork v0") {
		t.Errorf("go.mod keeps gockup's replace of gioui.org beside the design system's:\n%s", got)
	}
	b.adapters = append(b.adapters, adapter{installed: installed{Name: "two"}, module: "example.com/two", root: filepath.Join(root, "two")})
	if _, err := b.goMod(); err == nil || !strings.Contains(err.Error(), "replace gioui.org differently") {
		t.Errorf("two design systems on different forks = %v, want a conflict", err)
	}
	main := b.mainGo()
	if !strings.Contains(main, `gockup.Main(material.System(), gockup.System{Name: "one", Register: ds0.Register}`) {
		t.Errorf("main.go:\n%s", main)
	}
}

func TestDefaultName(t *testing.T) {
	if got := defaultName("github.com/lichdotdev/gockup-lich"); got != "lich" {
		t.Errorf("defaultName = %q, want lich", got)
	}
}

// TestInstall builds gockup with a design system for real and asks the
// build for its components, as the window does after add_design_system.
func TestInstall(t *testing.T) {
	if testing.Short() {
		t.Skip("compiles gockup")
	}
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("no go command")
	}
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	self, err := filepath.Abs(".")
	if err != nil {
		t.Fatal(err)
	}
	ds := filepath.Join(t.TempDir(), "gockup-tiny")
	writeModule(t, ds, "module example.com/gockup-tiny\n\ngo 1.27.0\n\nrequire "+modulePath+" v0.0.0\n\nreplace "+modulePath+" => "+self+"\n", map[string]string{
		"tiny.go": `package tiny

import (
	"gioui.org/layout"

	"github.com/lichdotdev/gockup"
)

func Register(r *gockup.Registry) {
	r.Register("TinyBadge", gockup.Component{Doc: "a tiny badge", Layout: func(*gockup.Ctx) layout.Dimensions { return layout.Dimensions{} }})
}
`,
	})
	if _, err := install("", filepath.Join(t.TempDir(), "missing"), nil); err == nil {
		t.Error("installing a missing directory succeeded")
	}
	name, err := install("", ds, nil)
	if err != nil {
		t.Fatal(err)
	}
	if name != "tiny" {
		t.Errorf("name = %q, want tiny", name)
	}
	list, err := readInstalled()
	if err != nil || len(list) != 1 || list[0].Source != ds {
		t.Fatalf("installed = %+v, %v", list, err)
	}
	b, err := newDSBuild(list)
	if err != nil {
		t.Fatal(err)
	}
	if !b.current() {
		t.Error("the build is not current right after install")
	}
	// without the debug symbols, which nothing reads: a smaller binary, linked sooner
	if out, _ := exec.Command("go", "tool", "nm", b.bin()).CombinedOutput(); !strings.Contains(string(out), "no symbols") {
		t.Errorf("the build has its symbols: go tool nm =\n%.300s", out)
	}
	out, err := exec.Command(b.bin(), "components", "-ds", "tiny").CombinedOutput()
	if err != nil || !strings.Contains(string(out), "TinyBadge") {
		t.Errorf("components -ds tiny = %v:\n%s", err, out)
	}
	if err := os.WriteFile(filepath.Join(ds, "tiny.go"), []byte("package tiny\n\nfunc Register() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if b.current() {
		t.Error("the build is still current after the adapter changed")
	}
	if _, err := install("tiny", ds, nil); err == nil || !strings.Contains(err.Error(), "go build failed") {
		t.Errorf("installing a broken adapter = %v, want the compile error", err)
	}
	if !isFile(b.bin()) {
		t.Error("a failed build removed the last good one")
	}
}

// TestBuildGoModOnAVersion: an adapter written against a local gockup
// (require v0.0.0) still builds when gockup comes as a published version.
func TestBuildGoModOnAVersion(t *testing.T) {
	root := t.TempDir()
	writeModule(t, root, "module example.com/one\n\nrequire "+modulePath+" v0.0.0\n\nreplace "+modulePath+" => ../gockup\n", map[string]string{})
	b := &dsBuild{adapters: []adapter{{installed: installed{Name: "one"}, module: "example.com/one", root: root}}}
	b.gockup.version = "v1.2.3"
	got, err := b.goMod()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, modulePath+" => "+modulePath+" v1.2.3") {
		t.Errorf("go.mod does not pin every require of gockup to v1.2.3:\n%s", got)
	}
}

func TestSourceDirWinsOverTheStampedVersion(t *testing.T) {
	old := sourceDir
	sourceDir = "/src/gockup"
	t.Cleanup(func() { sourceDir = old })
	if dir, version, err := gockupSource(); dir != "/src/gockup" || version != "" || err != nil {
		t.Errorf("gockupSource = %q, %q, %v; want the checkout -ldflags named", dir, version, err)
	}
}

// TestABrokenAdapterOpensTheLastGoodBuild: an adapter that stopped compiling
// left the next start with material alone, though the last build still drew.
func TestABrokenAdapterOpensTheLastGoodBuild(t *testing.T) {
	if testing.Short() {
		t.Skip("compiles gockup")
	}
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("no go command")
	}
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	gockup := filepath.Join(t.TempDir(), "gockup")
	if out, err := exec.Command("go", "build", "-o", gockup, "./cmd/gockup").CombinedOutput(); err != nil {
		t.Fatalf("%v:\n%s", err, out)
	}
	ds := filepath.Join(t.TempDir(), "gockup-tiny")
	writeModule(t, ds, "module example.com/gockup-tiny\n\ngo 1.27.0\n\nrequire "+modulePath+" v0.0.0\n", map[string]string{
		"tiny.go": `package tiny

import (
	"gioui.org/layout"

	"github.com/lichdotdev/gockup"
)

func Register(r *gockup.Registry) {
	r.Register("TinyBadge", gockup.Component{Layout: func(*gockup.Ctx) layout.Dimensions { return layout.Dimensions{} }})
}
`,
	})
	if _, err := install("", ds, nil); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ds, "tiny.go"), []byte("package tiny\n\nfunc Register() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(gockup, "components", "-ds", "tiny").CombinedOutput()
	if err != nil || !strings.Contains(string(out), "TinyBadge") {
		t.Errorf("with the adapter broken, components -ds tiny = %v:\n%s", err, out)
	}

	cmd := exec.Command(gockup, "mcp", "-db", filepath.Join(t.TempDir(), "db"))
	cmd.Stdin = strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"list_design_systems","arguments":{}}}` + "\n")
	out, err = cmd.Output()
	if err != nil || !strings.Contains(string(out), "tiny: ready, last good build (") || !strings.Contains(string(out), "main.go:") {
		t.Errorf("list_design_systems = %v, want the last good build and the compiler's line:\n%s", err, out)
	}

	// gockup updated since that build: running it would undo the update
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(gockup, later, later); err != nil {
		t.Fatal(err)
	}
	out, err = exec.Command(gockup, "components", "-ds", "tiny").CombinedOutput()
	if err == nil || !strings.Contains(string(out), "did not build") {
		t.Errorf("a newer gockup = %v, want it to say tiny did not build:\n%s", err, out)
	}

	// a release is told by its version: its file may be older than the build
	list, _ := readInstalled()
	b, _ := newDSBuild(list)
	b.gockup.version = "v0.0.0" // what the build has gockup as
	if !b.sameGockup(gockup) {
		t.Error("a build of the same release is not opened")
	}
	if b.gockup.version = "v0.0.1"; b.sameGockup(gockup) {
		t.Error("a build of another release is opened")
	}
}

// TestGoIsFoundWithoutTheShellsPath: started from the desktop's launcher, gockup
// has no go on its PATH and takes the one the user's shell sets up.
func TestGoIsFoundWithoutTheShellsPath(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the PATH does not depend on the shell")
	}
	bin := t.TempDir()
	shell := filepath.Join(bin, "shell")
	for p, text := range map[string]string{
		filepath.Join(bin, "go"): "#!/bin/sh\n",
		shell:                    "#!/bin/sh\necho a greeting\nPATH=" + bin + "\neval \"$2\"\n",
	} {
		if err := os.WriteFile(p, []byte(text), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", t.TempDir())
	t.Setenv("SHELL", shell)
	if got, err := goCommand(); err != nil || got != filepath.Join(bin, "go") {
		t.Errorf("goCommand = %q, %v; want the shell's", got, err)
	}
}

// TestAStuckGoIsStopped: a go get that never returned (the network gone, the
// module proxy not answering) kept the build, and the window waiting on it, forever.
func TestAStuckGoIsStopped(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake go is a shell script")
	}
	sleep, err := exec.LookPath("sleep")
	if err != nil {
		t.Skip("no sleep command")
	}
	bin := t.TempDir()
	// sleep as a child, the way go leaves git and the compiler running: the
	// output stays open after go itself is killed
	if err := os.WriteFile(filepath.Join(bin, "go"), []byte("#!/bin/sh\n"+sleep+" 60\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	oldFetch, oldBuild := goFetchTimeout, goBuildTimeout
	goFetchTimeout, goBuildTimeout = 100*time.Millisecond, 100*time.Millisecond
	t.Cleanup(func() { goFetchTimeout, goBuildTimeout = oldFetch, oldBuild })
	b, err := newDSBuild([]installed{{Name: "far", Source: "example.com/far@v1.0.0"}})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { _, err := b.build(); done <- err }()
	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "go get did not finish") {
			t.Errorf("build = %v, want go get stopped", err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("the build is still waiting on a stuck go")
	}
}

// TestABuildTellsItsSteps: a build was silent till it ended, minutes on a first
// one, with nothing to tell a stuck fetch from a long compile.
func TestABuildTellsItsSteps(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake go is a shell script")
	}
	bin := t.TempDir()
	// writes the binary go build -o asks for, and nothing else
	if err := os.WriteFile(filepath.Join(bin, "go"), []byte("#!/bin/sh\nfor a; do [ \"$p\" = -o ] && : > \"$a\"; p=$a; done\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	b, err := newDSBuild([]installed{{Name: "far", Source: "example.com/far@v1.0.0"}})
	if err != nil {
		t.Fatal(err)
	}
	var steps []string
	b.step = func(s string) { steps = append(steps, s) }
	if _, err := b.build(); err != nil {
		t.Fatal(err)
	}
	want := []string{"Fetching example.com/far@v1.0.0", "Resolving modules", "Compiling gockup with the design systems"}
	if !slices.Equal(steps, want) {
		t.Errorf("steps = %q, want %q", steps, want)
	}
}

// TestAFetchedDesignSystemIsPinned: one added as example.com/far went on to
// whatever was latest at each rebuild, one of another design system included.
func TestAFetchedDesignSystemIsPinned(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake go is a shell script")
	}
	bin := t.TempDir()
	// latest is v1.2.3 for go list; go build writes the -o it is given
	fake := "#!/bin/sh\ncase \"$1\" in\nbuild) for a; do [ \"$p\" = -o ] && : > \"$a\"; p=$a; done ;;\nlist) echo v1.2.3 ;;\nesac\nexit 0\n"
	if err := os.WriteFile(filepath.Join(bin, "go"), []byte(fake), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	if _, err := install("", "example.com/far", nil); err != nil {
		t.Fatal(err)
	}
	list, err := readInstalled()
	if err != nil || len(list) != 1 || list[0].Source != "example.com/far@v1.2.3" {
		t.Errorf("installed = %+v, %v; want far pinned to v1.2.3", list, err)
	}
}

// TestABuildKeepsItsSourcesToItself: two processes building at once wrote their
// go.mod and main.go over each other's in gockup/build, the lock being per
// process; each build now has its own directory, and gockup/build only what it made.
func TestABuildKeepsItsSourcesToItself(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake go is a shell script")
	}
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "go"), []byte("#!/bin/sh\nfor a; do [ \"$p\" = -o ] && : > \"$a\"; p=$a; done\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	b, err := newDSBuild([]installed{{Name: "far", Source: "example.com/far@v1.0.0"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.build(); err != nil {
		t.Fatal(err)
	}
	var left []string
	for _, dir := range []string{b.dir, filepath.Dir(b.dir)} {
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			left = append(left, filepath.Join(filepath.Base(dir), e.Name()))
		}
	}
	slices.Sort(left)
	if want := []string{filepath.Join("build", "fingerprint"), filepath.Join("build", "gockup"), filepath.Join("gockup", "build")}; !slices.Equal(left, want) {
		t.Errorf("left in the cache: %q, want %q", left, want)
	}
}

func TestAnAbandonedBuildIsRemoved(t *testing.T) {
	cache := t.TempDir()
	old, running := filepath.Join(cache, "build-1"), filepath.Join(cache, "build-2")
	for _, d := range []string{old, running} {
		if err := os.Mkdir(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	long := time.Now().Add(-abandonedBuild - time.Hour)
	if err := os.Chtimes(old, long, long); err != nil {
		t.Fatal(err)
	}
	removeAbandonedBuilds(cache)
	if isDir(old) || !isDir(running) {
		t.Errorf("abandoned left: %v, running removed: %v", isDir(old), !isDir(running))
	}
}

// TestABuildErrorHidesCredentials: go's output names the URLs it fetched from,
// a token in them included, and a build's error goes to the model over MCP.
func TestABuildErrorHidesCredentials(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake go is a shell script")
	}
	bin := t.TempDir()
	fake := "#!/bin/sh\necho 'go: reading https://me:ghp_s3cret@proxy.example.com/far/@v/list: 403 Forbidden' >&2\nexit 1\n"
	if err := os.WriteFile(filepath.Join(bin, "go"), []byte(fake), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	b, err := newDSBuild([]installed{{Name: "far", Source: "example.com/far@v1.0.0"}})
	if err != nil {
		t.Fatal(err)
	}
	_, err = b.build()
	if err == nil || strings.Contains(err.Error(), "ghp_s3cret") || strings.Contains(err.Error(), "me:") || !strings.Contains(err.Error(), "proxy.example.com/far/@v/list: 403") {
		t.Errorf("build = %v, want the error without the credentials", err)
	}
}

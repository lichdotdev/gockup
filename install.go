package gockup

import (
	"context"
	"crypto/sha256"
	"debug/buildinfo"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"time"
)

const modulePath = "github.com/lichdotdev/gockup"

// goMod is gockup's own go.mod: a build of design systems needs its replaces,
// which a module depending on gockup does not inherit.
//
//go:embed go.mod
var goMod string

// sourceDir is the checkout this binary was built from, for a build from one
// under -trimpath, which hides it: go build -ldflags "-X github.com/lichdotdev/gockup.sourceDir=$PWD".
var sourceDir string

// installed is a design system added to this machine: its name and where its
// adapter is, a directory or a module path with an optional @version.
type installed struct {
	Name   string `json:"name"`
	Source string `json:"source"`
}

func installListPath() (string, error) {
	dir, err := os.UserConfigDir()
	return filepath.Join(dir, "gockup", "design-systems.json"), err
}

func readInstalled() ([]installed, error) {
	p, err := installListPath()
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(p)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var list []installed
	return list, json.Unmarshal(data, &list)
}

func writeInstalled(list []installed) error {
	p, err := installListPath()
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	return os.WriteFile(p, append(data, '\n'), 0o644)
}

// adapter is an installed design system resolved for a build.
type adapter struct {
	installed
	pkg     string // import path of the package with Register
	module  string // its module, "" for one fetched with go get
	root    string // the module's directory, "" for one fetched
	version string // for one fetched: what go get asks for
}

func resolveAdapter(in installed) (adapter, error) {
	a := adapter{installed: in}
	if !isDir(in.Source) {
		a.pkg, a.version, _ = strings.Cut(in.Source, "@")
		if a.version == "" {
			a.version = "latest"
		}
		return a, nil
	}
	root := in.Source
	for !isFile(filepath.Join(root, "go.mod")) {
		if filepath.Dir(root) == root {
			return a, fmt.Errorf("%s is not in a Go module: the adapter package needs a go.mod", in.Source)
		}
		root = filepath.Dir(root)
	}
	mod, err := readGoMod(filepath.Join(root, "go.mod"))
	if err != nil {
		return a, err
	}
	rel, err := filepath.Rel(root, in.Source)
	if err != nil {
		return a, err
	}
	a.module, a.root, a.pkg = mod.module, root, path.Join(mod.module, filepath.ToSlash(rel))
	return a, nil
}

// defaultName names a design system after its package: lich for gockup-lich.
func defaultName(pkg string) string {
	return strings.TrimPrefix(path.Base(pkg), "gockup-")
}

type goModFile struct {
	module, goVersion string
	replaces          map[string]string // left side, "path" or "path version", to right side
}

func readGoMod(p string) (goModFile, error) {
	data, err := os.ReadFile(p)
	if err != nil {
		return goModFile{}, err
	}
	return parseGoMod(string(data), filepath.Dir(p)), nil
}

// parseGoMod reads the lines a build of design systems needs, its replaces
// with local paths made absolute against dir.
func parseGoMod(src, dir string) goModFile {
	m := goModFile{replaces: map[string]string{}}
	inReplace := false
	for line := range strings.Lines(src) {
		line, _, _ = strings.Cut(line, "//")
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "module "):
			m.module = strings.Trim(strings.TrimSpace(strings.TrimPrefix(line, "module ")), `"`)
		case strings.HasPrefix(line, "go "):
			m.goVersion = strings.TrimSpace(strings.TrimPrefix(line, "go "))
		case line == "replace (":
			inReplace = true
		case inReplace && line == ")":
			inReplace = false
		case strings.HasPrefix(line, "replace ") || inReplace:
			left, right, ok := strings.Cut(strings.TrimPrefix(line, "replace "), "=>")
			if !ok {
				continue
			}
			right = strings.TrimSpace(right)
			if strings.HasPrefix(right, "./") || strings.HasPrefix(right, "../") {
				right = filepath.Join(dir, right)
			}
			m.replaces[strings.TrimSpace(left)] = right
		}
	}
	return m
}

func replacedPath(left string) string { p, _, _ := strings.Cut(left, " "); return p }

// gockupSource is where a build of design systems takes gockup from: the
// checkout this binary was built from, or the version it was.
func gockupSource() (dir, version string, err error) {
	if sourceDir != "" {
		return sourceDir, "", nil
	}
	// a build from a checkout without -trimpath: that checkout, as it is now
	if _, file, _, ok := runtime.Caller(0); ok && filepath.IsAbs(file) && isFile(filepath.Join(filepath.Dir(file), "go.mod")) {
		return filepath.Dir(file), "", nil
	}
	if bi, ok := debug.ReadBuildInfo(); ok {
		m := gockupModule(bi)
		switch {
		case m == nil:
		case m.Replace != nil && filepath.IsAbs(m.Replace.Path):
			return m.Replace.Path, "", nil
		// a build in a checkout is stamped with its commit, +dirty when it has edits that commit lacks
		case m.Version != "" && m.Version != "(devel)" && !strings.HasSuffix(m.Version, "+dirty"):
			return "", m.Version, nil
		}
	}
	return "", "", errors.New("cannot tell which gockup this is: install it from a checkout, go install ./cmd/gockup")
}

// gockupModule is gockup in a binary, its main module or a dependency; nil for none.
func gockupModule(bi *debug.BuildInfo) *debug.Module {
	if bi.Main.Path == modulePath {
		return &bi.Main
	}
	for _, d := range bi.Deps {
		if d.Path == modulePath {
			return d
		}
	}
	return nil
}

// version is the release this binary is, or what Go stamped a build from a checkout with.
func version() string {
	if bi, ok := debug.ReadBuildInfo(); ok {
		if m := gockupModule(bi); m != nil && m.Version != "" {
			return m.Version
		}
	}
	return "(devel)"
}

// goCommand finds go. A process started from the desktop's launcher has the
// session's PATH, often without go: the one the user's shell sets up is taken then.
func goCommand() (string, error) {
	if p, err := exec.LookPath("go"); err == nil {
		return p, nil
	}
	if path := shellPath(); path != "" {
		os.Setenv("PATH", path)
	}
	return exec.LookPath("go")
}

// How long a go command of a build may run before it is stopped: generous for a
// first build on a slow connection, which fetches and compiles Gio.
var (
	goFetchTimeout = 10 * time.Minute // go get, go mod tidy
	goBuildTimeout = 20 * time.Minute // go build
)

// buildMu keeps a build from the tool and one from the watch apart.
var buildMu sync.Mutex

// dsBuild is the binary with the installed design systems, kept in the cache.
type dsBuild struct {
	dir      string
	list     []installed
	adapters []adapter
	gockup   struct{ dir, version string }
	step     func(string)      // told what the build is doing as each go command starts; nil for no one
	resolved map[string]string // the version each adapter fetched by package path came out as, once built
}

// newDSBuild is the build of list. With an error it may still come, for the
// last good binary in it.
func newDSBuild(list []installed) (*dsBuild, error) {
	cache, err := os.UserCacheDir()
	if err != nil {
		return nil, err
	}
	b := &dsBuild{dir: filepath.Join(cache, "gockup", "build"), list: list}
	if b.gockup.dir, b.gockup.version, err = gockupSource(); err != nil {
		return b, err
	}
	for _, in := range list {
		a, err := resolveAdapter(in)
		if err != nil {
			return b, fmt.Errorf("design system %s: %w", in.Name, err)
		}
		b.adapters = append(b.adapters, a)
	}
	return b, nil
}

func (b *dsBuild) bin() string {
	name := "gockup"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return filepath.Join(b.dir, name)
}

// sources are the directories whose Go code goes into the build: gockup's
// checkout, the adapters' modules and what they replace with local paths.
func (b *dsBuild) sources() []string {
	var dirs []string
	if b.gockup.dir != "" {
		dirs = append(dirs, b.gockup.dir)
	}
	for _, a := range b.adapters {
		if a.root == "" {
			continue
		}
		dirs = append(dirs, a.root)
		if mod, err := readGoMod(filepath.Join(a.root, "go.mod")); err == nil {
			for _, right := range mod.replaces {
				if filepath.IsAbs(right) {
					dirs = append(dirs, right)
				}
			}
		}
	}
	slices.Sort(dirs)
	return slices.Compact(dirs)
}

// fingerprint changes whenever the build would come out different.
func (b *dsBuild) fingerprint() string {
	h := sha256.New()
	json.NewEncoder(h).Encode(b.list)
	fmt.Fprintln(h, b.gockup.dir, b.gockup.version, runtime.Version())
	for _, dir := range b.sources() {
		fmt.Fprintln(h, dir, newestChange(dir).UnixNano())
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}

func (b *dsBuild) current() bool {
	fp, err := os.ReadFile(filepath.Join(b.dir, "fingerprint"))
	return err == nil && string(fp) == b.fingerprint() && isFile(b.bin())
}

// build makes the binary unless it is current, keeping the last good one
// when it fails; the error carries the compiler's output.
func (b *dsBuild) build() (string, error) {
	buildMu.Lock()
	defer buildMu.Unlock()
	if b.current() {
		return b.bin(), nil
	}
	fp := b.fingerprint()
	goBin, err := goCommand()
	if err != nil {
		return "", errors.New("design systems are compiled into gockup, and the go command is not on PATH")
	}
	if err := os.MkdirAll(b.dir, 0o755); err != nil {
		return "", err
	}
	// a directory of its own: buildMu keeps this process's builds apart, not another process's.
	// Beside b.dir, for the binary to be renamed into it.
	work, err := os.MkdirTemp(filepath.Dir(b.dir), "build-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(work)
	removeAbandonedBuilds(filepath.Dir(b.dir))
	goModText, err := b.goMod()
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(work, "go.mod"), []byte(goModText), 0o644); err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(work, "main.go"), []byte(b.mainGo()), 0o644); err != nil {
		return "", err
	}
	tell := func(step string) {
		if b.step != nil {
			b.step(step)
		}
	}
	run := func(limit time.Duration, args ...string) (string, error) {
		ctx, cancel := context.WithTimeout(context.Background(), limit)
		defer cancel()
		cmd := exec.CommandContext(ctx, goBin, args...)
		cmd.Dir = work
		cmd.Env = append(os.Environ(), "GOWORK=off", "GOFLAGS=-mod=mod")
		// go's children (git, the compiler) outlive it when it is killed and hold its output open
		cmd.WaitDelay = time.Second
		quiet(cmd)
		var stdout, stderr strings.Builder
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		err := cmd.Run()
		if ctx.Err() != nil {
			return "", fmt.Errorf("go %s did not finish in %s and was stopped: the network or the module proxy may be down", args[0], limit)
		}
		if err != nil {
			return "", fmt.Errorf("go %s failed:\n%s", args[0], hideCredentials(strings.TrimSpace(stdout.String()+stderr.String())))
		}
		return stdout.String(), nil
	}
	var fetched []string
	for _, a := range b.adapters {
		if a.root == "" {
			tell("Fetching " + a.pkg + "@" + a.version)
			if _, err := run(goFetchTimeout, "get", a.pkg+"@"+a.version); err != nil {
				return "", err
			}
			fetched = append(fetched, a.pkg)
		}
	}
	tell("Resolving modules")
	if _, err := run(goFetchTimeout, "mod", "tidy"); err != nil {
		return "", err
	}
	if len(fetched) > 0 {
		out, err := run(goFetchTimeout, append([]string{"list", "-f", "{{.Module.Version}}"}, fetched...)...)
		if err != nil {
			return "", err
		}
		b.resolved = map[string]string{}
		for i, v := range strings.Split(strings.TrimSuffix(out, "\n"), "\n") {
			if i < len(fetched) && v != "" {
				b.resolved[fetched[i]] = v
			}
		}
	}
	tell("Compiling gockup with the design systems")
	// -trimpath: the build follows its sources through the fingerprint, not
	// through the watch a checkout's build keeps on its own module.
	// -s -w: nothing reads its debug symbols, and a panic's trace does not need them
	built := filepath.Join(work, filepath.Base(b.bin()))
	if _, err := run(goBuildTimeout, "build", "-trimpath", "-ldflags", "-s -w", "-o", built, "."); err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(work, "fingerprint"), []byte(fp), 0o644); err != nil {
		return "", err
	}
	if err := os.Rename(built, b.bin()); err != nil {
		return "", err
	}
	return b.bin(), os.Rename(filepath.Join(work, "fingerprint"), filepath.Join(b.dir, "fingerprint"))
}

// urlCredentials is the user and password of a URL, a GOPROXY's token say.
var urlCredentials = regexp.MustCompile(`(\w://)[^/@\s]+@`)

// hideCredentials takes them out of go's output, which goes to the model over MCP.
func hideCredentials(out string) string { return urlCredentials.ReplaceAllString(out, "${1}***@") }

// abandonedBuild is older than any build still running can be, every go command of it under its timeout.
const abandonedBuild = 24 * time.Hour

// removeAbandonedBuilds deletes the directories of builds whose process was
// killed mid-way, a half-written binary in them.
func removeAbandonedBuilds(cache string) {
	dirs, _ := filepath.Glob(filepath.Join(cache, "build-*"))
	for _, d := range dirs {
		if st, err := os.Stat(d); err == nil && time.Since(st.ModTime()) > abandonedBuild {
			os.RemoveAll(d)
		}
	}
}

func (b *dsBuild) goMod() (string, error) {
	base := parseGoMod(goMod, "")
	if b.gockup.dir != "" {
		var err error
		if base, err = readGoMod(filepath.Join(b.gockup.dir, "go.mod")); err != nil {
			return "", err
		}
	}
	replaces := base.replaces
	type by struct{ name, right string }
	from := map[string]by{} // replaced path to the design system that replaced it, and with what
	version := b.gockup.version
	if b.gockup.dir != "" {
		version = "v0.0.0"
		replaces[modulePath] = b.gockup.dir
	} else {
		// every require of gockup lands on this one, an adapter's v0.0.0 against a local checkout too
		replaces[modulePath] = modulePath + " " + version
	}
	var req strings.Builder
	fmt.Fprintf(&req, "\t%s %s\n", modulePath, version)
	for _, a := range b.adapters {
		if a.root == "" {
			continue
		}
		fmt.Fprintf(&req, "\t%s v0.0.0\n", a.module)
		replaces[a.module] = a.root
		mod, err := readGoMod(filepath.Join(a.root, "go.mod"))
		if err != nil {
			return "", err
		}
		for left, right := range mod.replaces {
			p := replacedPath(left)
			if p == modulePath || p == a.module {
				continue
			}
			if other, ok := from[p]; ok && other.right != right {
				return "", fmt.Errorf("design systems %s and %s replace %s differently: they cannot be built together", other.name, a.Name, p)
			}
			// a design system's replace wins over gockup's: it is what its components were written against
			for l := range replaces {
				if replacedPath(l) == p {
					delete(replaces, l)
				}
			}
			replaces[left], from[p] = right, by{a.Name, right}
		}
	}
	var out strings.Builder
	fmt.Fprintf(&out, "// Code generated by gockup from the installed design systems; DO NOT EDIT.\n\nmodule gockup.local/build\n\ngo %s\n\nrequire (\n%s)\n", base.goVersion, req.String())
	if len(replaces) > 0 {
		out.WriteString("\nreplace (\n")
		for _, left := range slices.Sorted(maps.Keys(replaces)) {
			fmt.Fprintf(&out, "\t%s => %s\n", left, replaces[left])
		}
		out.WriteString(")\n")
	}
	return out.String(), nil
}

func (b *dsBuild) mainGo() string {
	var imports, systems strings.Builder
	for i, a := range b.adapters {
		fmt.Fprintf(&imports, "\tds%d %q\n", i, a.pkg)
		fmt.Fprintf(&systems, ", gockup.System{Name: %q, Register: ds%d.Register}", a.Name, i)
	}
	return fmt.Sprintf(`// Code generated by gockup from the installed design systems; DO NOT EDIT.

package main

import (
	"github.com/lichdotdev/gockup"
	"github.com/lichdotdev/gockup/material"
	_ "github.com/lichdotdev/gockup/winicon"
%s)

func main() { gockup.Main(material.System()%s) }
`, imports.String(), systems.String())
}

// newestChange is the latest modification of the Go sources under root.
func newestChange(root string) time.Time {
	var newest time.Time
	filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		name := d.Name()
		if d.IsDir() {
			if p != root && (strings.HasPrefix(name, ".") || name == "vendor" || name == "testdata") {
				return filepath.SkipDir
			}
			return nil
		}
		if filepath.Ext(name) != ".go" && name != "go.mod" && name != "go.sum" {
			return nil
		}
		if info, err := d.Info(); err == nil && info.ModTime().After(newest) {
			newest = info.ModTime()
		}
		return nil
	})
	return newest
}

func isDir(p string) bool  { st, err := os.Stat(p); return err == nil && st.IsDir() }
func isFile(p string) bool { st, err := os.Stat(p); return err == nil && !st.IsDir() }

func sameFile(a, b string) bool {
	sa, errA := os.Stat(a)
	sb, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(sa, sb)
}

// useInstalled gives this process every design system installed on the
// machine: a binary without them, or with an out of date build of them,
// hands over to a current build, made first. w then follows their sources
// and the list of them, rebuilding as they change.
func (sys *systems) useInstalled(w *sourceWatch) {
	if p, err := installListPath(); err == nil {
		w.extra = append(w.extra, p)
	}
	w.rebuild = func() (string, error) {
		list, err := readInstalled()
		if err != nil {
			return "", err
		}
		if len(list) == 0 && w.mainDir != "" {
			return w.goBuild()
		}
		b, err := newDSBuild(list)
		var bin string
		if err == nil {
			b.step = func(s string) { w.setStatus("Design systems changed: " + s + "…") }
			bin, err = b.build()
		}
		if err != nil && sys.didNotBuild(list, err) {
			err = errLastGoodBuild
		}
		return bin, err
	}
	told := os.Getenv(buildErrorEnv)
	os.Unsetenv(buildErrorEnv)
	list, err := readInstalled()
	if err != nil {
		w.setStatus("Reading the installed design systems: " + err.Error())
		return
	}
	if len(list) == 0 {
		return
	}
	self, _ := os.Executable()
	os.Setenv(baseBinEnv, baseBin)
	defer os.Unsetenv(baseBinEnv)
	b, err := newDSBuild(list)
	inBuild := b != nil && sameFile(self, b.bin())
	sys.added = map[string]string{}
	if inBuild {
		// the last good build may still have one removed since: added too, not built in
		for _, name := range sys.names[1:] {
			sys.added[name] = ""
		}
	}
	for _, in := range list {
		sys.added[in.Name] = in.Source
	}
	if b != nil {
		// gockup's own checkout stays out: editing it must not restart a window in use
		w.extra = append(w.extra, slices.DeleteFunc(b.sources(), func(dir string) bool { return dir == b.gockup.dir })...)
	}
	switch {
	case err != nil:
	case inBuild && told != "":
		err = errors.New(told)
	case inBuild && b.current():
		return
	default:
		var bin string
		if bin, err = b.build(); err == nil {
			err = handOver(bin)
		}
	}
	if b != nil && !inBuild && b.sameGockup(self) {
		os.Setenv(buildErrorEnv, firstProblem(err.Error()))
		handOver(b.bin())
		os.Unsetenv(buildErrorEnv)
	}
	if sys.didNotBuild(list, err) {
		w.setStatus(errLastGoodBuild.Error())
		return
	}
	w.setStatus("Design systems not loaded: " + err.Error())
}

// buildErrorEnv tells the last good build, handed over to, why there is no
// current one, for it not to try the same build again.
const buildErrorEnv = "GOCKUP_BUILD_ERROR"

var errLastGoodBuild = errors.New("The design systems did not build: gockup is running their last good build. See Design systems.")

// sameGockup reports whether there is a build and it is of the gockup at self,
// not of one updated since, which opening it would undo: the same release or,
// from a checkout, a build newer than self.
func (b *dsBuild) sameGockup(self string) bool {
	if b.gockup.version != "" {
		bi, err := buildinfo.ReadFile(b.bin())
		if err != nil {
			return false
		}
		m := gockupModule(bi)
		return m != nil && m.Version == b.gockup.version
	}
	built, err := os.Stat(b.bin())
	if err != nil {
		return false
	}
	own, err := os.Stat(self)
	return err == nil && built.ModTime().After(own.ModTime())
}

// install adds the design system at source as name, or replaces the one of
// that name, building gockup with it before it is recorded; the running
// process picks the build up through its watch on the list.
func install(name, source string, step func(string)) (string, error) {
	if source == "" {
		return "", errors.New("source is required: the adapter package's directory, or its module path")
	}
	if isDir(source) {
		abs, err := filepath.Abs(source)
		if err != nil {
			return "", err
		}
		source = abs
	} else if filepath.IsAbs(source) || strings.HasPrefix(source, ".") {
		return "", fmt.Errorf("no directory %s", source)
	}
	if name == "" {
		a, err := resolveAdapter(installed{Source: source})
		if err != nil {
			return "", err
		}
		name = defaultName(a.pkg)
	}
	if name == "material" {
		return "", errors.New("material is built in: give the design system another name")
	}
	list, err := readInstalled()
	if err != nil {
		return "", err
	}
	list = slices.DeleteFunc(list, func(in installed) bool { return in.Name == name })
	list = append(list, installed{Name: name, Source: source})
	b, err := newDSBuild(list)
	if err != nil {
		return "", err
	}
	b.step = step
	if _, err := b.build(); err != nil {
		return "", err
	}
	// pinned: a later build, of another design system say, must not move it to a newer latest
	if a := b.adapters[len(b.adapters)-1]; a.root == "" && b.resolved[a.pkg] != "" {
		list[len(list)-1].Source = a.pkg + "@" + b.resolved[a.pkg]
	}
	return name, writeInstalled(list)
}

// uninstall takes the design system name off the machine; the running
// process picks the change up through its watch on the list.
func uninstall(name string) error {
	if name == "material" {
		return errors.New("material is built in and stays")
	}
	list, err := readInstalled()
	if err != nil {
		return err
	}
	rest := slices.DeleteFunc(slices.Clone(list), func(in installed) bool { return in.Name == name })
	if len(rest) == len(list) {
		return fmt.Errorf("no design system %q was added", name)
	}
	return writeInstalled(rest)
}

// rebuildInstalled builds the installed design systems again, changed or not;
// the running process does it, through its watch on the list.
func rebuildInstalled() error {
	list, err := readInstalled()
	if err != nil {
		return err
	}
	b, err := newDSBuild(list)
	if err != nil {
		return err
	}
	if err := os.Remove(filepath.Join(b.dir, "fingerprint")); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	p, err := installListPath()
	if err != nil {
		return err
	}
	now := time.Now()
	return os.Chtimes(p, now, now)
}

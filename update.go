package gockup

import (
	"archive/tar"
	"archive/zip"
	"cmp"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const (
	repoURL = "https://github.com/lichdotdev/gockup"
	// lookTimeout bounds the question for the latest release.
	lookTimeout = 20 * time.Second
	// maxAnswer bounds what is read of GitHub's answer and of the checksums.
	maxAnswer = 1 << 20
)

// baseBinEnv carries the gockup the user installed to the build of design
// systems it hands over to, which runs from the cache: it is the one to update.
const baseBinEnv = "GOCKUP_BASE"

// baseBin is the gockup the user installed, its links followed.
var baseBin = func() string {
	bin := os.Getenv(baseBinEnv)
	os.Unsetenv(baseBinEnv)
	if bin == "" {
		bin, _ = os.Executable()
	}
	if real, err := filepath.EvalSymlinks(bin); err == nil {
		bin = real
	}
	return bin
}()

// release is a version published on GitHub.
type release struct {
	Version string // v0.5.0
	Notes   string
}

func (r release) page() string { return repoURL + "/releases/tag/" + r.Version }

// releaseVersion is the form of the versions gockup offers: no prereleases.
var releaseVersion = regexp.MustCompile(`^v(\d+)\.(\d+)\.(\d+)(-.+)?$`)

// newer reports whether version a, of a release, comes after b; a prerelease
// comes before its release.
func newer(a, b string) bool {
	x, y := releaseVersion.FindStringSubmatch(a), releaseVersion.FindStringSubmatch(b)
	if x == nil || y == nil {
		return false
	}
	for i := 1; i <= 3; i++ {
		m, _ := strconv.Atoi(x[i])
		n, _ := strconv.Atoi(y[i])
		if m != n {
			return m > n
		}
	}
	return x[4] == "" && y[4] != ""
}

// installKind is how gockup got where it is, which says who updates it.
type installKind int

const (
	// installOwn is a release's binary in a place gockup can write to.
	installOwn installKind = iota
	// installPackaged is a package manager's, whose command updates it.
	installPackaged
	// installFixed is one gockup cannot write over.
	installFixed
	// installSource is a build from a checkout.
	installSource
)

type installation struct {
	kind installKind
	// by is the package manager and command what updates gockup with it.
	by, command string
}

// howInstalled finds how bin, the base gockup, was installed.
func howInstalled(bin string) installation {
	if dir, _, err := gockupSource(); err != nil || dir != "" || !releaseVersion.MatchString(version()) {
		return installation{kind: installSource}
	}
	switch runtime.GOOS {
	case "linux":
		if _, err := exec.LookPath("pacman"); err == nil {
			if owner, err := exec.Command("pacman", "-Qqo", bin).Output(); err == nil {
				helper := "yay"
				if _, err := exec.LookPath(helper); err != nil {
					if _, err := exec.LookPath("paru"); err == nil {
						helper = "paru"
					}
				}
				return installation{installPackaged, "the AUR", helper + " -S " + strings.TrimSpace(string(owner))}
			}
		}
	case "darwin":
		for _, prefix := range []string{"/opt/homebrew", "/usr/local"} {
			if _, err := os.Stat(prefix + "/Caskroom/gockup"); err == nil && !strings.HasPrefix(bin, os.Getenv("HOME")+"/") {
				return installation{installPackaged, "Homebrew", "brew upgrade --cask gockup"}
			}
		}
	}
	target, err := updateTarget(bin, runtime.GOOS)
	if err != nil || !writable(filepath.Dir(target)) {
		return installation{kind: installFixed}
	}
	return installation{kind: installOwn}
}

func writable(dir string) bool {
	f, err := os.CreateTemp(dir, ".gockup-")
	if err != nil {
		return false
	}
	f.Close()
	return os.Remove(f.Name()) == nil
}

// updateTarget is what an update replaces: the binary, or on macOS the bundle
// around it, whose signature seals every file in it.
func updateTarget(bin, goos string) (string, error) {
	if goos != "darwin" {
		return bin, nil
	}
	app := filepath.Dir(filepath.Dir(filepath.Dir(bin)))
	if filepath.Ext(app) != ".app" {
		return "", fmt.Errorf("%s is not in gockup.app", bin)
	}
	return app, nil
}

// updater gets releases from GitHub, for a system.
type updater struct {
	api, files   string // the latest release's address, and where the files of each are
	goos, goarch string
}

var gitHub = updater{
	api:   "https://api.github.com/repos/lichdotdev/gockup/releases/latest",
	files: repoURL + "/releases/download",
	goos:  runtime.GOOS, goarch: runtime.GOARCH,
}

func get(ctx context.Context, url string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "gockup")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusOK {
		res.Body.Close()
		return nil, fmt.Errorf("GitHub answered %s", res.Status)
	}
	return res, nil
}

func (u updater) latest(ctx context.Context) (release, error) {
	ctx, cancel := context.WithTimeout(ctx, lookTimeout)
	defer cancel()
	res, err := get(ctx, u.api)
	if err != nil {
		return release{}, err
	}
	defer res.Body.Close()
	var got struct {
		Tag  string `json:"tag_name"`
		Body string `json:"body"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, maxAnswer)).Decode(&got); err != nil {
		return release{}, fmt.Errorf("reading GitHub's answer: %w", err)
	}
	if !releaseVersion.MatchString(got.Tag) {
		return release{}, fmt.Errorf("the latest release, %q, is not a version", got.Tag)
	}
	return release{got.Tag, got.Body}, nil
}

// update replaces the gockup at bin with version: nothing is touched until
// the new one is here, is the one the release has, and starts. progress is
// told how much of the download has come, in bytes.
func (u updater) update(ctx context.Context, bin, version string, progress func(done, total int64)) error {
	target, err := updateTarget(bin, u.goos)
	if err != nil {
		return err
	}
	// beside the target, for the last step to be a rename
	dir, err := os.MkdirTemp(filepath.Dir(target), ".gockup-update-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	name := fmt.Sprintf("gockup_%s_%s.tar.gz", u.goos, u.goarch)
	if u.goos == "windows" {
		name = fmt.Sprintf("gockup_%s_%s.zip", u.goos, u.goarch)
	}
	from := u.files + "/" + version + "/"
	want, err := checksum(ctx, from+"checksums.txt", name)
	if err != nil {
		return err
	}
	archive := filepath.Join(dir, name)
	got, err := download(ctx, from+name, archive, progress)
	if err != nil {
		return err
	}
	if got != want {
		return fmt.Errorf("%s is not the file the release has: its checksum differs", name)
	}
	fresh := filepath.Join(dir, "new")
	if err := unpack(archive, fresh); err != nil {
		return fmt.Errorf("unpacking %s: %w", name, err)
	}
	fresh, run := filepath.Join(fresh, "gockup"), ""
	switch u.goos {
	case "windows":
		fresh += ".exe"
	case "darwin":
		fresh += ".app"
		run = filepath.Join(fresh, "Contents", "MacOS", "gockup")
	}
	check := exec.CommandContext(ctx, cmp.Or(run, fresh), "version")
	quiet(check)
	out, err := check.Output()
	if err != nil {
		return fmt.Errorf("gockup %s does not start here: %w", version, err)
	}
	if told := strings.TrimSpace(string(out)); told != version {
		return fmt.Errorf("the file for %s is gockup %s", version, told)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return swap(fresh, target)
}

func checksum(ctx context.Context, url, name string) (string, error) {
	res, err := get(ctx, url)
	if err != nil {
		return "", fmt.Errorf("the release's checksums: %w", err)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, maxAnswer))
	if err != nil {
		return "", fmt.Errorf("the release's checksums: %w", err)
	}
	for line := range strings.Lines(string(data)) {
		if f := strings.Fields(line); len(f) == 2 && f[1] == name {
			return f[0], nil
		}
	}
	return "", fmt.Errorf("the release has no %s", name)
}

// countingWriter tells how much went through it.
type countingWriter struct {
	done, total int64
	tell        func(done, total int64)
}

func (w *countingWriter) Write(p []byte) (int, error) {
	w.done += int64(len(p))
	w.tell(w.done, w.total)
	return len(p), nil
}

// download saves url at file and returns its SHA-256.
func download(ctx context.Context, url, file string, progress func(done, total int64)) (string, error) {
	res, err := get(ctx, url)
	if err != nil {
		return "", fmt.Errorf("downloading: %w", err)
	}
	defer res.Body.Close()
	f, err := os.Create(file)
	if err != nil {
		return "", err
	}
	defer f.Close()
	sum := sha256.New()
	if _, err := io.Copy(io.MultiWriter(f, sum, &countingWriter{total: res.ContentLength, tell: progress}), res.Body); err != nil {
		return "", fmt.Errorf("downloading: %w", err)
	}
	return hex.EncodeToString(sum.Sum(nil)), f.Close()
}

// unpack writes the files of a release's archive in dir.
func unpack(archive, dir string) error {
	write := func(name string, mode fs.FileMode, r io.Reader) error {
		name = path.Clean(name)
		if !filepath.IsLocal(filepath.FromSlash(name)) {
			return fmt.Errorf("it has a file out of it, %q", name)
		}
		to := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			return err
		}
		f, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode.Perm())
		if err != nil {
			return err
		}
		defer f.Close()
		if _, err := io.Copy(f, r); err != nil {
			return err
		}
		return f.Close()
	}
	if strings.HasSuffix(archive, ".zip") {
		z, err := zip.OpenReader(archive)
		if err != nil {
			return err
		}
		defer z.Close()
		for _, f := range z.File {
			if f.FileInfo().IsDir() {
				continue
			}
			r, err := f.Open()
			if err != nil {
				return err
			}
			err = write(f.Name, f.Mode()|0o600, r)
			r.Close()
			if err != nil {
				return err
			}
		}
		return nil
	}
	f, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	for t := tar.NewReader(gz); ; {
		h, err := t.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		switch h.Typeflag {
		case tar.TypeDir:
		case tar.TypeReg:
			if err := write(h.Name, h.FileInfo().Mode(), t); err != nil {
				return err
			}
		default:
			return fmt.Errorf("it has %q, not a file", h.Name)
		}
	}
}

// replacedSuffix names what an update replaced, till it can be deleted:
// Windows keeps the file of a program that runs.
const replacedSuffix = ".old"

// swap puts fresh in target's place, or leaves target as it was.
func swap(fresh, target string) error {
	if runtime.GOOS != "windows" && isFile(target) {
		return os.Rename(fresh, target)
	}
	old := target + replacedSuffix
	if err := os.RemoveAll(old); err != nil {
		return err
	}
	if err := os.Rename(target, old); err != nil {
		return err
	}
	if err := os.Rename(fresh, target); err != nil {
		return errors.Join(err, os.Rename(old, target))
	}
	os.RemoveAll(old)
	return nil
}

// dropReplaced deletes what the last update could not.
func dropReplaced(bin string) {
	if target, err := updateTarget(bin, runtime.GOOS); err == nil {
		os.RemoveAll(target + replacedSuffix)
	}
}

// openPage opens an address in the user's browser.
func openPage(url string) error {
	cmd := exec.Command("xdg-open", url)
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}

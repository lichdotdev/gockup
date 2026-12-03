package gockup

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gioui.org/x/explorer"

	"github.com/lichdotdev/gockup/dsl"
)

// exportScale is the PNGs' pixels per dp, render_screen's default.
const exportScale = 2

// pngName is a screen's file name: a slash would make it a folder.
func pngName(screen string) string {
	return strings.NewReplacer("/", "-", "\\", "-").Replace(screen) + ".png"
}

// writePNGs renders each screen into dir, one file each.
func writePNGs(dir string, screens []*dsl.Screen, render func(*dsl.Screen) ([]byte, error)) error {
	for _, sc := range screens {
		png, err := render(sc)
		if err != nil {
			return fmt.Errorf("%s: %w", sc.Name, err)
		}
		if err := os.WriteFile(filepath.Join(dir, pngName(sc.Name)), png, 0o644); err != nil {
			return err
		}
	}
	return nil
}

// renderer renders the open project's screens off the window, as its
// snapshots do; a.mu must be held to make it, and must not be to call it.
func (a *studio) renderer() func(*dsl.Screen) ([]byte, error) {
	s := NewSession(a.reg)
	s.SetAssets(a.assets)
	s.layoutMu = &a.mu
	return func(sc *dsl.Screen) ([]byte, error) { return s.RenderPNG(sc, exportScale) }
}

// inBackground runs a dialog's work off the window, which keeps drawing
// while the dialog is open, then tells its outcome in the status.
func (a *studio) inBackground(work func() (string, error)) {
	go func() {
		done, err := work()
		a.mu.Lock()
		switch {
		case errors.Is(err, explorer.ErrUserDecline):
		case err != nil:
			a.status = err.Error()
		default:
			a.status = done
		}
		a.catchUp()
		a.refresh()
		a.mu.Unlock()
		a.invalidate()
	}()
}

// exportScreen saves a screen as a PNG where the save dialog says.
func (a *studio) exportScreen(name string) {
	sc := a.file.Screen(name)
	if sc == nil {
		a.status = fmt.Sprintf("no screen %q", name)
		return
	}
	render := a.renderer()
	a.inBackground(func() (string, error) {
		png, err := render(sc)
		if err != nil {
			return "", err
		}
		w, err := a.explorer.CreateFile(pngName(name))
		if err != nil {
			return "", err
		}
		if _, err := w.Write(png); err != nil {
			w.Close()
			return "", err
		}
		return "Exported " + pngName(name), w.Close()
	})
}

// exportPage saves a page's screens as PNGs, in a folder named for the
// page inside the one picked.
func (a *studio) exportPage(group string) {
	var screens []*dsl.Screen
	for _, d := range a.decls {
		if sc := a.file.Screen(d.Name); d.Kind == dsl.ScreenDecl && d.Group == group && sc != nil {
			screens = append(screens, sc)
		}
	}
	render := a.renderer()
	a.inBackground(func() (string, error) {
		parent, err := a.explorer.ChooseFolder()
		if err != nil {
			return "", err
		}
		dir := filepath.Join(parent, strings.ReplaceAll(groupTitle(group), "/", "-"))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return "", err
		}
		if err := writePNGs(dir, screens, render); err != nil {
			return "", err
		}
		return fmt.Sprintf("Exported %s to %s", plural(len(screens), "screen"), dir), nil
	})
}

// exportProjectTo saves a project as a .gockup file, its assets beside it,
// in the folder picked.
func (a *studio) exportProjectTo(project string) {
	a.inBackground(func() (string, error) {
		dir, err := a.explorer.ChooseFolder()
		if err != nil {
			return "", err
		}
		file := filepath.Join(dir, slug(project)+fileExt)
		a.mu.Lock()
		err = exportProject(a.db, project, file)
		a.mu.Unlock()
		if err != nil {
			return "", err
		}
		return "Exported to " + file, nil
	})
}

// importPicked imports the .gockup file picked, with the assets beside it,
// into the project named for the file; one changed since it was last
// imported or exported is left as it is.
func (a *studio) importPicked() {
	a.inBackground(func() (string, error) {
		rc, err := a.explorer.ChooseFile(fileExt)
		if err != nil {
			return "", err
		}
		rc.Close()
		f, ok := rc.(*os.File)
		if !ok {
			// the assets are read from beside the file, so it needs a path
			return "", errors.New("import needs a file on this computer")
		}
		a.mu.Lock()
		defer a.mu.Unlock()
		return a.importFile(f.Name())
	})
}

// importFile imports the .gockup file at path into the project named for
// it and opens that project; a.mu must be held.
func (a *studio) importFile(path string) (string, error) {
	project := strings.TrimSuffix(filepath.Base(path), fileExt)
	decls, assets, err := a.reg.importProject(path, project, a.db.ReplaceUnchanged)
	if err != nil {
		return "", err
	}
	a.act("open:" + project)
	a.sawAll()
	a.regen()
	return fmt.Sprintf("Imported %s: %s, %s", project, plural(decls, "declaration"), plural(assets, "asset")), nil
}

package gockup

import (
	"bytes"
	"maps"
	"slices"

	"github.com/lichdotdev/gockup/dsl"
)

// reading is what a project's declarations and assets come to, drawn with
// reg: the most of a load's time, and nothing of the window's.
type reading struct {
	reg    *Registry
	decls  []dsl.Decl
	assets map[string][]byte

	file  *dsl.File
	probs []Problem
	err   error
	// contents are the prints of what each screen draws, by name.
	contents map[string]uint64
}

func read(reg *Registry, decls []dsl.Decl, assets map[string][]byte) *reading {
	r := &reading{reg: reg, decls: decls, assets: assets}
	r.file, r.probs, r.err = reg.LoadDecls(decls, assets)
	if r.file != nil {
		r.contents = make(map[string]uint64, len(r.file.Screens))
		for _, sc := range r.file.Screens {
			r.contents[sc.Name] = contentPrint(reg, sc, assets)
		}
	}
	return r
}

func (r *reading) of(reg *Registry, decls []dsl.Decl, assets map[string][]byte) bool {
	return r != nil && r.reg == reg && slices.Equal(r.decls, decls) && maps.EqualFunc(r.assets, assets, bytes.Equal)
}

// readAhead reads the open project when another process wrote to it, before
// a.mu is taken for the load: the window draws meanwhile. nil when there is
// nothing to read, or no way to, which the load then tells.
func (a *studio) readAhead() *reading {
	a.mu.Lock()
	project, reg, version := a.project, a.reg, a.version
	a.mu.Unlock()
	if v, err := a.db.Version(); err != nil || v == version || project == "" {
		return nil
	}
	decls, err := a.db.Decls(project)
	if err != nil {
		return nil
	}
	assets, err := a.db.Assets(project)
	if err != nil {
		return nil
	}
	return read(reg, decls, assets)
}

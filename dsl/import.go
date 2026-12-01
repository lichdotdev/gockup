package dsl

import (
	"fmt"
	"os"
	"path/filepath"
)

// FileExt is the extension of mockup files, the only kind an import may name.
const FileExt = ".gockup"

func ParseFile(path string) (*File, error) {
	src, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return ParseAt(string(src), path)
}

// ParseAt parses src as if it were the file at path, which its imports are
// resolved against. Only fragments are taken from an imported file; its
// screens are its own showcase.
func ParseAt(src, path string) (*File, error) {
	f, imports, err := parseRaw(src)
	if err != nil {
		return nil, err
	}
	if len(imports) > 0 {
		if path == "" {
			return nil, &Error{imports[0].line, "import needs the importing file's path"}
		}
		self, err := filepath.Abs(path)
		if err != nil {
			return nil, err
		}
		l := &loader{seen: map[string]bool{self: true}}
		frags, err := l.load(filepath.Dir(self), imports)
		if err != nil {
			return nil, err
		}
		f.Fragments = append(f.Fragments, frags...)
		f.Deps = l.deps
	}
	if err := expandFile(f); err != nil {
		return nil, err
	}
	return f, nil
}

type loader struct {
	seen map[string]bool
	deps []string
}

func (l *loader) load(dir string, imports []importDecl) ([]*Fragment, error) {
	var frags []*Fragment
	for _, imp := range imports {
		if filepath.Ext(imp.path) != FileExt {
			return nil, &Error{imp.line, fmt.Sprintf("import %q: only %s files can be imported", imp.path, FileExt)}
		}
		path := imp.path
		if !filepath.IsAbs(path) {
			path = filepath.Join(dir, path)
		}
		if l.seen[path] {
			continue // imported twice, or a cycle: its fragments are already in
		}
		l.seen[path] = true
		l.deps = append(l.deps, path)
		src, err := os.ReadFile(path)
		if err != nil {
			return nil, &Error{imp.line, fmt.Sprintf("import %q: %v", imp.path, err)}
		}
		sub, subImports, err := parseRaw(string(src))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		for _, fr := range sub.Fragments {
			fr.File = path
			tagFile(fr.Root, path)
			for i := range fr.Params {
				fr.Params[i].File = path
			}
		}
		nested, err := l.load(filepath.Dir(path), subImports)
		if err != nil {
			return nil, err
		}
		frags = append(append(frags, sub.Fragments...), nested...)
	}
	return frags, nil
}

func tagFile(n *Node, path string) {
	n.File = path
	for i := range n.Props {
		n.Props[i].File = path
	}
	for _, c := range n.Children {
		tagFile(c, path)
	}
}

func where(file string) string {
	if file == "" {
		return "this file"
	}
	return file
}

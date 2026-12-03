package gockup

import (
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/lichdotdev/gockup/dsl"
	"github.com/lichdotdev/gockup/store"
)

const usage = `usage:
  %[1]s [app] [-db path] [-mcp addr] [-pprof addr]
                                               projects window, serving MCP over HTTP on addr
                                               (127.0.0.1:7531; "" for none), and Go's profiler
                                               on its own (none by default)
  %[1]s mcp [-db path]                         MCP server on stdio
  %[1]s projects [-db path]                    list projects
  %[1]s import <file.gockup> [-project name] [-force] [-db path]
                                               file into a project, replacing its content;
                                               refused over work done since the last import
                                               or export unless -force
  %[1]s export <project> [-o file] [-db path]  project as one .gockup file
  %[1]s delete <project> [-db path]            delete a project
  %[1]s asset add <project> <file.svg|png>... [-db path]
  %[1]s asset rm <project> <name> [-db path]
  %[1]s asset ls <project> [-db path]
  %[1]s preview <file.gockup>                  live window, reloads on save
  %[1]s render <file.gockup> [-o dir] [-scale n] one PNG per screen
  %[1]s overview <file.gockup> [-o file.png] [-scale n] every screen on one PNG
  %[1]s check <file.gockup>                    report problems
  %[1]s components                             list registered components
  %[1]s version                                print the version

-ds name picks the design system of preview, render, overview, check, components
and import; the default otherwise (import: the first that draws the file).
`

// Main is the entry point of a gockup binary drawing with systems, the first
// the default. The design systems installed on the machine (add_design_system)
// come along: a binary without them hands over to the build that has them.
func Main(systems ...System) {
	if len(os.Args) == 2 && os.Args[1] == "version" {
		fmt.Println(version())
		return
	}
	src := &sourceWatch{since: time.Now()}
	if _, file, _, ok := runtime.Caller(1); ok {
		if w := newSourceWatch(file, src.since); w != nil {
			src = w
		}
	}
	prog := filepath.Base(os.Args[0])
	cmd, args := "app", os.Args[1:]
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		cmd, args = args[0], args[1:]
	}
	if cmd == "app" {
		leaveConsole()
	}
	sys := newSystems(systems, src)
	sys.useInstalled(src)
	args, ds := cutFlag(args, "-ds")
	r, err := sys.get(ds)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	switch cmd {
	case "app":
		var flags *flag.FlagSet
		var addr, profiler *string
		err = withDB("app", args, func(db *store.DB, _ []string) error {
			if *profiler != "" {
				if err := serveProfiler(*profiler); err != nil {
					return err
				}
			}
			return sys.app(db, func() string {
				if *addr == "" {
					return ""
				}
				if err := sys.serveMCPHTTP(flags.Lookup("db").Value.String(), *addr); err != nil {
					return "MCP not served: " + err.Error()
				}
				return ""
			})
		}, func(fs *flag.FlagSet) {
			flags = fs
			addr = fs.String("mcp", defaultMCPAddr, "address the window serves MCP on, over HTTP; empty for none")
			profiler = fs.String("pprof", "", "address the window serves Go's profiler on; empty for none")
		})
	case "projects":
		err = withDB("projects", args, func(db *store.DB, _ []string) error { return listProjects(db) })
	case "import":
		err = sys.importCmd(args, prog, ds)
	case "export":
		err = exportCmd(args, prog)
	case "asset":
		err = assetCmd(args, prog)
	case "delete":
		if len(args) == 0 {
			fmt.Fprintf(os.Stderr, usage, prog)
			os.Exit(2)
		}
		err = withDB("delete", args[1:], func(db *store.DB, _ []string) error { return db.DeleteProject(args[0]) })
	case "preview":
		r.Preview(fileArg1(args, prog))
	case "render":
		err = r.renderCmd(args, prog)
	case "overview":
		err = r.overviewCmd(args, prog)
	case "check":
		err = r.checkCmd(fileArg1(args, prog))
	case "mcp":
		err = withDB("mcp", args, func(db *store.DB, _ []string) error { return sys.serveMCP(db, os.Stdin, os.Stdout) })
	case "components":
		fmt.Print(syntaxReference + r.Describe())
	default:
		fmt.Fprintf(os.Stderr, usage, prog)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// defaultDB holds every project, each drawn with the design system it records.
func defaultDB() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = "."
	}
	return filepath.Join(dir, "gockup", "gockup.db")
}

// legacyDB is where gockup kept its projects when every design system was a
// binary of its own and the material one was the binary gockup shipped.
const legacyDB = "gockup-material.db"

// adoptLegacyDB moves the material binary's database, with its WAL files, to
// path when nothing is there yet.
func adoptLegacyDB(path string) error {
	old := filepath.Join(filepath.Dir(path), legacyDB)
	if isFile(path) || !isFile(old) {
		return nil
	}
	for _, suffix := range []string{"-wal", "-shm", ""} {
		if err := os.Rename(old+suffix, path+suffix); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}

// cutFlag takes name and its value out of args, wherever they are.
func cutFlag(args []string, name string) ([]string, string) {
	for i, a := range args {
		if a == name && i+1 < len(args) {
			return slices.Delete(slices.Clone(args), i, i+2), args[i+1]
		}
		if v, ok := strings.CutPrefix(a, name+"="); ok {
			return slices.Delete(slices.Clone(args), i, i+1), v
		}
	}
	return args, ""
}

// withDB parses fs's flags, a -db among them, and runs fn on the open database.
func withDB(name string, args []string, fn func(db *store.DB, rest []string) error, flags ...func(fs *flag.FlagSet)) error {
	fs := flag.NewFlagSet(name, flag.ExitOnError)
	path := fs.String("db", defaultDB(), "database file")
	for _, f := range flags {
		f(fs)
	}
	fs.Parse(args)
	if *path == defaultDB() {
		if err := adoptLegacyDB(*path); err != nil {
			return err
		}
	}
	db, err := store.Open(*path)
	if err != nil {
		return err
	}
	defer db.Close()
	return fn(db, fs.Args())
}

func listProjects(db *store.DB) error {
	ps, err := db.Projects()
	if err != nil {
		return err
	}
	for _, p := range ps {
		fmt.Printf("%s\t%d screens\t%d fragments\t%s\n", p.Name, p.Screens, p.Fragments, p.Updated.Local().Format("2006-01-02 15:04"))
	}
	return nil
}

func (sys *systems) importCmd(args []string, prog, ds string) error {
	if len(args) == 0 {
		fmt.Fprintf(os.Stderr, usage, prog)
		os.Exit(2)
	}
	path := args[0]
	var project *string
	var force *bool
	return withDB("import", args[1:], func(db *store.DB, _ []string) error {
		replace := db.ReplaceUnchanged
		if *force {
			replace = db.Replace
		}
		ds, decls, assets, err := sys.importProject(db, path, *project, ds, replace)
		if errors.Is(err, store.ErrChanged) {
			return fmt.Errorf("%w, or pass -force to drop it", err)
		} else if err != nil {
			return err
		}
		fmt.Printf("imported %d declarations and %d assets into %s, drawn with %s\n", decls, assets, *project, ds)
		return nil
	}, func(fs *flag.FlagSet) {
		project = fs.String("project", strings.TrimSuffix(filepath.Base(path), fileExt), "project to create or replace")
		force = fs.Bool("force", false, "replace the project even if it changed since its last import or export")
	})
}

func exportCmd(args []string, prog string) error {
	if len(args) == 0 {
		fmt.Fprintf(os.Stderr, usage, prog)
		os.Exit(2)
	}
	project := args[0]
	var out *string
	return withDB("export", args[1:], func(db *store.DB, _ []string) error {
		if err := exportProject(db, project, *out); err != nil {
			return err
		}
		fmt.Println(*out)
		return nil
	}, func(fs *flag.FlagSet) {
		out = fs.String("o", slug(project)+fileExt, "output file")
	})
}

// importProject imports with the design system ds or, for "", the first that
// draws the file without errors, and records it on the project.
func (sys *systems) importProject(db *store.DB, path, project, ds string, replace func(string, []dsl.Decl, map[string][]byte) error) (string, int, int, error) {
	names := sys.names
	if ds != "" {
		if _, err := sys.get(ds); err != nil {
			return "", 0, 0, err
		}
		names = []string{ds}
	}
	var first error
	for _, name := range names {
		decls, assets, err := sys.regs[name].importProject(path, project, replace)
		if err == nil {
			return name, decls, assets, db.SetDesignSystem(project, name)
		}
		if errors.Is(err, store.ErrChanged) || errors.Is(err, fs.ErrNotExist) {
			return "", 0, 0, err
		}
		if first == nil {
			first = err
		}
	}
	return "", 0, 0, first
}

// importProject puts the .gockup file at path and the assets beside it in
// project with replace; it reports how many declarations and assets it took.
func (r *Registry) importProject(path, project string, replace func(string, []dsl.Decl, map[string][]byte) error) (int, int, error) {
	decls, err := dsl.SplitFile(path)
	if err != nil {
		return 0, 0, err
	}
	assets, err := AssetsBeside(path)
	if err != nil {
		return 0, 0, err
	}
	_, probs, err := r.LoadDecls(decls, assets)
	if err != nil {
		return 0, 0, err
	}
	if errs := Errors(probs); len(errs) > 0 {
		return 0, 0, fmt.Errorf("not imported:\n%s", joinProblems(probs))
	}
	if err := replace(project, decls, assets); errors.Is(err, store.ErrChanged) {
		return 0, 0, fmt.Errorf("not imported: %w; export it first to keep that work", err)
	} else if err != nil {
		return 0, 0, err
	}
	return len(decls), len(assets), nil
}

// exportProject writes project as one .gockup file, its assets beside it,
// and takes it as in sync with that file.
func exportProject(db *store.DB, project, file string) error {
	decls, err := db.Decls(project)
	if err != nil {
		return err
	}
	assets, err := db.Assets(project)
	if err != nil {
		return err
	}
	if err := os.WriteFile(file, []byte(dsl.JoinDecls(decls)), 0o644); err != nil {
		return err
	}
	if err := writeAssets(file, assets); err != nil {
		return err
	}
	return db.MarkSynced(project, decls, assets)
}

func assetCmd(args []string, prog string) error {
	// positionals first, then the flags
	n := slices.IndexFunc(args, func(a string) bool { return strings.HasPrefix(a, "-") })
	if n < 0 {
		n = len(args)
	}
	pos := args[:n]
	if len(pos) < 2 || pos[0] == "add" && len(pos) < 3 || pos[0] == "rm" && len(pos) != 3 {
		fmt.Fprintf(os.Stderr, usage, prog)
		os.Exit(2)
	}
	project := pos[1]
	return withDB("asset", args[n:], func(db *store.DB, _ []string) error {
		switch pos[0] {
		case "add":
			for _, path := range pos[2:] {
				data, err := os.ReadFile(path)
				if err != nil {
					return err
				}
				if err := CheckAsset(filepath.Base(path), data); err != nil {
					return err
				}
				if err := db.PutAsset(project, filepath.Base(path), data); err != nil {
					return err
				}
			}
			return nil
		case "rm":
			return db.DeleteAsset(project, pos[2])
		case "ls":
			assets, err := db.Assets(project)
			if err != nil {
				return err
			}
			for _, name := range slices.Sorted(maps.Keys(assets)) {
				fmt.Printf("%s\t%d bytes\n", name, len(assets[name]))
			}
			return nil
		}
		fmt.Fprintf(os.Stderr, usage, prog)
		os.Exit(2)
		return nil
	})
}

// writeAssets writes assets into file's AssetDir and warns about the files
// there the project does not have, which an import would bring back.
func writeAssets(file string, assets map[string][]byte) error {
	dir := AssetDir(file)
	if len(assets) > 0 {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	for name, data := range assets {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
			return err
		}
	}
	onDisk, err := AssetsBeside(file)
	if err != nil {
		return err
	}
	for name := range onDisk {
		if _, ok := assets[name]; !ok {
			fmt.Fprintf(os.Stderr, "warning: %s is not in the project; an import would add it back\n", filepath.Join(dir, name))
		}
	}
	return nil
}

func fileArg1(args []string, prog string) string {
	if len(args) != 1 {
		fmt.Fprintf(os.Stderr, usage, prog)
		os.Exit(2)
	}
	return args[0]
}

func (r *Registry) checkCmd(path string) error {
	_, probs, err := r.Load(path)
	if err != nil {
		return err
	}
	if errs := Errors(probs); len(errs) > 0 {
		return fmt.Errorf("%s", joinProblems(probs))
	}
	if len(probs) > 0 {
		fmt.Println(joinProblems(probs))
	}
	fmt.Println("ok")
	return nil
}

func (r *Registry) renderCmd(args []string, prog string) error {
	fs := flag.NewFlagSet("render", flag.ExitOnError)
	out := fs.String("o", ".", "output directory")
	scale := fs.Float64("scale", defaultRenderScale, "pixels per dp")
	if len(args) == 0 {
		fmt.Fprintf(os.Stderr, usage, prog)
		os.Exit(2)
	}
	path := args[0]
	fs.Parse(args[1:])
	f, probs, err := r.Load(path)
	if err != nil {
		return err
	}
	for _, p := range probs {
		fmt.Fprintln(os.Stderr, p)
	}
	sess := NewSession(r)
	assets, err := AssetsBeside(path)
	if err != nil {
		return err
	}
	sess.SetAssets(assets)
	base := strings.TrimSuffix(filepath.Base(path), fileExt)
	for _, sc := range f.Screens {
		img, err := sess.RenderPNG(sc, float32(*scale))
		if err != nil {
			return err
		}
		name := filepath.Join(*out, base+"-"+slug(sc.Name)+".png")
		if err := os.WriteFile(name, img, 0o644); err != nil {
			return err
		}
		fmt.Println(name)
	}
	return nil
}

func (r *Registry) overviewCmd(args []string, prog string) error {
	if len(args) == 0 {
		fmt.Fprintf(os.Stderr, usage, prog)
		os.Exit(2)
	}
	path := args[0]
	fs := flag.NewFlagSet("overview", flag.ExitOnError)
	out := fs.String("o", strings.TrimSuffix(filepath.Base(path), fileExt)+"-overview.png", "output file")
	scale := fs.Float64("scale", defaultOverviewScale, "pixels per dp")
	fs.Parse(args[1:])
	f, probs, err := r.Load(path)
	if err != nil {
		return err
	}
	for _, p := range probs {
		fmt.Fprintln(os.Stderr, p)
	}
	assets, err := AssetsBeside(path)
	if err != nil {
		return err
	}
	sess := NewSession(r)
	sess.SetAssets(assets)
	img, err := sess.RenderOverview(f.Screens, float32(*scale))
	if err != nil {
		return err
	}
	if err := os.WriteFile(*out, img, 0o644); err != nil {
		return err
	}
	fmt.Println(*out)
	return nil
}

func slug(s string) string {
	return strings.Map(func(r rune) rune {
		if r == ' ' || r == '/' || r == '\\' {
			return '-'
		}
		return r
	}, strings.ToLower(s))
}

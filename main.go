package gockup

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/lichdotdev/gockup/dsl"
	"github.com/lichdotdev/gockup/store"
)

const usage = `usage:
  %[1]s [app] [-db path]                       projects window
  %[1]s mcp [-db path]                         MCP server on stdio
  %[1]s projects [-db path]                    list projects
  %[1]s import <file.gockup> [-project name] [-force] [-db path]
                                               file into a project, replacing its content;
                                               refused over work done since the last import
                                               or export unless -force
  %[1]s export <project> [-o file] [-db path]  project as one .gockup file
  %[1]s delete <project> [-db path]            delete a project
  %[1]s preview <file.gockup>                  live window, reloads on save
  %[1]s render <file.gockup> [-o dir] [-scale n] one PNG per screen
  %[1]s overview <file.gockup> [-o file.png] [-scale n] every screen on one PNG
  %[1]s check <file.gockup>                    report problems
  %[1]s components                             list registered components
`

// Main is the entry point of a design system's gockup binary.
func Main(r *Registry) {
	if _, file, _, ok := runtime.Caller(1); ok {
		r.src = newSourceWatch(file, time.Now())
	}
	prog := filepath.Base(os.Args[0])
	cmd, args := "app", os.Args[1:]
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		cmd, args = args[0], args[1:]
	}
	var err error
	switch cmd {
	case "app":
		err = withDB("app", args, func(db *store.DB, _ []string) error { return r.App(db) })
	case "projects":
		err = withDB("projects", args, func(db *store.DB, _ []string) error { return listProjects(db) })
	case "import":
		err = r.importCmd(args, prog)
	case "export":
		err = exportCmd(args, prog)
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
		err = withDB("mcp", args, func(db *store.DB, _ []string) error { return r.ServeMCP(db, os.Stdin, os.Stdout) })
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

// defaultDB is one database per design system binary: a project drawn with one
// registry's components does not render in another's.
func defaultDB() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = "."
	}
	return filepath.Join(dir, "gockup", strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe")+".db")
}

// withDB parses fs's flags, a -db among them, and runs fn on the open database.
func withDB(name string, args []string, fn func(db *store.DB, rest []string) error, flags ...func(fs *flag.FlagSet)) error {
	fs := flag.NewFlagSet(name, flag.ExitOnError)
	path := fs.String("db", defaultDB(), "database file")
	for _, f := range flags {
		f(fs)
	}
	fs.Parse(args)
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

func (r *Registry) importCmd(args []string, prog string) error {
	if len(args) == 0 {
		fmt.Fprintf(os.Stderr, usage, prog)
		os.Exit(2)
	}
	path := args[0]
	var project *string
	var force *bool
	return withDB("import", args[1:], func(db *store.DB, _ []string) error {
		decls, err := dsl.SplitFile(path)
		if err != nil {
			return err
		}
		_, probs, err := r.LoadDecls(decls)
		if err != nil {
			return err
		}
		if errs := Errors(probs); len(errs) > 0 {
			return fmt.Errorf("not imported:\n%s", joinProblems(probs))
		}
		replace := db.ReplaceUnchanged
		if *force {
			replace = db.Replace
		}
		if err := replace(*project, decls); errors.Is(err, store.ErrChanged) {
			return fmt.Errorf("not imported: %w; export it first to keep that work, or pass -force to drop it", err)
		} else if err != nil {
			return err
		}
		fmt.Printf("imported %d declarations into %s\n", len(decls), *project)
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
		decls, err := db.Decls(project)
		if err != nil {
			return err
		}
		if err := os.WriteFile(*out, []byte(dsl.JoinDecls(decls)), 0o644); err != nil {
			return err
		}
		if err := db.MarkSynced(project, decls); err != nil {
			return err
		}
		fmt.Println(*out)
		return nil
	}, func(fs *flag.FlagSet) {
		out = fs.String("o", slug(project)+fileExt, "output file")
	})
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
	img, err := NewSession(r).RenderOverview(f.Screens, float32(*scale))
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

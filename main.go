package gockup

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const usage = `usage:
  %[1]s preview <file.gockup>                  live window, reloads on save
  %[1]s render <file.gockup> [-o dir] [-scale n] one PNG per screen
  %[1]s overview <file.gockup> [-o file.png] [-scale n] every screen on one PNG
  %[1]s check <file.gockup>                    report problems
  %[1]s mcp [-dir mockups]                     MCP server on stdio
  %[1]s components                             list registered components
`

// Main is the entry point of a design system's gockup binary.
func Main(r *Registry) {
	if _, file, _, ok := runtime.Caller(1); ok {
		r.src = newSourceWatch(file, time.Now())
	}
	prog := filepath.Base(os.Args[0])
	if len(os.Args) < 2 {
		fmt.Fprintf(os.Stderr, usage, prog)
		os.Exit(2)
	}
	cmd, args := os.Args[1], os.Args[2:]
	var err error
	switch cmd {
	case "preview":
		r.Preview(fileArg1(args, prog))
	case "render":
		err = r.renderCmd(args, prog)
	case "overview":
		err = r.overviewCmd(args, prog)
	case "check":
		err = r.checkCmd(fileArg1(args, prog))
	case "mcp":
		fs := flag.NewFlagSet("mcp", flag.ExitOnError)
		dir := fs.String("dir", ".", "mockups directory")
		fs.Parse(args)
		err = r.ServeMCP(*dir, os.Stdin, os.Stdout)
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

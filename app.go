package gockup

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"gioui.org/app"
	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/lichdotdev/gockup/dsl"
	"github.com/lichdotdev/gockup/store"
)

// appStateEnv carries the open project and selection across a restart into a new build.
const appStateEnv = "GOCKUP_APP_STATE"

type appState struct {
	Project string
	Kind    dsl.DeclKind
	Name    string
}

//go:embed app.gockup
var appLibrary string

var (
	textColor = color.NRGBA{R: 0x1c, G: 0x1c, B: 0x1e, A: 0xff}
	linkColor = color.NRGBA{R: 0x2a, G: 0x5b, B: 0xd7, A: 0xff}
)

// Colors written into the generated UI's source.
const (
	selectedBg    = "#d8e0ff"
	problemsColor = "#ffd9d9"
)

// studio is the projects window. Its own UI is a gockup screen, regenerated
// from the database's state and drawn by a Session over a small registry of
// its own; actions are goto targets ("open:Project") its Goto receives.
type studio struct {
	reg *Registry // the design system's, for the mockups
	ui  *Registry // the app's own
	db  *store.DB
	// invalidate asks for a frame; the window's in the app, a no-op in tests.
	invalidate func()

	mu      sync.Mutex
	uiSess  *Session
	sess    *Session
	view    *dsl.Screen
	project string // "" is the projects list
	selKind dsl.DeclKind
	selName string
	// confirm is the delete action clicked once, waiting for the second click.
	confirm   string
	status    string
	srcStatus string

	decls   []dsl.Decl
	assets  map[string][]byte
	file    *dsl.File
	probs   []Problem
	loadErr error
	canvas  *dsl.Screen
}

// App opens the projects window. It never returns; call it from main.
func (r *Registry) App(db *store.DB) error {
	w := new(app.Window)
	a := newStudio(r, db, w.Invalidate)
	go a.watch()
	if r.src != nil {
		go r.src.run(func(bin string) {
			a.mu.Lock()
			env := append(os.Environ(), appStateEnv+"="+a.savedState())
			a.mu.Unlock()
			err := execSelf(bin, env)
			r.src.setStatus("Restart into the new build failed: " + err.Error())
			w.Invalidate()
		})
	}
	go func() {
		a.run(w)
		os.Exit(0)
	}()
	app.Main()
	return nil
}

func newStudio(r *Registry, db *store.DB, invalidate func()) *studio {
	a := &studio{reg: r, db: db, invalidate: invalidate, sess: NewSession(r)}
	a.ui = a.registry(material.NewTheme())
	a.uiSess = NewSession(a.ui)
	// both are called while a frame is laid out, with a.mu already held
	a.uiSess.Goto = a.act
	a.sess.Goto = func(screen string) { a.act("sel:screen:" + screen) }
	var st appState
	if err := json.Unmarshal([]byte(os.Getenv(appStateEnv)), &st); err == nil {
		a.project, a.selKind, a.selName = st.Project, st.Kind, st.Name
	}
	os.Unsetenv(appStateEnv)
	a.refresh()
	return a
}

func (a *studio) registry(th *material.Theme) *Registry {
	ui := NewRegistry()
	text := func(c *Ctx) layout.Dimensions {
		l := material.Label(th, unit.Sp(c.Number("size")), c.String("text"))
		l.Color = c.Color("color")
		if c.Bool("bold") {
			l.Font.Weight = font.Bold
		}
		return l.Layout(c.Gtx)
	}
	textProps := func(col color.NRGBA) []Prop {
		return []Prop{
			{Name: "text", Type: String},
			{Name: "size", Type: Number, Default: 14, Doc: "sp"},
			{Name: "color", Type: Color, Default: col},
			{Name: "bold", Type: Bool, Default: false},
		}
	}
	ui.Register("Text", Component{Props: textProps(textColor), Layout: text})
	ui.Register("Link", Component{Props: textProps(linkColor), Layout: text})
	ui.Register("Button", Component{
		Props: []Prop{{Name: "text", Type: String}},
		Layout: func(c *Ctx) layout.Dimensions {
			return material.Button(th, State[widget.Clickable](c, nil), c.String("text")).Layout(c.Gtx)
		},
	})
	ui.Register("Canvas", Component{Layout: func(c *Ctx) layout.Dimensions { return a.layoutCanvas(c.Gtx) }})
	return ui
}

// savedState is the open project and selection, for appStateEnv; a.mu must be held.
func (a *studio) savedState() string {
	b, _ := json.Marshal(appState{a.project, a.selKind, a.selName})
	return string(b)
}

// act runs an action named by a goto target of the app's UI.
func (a *studio) act(action string) {
	if action == "" {
		return
	}
	verb, arg, _ := strings.Cut(action, ":")
	a.status = ""
	var err error
	switch verb {
	case "home":
		a.project = ""
	case "open":
		a.project, a.selKind, a.selName = arg, "", ""
	case "new-project":
		err = a.newProject()
	case "del-project":
		if a.confirmed(action) {
			err = a.db.DeleteProject(arg)
		}
	case "sel":
		kind, name, _ := strings.Cut(arg, ":")
		a.selKind, a.selName = dsl.DeclKind(kind), name
	case "move":
		kind, rest, _ := strings.Cut(arg, ":")
		pos, name, _ := strings.Cut(rest, ":")
		to, _ := strconv.Atoi(pos)
		err = a.db.Move(a.project, dsl.DeclKind(kind), name, to)
	case "del":
		if a.confirmed(action) {
			kind, name, _ := strings.Cut(arg, ":")
			err = a.deleteItem(dsl.DeclKind(kind), name)
		}
	}
	if !strings.HasPrefix(verb, "del") {
		a.confirm = ""
	}
	if err != nil {
		a.status = err.Error()
	}
	a.refresh()
	a.invalidate()
}

// confirmed reports whether action was clicked twice in a row.
func (a *studio) confirmed(action string) bool {
	if a.confirm == action {
		a.confirm = ""
		return true
	}
	a.confirm = action
	return false
}

// untitledTries bounds the search for a free "Untitled N" name.
const untitledTries = 100

func (a *studio) newProject() error {
	for i := 1; i <= untitledTries; i++ {
		name := "Untitled"
		if i > 1 {
			name = fmt.Sprintf("Untitled %d", i)
		}
		err := a.db.CreateProject(name)
		if err == nil {
			a.project, a.selKind, a.selName = name, "", ""
			return nil
		}
		if !strings.Contains(err.Error(), "already exists") {
			return err
		}
	}
	return errors.New("no free Untitled name; rename some projects")
}

func (a *studio) deleteItem(kind dsl.DeclKind, name string) error {
	var rest []dsl.Decl
	for _, d := range a.decls {
		if d.Kind != kind || d.Name != name {
			rest = append(rest, d)
		}
	}
	if _, err := a.reg.checkDecls(rest, a.assets); err != nil {
		return fmt.Errorf("not deleted, the rest of the project needs it: %w", err)
	}
	return a.db.Delete(a.project, kind, name)
}

// watch reloads when another process (the MCP server) writes to the database.
func (a *studio) watch() {
	last, _ := a.db.Version()
	for range time.Tick(pollInterval) {
		v, err := a.db.Version()
		status := a.reg.src.Status()
		a.mu.Lock()
		redraw := status != a.srcStatus
		a.srcStatus = status
		if err == nil && v != last {
			last = v
			a.refresh()
			redraw = true
		}
		a.mu.Unlock()
		if redraw {
			a.invalidate()
		}
	}
}

// refresh rereads the database and regenerates the app's UI; a.mu must be held.
func (a *studio) refresh() {
	var src string
	if a.project != "" {
		src = a.loadProject()
	}
	if a.project == "" {
		src = a.homeScreen()
	}
	f, err := dsl.Parse(appLibrary + "\n" + src)
	if err != nil {
		// the generated UI is ours: a parse error here is a bug in this file
		panic(fmt.Sprintf("gockup app UI: %v\n%s", err, src))
	}
	a.view = f.Screens[0]
}

func (a *studio) homeScreen() string {
	var b strings.Builder
	b.WriteString(`screen "home" { Page title="Projects" {` + "\n")
	a.notices(&b)
	b.WriteString(`Flex axis=horizontal { Button text="New project" goto="new-project" }` + "\n")
	ps, err := a.db.Projects()
	if err != nil {
		fmt.Fprintf(&b, "Notice text=%q color=%q\n", err.Error(), problemsColor)
	}
	if len(ps) == 0 && err == nil {
		fmt.Fprintf(&b, "Text text=%q\n", "No projects yet: create one here, with the MCP server, or import a .gockup file.")
	}
	for _, p := range ps {
		del := "del-project:" + p.Name
		delText := "Delete"
		if a.confirm == del {
			delText = "Click again to delete"
		}
		detail := fmt.Sprintf("%d screens · %d components · updated %s", p.Screens, p.Fragments, p.Updated.Local().Format("2006-01-02 15:04"))
		fmt.Fprintf(&b, "ProjectRow name=%q detail=%q open=%q delete=%q deleteText=%q\n", p.Name, detail, "open:"+p.Name, del, delText)
	}
	b.WriteString("} }\n")
	return b.String()
}

// loadProject reads the open project; it returns its screen, or "" with the
// project closed when it is gone.
func (a *studio) loadProject() string {
	decls, err := a.db.Decls(a.project)
	if errors.Is(err, store.ErrNotFound) {
		a.project = ""
		return ""
	}
	a.decls, a.loadErr = decls, err
	a.file, a.probs, a.canvas = nil, nil, nil
	if err == nil {
		a.assets, a.loadErr = a.db.Assets(a.project)
	}
	if a.loadErr == nil {
		a.sess.SetAssets(a.assets)
		a.file, a.probs, a.loadErr = a.reg.LoadDecls(decls, a.assets)
	}
	if findDecl(decls, a.selKind, a.selName) < 0 {
		a.selKind, a.selName = "", ""
		if len(decls) > 0 {
			// screens come last: prefer the first of them
			first := decls[0]
			for _, d := range decls {
				if d.Kind == dsl.ScreenDecl {
					first = d
					break
				}
			}
			a.selKind, a.selName = first.Kind, first.Name
		}
	}
	a.canvas = a.canvasScreen()
	return a.projectScreen()
}

// canvasScreen is the selected screen, or the selected component laid out
// alone on a screen the size of the project's first.
func (a *studio) canvasScreen() *dsl.Screen {
	if a.file == nil {
		return nil
	}
	if a.selKind == dsl.ScreenDecl {
		return a.file.Screen(a.selName)
	}
	if a.selKind != dsl.FragmentDecl {
		return nil
	}
	size := "" // the DSL's default size when there is no screen to copy it from
	if len(a.file.Screens) > 0 {
		size = fmt.Sprintf("width=%d height=%d", a.file.Screens[0].Width, a.file.Screens[0].Height)
	}
	var frags []dsl.Decl
	for _, d := range a.decls {
		if d.Kind == dsl.FragmentDecl {
			frags = append(frags, d)
		}
	}
	text := fmt.Sprintf("screen %q %s { %s }", "component "+a.selName, size, a.selName)
	f, err := dsl.ParseDecls(append(frags, dsl.Decl{Kind: dsl.ScreenDecl, Name: "component " + a.selName, Text: text}))
	if err != nil {
		a.loadErr = err
		return nil
	}
	return f.Screens[0]
}

func (a *studio) projectScreen() string {
	var b strings.Builder
	b.WriteString(`screen "project" { Flex axis=horizontal align=stretch {` + "\n")
	b.WriteString(`Sized width=320 { Sidebar {` + "\n")
	b.WriteString(`Flex axis=horizontal { Button text="Projects" goto="home" }` + "\n")
	fmt.Fprintf(&b, "Text text=%q size=18 bold=true\n", a.project)
	for _, sec := range []struct {
		kind  dsl.DeclKind
		title string
	}{{dsl.ScreenDecl, "SCREENS"}, {dsl.FragmentDecl, "COMPONENTS"}} {
		fmt.Fprintf(&b, "SectionTitle text=%q\n", sec.title)
		var names []string
		for _, d := range a.decls {
			if d.Kind == sec.kind {
				names = append(names, d.Name)
			}
		}
		if len(names) == 0 {
			fmt.Fprintf(&b, "Text text=%q size=12 color=\"#6e6e78\"\n", "none yet")
		}
		for i, name := range names {
			ref := string(sec.kind) + ":" + name
			bg := "#00000000"
			if sec.kind == a.selKind && name == a.selName {
				bg = selectedBg
			}
			var up, down string
			if i > 0 {
				up = fmt.Sprintf("move:%s:%d:%s", sec.kind, i-1, name)
			}
			if i < len(names)-1 {
				down = fmt.Sprintf("move:%s:%d:%s", sec.kind, i+1, name)
			}
			delText := "del"
			if a.confirm == "del:"+ref {
				delText = "sure?"
			}
			fmt.Fprintf(&b, "ItemRow name=%q bg=%q open=%q up=%q down=%q delete=%q deleteText=%q\n",
				name, bg, "sel:"+ref, up, down, "del:"+ref, delText)
		}
	}
	b.WriteString("} }\n")
	b.WriteString(`Flex axis=vertical align=stretch weight=1 {` + "\n")
	a.notices(&b)
	if a.loadErr != nil {
		fmt.Fprintf(&b, "Notice text=%q color=%q\n", a.loadErr.Error(), problemsColor)
	} else if len(a.probs) > 0 {
		fmt.Fprintf(&b, "Notice text=%q color=%q\n", joinProblems(a.probs), problemsColor)
	}
	b.WriteString("Canvas weight=1\n} } }\n")
	return b.String()
}

func (a *studio) notices(b *strings.Builder) {
	for _, n := range []string{a.srcStatus, a.status} {
		if n != "" {
			fmt.Fprintf(b, "Notice text=%q\n", n)
		}
	}
}

func (a *studio) layoutCanvas(gtx layout.Context) layout.Dimensions {
	paint.FillShape(gtx.Ops, canvasBg, clip.Rect{Max: gtx.Constraints.Max}.Op())
	if sc := a.canvas; sc != nil {
		layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			size := image.Pt(gtx.Dp(unit.Dp(sc.Width)), gtx.Dp(unit.Dp(sc.Height)))
			gtx.Constraints = layout.Exact(size)
			defer clip.Rect{Max: size}.Push(gtx.Ops).Pop()
			a.sess.Layout(gtx, sc)
			return layout.Dimensions{Size: size}
		})
	}
	return layout.Dimensions{Size: gtx.Constraints.Max}
}

func (a *studio) run(w *app.Window) {
	w.Option(app.Title("gockup"), app.Size(unit.Dp(1200), unit.Dp(800)))
	var ops op.Ops
	for {
		switch e := w.Event().(type) {
		case app.DestroyEvent:
			return
		case app.FrameEvent:
			gtx := app.NewContext(&ops, e)
			a.mu.Lock()
			a.uiSess.Layout(gtx, a.view)
			a.mu.Unlock()
			e.Frame(gtx.Ops)
		}
	}
}

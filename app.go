package gockup

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"maps"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"gioui.org/app"
	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/font/opentype"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget/material"

	"golang.org/x/image/font/gofont/gomono"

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

//go:embed appicons/*.svg
var appIconFS embed.FS

var appCanvasBg = color.NRGBA{R: 0x0f, G: 0x0f, B: 0x12, A: 0xff}

var textColor = color.NRGBA{R: 0xec, G: 0xec, B: 0xf0, A: 0xff}

// Colors written into the generated UI's source; app.gockup holds the rest.
const (
	selectedBg = "#1f1f24"
	okColor    = "#3ecf8e"
	warnColor  = "#f5b14c"
	errColor   = "#ff5c5c"
	mutedColor = "#5c5c66"
)

// tileColors tell projects apart on the home grid, in turn.
var tileColors = []string{"#9b8cff", "#4cc9b0", "#f5b14c", "#ff7aa8", "#5ea8ff"}

// assetKind selects an asset in the sidebar; assets are not declarations.
const assetKind dsl.DeclKind = "asset"

// homeColumns is how many project cards a row of the home grid holds.
const homeColumns = 3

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
	inspector bool
	board     board
	th        *material.Theme
	status    string
	srcStatus string

	decls   []dsl.Decl
	assets  map[string][]byte
	places  map[string][2]float32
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
	th := material.NewTheme()
	// system fonts for the UI, plus Go Mono for the inspector's source
	mono, _ := opentype.ParseCollection(gomono.TTF)
	th.Shaper = text.NewShaper(text.WithCollection(mono))
	a.th = th
	a.ui = a.registry(th)
	a.uiSess = NewSession(a.ui)
	a.uiSess.SetAssets(appIcons())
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
	ui.Register("Text", Component{
		Props: []Prop{
			{Name: "text", Type: String},
			{Name: "size", Type: Number, Default: 14, Doc: "sp"},
			{Name: "color", Type: Color, Default: textColor},
			{Name: "bold", Type: Bool, Default: false},
			{Name: "mono", Type: Bool, Default: false},
		},
		Layout: func(c *Ctx) layout.Dimensions {
			l := material.Label(th, unit.Sp(c.Number("size")), c.String("text"))
			l.Color = c.Color("color")
			if c.Bool("bold") {
				l.Font.Weight = font.Bold
			}
			l.Font.Typeface = "sans-serif"
			if c.Bool("mono") {
				l.Font.Typeface = "Go Mono"
			}
			return l.Layout(c.Gtx)
		},
	})
	ui.Register("Canvas", Component{Layout: func(c *Ctx) layout.Dimensions { return a.layoutCanvas(c.Gtx) }})
	return ui
}

func appIcons() map[string][]byte {
	icons := map[string][]byte{}
	entries, _ := appIconFS.ReadDir("appicons")
	for _, e := range entries {
		data, _ := appIconFS.ReadFile("appicons/" + e.Name())
		icons[e.Name()] = data
	}
	return icons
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
		a.board = board{fit: true}
	case "inspector":
		a.inspector = !a.inspector
	case "zoom-in", "zoom-out":
		f := float32(zoomStep)
		if verb == "zoom-out" {
			f = 1 / f
		}
		if a.board.zoom > 0 {
			a.board.zoomAt(f32.Pt(float32(a.board.size.X)/2, float32(a.board.size.Y)/2), f)
		}
	case "zoom-fit":
		a.board.fit = true
	case "new-project":
		err = a.newProject()
	case "del-project":
		if a.confirmed(action) {
			err = a.db.DeleteProject(arg)
		}
	case "sel":
		kind, name, _ := strings.Cut(arg, ":")
		a.selKind, a.selName = dsl.DeclKind(kind), name
		a.board.focus = name
	case "move":
		kind, rest, _ := strings.Cut(arg, ":")
		pos, name, _ := strings.Cut(rest, ":")
		to, _ := strconv.Atoi(pos)
		err = a.db.Move(a.project, dsl.DeclKind(kind), name, to)
	case "del":
		if a.confirmed(action) {
			kind, name, _ := strings.Cut(arg, ":")
			if dsl.DeclKind(kind) == assetKind {
				err = a.deleteAsset(name)
			} else {
				err = a.deleteItem(dsl.DeclKind(kind), name)
			}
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

func (a *studio) deleteAsset(name string) error {
	rest := maps.Clone(a.assets)
	delete(rest, name)
	if _, err := a.reg.checkDecls(a.decls, rest); err != nil {
		return fmt.Errorf("not deleted, the project still draws it: %w", err)
	}
	return a.db.DeleteAsset(a.project, name)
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
	if a.project != "" {
		a.loadProject()
	}
	a.regen()
}

// regen redraws the app's UI from the state already loaded; a.mu must be held.
func (a *studio) regen() {
	src := a.homeScreen()
	if a.project != "" {
		src = a.projectScreen()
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
	b.WriteString(`screen "home" { Page {` + "\n")
	b.WriteString(`Flex axis=horizontal align=center {` + "\n")
	b.WriteString(`Header title="Projects" subtitle="Mockups drawn with your real design system." weight=1` + "\n")
	b.WriteString(`PillButton text="New project" goto="new-project"` + "\n}\n")
	a.notices(&b)
	ps, err := a.db.Projects()
	if err != nil {
		fmt.Fprintf(&b, "Notice text=%q color=%q textColor=%q\n", err.Error(), "#2a1414", errColor)
	}
	if len(ps) == 0 && err == nil {
		fmt.Fprintf(&b, "EmptyCard text=%q\n", "No projects yet: create one here, with the MCP server, or import a .gockup file.")
	}
	for row := 0; row < len(ps); row += homeColumns {
		b.WriteString("Flex axis=horizontal spacing=16 {\n")
		for i := row; i < row+homeColumns; i++ {
			if i >= len(ps) {
				// keeps the cards of a short last row as wide as the others
				b.WriteString("Spacer weight=1\n")
				continue
			}
			p := ps[i]
			del := "del-project:" + p.Name
			delText := "Delete"
			if a.confirm == del {
				delText = "Click again to delete"
			}
			col := tileColors[i%len(tileColors)]
			fmt.Fprintf(&b, "ProjectCard weight=1 name=%q detail=%q updated=%q color=%q tint=%q open=%q delete=%q deleteText=%q\n",
				p.Name, fmt.Sprintf("%d screens · %d components", p.Screens, p.Fragments),
				"Updated "+p.Updated.Local().Format("2006-01-02 15:04"), col, col+"26", "open:"+p.Name, del, delText)
		}
		b.WriteString("}\n")
	}
	b.WriteString("} }\n")
	return b.String()
}

// loadProject reads the open project, closing it when it is gone.
func (a *studio) loadProject() {
	decls, err := a.db.Decls(a.project)
	if errors.Is(err, store.ErrNotFound) {
		a.project = ""
		return
	}
	a.decls, a.loadErr = decls, err
	a.file, a.probs, a.canvas = nil, nil, nil
	if err == nil {
		a.assets, a.loadErr = a.db.Assets(a.project)
	}
	if a.loadErr == nil {
		a.places, a.loadErr = a.db.Places(a.project)
	}
	if a.loadErr == nil {
		a.sess.SetAssets(a.assets)
		a.file, a.probs, a.loadErr = a.reg.LoadDecls(decls, a.assets)
	}
	if _, isAsset := a.assets[a.selName]; !(a.selKind == assetKind && isAsset) && findDecl(decls, a.selKind, a.selName) < 0 {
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
	if a.selKind == assetKind {
		text := fmt.Sprintf("screen %q { Center { Image src=%q } }", "asset "+a.selName, a.selName)
		f, err := dsl.ParseDecls([]dsl.Decl{{Kind: dsl.ScreenDecl, Name: "asset " + a.selName, Text: text}})
		if err != nil {
			a.loadErr = err
			return nil
		}
		return f.Screens[0]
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
	broken := map[string]string{} // declaration label → dot color
	for _, p := range a.probs {
		if !p.Warning {
			broken[p.File] = errColor
		} else if broken[p.File] == "" {
			broken[p.File] = warnColor
		}
	}
	var b strings.Builder
	b.WriteString(`screen "project" { Flex axis=horizontal align=stretch {` + "\n")
	b.WriteString("Sized width=280 { Sidebar {\nBackLink\n")
	fmt.Fprintf(&b, "Inset top=10 left=8 { Text text=%q size=20 bold=true }\n", a.project)
	sections := []struct {
		kind  dsl.DeclKind
		icon  string
		title string
		names []string
	}{{dsl.ScreenDecl, "screen.svg", "SCREENS", nil}, {dsl.FragmentDecl, "component.svg", "COMPONENTS", nil}, {assetKind, "image.svg", "ASSETS", nil}}
	for i := range sections {
		for _, d := range a.decls {
			if d.Kind == sections[i].kind {
				sections[i].names = append(sections[i].names, d.Name)
			}
		}
	}
	sections[2].names = slices.Sorted(maps.Keys(a.assets))
	for _, sec := range sections {
		fmt.Fprintf(&b, "SectionHeader icon=%q title=%q count=%q\n", sec.icon, sec.title, strconv.Itoa(len(sec.names)))
		if len(sec.names) == 0 {
			fmt.Fprintf(&b, "Inset left=10 top=4 bottom=4 { Text text=%q size=13 color=%q }\n", "none yet", mutedColor)
		}
		for i, name := range sec.names {
			ref := string(sec.kind) + ":" + name
			bg := "#00000000"
			if sec.kind == a.selKind && name == a.selName {
				bg = selectedBg
			}
			dot := okColor
			if c, ok := broken[dsl.Decl{Kind: sec.kind, Name: name}.Label()]; ok {
				dot = c
			}
			var up, down string
			if sec.kind != assetKind && i > 0 {
				up = fmt.Sprintf("move:%s:%d:%s", sec.kind, i-1, name)
			}
			if sec.kind != assetKind && i < len(sec.names)-1 {
				down = fmt.Sprintf("move:%s:%d:%s", sec.kind, i+1, name)
			}
			delIcon, delColor := "trash.svg", mutedColor
			if a.confirm == "del:"+ref {
				delIcon, delColor = "alert.svg", errColor
			}
			fmt.Fprintf(&b, "NavItem name=%q bg=%q dot=%q open=%q up=%q upColor=%q down=%q downColor=%q delete=%q deleteIcon=%q deleteColor=%q\n",
				name, bg, dot, "sel:"+ref, up, arrowColor(up), down, arrowColor(down), "del:"+ref, delIcon, delColor)
		}
	}
	b.WriteString("} }\nVLine\n")
	b.WriteString("Flex axis=vertical align=stretch weight=1 {\n")
	b.WriteString("Box color=\"#0b0b0d\" { Inset top=14 bottom=14 left=20 right=20 { Flex axis=horizontal align=center spacing=8 {\n")
	fmt.Fprintf(&b, "Crumb text=\"Projects\" open=\"home\"\nCrumb text=\"/\" color=%q\nCrumb text=%q\n", mutedColor, a.project)
	if a.selName != "" {
		fmt.Fprintf(&b, "Crumb text=\"/\" color=%q\nCrumb text=%q color=\"#ececf0\" bold=true\n", mutedColor, a.selName)
	}
	b.WriteString("Spacer weight=1\n")
	errs := len(Errors(a.probs))
	switch {
	case a.loadErr != nil || errs > 0:
		fmt.Fprintf(&b, "StatusPill text=%q color=%q tint=%q\n", plural(max(errs, 1), "problem"), errColor, errColor+"1f")
	case len(a.probs) > 0:
		fmt.Fprintf(&b, "StatusPill text=%q color=%q tint=%q\n", plural(len(a.probs), "warning"), warnColor, warnColor+"1f")
	default:
		fmt.Fprintf(&b, "StatusPill text=\"Valid\" color=%q tint=%q\n", okColor, okColor+"1f")
	}
	if a.inspector {
		b.WriteString("InspectorToggle color=\"#9b8cff\" bg=\"#9b8cff26\"\n")
	} else {
		b.WriteString("InspectorToggle\n")
	}
	b.WriteString("} } }\nHLine\n")
	a.notices(&b)
	b.WriteString("Overlay align=ne weight=1 {\nOverlay align=se {\nCanvas\n")
	if a.selKind == dsl.ScreenDecl {
		fmt.Fprintf(&b, "Inset all=16 { ZoomBar zoom=%q }\n", fmt.Sprintf("%d%%", int(math.Round(float64(a.board.zoom*100)))))
	}
	b.WriteString("}\n")
	if !a.inspector {
		b.WriteString("}\n} } }\n")
		return b.String()
	}
	b.WriteString("Inset all=16 { Panel title=\"INSPECTOR\" {\n")
	if a.loadErr != nil {
		fmt.Fprintf(&b, "Notice text=%q color=%q textColor=%q\n", a.loadErr.Error(), "#2a1414", errColor)
	}
	for _, p := range a.probs {
		col := errColor
		if p.Warning {
			col = warnColor
		}
		fmt.Fprintf(&b, "Notice text=%q color=%q textColor=%q\n", p.String(), "#1c1c20", col)
	}
	if i := findDecl(a.decls, a.selKind, a.selName); i >= 0 {
		fmt.Fprintf(&b, "Text text=\"SOURCE\" size=12 bold=true color=%q\n", mutedColor)
		fmt.Fprintf(&b, "Text text=%q size=12 mono=true color=\"#c9c9d1\"\n", a.decls[i].Text)
	} else if a.selKind == assetKind {
		fmt.Fprintf(&b, "Text text=%q size=13 color=%q\n", fmt.Sprintf("%s · %d bytes · Image src=%q", a.selName, len(a.assets[a.selName]), a.selName), mutedColor)
	}
	b.WriteString("} }\n}\n} } }\n")
	return b.String()
}

func arrowColor(action string) string {
	if action == "" {
		return "#00000000"
	}
	return mutedColor
}

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return fmt.Sprintf("%d %ss", n, word)
}

func (a *studio) notices(b *strings.Builder) {
	for _, n := range []string{a.srcStatus, a.status} {
		if n != "" {
			fmt.Fprintf(b, "Notice text=%q\n", n)
		}
	}
}

func (a *studio) layoutCanvas(gtx layout.Context) layout.Dimensions {
	if a.selKind == dsl.ScreenDecl && a.file != nil {
		zoomed := a.board.layout(gtx, a.th, a.sess, a.file.Screens, a.places, a.selName)
		if name := a.board.clicked; name != "" {
			a.board.clicked = ""
			a.selKind, a.selName = dsl.ScreenDecl, name
			zoomed = true
		}
		if name := a.board.dropped; name != "" {
			a.board.dropped = ""
			at := a.board.droppedAt
			a.places[name] = [2]float32{at.X, at.Y}
			if err := a.db.Place(a.project, name, at.X, at.Y); err != nil {
				a.status = err.Error()
			}
			zoomed = true
		}
		if zoomed {
			a.regen()
		}
		return layout.Dimensions{Size: gtx.Constraints.Max}
	}
	paint.FillShape(gtx.Ops, appCanvasBg, clip.Rect{Max: gtx.Constraints.Max}.Op())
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

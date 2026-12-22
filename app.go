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
	"sync/atomic"
	"time"
	"unicode/utf8"

	"gioui.org/app"
	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/font/opentype"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"gioui.org/x/explorer"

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
	Paged   bool   `json:",omitempty"`
	Page    string `json:",omitempty"`
	Systems bool   `json:",omitempty"`
}

//go:embed app.gockup
var appLibrary string

//go:embed appicons/*.svg
var appIconFS embed.FS

var appCanvasBg = color.NRGBA{R: 0x13, G: 0x10, B: 0x0e, A: 0xff}

var textColor = color.NRGBA{R: 0xfb, G: 0xf3, B: 0xee, A: 0xff}

// The sidebar's card is as wide as the user drags its edge, in dp, between
// sideMin and sideMax; it floats sideMargin off the window's edge, and as much
// again before anything beside it (app.gockup's Sidebar).
const (
	sideDefault = 270
	sideMin     = 220
	sideMax     = 480
	sideMargin  = 10
	// chevronGutter is the width a row's chevron takes left of its indent, dp:
	// a 9dp chevron and 3dp to the icon, which fits the indent of a row in no
	// group.
	chevronGutter = 12
)

// sidebarSpan is the board's width, in dp, under the floating sidebar.
func (a *studio) sidebarSpan() int { return a.sideWidth + 2*sideMargin }

// menuBeside is how far a row's context menu opens from the row's left edge,
// in dp: the row starts 24 in (10 around the card, 14 inside it) and the menu
// 8 past the card's right edge.
func (a *studio) menuBeside() int { return sideMargin + a.sideWidth + 8 - 24 }

// topSpan is the board's height, in dp, under the top bar's pills.
const topSpan = 56

// Colors written into the generated UI's source; app.gockup holds the rest.
const (
	okColor        = "#34e08f"
	warnColor      = "#ffcf4a"
	errColor       = "#ff4d7d"
	mutedColor     = "#6f625b"
	componentColor = "#ffab5e"
	// what is selected: its fill, a fainter one under another, and its text
	pickedFill  = "#3a2019"
	pickedFaint = "#2a1a15"
	pickedText  = "#ff9a80"
)

// tipState is whether the pointer is over a Tip's child.
type tipState struct{ hover bool }

var (
	tipBg  = color.NRGBA{R: 0x30, G: 0x28, B: 0x24, A: 0xff}
	tipKey = color.NRGBA{R: 0x9c, G: 0x8d, B: 0x84, A: 0xff}
)

func layoutTip(c *Ctx, th *material.Theme) layout.Dimensions {
	gtx := c.Gtx
	h := State[tipState](c, nil)
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: h, Kinds: pointer.Enter | pointer.Leave | pointer.Cancel})
		if !ok {
			break
		}
		if e, ok := ev.(pointer.Event); ok {
			h.hover = e.Kind == pointer.Enter
		}
	}
	kids := c.Children()
	items := make([]layout.StackChild, len(kids))
	for i, k := range kids {
		items[i] = layout.Stacked(k.Widget)
	}
	dims := layout.Stack{}.Layout(gtx, items...)
	area := clip.Rect{Max: dims.Size}.Push(gtx.Ops)
	// the child's own handlers (its goto) still get the pointer
	pass := pointer.PassOp{}.Push(gtx.Ops)
	event.Op(gtx.Ops, h)
	pass.Pop()
	area.Pop()
	if !h.hover {
		return dims
	}
	m := op.Record(gtx.Ops)
	tip := layout.Background{}.Layout(gtx,
		func(gtx layout.Context) layout.Dimensions {
			paint.FillShape(gtx.Ops, tipBg, clip.UniformRRect(image.Rectangle{Max: gtx.Constraints.Min}, gtx.Dp(6)).Op(gtx.Ops))
			return layout.Dimensions{Size: gtx.Constraints.Min}
		},
		func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: 5, Bottom: 5, Left: 8, Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						l := material.Label(th, 12, c.String("text"))
						l.Color, l.Font.Typeface = textColor, "sans-serif"
						return l.Layout(gtx)
					}),
					layout.Rigid(layout.Spacer{Width: 8}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						l := material.Label(th, 12, c.String("key"))
						l.Color, l.Font.Typeface = tipKey, "sans-serif"
						return l.Layout(gtx)
					}),
				)
			})
		},
	)
	call := m.Stop()
	// centered on the child, drawn after everything else so nothing covers it
	at := image.Pt((dims.Size.X-tip.Size.X)/2, -tip.Size.Y-gtx.Dp(8))
	if c.String("side") == "below" {
		at.Y = dims.Size.Y + gtx.Dp(8)
	}
	m = op.Record(gtx.Ops)
	st := op.Offset(at).Push(gtx.Ops)
	call.Add(gtx.Ops)
	st.Pop()
	op.Defer(gtx.Ops, m.Stop())
	return dims
}

// tileColors tell projects apart on the home grid, in turn.
var tileColors = []string{"#ff5f3d", "#23d9b7", "#ffcf4a", "#c58bff", "#4db5ff"}

// assetKind selects an asset in the sidebar; assets are not declarations.
const assetKind = store.AssetKind

// homeColumns is how many project cards a row of the home grid holds.
const homeColumns = 3

// studio is the projects window. Its own UI is a gockup screen, regenerated
// from the database's state and drawn by a Session over a small registry of
// its own; actions are goto targets ("open:Project") its Goto receives.
type studio struct {
	sys *systems
	reg *Registry // the open project's design system's, for the mockups
	ui  *Registry // the app's own
	db  *store.DB
	// invalidate asks for a frame; the window's in the app, a no-op in tests.
	invalidate func()
	// changed is whether one was asked for since the last: the window may show
	// something else.
	changed atomic.Bool
	still   still

	mu     sync.Mutex
	uiSess *Session
	sess   *Session
	// snaps draws the board's snapshots, from one load to the next: widgets
	// can be slow to make, and are made with the window waiting.
	snaps   *Session
	view    *dsl.Screen
	project string // "" is the projects list
	// What the model changed from outside the window: marked items keep a
	// dot in the sidebar and outlined screens a green outline until they are
	// selected; toast is the batch the toast at the bottom tells about.
	marked, outlined map[string]bool
	seen             seenState
	// version is the database's at the last look, which a write from outside moves
	version int64
	// dragLists are the sidebar's lists of rows, by kind, that a drag
	// reorders; dragKind the one being laid out and dragLaid its last Drag.
	dragLists map[string]*dragList
	dragKind  string
	dragLaid  *dragTarget
	toast     []change
	// toastFrom is the project's last change before the toast's batch, where
	// its Undo stops; lastChange is the last change at the last load.
	toastFrom, lastChange int64
	// toastShown counts the toasts, so an old one's timer leaves a newer be.
	toastShown int
	// paged is the board showing only the screens of the group page, as a
	// Figma page does; "" is the screens in no group. Not paged, a project
	// with groups shows the overview or the component selected.
	paged bool
	page  string
	// renaming is the row whose name is a field, kind:name; lastSel and
	// lastSelAt, the last click on a row, tell a double click.
	renaming  string
	lastSel   string
	lastSelAt time.Time
	// grid shows the pages as previews instead of a list.
	grid bool
	// opened is when the project was opened here, as far back as Ctrl+Z goes.
	opened  time.Time
	selKind dsl.DeclKind
	selName string
	// confirm is the delete action clicked once, waiting for the second click.
	confirm   string
	inspector bool
	// tab is the sidebar's open tab; "" is screens.
	tab dsl.DeclKind
	// folded holds the sections and layers closed, by key; openFolders the folders
	// open, by kind and group joined with groupSep: a folder starts closed.
	folded, openFolders map[string]bool
	// shownSel is the selection whose folder was last opened for it, so a new
	// selection opens its folder once and the user can close it again
	shownSel string
	// menu is the row whose more menu is open.
	menu string
	// layer is the layer of the selected screen picked in its tree.
	layer layerRef
	// light is the theme shown; systemLight the one the system asks for,
	// which the theme follows until the user picks the other.
	light, systemLight bool
	// settings is whether the settings page is open, over the view it was
	// opened from
	settings bool
	// systemsTab is the home showing the design systems, not the projects.
	systemsTab bool
	// section is the settings' open section: "" is Appearance, or mcpSettings,
	// updateSettings or changelogSettings.
	section string
	agents  agentsUI
	updates updatesUI
	// clip is text for the clipboard, written by the next frame; copied is
	// what the last action copied, "" for one that did not.
	clip, copied string
	// newName and newSystem are the New project dialog's field and pick.
	newName, newSystem string
	// dialog is the one over the window: "search", "shortcuts", "new-project",
	// "agents", "changelog" or none; searchQuery and searchPick the quick search's field and picked
	// result, dialogOpened counts the openings, for a field to start empty.
	dialog string
	// seenBefore is the version the user had, whose changes since the
	// changelog dialog tells.
	seenBefore string
	// picked are the screens selected together on the board, two or more,
	// selName the last of them; nil when one is
	picked []string
	// presenting is the screen shown alone, live, for its flow to be tried
	presenting string
	// trial is the journey being tried; pathHidden, whether its path is out
	// of the way, kept from one to the next.
	trial      trial
	pathHidden bool
	// journeysOpen is whether the sidebar lists the journeys, whose ways are by
	// name, and lit the one shown on the board, "" for none.
	journeysOpen bool
	ways         map[string]way
	lit          string
	// explorer opens the system's file dialogs; nil off a window
	explorer                 *explorer.Explorer
	searchQuery              string
	searchPick, dialogOpened int
	// sideWidth is the sidebar card's width, in dp. A drag of its edge starts
	// at sideFrom (dp from the card's left) with the width sideStart; sideLaid
	// is the width the edge's handle was last laid out at, which the pointer's
	// positions are relative to.
	sideWidth, sideStart, sideLaid int
	sideFrom                       float32
	sideDrag                       bool
	board                          board
	th                             *material.Theme
	status                         string
	srcStatus                      string

	decls  []dsl.Decl
	assets map[string][]byte
	places map[string][2]float32
	edited map[string]time.Time // when each screen last changed
	// ahead is the project as watch read it for the load it is about to do.
	ahead   *reading
	file    *dsl.File
	probs   []Problem
	loadErr error
	canvas  *dsl.Screen
}

// App opens the projects window. It never returns; call it from main.
func (r *Registry) App(db *store.DB) error { return single(r).app(db, func() string { return "" }) }

// app opens the window; serve starts its MCP server once renders can take
// the window's turn, and tells why it could not, for the status.
func (sys *systems) app(db *store.DB, serve func() string) error {
	r := sys.first()
	w := new(app.Window)
	a := newStudio(sys, db, w.Invalidate)
	sys.layoutMu = &a.mu
	a.explorer = explorer.NewExplorer(w)
	a.status = serve()
	a.loadTheme(systemLight())
	go a.watch()
	go func() {
		useShellPath()
		a.checkAgents()
		a.askAboutAgents()
	}()
	go a.lookByItself()
	if r.src != nil {
		go r.src.run(func(bin string) {
			a.mu.Lock()
			env := append(os.Environ(), appStateEnv+"="+a.savedState(), baseBinEnv+"="+baseBin)
			a.mu.Unlock()
			err := execSelf(bin, env)
			r.src.setStatus("Restart into the new build failed: " + err.Error())
			a.invalidate()
		})
	}
	go func() {
		a.run(w)
		os.Exit(0)
	}()
	app.Main()
	return nil
}

func newStudio(sys *systems, db *store.DB, invalidate func()) *studio {
	a := &studio{sys: sys, reg: sys.first(), db: db, sideWidth: sideDefault}
	a.invalidate = func() { a.changed.Store(true); invalidate() }
	a.sess = a.mockSession(a.reg)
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
	a.updates = updatesUI{from: gitHub, bin: baseBin, version: version(), install: installation{kind: installSource}, restart: restartInto}
	a.loadUpdates()
	a.sinceSeen()
	var st appState
	if err := json.Unmarshal([]byte(os.Getenv(appStateEnv)), &st); err == nil {
		a.project, a.selKind, a.selName = st.Project, st.Kind, st.Name
		a.paged, a.page, a.systemsTab = st.Paged, st.Page, st.Systems
		a.opened = time.Now()
	}
	os.Unsetenv(appStateEnv)
	a.version, _ = db.Version()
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
			{Name: "lines", Type: Number, Default: 0, Doc: "at most this many lines, the last cut with an ellipsis; 0 for any"},
		},
		Layout: func(c *Ctx) layout.Dimensions {
			l := material.Label(th, unit.Sp(c.Number("size")), c.String("text"))
			l.MaxLines = int(c.Number("lines"))
			l.Color = textColor
			if c.Has("color") {
				l.Color = c.Color("color")
			}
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
	ui.Register("SideResize", Component{
		Doc:   "the sidebar's right edge, which a drag moves",
		Props: []Prop{{Name: "width", Type: Number, Doc: "the card's width it was laid out at, dp"}},
		Layout: func(c *Ctx) layout.Dimensions {
			gtx := c.Gtx
			for {
				ev, ok := gtx.Event(pointer.Filter{Target: &a.sideWidth, Kinds: pointer.Press | pointer.Drag | pointer.Release | pointer.Cancel})
				if !ok {
					break
				}
				e, ok := ev.(pointer.Event)
				if !ok {
					continue
				}
				// the handle moves with the edge: a position is taken from where
				// the handle was laid out, not from where the edge is now
				at := e.Position.X/pxPerDp(gtx) + float32(a.sideLaid)
				switch e.Kind {
				case pointer.Press:
					a.sideFrom, a.sideStart, a.sideDrag = at, a.sideWidth, true
				case pointer.Drag:
					if w := min(max(a.sideStart+int(math.Round(float64(at-a.sideFrom))), sideMin), sideMax); a.sideDrag && w != a.sideWidth {
						a.sideWidth = w
						a.regen()
						a.invalidate()
					}
				case pointer.Release, pointer.Cancel:
					a.sideDrag = false
				}
			}
			size := image.Pt(gtx.Dp(6), gtx.Constraints.Max.Y)
			defer clip.Rect{Max: size}.Push(gtx.Ops).Pop()
			pointer.CursorColResize.Add(gtx.Ops)
			event.Op(gtx.Ops, &a.sideWidth)
			a.sideLaid = int(c.Number("width"))
			return layout.Dimensions{Size: size}
		},
	})
	ui.Register("DragList", Component{
		Doc:      "its children one under the other, stretched; a drag moves a Drag row among them",
		Children: true,
		Props:    []Prop{{Name: "kind", Type: String}},
		Layout:   a.layoutDragList,
	})
	ui.Register("LayerScroll", Component{
		Doc:      "the selected screen's layers, width wide, scrolled sideways when the sidebar is narrower",
		Children: true,
		Props:    []Prop{{Name: "width", Type: Number, Doc: "dp"}},
		Layout:   layoutLayerScroll,
	})
	ui.Register("Drag", Component{
		Doc:      "a row of the DragList around it: an item a drag moves, or with none a group's head it drops into",
		Children: true,
		Props:    []Prop{{Name: "item", Type: String}, {Name: "group", Type: String}},
		Layout:   a.layoutDrag,
	})
	ui.Register("WindowKeys", Component{
		Doc: "the keys the whole window answers: Ctrl+K, Ctrl+/ and Esc",
		Layout: func(c *Ctx) layout.Dimensions {
			a.windowKeys(c.Gtx)
			return layout.Dimensions{}
		},
	})
	ui.Register("Veil", Component{
		Doc:    "the dialogs' backdrop: it dims the window and a click on it closes the dialog",
		Props:  []Prop{{Name: "color", Type: Color, Default: textColor}},
		Layout: a.layoutVeil,
	})
	ui.Register("Tried", Component{
		Doc:    "the journey's screen, live",
		Props:  []Prop{{Name: "left", Type: Number, Doc: "what the path takes of the window, dp"}},
		Layout: a.layoutTried,
	})
	ui.Register("Presented", Component{
		Doc:    "the screen being presented, live, in the middle of the window; the arrow keys go through the page",
		Layout: func(c *Ctx) layout.Dimensions { return a.layoutPresented(c.Gtx) },
	})
	ui.Register("SearchInput", Component{
		Doc: "the quick search's field: typing filters the results, the arrows pick, Enter goes, Esc closes",
		Layout: func(c *Ctx) layout.Dimensions {
			return a.layoutSearchInput(c, th)
		},
	})
	ui.Register("NameInput", Component{
		Doc: "the New project dialog's name: Enter creates",
		Layout: func(c *Ctx) layout.Dimensions {
			return a.layoutNameInput(c, th)
		},
	})
	ui.Register("Tip", Component{
		Doc:      "shows text and a shortcut in a tooltip beside its child while the pointer is over it",
		Children: true,
		Props: []Prop{{Name: "text", Type: String}, {Name: "key", Type: String},
			{Name: "side", Type: Enum, Enum: []string{"above", "below"}, Doc: "below for a child at the window's top, where there is no room above"}},
		Layout: func(c *Ctx) layout.Dimensions {
			return layoutTip(c, th)
		},
	})
	ui.Register("Popover", Component{
		Doc: "its first child, and the others floating dx beside it over everything while open, as a context menu; " +
			"a right click on the first child does menu (ctx:<kind>:<name>), a press outside the open one closes it",
		Children: true,
		Props: []Prop{
			{Name: "open", Type: Bool, Default: false},
			{Name: "dx", Type: Number, Default: 0, Doc: "dp from the first child's left edge to the menu's"},
			{Name: "menu", Type: String, Doc: "the action of a right click on the first child"},
		},
		Layout: a.layoutPopover,
	})
	ui.Register("Field", Component{
		Doc: "a one line text field holding text, focused with it all selected; Enter does submit with the text " +
			"appended, Esc or a click elsewhere does rename-cancel; key tells one field from the next",
		Props: []Prop{{Name: "text", Type: String}, {Name: "key", Type: String}, {Name: "submit", Type: String},
			{Name: "size", Type: Number, Default: 13, Doc: "sp"}},
		Layout: func(c *Ctx) layout.Dimensions {
			return layoutField(c, th)
		},
	})
	ui.Register("Surface", Component{
		Doc:      "its children, taking the pointer over them from what is under (the board's flashlight); their own buttons still get it",
		Children: true,
		Layout:   layoutSurface,
	})
	ui.Register("HoverBox", Component{
		Doc:      "its children on a rounded background while the pointer is over them",
		Children: true,
		Props:    []Prop{{Name: "color", Type: Color, Default: color.NRGBA{}}, {Name: "radius", Type: Number, Default: 0}},
		Layout:   layoutHoverBox,
	})
	ui.Register("Thumb", Component{
		Doc: "a screen's preview, the board's snapshot of it, as wide as there is room",
		Props: []Prop{
			{Name: "name", Type: String},
			{Name: "cover", Type: Bool, Default: false, Doc: "the screen's top in the covers' shape, whatever its own; with no name, the room one takes"},
		},
		Layout: func(c *Ctx) layout.Dimensions {
			return a.layoutThumb(c.Gtx, c.String("name"), c.Bool("cover"))
		},
	})
	ui.Register("Canvas", Component{Layout: func(c *Ctx) layout.Dimensions { return a.layoutCanvas(c.Gtx) }})
	return ui
}

// layoutThumb draws the screen's snapshot at the width given, a blank page
// while there is none yet.
func (a *studio) layoutThumb(gtx layout.Context, name string, cover bool) layout.Dimensions {
	w := gtx.Constraints.Max.X
	if cover && name == "" {
		return layout.Dimensions{Size: image.Pt(w, coverHeight(w))}
	}
	var sc *dsl.Screen
	if a.file != nil {
		for _, s := range a.file.Screens {
			if s.Name == name {
				sc = s
			}
		}
	}
	if sc == nil || sc.Width <= 0 {
		return layout.Dimensions{}
	}
	size := image.Pt(w, w*sc.Height/sc.Width)
	radius := 0
	if cover {
		size.Y, radius = coverHeight(w), gtx.Dp(coverRadius)
	}
	defer clip.UniformRRect(image.Rectangle{Max: size}, radius).Push(gtx.Ops).Pop()
	paint.Fill(gtx.Ops, color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0xff})
	if a.board.render == nil {
		return layout.Dimensions{Size: size}
	}
	px := pxPerDp(gtx)
	snap, ok := a.board.covering(sc, px)
	if !ok || !a.board.moving || a.overview() {
		snap = a.board.snapshotOf(sc, a.thumbKey(sc, px))
	}
	if snap.key.scale == 0 {
		return layout.Dimensions{Size: size}
	}
	k := float32(w) / float32(snap.img.Size().X)
	defer op.Affine(f32.AffineId().Scale(f32.Point{}, f32.Pt(k, k))).Push(gtx.Ops).Pop()
	snap.img.Add(gtx.Ops)
	paint.PaintOp{}.Add(gtx.Ops)
	return layout.Dimensions{Size: size}
}

// popoverState holds a Popover's event tags: the first child, for a right
// click, and the area around the open menu, for a click outside it.
type popoverState struct{ anchor, outside int }

func (a *studio) layoutPopover(c *Ctx) layout.Dimensions {
	gtx, st, kids := c.Gtx, State[popoverState](c, nil), c.Children()
	if len(kids) == 0 {
		return layout.Dimensions{}
	}
	// a press closes this menu before a right click opens one, this one again
	// or another row's; each closes only its own, whatever order the rows
	// are laid out in
	own := strings.TrimPrefix(c.String("menu"), "ctx:")
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: &st.outside, Kinds: pointer.Press})
		if !ok {
			break
		}
		if _, ok := ev.(pointer.Event); ok && a.menu == own {
			a.act("menu-close")
		}
	}
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: &st.anchor, Kinds: pointer.Press})
		if !ok {
			break
		}
		if e, ok := ev.(pointer.Event); ok && e.Buttons.Contain(pointer.ButtonSecondary) {
			a.act(c.String("menu"))
		}
	}
	dims := kids[0].Widget(gtx)
	area := clip.Rect{Max: dims.Size}.Push(gtx.Ops)
	// the first child's own handlers (its goto) still get the primary button
	pass := pointer.PassOp{}.Push(gtx.Ops)
	event.Op(gtx.Ops, &st.anchor)
	pass.Pop()
	area.Pop()
	if !c.Bool("open") || len(kids) < 2 {
		return dims
	}
	// deferred, the menu keeps the first child's place, scrolled or not, and
	// draws over everything, out of the sidebar's clip
	m := op.Record(gtx.Ops)
	const everywhere = 1 << 20
	// the press outside goes on to what is under it: a right click on another
	// row opens its menu, a click selects
	outside := clip.Rect{Min: image.Pt(-everywhere, -everywhere), Max: image.Pt(everywhere, everywhere)}.Push(gtx.Ops)
	pass = pointer.PassOp{}.Push(gtx.Ops)
	event.Op(gtx.Ops, &st.outside)
	pass.Pop()
	outside.Pop()
	mgtx := gtx
	mgtx.Constraints = layout.Constraints{Max: gtx.Constraints.Max.Add(image.Pt(gtx.Dp(400), gtx.Dp(400)))}
	menu := op.Record(gtx.Ops)
	for _, k := range kids[1:] {
		k.Widget(mgtx)
	}
	call := menu.Stop()
	off := op.Offset(image.Pt(gtx.Dp(c.Dp("dx")), 0)).Push(gtx.Ops)
	call.Add(gtx.Ops)
	off.Pop()
	op.Defer(gtx.Ops, m.Stop())
	return dims
}

type fieldState struct {
	ed      widget.Editor
	key     string
	focused bool
}

func layoutField(c *Ctx, th *material.Theme) layout.Dimensions {
	gtx, st := c.Gtx, State[fieldState](c, nil)
	if st.key != c.String("key") {
		text := c.String("text")
		st.key, st.focused = c.String("key"), false
		st.ed.SingleLine, st.ed.Submit = true, true
		st.ed.SetText(text)
		st.ed.SetCaret(utf8.RuneCountInString(text), 0)
		gtx.Execute(key.FocusCmd{Tag: &st.ed})
	}
	for {
		ev, ok := st.ed.Update(gtx)
		if !ok {
			break
		}
		if e, ok := ev.(widget.SubmitEvent); ok {
			c.sess.Goto(c.String("submit") + strings.TrimSpace(e.Text))
		}
	}
	for {
		ev, ok := gtx.Event(key.Filter{Focus: &st.ed, Name: key.NameEscape})
		if !ok {
			break
		}
		if e, ok := ev.(key.Event); ok && e.State == key.Press {
			c.sess.Goto("rename-cancel")
		}
	}
	// a click elsewhere takes the focus: the rename is dropped, as Esc does
	focused := gtx.Focused(&st.ed)
	if st.focused && !focused {
		c.sess.Goto("rename-cancel")
	}
	st.focused = focused
	e := material.Editor(th, &st.ed, "")
	e.TextSize, e.Color, e.SelectionColor = unit.Sp(c.Number("size")), textColor, noteSelect
	e.Font.Typeface = "sans-serif"
	return e.Layout(gtx)
}

// surfaceTag is a Surface's handler: it filters nothing, its area only stops
// the pointer from reaching what is under it.
type surfaceTag struct{}

func layoutSurface(c *Ctx) layout.Dimensions {
	gtx := c.Gtx
	m := op.Record(gtx.Ops)
	dims := stacked(c.Children())(gtx)
	call := m.Stop()
	// under the children, so their handlers sit above it and still get the pointer
	area := clip.Rect{Max: dims.Size}.Push(gtx.Ops)
	event.Op(gtx.Ops, State[surfaceTag](c, nil))
	area.Pop()
	call.Add(gtx.Ops)
	return dims
}

func layoutHoverBox(c *Ctx) layout.Dimensions {
	gtx := c.Gtx
	h := State[tipState](c, nil)
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: h, Kinds: pointer.Enter | pointer.Leave | pointer.Cancel})
		if !ok {
			break
		}
		if e, ok := ev.(pointer.Event); ok {
			h.hover = e.Kind == pointer.Enter
		}
	}
	m := op.Record(gtx.Ops)
	dims := stacked(c.Children())(gtx)
	call := m.Stop()
	if h.hover {
		paint.FillShape(gtx.Ops, c.Color("color"), clip.UniformRRect(image.Rectangle{Max: dims.Size}, gtx.Dp(c.Dp("radius"))).Op(gtx.Ops))
	}
	call.Add(gtx.Ops)
	area := clip.Rect{Max: dims.Size}.Push(gtx.Ops)
	pass := pointer.PassOp{}.Push(gtx.Ops)
	event.Op(gtx.Ops, h)
	pass.Pop()
	area.Pop()
	return dims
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
	b, _ := json.Marshal(appState{a.project, a.selKind, a.selName, a.paged, a.page, a.systemsTab})
	return string(b)
}

// act runs an action named by a goto target of the app's UI.
func (a *studio) act(action string) {
	if action == "" {
		return
	}
	verb, arg, _ := strings.Cut(action, ":")
	a.catchUp()
	a.status, a.copied = "", ""
	if slices.Contains([]string{"home", "open", "move", "drop", "dup", "del", "grp", "newgrp", "undo", "redo", "toast-undo"}, verb) {
		// the toast's Undo goes back past the model's changes only: once the
		// user changes something too, it would take theirs as well
		a.toast = nil
	}
	var err error
	switch verb {
	case "home":
		a.project, a.presenting, a.trial, a.lit, a.journeysOpen = "", "", trial{}, "", false
	case "toast-undo":
		err = a.undoToast()
	case "toast-go":
		// not a second click on the row: that would rename it
		a.lastSel = ""
		a.act(arg)
	case "page":
		a.enterPage(arg)
	case "seen-all":
		a.sawAll()
	case "tidy":
		err = a.tidy()
	case "page-all":
		a.leavePage()
	case "open":
		a.paged = false
		a.project, a.selKind, a.selName, a.presenting, a.trial, a.lit, a.journeysOpen = arg, "", "", "", trial{}, "", false
		a.opened = time.Now()
		a.board, a.snaps = board{fit: true}, nil
	case "tab":
		a.tab, a.menu = dsl.DeclKind(arg), ""
	case "view":
		a.grid = arg == "grid"
	case "layer":
		off, _ := strconv.Atoi(arg)
		ref := layerRef{dsl.Decl{Kind: dsl.ScreenDecl, Name: a.selName}.Label(), off}
		if a.layer == ref {
			ref = layerRef{}
		}
		a.layer = ref
	case "theme":
		err = a.pickTheme(arg)
	case "search":
		a.dialog, a.searchQuery, a.searchPick, a.menu = "search", "", 0, ""
		a.dialogOpened++
	case "shortcuts":
		a.dialog, a.menu = "shortcuts", ""
	case "dialog-close":
		if a.dialog == "agents" {
			a.closeAgents()
		}
		a.dialog = ""
	case "search-go":
		i, _ := strconv.Atoi(arg)
		a.searchGo(i)
	case "settings":
		a.settings, a.section, a.menu, a.dialog = true, "", "", ""
	case "settings-section":
		a.section = arg
		if arg == mcpSettings {
			clear(a.agents.failed)
			go a.checkAgents()
		}
	case "update-look", "update-start", "update-cancel", "update-close", "update-page", "update-auto":
		err = a.updateAct(strings.TrimPrefix(verb, "update-"))
	case "update-open":
		a.settings, a.section, a.menu, a.dialog = true, updateSettings, "", ""
	case "settings-close":
		a.settings = false
	case "folder":
		a.openFolder(arg, !a.openFolders[arg])
	case "fold":
		if a.folded == nil {
			a.folded = map[string]bool{}
		}
		a.folded[arg] = !a.folded[arg]
	case "menu":
		if a.menu == arg {
			a.menu = ""
		} else {
			a.menu = arg
		}
	case "menu-close":
		a.menu = ""
	case "rename":
		a.renaming, a.menu = arg, ""
	case "rename-cancel":
		a.renaming = ""
	case "title":
		// a double click on the project's name renames it
		if a.lastSel == "title" && time.Since(a.lastSelAt) < doubleClick {
			a.renaming, a.lastSel = "project:"+a.project, ""
			break
		}
		a.lastSel, a.lastSelAt = "title", time.Now()
	case "rename-to":
		ref, name, _ := strings.Cut(arg, groupSep)
		kind, old, _ := strings.Cut(ref, ":")
		a.renaming = ""
		if kind != "project" {
			err = a.renameItem(dsl.DeclKind(kind), old, name)
		} else if name != "" && name != old {
			if err = a.db.RenameProject(old, name); err == nil {
				a.project = name
			}
		}
	case "ctx":
		// a right click only opens the row's menu: the selection, the board
		// and the page stay as they are
		a.menu = arg
	case "grp":
		kind, rest, _ := strings.Cut(arg, ":")
		name, group, _ := strings.Cut(rest, groupSep)
		err = a.db.SetGroup(a.project, dsl.DeclKind(kind), name, group)
		a.menu = ""
	case "newgrp":
		kind, name, _ := strings.Cut(arg, ":")
		err = a.db.SetGroup(a.project, dsl.DeclKind(kind), name, a.newGroupName(dsl.DeclKind(kind)))
		a.menu = ""
	case "inspector":
		a.inspector = !a.inspector
	case "zoom-in", "zoom-out":
		f := float32(zoomStep)
		if verb == "zoom-out" {
			f = 1 / f
		}
		if a.board.zoom > 0 {
			a.board.zoomAt(a.board.middle(), f)
		}
	case "tool":
		a.board.tool = map[string]tool{"hand": toolHand, "note": toolNote}[arg]
	case "zoom-fit":
		a.board.fit = true
	case "undo":
		if err = a.db.Undo(a.project, a.opened); errors.Is(err, store.ErrNotFound) {
			err = nil
		}
	case "redo":
		if err = a.db.Redo(a.project, a.opened); errors.Is(err, store.ErrNotFound) {
			err = nil
		}
	case "new-project":
		a.menu = ""
		err = a.newProject()
	case "ask-project":
		a.askProject()
	case "pick-system":
		a.newSystem = arg
	case "home-tab":
		a.systemsTab, a.dialog = arg == "systems", ""
	case "rebuild-system":
		if err = rebuildInstalled(); err == nil {
			a.status = "Rebuilding " + arg + ": gockup restarts when it is done."
		}
	case "del-system":
		if a.confirmed(action) {
			if err = uninstall(arg); err == nil {
				a.status = "Removed " + arg + ": gockup restarts without it. Its projects stay."
			}
		}
	case "copy":
		a.clip, a.copied = arg, arg
	case "agent-pick":
		a.pickAgent(arg)
	case "agents-connect":
		a.connectPicked()
	case "agent-connect":
		a.connectAgent(arg)
	case "agent-off":
		a.disconnectAgent(arg)
	case "agent-dismiss":
		a.sawAgents(arg)
	case "agent-copy":
		err = a.copyAgentEntry(arg)
		a.copied = action
	case "del-project":
		if a.confirmed(action) {
			err = a.db.DeleteProject(arg)
		}
	case "sel":
		// a second click on a row soon after the first renames it, as Figma does
		if a.lastSel == arg && time.Since(a.lastSelAt) < doubleClick {
			a.renaming, a.lastSel = arg, ""
			break
		}
		a.lastSel, a.lastSelAt = arg, time.Now()
		a.picked = nil
		kind, name, _ := strings.Cut(arg, ":")
		if a.selKind != dsl.DeclKind(kind) || a.selName != name {
			a.menu = ""
		}
		a.selKind, a.selName, a.tab = dsl.DeclKind(kind), name, dsl.DeclKind(kind)
		// a screen's folder is its page: picking the screen opens it
		if i := findDecl(a.decls, a.selKind, name); a.selKind == dsl.ScreenDecl && i >= 0 && a.pages() != nil {
			if g := a.decls[i].Group; !a.paged || g != a.page {
				a.enterPage(g)
			}
		}
		a.board.focus = name
		a.sawItem(a.selKind, name)
	case "move":
		kind, rest, _ := strings.Cut(arg, ":")
		pos, name, _ := strings.Cut(rest, ":")
		to, _ := strconv.Atoi(pos)
		err = a.db.Move(a.project, dsl.DeclKind(kind), name, to)
	case "drop":
		err = a.dropAction(arg)
	case "export-png":
		a.menu = ""
		a.exportScreen(arg)
	case "export-page":
		a.menu = ""
		a.exportPage(arg)
	case "export-project":
		a.exportProjectTo(arg)
	case "import":
		a.importPicked()
	case "journeys":
		a.journeysOpen = !a.journeysOpen
	case "journeys-on":
		a.journeysOn(arg)
	case "light":
		a.lightJourney(arg)
	case "journey-new":
		err = a.newJourney()
	case "journey-rename":
		a.renaming = arg
	case "try":
		a.try(arg)
	case "try-back":
		a.trialBack()
	case "try-restart":
		a.restartTrial()
	case "try-path":
		a.pathHidden = !a.pathHidden
	case "try-exit":
		a.trialExit()
	case "present":
		if a.selKind == dsl.ScreenDecl {
			a.present(a.selName)
		}
	case "present-go":
		a.present(arg)
	case "present-prev":
		a.presentStep(-1)
	case "present-next":
		a.presentStep(1)
	case "present-exit":
		a.presentExit()
	case "align":
		err = a.align(arg)
	case "dup":
		kind, name, _ := strings.Cut(arg, ":")
		err = a.duplicate(dsl.DeclKind(kind), name)
		a.menu = ""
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

// newGroupName is the first "Group N" no item of kind uses.
func (a *studio) newGroupName(kind dsl.DeclKind) string {
	for i := 1; ; i++ {
		name := fmt.Sprintf("Group %d", i)
		if !slices.ContainsFunc(a.decls, func(d dsl.Decl) bool { return d.Kind == kind && d.Group == name }) {
			return name
		}
	}
}

// untitled names a project created without a name.
const untitled = "Untitled"

// untitledTries bounds the search for a free "Untitled N" name.
const untitledTries = 100

// drawnWith ends a project card's detail with its design system, when there is a choice of them.
func (a *studio) drawnWith(ds string) string {
	if len(a.sys.names) < 2 {
		return ""
	}
	if ds == "" {
		ds = a.sys.names[0]
	}
	return " · " + ds
}

// newProject creates the project the dialog asked for and opens it, named
// Untitled when it was given no name.
func (a *studio) newProject() error {
	ds, err := a.sys.resolve(a.newSystem)
	if err != nil {
		return err
	}
	if name := strings.TrimSpace(a.newName); name != "" {
		if err := a.db.CreateProject(name, ds); err != nil {
			return err
		}
		a.openNew(name)
		return nil
	}
	for i := 1; i <= untitledTries; i++ {
		name := untitled
		if i > 1 {
			name = fmt.Sprintf("%s %d", untitled, i)
		}
		err := a.db.CreateProject(name, ds)
		if err == nil {
			a.openNew(name)
			return nil
		}
		if !strings.Contains(err.Error(), "already exists") {
			return err
		}
	}
	return errors.New("no free Untitled name; rename some projects")
}

func (a *studio) openNew(name string) {
	a.project, a.selKind, a.selName = name, "", ""
	a.dialog, a.newName, a.newSystem = "", "", ""
}

func (a *studio) deleteItem(kind dsl.DeclKind, name string) error {
	if kind == dsl.ScreenDecl {
		return deleteScreen(a.reg, a.db, a.project, a.decls, a.assets, name, notesOn(a.decls, name))
	}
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
	for range time.Tick(pollInterval) {
		status := a.sys.first().src.Status()
		ahead := a.readAhead()
		a.mu.Lock()
		a.ahead = ahead
		redraw := status != a.srcStatus
		a.srcStatus = status
		if a.catchUp() {
			redraw = true
		}
		a.ahead = nil
		a.mu.Unlock()
		if redraw {
			a.invalidate()
		}
	}
}

// doubleClick is how close two clicks on a row are to rename it.
const doubleClick = 400 * time.Millisecond

// renameItem renames an item and everything pointing at it: gotos for a
// screen, calls for a fragment, Image srcs for an asset; refused when the
// project would stop being valid.
func (a *studio) renameItem(kind dsl.DeclKind, old, name string) error {
	if name == old || name == "" {
		return nil
	}
	assets := a.assets
	var next []dsl.Decl
	var err error
	switch kind {
	case dsl.ScreenDecl:
		next, err = dsl.RenameScreen(a.decls, old, name)
	case dsl.FragmentDecl:
		next, err = dsl.RenameFragment(a.decls, old, name)
	case dsl.JourneyDecl:
		next, err = dsl.RenameJourney(a.decls, old, name)
	case assetKind:
		next, err = dsl.RenameAsset(a.decls, old, name)
		assets = maps.Clone(a.assets)
		assets[name] = assets[old]
		delete(assets, old)
	default:
		return fmt.Errorf("cannot rename a %s", kind)
	}
	if err != nil {
		return err
	}
	if _, err := a.reg.checkDecls(next, assets); err != nil {
		return fmt.Errorf("not renamed: %w", err)
	}
	if err := a.db.Rename(a.project, kind, old, name, next); err != nil {
		return err
	}
	if a.selKind == kind && a.selName == old {
		a.selName = name
	}
	if kind == dsl.JourneyDecl && a.lit == old {
		a.lit = name
	}
	return nil
}

// toastFor is how long the toast stays after the model's last change.
const toastFor = 5 * time.Second

// refreshFromOutside is refresh after another process (the model, through
// the MCP server) wrote to the database: what it changed in the open project
// is marked and told by the toast. a.mu must be held.
func (a *studio) refreshFromOutside() {
	project, old, from, was := a.project, a.decls, a.lastChange, a.file
	if a.project != "" {
		a.loadProject()
	}
	a.regen()
	if project == "" || project != a.project {
		return
	}
	cs := declChanges(old, a.decls)
	if len(cs) == 0 {
		return
	}
	frags := map[string]bool{}
	var added, edited []string
	for _, c := range cs {
		if c.verb == "deleted" {
			continue
		}
		switch {
		case c.decl.Kind != dsl.ScreenDecl:
			frags[c.decl.Label()] = true
			continue
		case c.verb == "added":
			added = append(added, c.decl.Name)
		default:
			edited = append(edited, c.decl.Name)
		}
	}
	if a.file != nil {
		edited = append(edited, screensUsing(a.file, frags)...)
	}
	if a.selKind == dsl.ScreenDecl {
		a.board.modelChanged(time.Now(), added, edited)
		a.board.model.name = a.writer()
		a.measureEdits(was)
	}
	if len(a.toast) == 0 {
		a.toastFrom = from
	}
	a.toast = append(a.toast, cs...)
	a.toastShown++
	shown := a.toastShown
	time.AfterFunc(toastFor, func() {
		a.mu.Lock()
		if a.toastShown == shown {
			a.toast = nil
			a.regen()
		}
		a.mu.Unlock()
		a.invalidate()
	})
	a.regen()
}

// measureEdits finds where the changes of the board's new edits are, was the
// project before them, for the model's pointer to go there. It lays the
// screens out, so it does not hold the window for it.
func (a *studio) measureEdits(was *dsl.File) {
	if a.file == nil || was == nil || a.snaps == nil {
		return
	}
	b, snaps, px, invalidate := &a.board, a.snaps, a.board.px, a.invalidate
	if px == 0 {
		return // nothing drawn yet
	}
	type asked struct {
		sc    *dsl.Screen
		e     *edit
		nodes []*dsl.Node
	}
	var asks []asked
	for _, sc := range a.boardScreens() {
		e := b.edits[sc.Name]
		if e == nil || e.found.Load() != nil {
			continue
		}
		var nodes []*dsl.Node
		if old := was.Screen(sc.Name); old != nil {
			nodes = changedNodes(old.Root, sc.Root)
		} else {
			nodes = partsOf(sc.Root)
		}
		if asks = append(asks, asked{sc, e, nodes}); len(asks) == maxQueue {
			break
		}
	}
	go func() {
		for _, q := range asks {
			areas := fewer(snaps.nodeAreas(q.sc, q.nodes, px))
			q.e.found.Store(&found{areas, px})
			invalidate()
		}
	}()
}

// enterPage shows only the group's screens on the board, framed, with one of
// them selected.
func (a *studio) enterPage(group string) {
	a.paged, a.page, a.board.fit = true, group, true
	in := func(d dsl.Decl) bool { return d.Kind == dsl.ScreenDecl && d.Group == group }
	if i := findDecl(a.decls, a.selKind, a.selName); i >= 0 && in(a.decls[i]) {
		return
	}
	if i := slices.IndexFunc(a.decls, in); i >= 0 {
		a.selKind, a.selName, a.tab = dsl.ScreenDecl, a.decls[i].Name, dsl.ScreenDecl
	}
}

// tidy lays the board's screens out again as the user's journey (flowPlaces),
// one change for Undo, as Figma's tidy up: the open page's from where its
// frames start, every screen from the board's origin.
func (a *studio) tidy() error {
	screens := a.boardScreens()
	if len(screens) == 0 {
		return nil
	}
	var origin f32.Point
	if a.paged {
		origin = f32.Pt(math.MaxFloat32, math.MaxFloat32)
		for _, p := range boardPlaces(screens, a.places) {
			origin = f32.Pt(min(origin.X, p.X), min(origin.Y, p.Y))
		}
	}
	places := map[string][2]float32{}
	for name, p := range flowPlaces(screens) {
		p = p.Add(origin)
		places[name] = [2]float32{p.X, p.Y}
	}
	a.board.fit = true
	return a.db.Arrange(a.project, places)
}

// boardScreens are the screens the board shows: the page's, or every one.
func (a *studio) boardScreens() []*dsl.Screen {
	if a.file == nil {
		return nil
	}
	if !a.paged {
		return a.file.Screens
	}
	// every frame asks: one look through the declarations, not one a screen
	onPage := map[string]bool{}
	for _, d := range a.decls {
		if d.Kind == dsl.ScreenDecl && d.Group == a.page {
			onPage[d.Name] = true
		}
	}
	var out []*dsl.Screen
	for _, sc := range a.file.Screens {
		if onPage[sc.Name] {
			out = append(out, sc)
		}
	}
	return out
}

// boardNotes are the notes on the board: the ones pinned to its screens, and
// the free ones, which are on no page and so show on all of them.
func (a *studio) boardNotes(screens []*dsl.Screen) []*dsl.Note {
	if a.file == nil {
		return nil
	}
	var out []*dsl.Note
	for _, n := range a.file.Notes {
		if n.On == "" || slices.ContainsFunc(screens, func(sc *dsl.Screen) bool { return sc.Name == n.On }) {
			out = append(out, n)
		}
	}
	return out
}

// undoToast takes back the toast's whole batch: every change since toastFrom.
func (a *studio) undoToast() error {
	for range historyLimitGuard {
		last, err := a.db.LastChange(a.project)
		if err != nil || last <= a.toastFrom {
			return err
		}
		if err := a.db.Undo(a.project, a.opened); err != nil {
			return err
		}
	}
	return nil
}

// historyLimitGuard bounds undoToast's loop should the history misbehave;
// the store keeps 100 changes a project.
const historyLimitGuard = 100

// refresh rereads the database and regenerates the app's UI; a.mu must be held.
func (a *studio) refresh() {
	if a.project != "" {
		project, before := a.seen.project, a.seen.now
		a.loadProject()
		if a.project != "" && a.project == project {
			a.sawOwnChanges(before)
		}
	}
	a.regen()
}

// regen redraws the app's UI from the state already loaded; a.mu must be held.
func (a *studio) regen() {
	var src string
	switch {
	case a.settings:
		src = a.settingsScreen()
	case a.trial.on():
		src = a.trialScreen()
	case a.presenting != "":
		src = a.presentScreen()
	case a.project != "":
		src = a.projectScreen()
	case a.systemsTab:
		src = a.systemsScreen()
	default:
		src = a.homeScreen()
	}
	src = a.overPage(src)
	src = appLibrary + "\n" + src
	if a.light {
		src = lightSource(src)
	}
	f, err := dsl.Parse(src)
	if err != nil {
		// the generated UI is ours: a parse error here is a bug in this file
		panic(fmt.Sprintf("gockup app UI: %v\n%s", err, src))
	}
	a.view = f.Screens[0]
}

func (a *studio) homeScreen() string {
	var b strings.Builder
	b.WriteString(`screen "home" { Page {` + "\n")
	a.homeHead(&b)
	a.updateNotice(&b)
	a.agentNotices(&b)
	ps, err := a.db.Projects()
	if err != nil {
		fmt.Fprintf(&b, "Notice text=%q color=%q textColor=%q\n", err.Error(), "#2e131b", errColor)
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
			updated, updatedColor, dot := "Updated "+p.Updated.Local().Format("2006-01-02 15:04"), mutedColor, "#00000000"
			if n, err := a.unseenScreens(p.Name); err != nil {
				updated, updatedColor = err.Error(), errColor
			} else if n > 0 {
				updated, updatedColor, dot = plural(n, "screen")+" changed by the model", okColor, okColor
			}
			fmt.Fprintf(&b, "ProjectCard weight=1 name=%q detail=%q updated=%q updatedColor=%q dot=%q color=%q tint=%q open=%q export=%q delete=%q deleteText=%q\n",
				p.Name, fmt.Sprintf("%d screens · %d components%s", p.Screens, p.Fragments, a.drawnWith(p.DesignSystem)),
				updated, updatedColor, dot, col, col+"26", "open:"+p.Name, "export-project:"+p.Name, del, delText)
		}
		b.WriteString("}\n")
	}
	b.WriteString("} }\n")
	return b.String()
}

// mockSession draws the mockups with reg; a.mu is held when its gotos run,
// while a frame is laid out.
func (a *studio) mockSession(reg *Registry) *Session {
	sess := NewSession(reg)
	sess.Goto = func(screen string) {
		if a.presenting != "" {
			a.act("present-go:" + screen)
			return
		}
		a.act("sel:screen:" + screen)
	}
	return sess
}

// useDesignSystem draws with the open project's design system.
func (a *studio) useDesignSystem() error {
	ds, err := a.db.DesignSystem(a.project)
	if err != nil {
		return err
	}
	reg, err := a.sys.get(ds)
	if err != nil {
		return err
	}
	if reg != a.reg {
		a.reg = reg
		a.sess = a.mockSession(reg)
	}
	return nil
}

// loadProject reads the open project, closing it when it is gone.
func (a *studio) loadProject() {
	decls, err := a.db.Decls(a.project)
	if errors.Is(err, store.ErrNotFound) {
		a.project, a.trial = "", trial{}
		return
	}
	a.decls, a.loadErr = decls, err
	if a.loadErr == nil {
		a.loadSeen()
		a.loadErr = a.useDesignSystem()
	}
	a.lastChange, _ = a.db.LastChange(a.project)
	a.file, a.probs, a.canvas = nil, nil, nil
	if a.loadErr == nil {
		a.assets, a.loadErr = a.db.Assets(a.project)
	}
	if a.loadErr == nil {
		a.places, a.loadErr = a.db.Places(a.project)
	}
	if a.loadErr == nil {
		a.edited, a.loadErr = a.db.ScreensEdited(a.project)
	}
	a.board.invalidate = a.invalidate
	reg, assets := a.reg, a.assets
	if a.snaps == nil || a.snaps.reg != reg {
		a.snaps = NewSession(reg)
		a.snaps.layoutMu = &a.mu
	}
	snaps := a.snaps
	snaps.SetAssets(assets)
	a.board.measure = func(sc *dsl.Screen, px float32) []image.Rectangle {
		sess := NewSession(reg)
		sess.SetAssets(assets)
		return sess.gotoAreas(sc, px)
	}
	a.board.render = func(sc *dsl.Screen, px, scale float32) (*image.RGBA, error) {
		return snaps.renderLaidOutAt(sc, px, scale)
	}
	if a.loadErr == nil {
		a.sess.SetAssets(a.assets)
		r := a.ahead
		if !r.of(reg, decls, assets) {
			r = read(reg, decls, assets)
		}
		a.file, a.probs, a.loadErr = r.file, r.probs, r.err
		if a.file != nil {
			a.board.loaded(r.contents)
		}
	}
	if _, isAsset := a.assets[a.selName]; !(a.selKind == assetKind && isAsset) && findDecl(decls, a.selKind, a.selName) < 0 {
		a.selKind, a.selName = "", ""
		if a.pages() != nil {
			// a page selects its first screen; the overview, none
			if i := slices.IndexFunc(decls, func(d dsl.Decl) bool { return d.Kind == dsl.ScreenDecl && d.Group == a.page }); a.paged && i >= 0 {
				a.selKind, a.selName = dsl.ScreenDecl, decls[i].Name
			}
		} else if len(decls) > 0 {
			// screens come last: prefer the first of them
			first := decls[0]
			for _, d := range decls {
				if d.Kind == dsl.ScreenDecl {
					first = d
					break
				}
			}
			if first.Kind != dsl.NoteDecl && first.Kind != dsl.JourneyDecl && first.Kind != dsl.MotionDecl {
				a.selKind, a.selName = first.Kind, first.Name
			}
		}
	}
	if a.paged && !slices.ContainsFunc(decls, func(d dsl.Decl) bool { return d.Kind == dsl.ScreenDecl && d.Group == a.page }) {
		// the page's last screen went to another group or away; a component
		// being looked at stays
		if a.selKind == dsl.ScreenDecl {
			a.leavePage()
		} else {
			a.paged, a.board.fit = false, true
		}
	}
	if i := findDecl(decls, a.selKind, a.selName); i >= 0 && a.selKind == dsl.ScreenDecl && !a.paged && a.pages() != nil {
		// a copy made from the overview, or the project's first group
		a.enterPage(decls[i].Group)
	}
	a.canvas = a.canvasScreen()
	a.loadJourneys()
	a.keepTrying()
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

// openFolder opens or closes the folder named key.
func (a *studio) openFolder(key string, open bool) {
	if a.openFolders == nil {
		a.openFolders = map[string]bool{}
	}
	a.openFolders[key] = open
}

// showSelection opens the folder of an item newly selected, wherever it was
// selected from: the sidebar, the board or the project's opening.
func (a *studio) showSelection() {
	sel := string(a.selKind) + ":" + a.selName
	if sel == a.shownSel {
		return
	}
	a.shownSel = sel
	if i := findDecl(a.decls, a.selKind, a.selName); i >= 0 {
		a.openFolder(string(a.selKind)+groupSep+a.decls[i].Group, true)
	}
}

func (a *studio) projectScreen() string {
	a.showSelection()
	broken := map[string]string{} // declaration label → dot color
	for _, p := range a.probs {
		if !p.Warning {
			broken[p.File] = errColor
		} else if broken[p.File] == "" {
			broken[p.File] = warnColor
		}
	}
	// the board runs under everything; the sidebar, the top bar's two pills,
	// the inspector and the board's tools float over it
	var b strings.Builder
	b.WriteString(`screen "project" { Overlay align=sw {` + "\nOverlay align=se {\nOverlay align=ne {\nOverlay align=nw {\nCanvas\n")
	if a.overview() {
		a.overviewCards(&b, time.Now())
	}
	fmt.Fprintf(&b, "ProjectSidebar width=%d {\nSidebarTree weight=1 {\nBackLink\n", a.sideWidth)
	if ref := "project:" + a.project; a.renaming == ref {
		fmt.Fprintf(&b, "Inset top=6 { RenameTitle name=%q key=%q submit=%q }\n", a.project, ref, "rename-to:"+ref+groupSep)
	} else {
		fmt.Fprintf(&b, "Inset top=10 left=6 { Text text=%q size=20 bold=true goto=\"title\" }\n", a.project)
	}
	b.WriteString("SearchField\n")
	a.sidebarTree(&b, broken)
	b.WriteString("}\n")
	if a.journeysOpen {
		a.journeysSection(&b)
	}
	b.WriteString("}\n")
	fmt.Fprintf(&b, "Inset left=%d top=10 { Flex axis=vertical spacing=8 {\nPill { Inset top=6 bottom=6 { Flex axis=horizontal align=center spacing=8 {\n", a.sidebarSpan())
	fmt.Fprintf(&b, "Crumb text=\"Projects\" open=\"home\"\nCrumb text=\"/\" color=%q\nCrumb text=%q open=\"page-all\"\n", mutedColor, a.project)
	if a.paged {
		fmt.Fprintf(&b, "Crumb text=\"/\" color=%q\nCrumb text=%q color=\"#dccfc7\"\n", mutedColor, groupTitle(a.page))
	}
	if a.overview() {
		fmt.Fprintf(&b, "Crumb text=\"/\" color=%q\nCrumb text=%q color=\"#fbf3ee\" bold=true\n", mutedColor, overviewTitle)
	}
	if a.selName != "" {
		last := a.selName
		if len(a.picked) > 1 {
			last = plural(len(a.picked), "screen")
		}
		fmt.Fprintf(&b, "Crumb text=\"/\" color=%q\nCrumb text=%q color=\"#fbf3ee\" bold=true\n", mutedColor, last)
	}
	b.WriteString("} } }\n")
	a.notices(&b)
	b.WriteString("} }\n}\n")
	b.WriteString("Inset top=10 right=10 { Flex axis=vertical spacing=10 align=end {\nPill top=6 bottom=6 left=6 right=8 { Flex axis=horizontal align=center spacing=8 {\n")
	if a.journeysOpen {
		fmt.Fprintf(&b, "JourneysButton color=%q bg=%q\n", pickedText, pickedFill)
	} else {
		b.WriteString("JourneysButton\n")
	}
	if a.selKind == dsl.ScreenDecl {
		b.WriteString("PresentButton\n")
	}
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
		fmt.Fprintf(&b, "InspectorToggle color=%q bg=%q\n", pickedText, pickedFill)
	} else {
		b.WriteString("InspectorToggle\n")
	}
	b.WriteString("} }\n")
	if a.inspector {
		a.inspectorPanel(&b)
	}
	b.WriteString("} }\n}\n")
	if a.selKind == dsl.ScreenDecl {
		on, onBg, off, offBg := pickedText, pickedFill, "#9c8d84", "#00000000"
		pill := func(name string, open bool) string {
			col, bg := off, offBg
			if open {
				col, bg = on, onBg
			}
			return fmt.Sprintf("%s=%q %sBg=%q", name, col, name, bg)
		}
		hand := a.board.hand()
		note := !hand && a.board.tool == toolNote
		tools := pill("move", !hand && !note) + " " + pill("hand", hand) + " " + pill("note", note)
		b.WriteString("Inset all=10 { Flex axis=horizontal align=center spacing=8 {\n")
		a.alignBar(&b)
		fmt.Fprintf(&b, "ToolBar %s\nZoomBar zoom=%q\n} }\n", tools, fmt.Sprintf("%d%%", int(math.Round(float64(a.board.zoom*100)))))
	}
	b.WriteString("}\n")
	if w, ok := a.ways[a.lit]; ok && a.selKind == dsl.ScreenDecl {
		fmt.Fprintf(&b, "Inset left=%d bottom=10 { JourneyBar name=%q text=%q try=%q close=%q }\n",
			a.sidebarSpan(), a.lit, plural(len(w.steps), "screen"), "try:"+a.lit, "light:"+a.lit)
	}
	if len(a.toast) > 0 {
		first, more := a.toast[0], ""
		if n := len(a.toast) - 1; n > 0 {
			more = fmt.Sprintf(" and %d more", n)
		}
		fmt.Fprintf(&b, "Inset left=%d bottom=64 { Flex axis=horizontal {\nSpacer weight=1\nToastPill text=%q name=%q more=%q open=%q { Image src=\"edit.svg\" width=14 color=\"#ff5f3d\" }\nSpacer weight=1\n} }\n",
			a.sidebarSpan(), "The model "+first.verb, first.decl.Name, more, a.toastOpen())
	}
	b.WriteString("} }\n")
	return b.String()
}

// inspectorPanel writes the inspector: problems, then the selected item's source.
func (a *studio) inspectorPanel(b *strings.Builder) {
	b.WriteString("Panel title=\"INSPECTOR\" {\n")
	if a.loadErr != nil {
		fmt.Fprintf(b, "Notice text=%q color=%q textColor=%q\n", a.loadErr.Error(), "#2e131b", errColor)
	}
	for _, p := range a.probs {
		col := errColor
		if p.Warning {
			col = warnColor
		}
		fmt.Fprintf(b, "Notice text=%q color=%q textColor=%q\n", p.String(), "#231d1a", col)
	}
	if a.selKind == dsl.FragmentDecl {
		a.usagesSection(b)
	}
	if i := findDecl(a.decls, a.selKind, a.selName); i >= 0 {
		fmt.Fprintf(b, "Text text=\"SOURCE\" size=12 bold=true color=%q\n", mutedColor)
		fmt.Fprintf(b, "Text text=%q size=12 mono=true color=\"#dccfc7\"\n", a.decls[i].Text)
	} else if a.selKind == assetKind {
		fmt.Fprintf(b, "Text text=%q size=13 color=%q\n", fmt.Sprintf("%s · %d bytes · Image src=%q", a.selName, len(a.assets[a.selName]), a.selName), mutedColor)
	}
	b.WriteString("}\n")
}

// kindIcon is the icon of a kind's rows and its color: screens blue,
// components apricot, images green.
var kindIcon = map[dsl.DeclKind][2]string{
	dsl.ScreenDecl:   {"screen.svg", "#4db5ff"},
	dsl.FragmentDecl: {"component.svg", componentColor},
	assetKind:        {"image.svg", okColor},
}

// groupSep joins the parts of an action that may hold any character, as
// names do; it cannot appear in a name typed in the DSL.
const groupSep = "\x1f"

// pagesTab reports whether the sidebar shows the screens; the other tab,
// Assets, shows the components and the images.
func (a *studio) pagesTab() bool { return a.tab == "" || a.tab == dsl.ScreenDecl }

// sidebarTree writes the tabs, Pages and Assets, and the open one's sections.
func (a *studio) sidebarTree(b *strings.Builder, broken map[string]string) {
	tab := func(text string, kind dsl.DeclKind, open bool) {
		if open {
			fmt.Fprintf(b, "SideTab text=%q color=\"#fbf3ee\" line=\"#ff5f3d\" open=%q\n", text, "tab:"+string(kind))
		} else {
			fmt.Fprintf(b, "SideTab text=%q open=%q\n", text, "tab:"+string(kind))
		}
	}
	b.WriteString("Inset top=16 left=4 right=4 { Flex axis=horizontal align=end spacing=14 {\n")
	tab("Pages", dsl.ScreenDecl, a.pagesTab())
	tab("Assets", assetKind, !a.pagesTab())
	if a.pagesTab() {
		on, off := "#fbf3ee", "#80726a"
		if a.grid {
			on, off = off, on
		}
		fmt.Fprintf(b, "Spacer weight=1\nViewSwitch list=%q grid=%q\n", on, off)
	}
	b.WriteString("} }\nHLine\n")
	if a.pagesTab() {
		a.kindTree(b, dsl.ScreenDecl, 4, broken)
		return
	}
	a.kindSection(b, "COMPONENTS", dsl.FragmentDecl, broken)
	a.kindSection(b, "IMAGES", assetKind, broken)
}

// kindSection writes a section of the Assets tab, folded with the key kind.
func (a *studio) kindSection(b *strings.Builder, title string, kind dsl.DeclKind, broken map[string]string) {
	key := string(kind)
	fmt.Fprintf(b, "Section title=%q chevron=%q open=%q\n", fmt.Sprintf("%s · %d", title, len(a.tabItems(kind))), chevron(a.folded[key]), "fold:"+key)
	if !a.folded[key] {
		a.kindTree(b, kind, 16, broken)
	}
}

func chevron(folded bool) string {
	if folded {
		return "chevron-right.svg"
	}
	return "down.svg"
}

// kindTree writes a kind's items: its groups as sections that fold, then
// the items in none.
func (a *studio) kindTree(b *strings.Builder, kind dsl.DeclKind, indent int, broken map[string]string) {
	items := a.tabItems(kind)
	if len(items) == 0 {
		fmt.Fprintf(b, "Inset left=%d top=8 bottom=4 { Text text=%q size=13 color=%q }\n", indent+8, "none yet", mutedColor)
		return
	}
	if kind != assetKind {
		fmt.Fprintf(b, "DragList kind=%q {\n", kind)
		defer b.WriteString("}\n")
	}
	var groups []string
	for _, it := range items {
		if it.Group != "" && !slices.Contains(groups, it.Group) {
			groups = append(groups, it.Group)
		}
	}
	rows := func(group string, indent int) {
		var siblings []string
		for _, it := range items {
			if it.Group == group {
				siblings = append(siblings, it.Name)
			}
		}
		if a.grid && kind == dsl.ScreenDecl {
			a.cells(b, siblings)
			return
		}
		for i, name := range siblings {
			a.treeRow(b, kind, items, groups, siblings, i, name, indent, broken)
			if kind == dsl.ScreenDecl && kind == a.selKind && name == a.selName {
				a.layerTree(b, name, indent+8)
			}
		}
	}
	if len(groups) == 0 {
		rows("", indent+8)
		return
	}
	if kind == dsl.ScreenDecl {
		a.pageHeads(b, items, rows)
		return
	}
	section := func(group, title string) {
		if !slices.ContainsFunc(items, func(d dsl.Decl) bool { return d.Group == group }) {
			return
		}
		key := string(kind) + groupSep + group
		fmt.Fprintf(b, "Drag group=%q { Section title=%q chevron=%q open=%q indent=%d }\n", group, strings.ToUpper(title), chevron(!a.openFolders[key]), "folder:"+key, indent)
		if a.openFolders[key] {
			rows(group, indent+8)
		}
	}
	for _, g := range groups {
		section(g, g)
	}
	section("", "Ungrouped")
}

// pageHeads writes the Pages tab's groups as pages: the overview, then each
// group, whose name enters it and whose chevron folds its rows.
func (a *studio) pageHeads(b *strings.Builder, items []dsl.Decl, rows func(group string, indent int)) {
	head := func(name, count, dot, icon, chevron, chevronColor, fold, open string, on, menuOpen bool) {
		bg, col := "#00000000", "#9c8d84"
		switch {
		case on:
			bg, col = pickedFill, pickedText
		case menuOpen:
			// as a row its menu is open on
			bg = "#302824"
		}
		fmt.Fprintf(b, "GroupHead name=%q count=%q bg=%q color=%q icon=%q chevron=%q chevronColor=%q fold=%q open=%q dot=%q\n",
			name, count, bg, col, icon, chevron, chevronColor, fold, open, dot)
	}
	head(overviewTitle, strconv.Itoa(len(items)), "#00000000", "grid.svg", "down.svg", "#00000000", "", "page-all", a.overview(), false)
	_, changed := a.changedPages()
	for _, g := range a.pages() {
		n, dot := 0, "#00000000"
		if changed[g] > 0 {
			dot = okColor
		}
		for _, it := range items {
			if it.Group == g {
				n++
			}
		}
		key := string(dsl.ScreenDecl) + groupSep + g
		menu := "pagemenu:" + g
		fmt.Fprintf(b, "Drag group=%q {\nPopover open=%t dx=%d menu=%q {\n", g, a.menu == menu, a.menuBeside(), "ctx:"+menu)
		head(groupTitle(g), strconv.Itoa(n), dot, "folder.svg", chevron(!a.openFolders[key]), "#80726a", "folder:"+key, "page:"+g, a.paged && a.page == g, a.menu == menu)
		if a.menu == menu {
			fmt.Fprintf(b, "ContextMenu {\nMenuItem text=\"Export page as PNGs\" icon=\"export.svg\" open=%q\n}\n", "export-page:"+g)
		}
		b.WriteString("}\n}\n")
		if a.openFolders[key] {
			rows(g, 30)
		}
	}
}

// groupTitle is how a group is named in the UI; "" is the items in none.
func groupTitle(group string) string {
	if group == "" {
		return "Ungrouped"
	}
	return group
}

// cells writes screens as a grid of previews, two a row.
func (a *studio) cells(b *strings.Builder, names []string) {
	for i := 0; i < len(names); i += 2 {
		b.WriteString("Inset top=4 bottom=8 left=4 right=4 { Flex axis=horizontal spacing=10 {\n")
		for _, name := range names[i:min(i+2, len(names))] {
			if a.selKind == dsl.ScreenDecl && name == a.selName {
				fmt.Fprintf(b, "Cell name=%q open=%q border=\"#ff5f3d\" color=\"#fbf3ee\"\n", name, "sel:screen:"+name)
			} else {
				fmt.Fprintf(b, "Cell name=%q open=%q\n", name, "sel:screen:"+name)
			}
		}
		if i+1 == len(names) {
			b.WriteString("Spacer weight=1\n")
		}
		b.WriteString("} }\n")
	}
}

// tabItems lists a kind's items, in order; assets have no group.
func (a *studio) tabItems(kind dsl.DeclKind) []dsl.Decl {
	if kind == assetKind {
		var out []dsl.Decl
		for _, name := range slices.Sorted(maps.Keys(a.assets)) {
			out = append(out, dsl.Decl{Kind: assetKind, Name: name})
		}
		return out
	}
	var out []dsl.Decl
	for _, d := range a.decls {
		if d.Kind == kind {
			out = append(out, d)
		}
	}
	return out
}

func (a *studio) treeRow(b *strings.Builder, kind dsl.DeclKind, items []dsl.Decl, groups, siblings []string, i int, name string, indent int, broken map[string]string) {
	ref := string(kind) + ":" + name
	icon, iconColor := kindIcon[kind][0], kindIcon[kind][1]
	if c, ok := broken[dsl.Decl{Kind: kind, Name: name}.Label()]; ok {
		iconColor = c
	}
	selected := kind == a.selKind && name == a.selName
	dot := "#00000000"
	if a.marked[dsl.Decl{Kind: kind, Name: name}.Label()] {
		dot = okColor
	}
	if a.renaming == ref {
		fmt.Fprintf(b, "RenameRow name=%q icon=%q iconColor=%q indent=%d key=%q submit=%q\n", name, icon, iconColor, indent, ref, "rename-to:"+ref+groupSep)
		return
	}
	open := a.menu == ref
	if kind != assetKind {
		fmt.Fprintf(b, "Drag item=%q group=%q {\n", name, items[slices.IndexFunc(items, func(d dsl.Decl) bool { return d.Name == name })].Group)
		defer b.WriteString("}\n")
	}
	fmt.Fprintf(b, "Popover open=%t dx=%d menu=%q {\n", open, a.menuBeside(), "ctx:"+ref)
	defer b.WriteString("}\n")
	index := func(n string) int { return slices.IndexFunc(items, func(d dsl.Decl) bool { return d.Name == n }) }
	switch {
	case selected:
		bg := pickedFill
		if a.paged && kind == dsl.ScreenDecl {
			bg = pickedFaint // lighter than the open page's head right above it
		}
		chev, chevColor, fold := "down.svg", "#00000000", ""
		if kind == dsl.ScreenDecl {
			key := screenFold(dsl.Decl{Kind: kind, Name: name}.Label())
			chev, chevColor, fold = chevron(a.folded[key]), mutedColor, "fold:"+key
		}
		fmt.Fprintf(b, "Row name=%q icon=%q iconColor=%q dot=%q bg=%q color=%q indent=%d open=%q more=%q moreColor=%q chevron=%q chevronColor=%q chevronAt=%d fold=%q\n",
			name, icon, iconColor, dot, bg, pickedText, indent, "sel:"+ref, "menu:"+ref, "#9c8d84", chev, chevColor, max(0, indent-chevronGutter), fold)
	case kind == dsl.ScreenDecl && slices.Contains(a.picked, name):
		// picked with the selected one: filled, its menu and layers the selected one's
		fmt.Fprintf(b, "Row name=%q icon=%q iconColor=%q dot=%q bg=%q color=%q indent=%d open=%q\n", name, icon, iconColor, dot, pickedFill, pickedText, indent, "sel:"+ref)
	case open:
		// the row a right click opened the menu of, not selected
		fmt.Fprintf(b, "Row name=%q icon=%q iconColor=%q dot=%q bg=\"#302824\" indent=%d open=%q\n", name, icon, iconColor, dot, indent, "sel:"+ref)
	default:
		fmt.Fprintf(b, "Row name=%q icon=%q iconColor=%q dot=%q indent=%d open=%q\n", name, icon, iconColor, dot, indent, "sel:"+ref)
	}
	if !open {
		return
	}
	b.WriteString("ContextMenu {\n")
	fmt.Fprintf(b, "MenuItem text=\"Rename\" icon=\"edit.svg\" open=%q\n", "rename:"+ref)
	if kind != assetKind {
		fmt.Fprintf(b, "MenuItem text=\"Duplicate\" icon=\"copy.svg\" key=\"Ctrl+D\" open=%q\n", "dup:"+ref)
		if kind == dsl.ScreenDecl {
			fmt.Fprintf(b, "MenuItem text=\"Export PNG\" icon=\"export.svg\" key=\"Ctrl+Shift+E\" open=%q\n", "export-png:"+name)
		}
		current := items[index(name)].Group
		for _, g := range groups {
			if g != current {
				fmt.Fprintf(b, "MenuItem text=%q open=%q\n", "Move to "+g, "grp:"+string(kind)+":"+name+groupSep+g)
			}
		}
		fmt.Fprintf(b, "MenuItem text=\"New group\" icon=\"plus.svg\" open=%q\n", "newgrp:"+ref)
		if current != "" {
			fmt.Fprintf(b, "MenuItem text=\"Remove from group\" open=%q\n", "grp:"+string(kind)+":"+name+groupSep)
		}
		b.WriteString("MenuDivider\n")
	}
	delText := "Delete"
	if a.confirm == "del:"+ref {
		delText = "Click again to delete"
	}
	fmt.Fprintf(b, "MenuItem text=%q icon=\"trash.svg\" color=%q open=%q\n", delText, errColor, "del:"+ref)
	b.WriteString("}\n")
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
	a.board.writing = a.writing(gtx)
	// no Focus, like the board's tool keys: they work wherever the focus is, but
	// for the ones a text field answers itself
	keys := []event.Filter{
		key.Filter{Name: "T", Required: key.ModShortcut | key.ModAlt},
		key.Filter{Name: "D", Required: key.ModShortcut},
		key.Filter{Name: "E", Required: key.ModShortcut | key.ModShift},
	}
	if !a.board.writing {
		keys = append(keys,
			key.Filter{Name: "Z", Required: key.ModShortcut, Optional: key.ModShift},
			key.Filter{Name: "A", Required: key.ModShortcut},
			key.Filter{Name: "P", Optional: key.ModShift},
			key.Filter{Name: "J", Optional: key.ModShift},
		)
	}
	for {
		ev, ok := gtx.Event(keys...)
		if !ok {
			break
		}
		e, ok := ev.(key.Event)
		switch {
		case !ok || e.State != key.Press:
		case e.Name == "T":
			if a.selKind == dsl.ScreenDecl {
				a.act("tidy")
			}
		case e.Name == "P":
			a.act("present")
		case e.Name == "J":
			a.act("journeys")
		case e.Name == "A":
			if a.selKind == dsl.ScreenDecl {
				a.pickAll()
			}
		case e.Name == "E":
			if a.selKind == dsl.ScreenDecl {
				a.act("export-png:" + a.selName)
			}
		case e.Name == "D":
			if a.selKind == dsl.ScreenDecl || a.selKind == dsl.FragmentDecl {
				a.act("dup:" + string(a.selKind) + ":" + a.selName)
			}
		case e.Modifiers.Contain(key.ModShift):
			a.act("redo")
		default:
			a.act("undo")
		}
	}
	if a.selKind == dsl.ScreenDecl && a.file != nil {
		a.board.covered = image.Pt(gtx.Dp(unit.Dp(a.sidebarSpan())), gtx.Dp(topSpan))
		a.board.outlined = a.outlined
		a.sess.highlight = a.layer
		screens := a.boardScreens()
		a.board.picked = nil
		for _, name := range a.picked {
			if a.board.picked == nil {
				a.board.picked = map[string]bool{}
			}
			a.board.picked[name] = true
		}
		a.board.lit, a.board.way = a.lit, nil
		if w, ok := a.ways[a.lit]; ok {
			a.board.way = &w
		}
		zoomed := a.board.layout(gtx, a.th, a.sess, screens, a.places, a.boardNotes(screens), a.selName)
		if did := a.board.did; did != "" {
			a.board.did = ""
			a.act(did)
		}
		if a.boardPicks() {
			zoomed = true
		}
		if a.writeNotes() {
			zoomed = true
		}
		if name := a.board.clicked; name != "" {
			a.board.clicked = ""
			a.picked = nil
			a.selKind, a.selName = dsl.ScreenDecl, name
			a.sawItem(dsl.ScreenDecl, name)
			zoomed = true
		}
		if name := a.board.dropped; name != "" {
			a.board.dropped = ""
			at := a.board.droppedAt
			a.places[name] = [2]float32{at.X, at.Y}
			a.toast = nil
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
		layout.Inset{Left: unit.Dp(a.sidebarSpan()), Top: topSpan}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return a.layoutComponent(gtx, sc)
		})
	}
	return layout.Dimensions{Size: gtx.Constraints.Max}
}

// layoutComponent draws a component alone, centered in the room it is given.
func (a *studio) layoutComponent(gtx layout.Context, sc *dsl.Screen) layout.Dimensions {
	return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		size := image.Pt(gtx.Dp(unit.Dp(sc.Width)), gtx.Dp(unit.Dp(sc.Height)))
		gtx.Constraints = layout.Exact(size)
		defer clip.Rect{Max: size}.Push(gtx.Ops).Pop()
		a.sess.Layout(gtx, sc)
		return layout.Dimensions{Size: size}
	})
}

func (a *studio) run(w *app.Window) {
	w.Option(app.Title("gockup"), app.Size(unit.Dp(1200), unit.Dp(800)))
	var ops op.Ops
	for {
		e := w.Event()
		a.explorer.ListenEvents(e)
		switch e := e.(type) {
		case app.DestroyEvent:
			return
		case app.FrameEvent:
			gtx := app.NewContext(&ops, e)
			a.mu.Lock()
			a.frame(gtx)
			a.mu.Unlock()
			e.Frame(gtx.Ops)
		}
	}
}

package gockup

import (
	"fmt"
	"image"
	"image/color"
	"os"
	"strings"
	"sync"
	"time"

	"gioui.org/app"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/lichdotdev/gockup/dsl"
)

// pollInterval is how often the preview checks the file for changes.
const pollInterval = 300 * time.Millisecond

// screenEnv carries the selected screen across a restart into a new build.
const screenEnv = "GOCKUP_PREVIEW_SCREEN"

// toastDuration is how long the reload notification stays on screen.
const toastDuration = 3 * time.Second

var (
	canvasBg  = color.NRGBA{R: 0xe8, G: 0xe8, B: 0xec, A: 0xff}
	toastOK   = color.NRGBA{R: 0x32, G: 0x32, B: 0x38, A: 0xf0}
	toastFail = color.NRGBA{R: 0xb0, G: 0x20, B: 0x20, A: 0xf0}
	staleBg   = color.NRGBA{R: 0xff, G: 0xf3, B: 0xc4, A: 0xff}
	staleFg   = color.NRGBA{R: 0x6b, G: 0x4f, B: 0x00, A: 0xff}
)

type preview struct {
	reg  *Registry
	sess *Session
	path string
	win  *app.Window

	mu       sync.Mutex
	file     *dsl.File
	problems string
	selected string
	// srcStatus mirrors the source watch, e.g. a rebuild in progress or a build error.
	srcStatus string

	toast   string
	toastBg color.NRGBA
	// toastUntil is zero until the toast is first drawn: a hidden window gets
	// no frames, so counting from the reload would expire it unseen.
	toastUntil time.Time

	tabs map[string]*widget.Clickable
}

// Preview opens a window that renders the file live and reloads it on save.
// It never returns; call it from main.
func (r *Registry) Preview(path string) {
	p := &preview{reg: r, sess: NewSession(r), path: path, win: new(app.Window), tabs: map[string]*widget.Clickable{}}
	// called while a frame is laid out, with p.mu already held
	p.sess.Goto = func(screen string) {
		p.selected = screen
		p.win.Invalidate()
	}
	p.selected = os.Getenv(screenEnv)
	os.Unsetenv(screenEnv)
	mtime := latestMtime(path)
	p.reload()
	go p.watch(mtime)
	if r.src != nil {
		go r.src.run(p.restart)
	}
	go func() {
		p.run()
		os.Exit(0)
	}()
	app.Main()
}

// reload must be called with p.mu held.
func (p *preview) reload() (problems int, err error) {
	f, probs, err := p.reg.Load(p.path)
	if err != nil {
		// keep showing the last good file while the user is mid-edit
		p.problems = err.Error()
		return 0, err
	}
	assets, err := AssetsBeside(p.path)
	if err != nil {
		p.problems = err.Error()
		return 0, err
	}
	p.sess.SetAssets(assets)
	lines := make([]string, len(probs))
	for i, pr := range probs {
		lines[i] = pr.String()
	}
	p.file, p.problems = f, strings.Join(lines, "\n")
	if f.Screen(p.selected) == nil && len(f.Screens) > 0 {
		p.selected = f.Screens[0].Name
	}
	return len(probs), nil
}

// watch reloads whenever the newest mtime of the file and its imports moves
// past last, the one of the version already loaded.
func (p *preview) watch(last time.Time) {
	for range time.Tick(pollInterval) {
		status := p.reg.src.Status()
		p.mu.Lock()
		// shortcut: the assets folder's mtime moves when a file is added or
		// removed, not when one is rewritten in place; stat each file if that matters
		paths := []string{p.path, AssetDir(p.path)}
		if p.file != nil {
			paths = append(paths, p.file.Deps...)
		}
		p.mu.Unlock()
		mtime := latestMtime(paths...)
		changed := !mtime.IsZero() && !mtime.Equal(last)
		p.mu.Lock()
		redraw := status != p.srcStatus
		p.srcStatus = status
		if changed {
			last = mtime
			p.notify(p.reload())
			redraw = true
		}
		p.mu.Unlock()
		if redraw {
			p.win.Invalidate()
		}
	}
}

// restart replaces the process with a fresh build, reopening the same screen.
func (p *preview) restart(bin string) {
	p.mu.Lock()
	env := append(os.Environ(), screenEnv+"="+p.selected)
	p.mu.Unlock()
	err := execSelf(bin, env)
	p.reg.src.setStatus("Restart into the new build failed: " + err.Error())
	p.win.Invalidate()
}

// latestMtime is the newest modification time among paths, skipping the missing.
func latestMtime(paths ...string) time.Time {
	var latest time.Time
	for _, path := range paths {
		if st, err := os.Stat(path); err == nil && st.ModTime().After(latest) {
			latest = st.ModTime()
		}
	}
	return latest
}

func (p *preview) notify(problems int, err error) {
	p.toast, p.toastBg = "Updated "+time.Now().Format(time.TimeOnly), toastOK
	switch {
	case err != nil:
		p.toast, p.toastBg = "Not updated: the file doesn't parse", toastFail
	case problems == 1:
		p.toast += " · 1 problem"
	case problems > 1:
		p.toast += fmt.Sprintf(" · %d problems", problems)
	}
	p.toastUntil = time.Time{}
}

func (p *preview) run() {
	th := material.NewTheme()
	p.win.Option(app.Title("gockup — "+p.path), app.Size(unit.Dp(900), unit.Dp(800)))
	var ops op.Ops
	for {
		switch e := p.win.Event().(type) {
		case app.DestroyEvent:
			return
		case app.FrameEvent:
			gtx := app.NewContext(&ops, e)
			p.mu.Lock()
			p.layout(gtx, th)
			p.mu.Unlock()
			e.Frame(gtx.Ops)
		}
	}
}

func (p *preview) layout(gtx layout.Context, th *material.Theme) {
	paint.Fill(gtx.Ops, canvasBg)
	layout.Stack{Alignment: layout.S}.Layout(gtx,
		layout.Expanded(func(gtx layout.Context) layout.Dimensions { return p.layoutContent(gtx, th) }),
		layout.Stacked(func(gtx layout.Context) layout.Dimensions { return p.layoutToast(gtx, th) }),
	)
}

func (p *preview) layoutToast(gtx layout.Context, th *material.Theme) layout.Dimensions {
	if p.toast == "" {
		return layout.Dimensions{}
	}
	if p.toastUntil.IsZero() {
		p.toastUntil = gtx.Now.Add(toastDuration)
	}
	if !gtx.Now.Before(p.toastUntil) {
		p.toast = ""
		return layout.Dimensions{}
	}
	gtx.Execute(op.InvalidateCmd{At: p.toastUntil})
	return layout.Inset{Bottom: 24}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Background{}.Layout(gtx,
			func(gtx layout.Context) layout.Dimensions {
				rect := clip.UniformRRect(image.Rectangle{Max: gtx.Constraints.Min}, gtx.Dp(8))
				paint.FillShape(gtx.Ops, p.toastBg, rect.Op(gtx.Ops))
				return layout.Dimensions{Size: gtx.Constraints.Min}
			},
			func(gtx layout.Context) layout.Dimensions {
				l := material.Body2(th, p.toast)
				l.Color = color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0xff}
				return layout.Inset{Top: 10, Bottom: 10, Left: 16, Right: 16}.Layout(gtx, l.Layout)
			},
		)
	})
}

func (p *preview) layoutContent(gtx layout.Context, th *material.Theme) layout.Dimensions {
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if p.srcStatus == "" {
				return layout.Dimensions{}
			}
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			return banner(gtx, staleBg, staleFg, p.srcStatus)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return p.layoutTabs(gtx, th) }),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if p.problems == "" {
				return layout.Dimensions{}
			}
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			return errorBox(gtx, p.problems)
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			if p.file == nil {
				return layout.Dimensions{Size: gtx.Constraints.Max}
			}
			sc := p.file.Screen(p.selected)
			return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				size := image.Pt(gtx.Dp(unit.Dp(sc.Width)), gtx.Dp(unit.Dp(sc.Height)))
				gtx.Constraints = layout.Exact(size)
				defer clip.Rect{Max: size}.Push(gtx.Ops).Pop()
				p.sess.Layout(gtx, sc)
				return layout.Dimensions{Size: size}
			})
		}),
	)
}

func (p *preview) layoutTabs(gtx layout.Context, th *material.Theme) layout.Dimensions {
	if p.file == nil {
		return layout.Dimensions{}
	}
	var items []layout.FlexChild
	for _, sc := range p.file.Screens {
		clk := p.tabs[sc.Name]
		if clk == nil {
			clk = new(widget.Clickable)
			p.tabs[sc.Name] = clk
		}
		if clk.Clicked(gtx) {
			p.selected = sc.Name
		}
		btn := material.Button(th, clk, sc.Name)
		if sc.Name != p.selected {
			btn.Background = color.NRGBA{R: 0x90, G: 0x90, B: 0x9a, A: 0xff}
		}
		items = append(items, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.UniformInset(4).Layout(gtx, btn.Layout)
		}))
	}
	return layout.Flex{}.Layout(gtx, items...)
}

# gockup guide

The language of the mockups, projects, design systems and the MCP server. What gockup is and how to install
it: the [README](../README.md).

## The language

```
screen "Login" width=360 height=640 {
  Inset all=24 {
    Flex axis=vertical spacing=16 align=stretch {
      H4 text="Welcome back"
      Editor hint="E-mail"
      Button text="Sign in"
    }
  }
}
```

Repeated pieces become fragments: parameters with defaults, `$name` to read them, and `Slot` for the caller's children.

```
fragment Card title="" {
  Box color="#ffffff" radius=8 { Inset all=16 { Flex axis=vertical spacing=8 { H6 text=$title Slot } } }
}

screen "Profile" { Card title="Account" { Body1 text="ana@example.com" } }
```

Fragments can live in their own files: `import "lib/shared.gockup"` pulls in that file's fragments (its screens
stay its own showcase). Layout primitives: `Flex`, `Inset`, `Box`, `Center`, `Spacer`, `Sized`, `Scroll` and
`Overlay` (draw an open menu or a dialog over a base); `Box border=1 borderColor=` outlines a card, and
`Image src="logo.svg"` draws an asset (.svg or .png, `color=` repaints a one-color icon). `goto="Screen"` on any node walks a flow in the preview,
`journey "Create account" from="Login" to="Welcome"` names a way through the app, shown on the board and to try as if it
were working (there, `goto=back` opens the screen the user came from), `note "Why" on="Login" status=decided text="…"`
leaves context on the board for whoever reads the project next, the model included,
`theme=` on a screen picks a look. [AUTHORING.md](AUTHORING.md) is the guide for mockups of many screens.

A screen can also change in place while a journey is tried. `state` declares what can change and how it starts, `set`
changes it on a click, and `When` has its children only while the states have the values it lists:

```
screen "Register" {
  state error=no
  Flex axis=vertical spacing=16 {
    Editor hint="E-mail"
    When error=yes { Caption text="That is not an e-mail yet" }
    When error=no  { Button text="Create account" set="error=yes" }
    When error=yes { Button text="Create account" goto="Welcome" }
  }
}
```

There are no expressions and nothing reads what is typed: a journey is played, not programmed. The board shows the screen
as it starts; `render_screen` takes the state to draw it in.

How something moves is tried the same way. A `motion` names an animation, keyframes over a duration, and `enter=` on any
node plays it as the node appears: as its screen opens, or as a `set` makes its `When` hold.

```
motion "Grow in" dur=240 ease=out {
  at 0% height=0 opacity=0
}

screen "Sidebar – new session" {
  state new=no
  Flex axis=vertical {
    When new=yes { SessionRow title="New" enter="Grow in" }
    SessionRow title="Old"
    Button text="New session" set="new=yes"
  }
}
```

A keyframe moves `opacity` and `height` (0 to 1), `x` and `y` (dp) and `scale`; a value the keyframe at 0% or 100% leaves
out is the node's own there, so `at 0% opacity=0` alone fades it in. `height` grows the space the node takes and pushes
what follows; `x`, `y` and `scale` move it over the rest. `dur` is in ms (200 by default) and `ease` is `linear`, `in`,
`out` (the default) or `inout`. The board shows a screen once its motions are over; `render_screen` with `at` and
`frames` shows them on the way.

`exit=` on a node inside a `When` plays its motion backwards as the `When` stops holding. `setAfter="state=value"` beside
an `enter` gives a state its value once the motion ends, so steps follow one another with no click: a row dragged to its
place is played, not dragged.

`loop=` plays a motion over and over while the node is on its screen. A skeleton's shine is a band a loop moves across a
`Box clip=true`, which cuts what is in it to its shape:

```
motion "Shine" dur=1200 ease=linear { at 0% x=-80 at 100% x=320 }

Box color="#eeeeee" radius=8 clip=true {
  Spacer width=320 height=48
  Box color="#ffffff88" loop="Shine" { Spacer width=80 height=48 }
}
```

The board and `render_screen` without `at` or `frames` draw a loop at its start.

`hover=` plays a motion on while the pointer is over the node, and back as it leaves; `press=` while it is pressed. Each
picks up from where it is, as a transition in CSS does: `Button text="Save" hover="Lift" press="Sink"`. `render_screen`
with `hover` or `press`, a point in dp, draws the screen with the pointer there.

`follow=` plays a motion as far as something else has gone instead of over time. A `Scroll` with an `id` drives it: the
motion goes from its start to its end over the Scroll's first `over` dp (100 by default).

```
motion "Shrink" ease=linear { at 100% height=0.4 opacity=0.6 }

Flex axis=vertical {
  Box color="#ffd8cc" follow="Shrink" followId="feed" { Inset all=24 { H4 text="Inbox" } }
  Scroll id="feed" over=120 weight=1 { … }
}
```

`dragAxis=y` (or `x`) makes a node follow the pointer while pressed, drawn over the rest. Let go `dropAt` dp along (negative
for up or left) or further, its `drop` gives a state a value; short of it, it goes back. With an `id`, it drives the
follows of it as far as it is of its `dropAt`, so what it passes makes room:

```
motion "Make room" ease=linear { at 100% y=-56 }

screen "Reorder" {
  state order=ab
  Flex axis=vertical {
    When order=ab {
      Row title="A" dragAxis=y id="rowA" dropAt=56 drop="order=ba"
      Row title="B" follow="Make room" followId="rowA"
    }
    When order=ba { Row title="B"  Row title="A" }
  }
}
```

`try_journey` drags too, a click with `drag` the way to move.

```
motion "Down" dur=300 ease=inout { at 0% scale=1.02 at 100% y=56 }
motion "Up"   dur=300 ease=inout { at 100% y=-56 }

screen "Reorder" {
  state order=ab
  Flex axis=vertical {
    When order=ab     { Row title="A" set="order=moving"  Row title="B" }
    When order=moving { Row title="A" enter="Down" setAfter="order=ba"  Row title="B" enter="Up" }
    When order=ba     { Row title="B"  Row title="A" }
  }
}
```

## Projects

A project holds screens and fragments (its reusable components) and draws with one design system, the one
it was created with. Every project is kept in one local SQLite database, `gockup.db` in the user config
directory (`-db` picks another file). Running `gockup` with no command opens the projects
window: the project list, then a project's screens and components beside a live canvas that follows every
write the MCP server makes. Its own UI is a gockup screen too ([app.gockup](../app.gockup)).

```sh
gockup                                  # projects window
gockup import examples/login.gockup     # a file into a project (replaces its content)
gockup export login -o login.gockup     # a project back as one file, to version it
```

Assets (icons and images) belong to a project: `asset add <project> logo.svg` or the MCP's `add_asset`.
`export` writes them into `login.assets/` beside `login.gockup`, and `import` reads them from there, as do
`preview` and `render` on a file.

`import` refuses to replace a project changed since its last import or export, so work done in the app or
by the model is not lost to an old file: export it first, or pass `-force` to drop it. The database
migrates itself on open (`PRAGMA user_version`); a build older than the database refuses to open it.

## Files from the command line

```sh
gockup preview examples/trailhead.gockup   # live window, reloads on save
gockup render examples/trailhead.gockup -o /tmp
gockup overview examples/trailhead.gockup  # every screen on one PNG
gockup components                          # syntax + catalog
```

## Use your design system

gockup comes with Gio's `widget/material`. Your design system joins it through an adapter: a Go package
exporting `Register`, which registers each of your widgets as a component.

```go
package gockupds

func Register(r *gockup.Registry) { // the layout primitives are built in
	r.Register("PrimaryButton", gockup.Component{
		Props: []gockup.Prop{{Name: "text", Type: gockup.String}},
		Layout: func(c *gockup.Ctx) layout.Dimensions {
			clk := gockup.State[widget.Clickable](c, nil) // survives frames and file reloads
			return ds.PrimaryButton(theme, clk, c.String("text")).Layout(c.Gtx)
		},
	})
}
```

The model writes it for you: `list_design_systems` gives it the steps, and `add_design_system` installs the
adapter by its directory or module path. Go can't load packages at runtime, so gockup compiles itself with
every installed design system into `gockup/build` in the user cache directory, then restarts into that
build. Each later `gockup` starts that build, rebuilding it first when an adapter, or what it replaces with a
local path, has changed. A compile error comes back to the model to fix. Until then the last build that
compiled opens. Building needs the `go` command. One added by module path is pinned to the version it came
out as (`@latest` included): later builds keep it there, and adding it again moves it to a newer one.

The board draws screens at any zoom. A widget that draws its text as images, as a code view or a terminal
does, needs them filtered with `paint.FilterLinear`: with `FilterNearest` strokes go missing at any zoom but
100%. The views of [godemirror](https://github.com/lichdotdev/godemirror) have `Scaled` for it, from v0.16.0.

[`material/material.go`](../material/material.go) is a complete adapter. Projects pick theirs with `create_project`'s `design_system`;
`-ds name` picks one for `preview`, `render`, `overview`, `check` and `components` on a file, and `import`
takes the first that draws the file unless `-ds` names one.

## MCP

The projects window connects the coding agents it finds on the computer, at its first start or in Settings › MCP:
each gets one entry, `gockup`, that runs `gockup mcp` for all the user's projects. The rest is for any other client.

The projects window serves MCP over HTTP while it is open, on the database it shows (`-mcp addr` moves it,
`-mcp ""` turns it off):

```sh
claude mcp add --transport http gockup http://127.0.0.1:7531/mcp
```

The `mcp` command serves it on stdio, window or not: `claude mcp add gockup -- gockup mcp`.

Tools: `list_design_systems`, `add_design_system`, `remove_design_system`, `list_components`, `list_projects`, `create_project`, `rename_project`, `delete_project`, `list_assets`, `add_asset`, `delete_asset`, `read_project`, `read_item`,
`list_places`, `place_screens` (where frames sit on the board, moved as one undoable change),
`write_item` (one screen, fragment, note or journey; the whole project is validated, nothing invalid is written), `edit_item`
(replace a snippet), `rename_item` (the gotos, calls, notes and journeys pointing at it follow), `delete_item`, `move_item`, `validate_item`, `render_screen` (PNG via the headless GPU renderer; `at` and `frames` draw it mid-animation),
`render_overview` (every screen on one PNG), `try_journey` (the model walks a journey click by click, with live widgets, and is told
what each click did, the ones that did nothing and the screens no click opens). Keep the projects window open to watch the model work live.

The `from_app` prompt (`/mcp__gockup__from_app` in Claude Code) mocks up an app you already have: the
model reads its UI code and rebuilds every screen as a project, with your design system's components,
listing the widgets none of them draws.

When an installed adapter changes, the window, `preview` and `mcp` rebuild and restart themselves in place,
as `go run ./cmd/gockup` does when gockup's own source changes; a build error shows up in the window's
status and in tool results while the previous build keeps running. Windows only gets the warning.

Rendering needs a GPU context (EGL on Linux, Metal on macOS, D3D11 on Windows).

# gockup

Mockups for [Gio](https://gioui.org) apps rendered with your **real** design system components, plus an MCP server so a model can write and look at them.

```sh
curl -fsSL https://raw.githubusercontent.com/lichdotdev/gockup/main/install.sh | sh
```

It needs `git` and `go`, keeps a checkout in `~/.local/share/gockup` (run it again to update), installs
`gockup` and registers its MCP server with Claude Code; another client takes `gockup mcp` over stdio.

(Not `go install …@latest`: Go refuses it for gockup, whose `go.mod` replaces `gioui.org` with the
[lichdotdev fork](https://github.com/lichdotdev/gio).) Then ask your model for mockups drawn with your design system. It adds the design system (an adapter it
writes, then `add_design_system`), creates the project, writes the screens and renders them to check. Run
`gockup` to watch it work in the projects window.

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
`Image src="logo.svg"` draws an asset (.svg or .png, `color=` repaints a one-color icon). `goto="Screen"` on any node walks a flow in the preview, `note "Why" on="Login" status=decided text="…"`
leaves context on the board for whoever reads the project next, the model included,
`theme=` on a screen picks a look. [docs/AUTHORING.md](docs/AUTHORING.md) is the guide for mockups of many screens.

## Projects

A project holds screens and fragments (its reusable components) and draws with one design system, the one
it was created with. Every project is kept in one local SQLite database, `gockup.db` in the user config
directory (`-db` picks another file). Running `gockup` with no command opens the projects
window: the project list, then a project's screens and components beside a live canvas that follows every
write the MCP server makes. Its own UI is a gockup screen too ([app.gockup](app.gockup)).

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

## Try it

```sh
go run ./cmd/gockup preview examples/login.gockup   # live window, reloads on save
go run ./cmd/gockup render examples/login.gockup -o /tmp
go run ./cmd/gockup overview examples/login.gockup  # every screen on one PNG
go run ./cmd/gockup components                      # syntax + catalog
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
local path, has changed. A compile error comes back to the model to fix. Until then the last build that compiled opens. Building needs the `go` command.

`material/material.go` is a complete adapter. Projects pick theirs with `create_project`'s `design_system`;
`-ds name` picks one for `preview`, `render`, `overview`, `check` and `components` on a file, and `import`
takes the first that draws the file unless `-ds` names one.

## MCP

The projects window serves MCP over HTTP while it is open, on the database it shows (`-mcp addr` moves it,
`-mcp ""` turns it off):

```sh
claude mcp add --transport http gockup http://127.0.0.1:7531/mcp
```

The `mcp` command serves it on stdio, window or not: `claude mcp add gockup -- gockup mcp`.

Tools: `list_design_systems`, `add_design_system`, `remove_design_system`, `list_components`, `list_projects`, `create_project`, `rename_project`, `delete_project`, `list_assets`, `add_asset`, `delete_asset`, `read_project`, `read_item`,
`list_places`, `place_screens` (where frames sit on the board, moved as one undoable change),
`write_item` (one screen, fragment or note; the whole project is validated, nothing invalid is written), `edit_item`
(replace a snippet), `rename_item` (the gotos, calls and notes pointing at it follow), `delete_item`, `move_item`, `validate_item`, `render_screen` (PNG via the headless GPU renderer),
`render_overview` (every screen on one PNG). Keep the projects window open to watch the model work live.

The `from_app` prompt (`/mcp__gockup__from_app` in Claude Code) mocks up an app you already have: the
model reads its UI code and rebuilds every screen as a project, with your design system's components,
listing the widgets none of them draws.

When an installed adapter changes, the window, `preview` and `mcp` rebuild and restart themselves in place,
as `go run ./cmd/gockup` does when gockup's own source changes; a build error shows up in the window's
status and in tool results while the previous build keeps running. Windows only gets the warning.

Rendering needs a GPU context (EGL on Linux, Metal on macOS, D3D11 on Windows).

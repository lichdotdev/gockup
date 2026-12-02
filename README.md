# gockup

Mockups for [Gio](https://gioui.org) apps rendered with your **real** design system components, plus an MCP server so a model can write and look at them.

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

A project holds screens and fragments (its reusable components), kept in a local SQLite database, one per
design system binary (`-db` picks another file). Running the binary with no command opens the projects
window: the project list, then a project's screens and components beside a live canvas that follows every
write the MCP server makes. Its own UI is a gockup screen too ([app.gockup](app.gockup)).

```sh
go run ./cmd/gockup-material                                  # projects window
go run ./cmd/gockup-material import examples/login.gockup     # a file into a project (replaces its content)
go run ./cmd/gockup-material export login -o login.gockup     # a project back as one file, to version it
```

Assets (icons and images) belong to a project: `asset add <project> logo.svg` or the MCP's `add_asset`.
`export` writes them into `login.assets/` beside `login.gockup`, and `import` reads them from there, as do
`preview` and `render` on a file.

`import` refuses to replace a project changed since its last import or export, so work done in the app or
by the model is not lost to an old file: export it first, or pass `-force` to drop it. The database
migrates itself on open (`PRAGMA user_version`); a build older than the database refuses to open it.

## Try it

```sh
go run ./cmd/gockup-material preview examples/login.gockup   # live window, reloads on save
go run ./cmd/gockup-material render examples/login.gockup -o /tmp
go run ./cmd/gockup-material overview examples/login.gockup         # every screen on one PNG
go run ./cmd/gockup-material components                     # syntax + catalog
```

## Use your design system

Go can't load packages at runtime, so gockup is a library: you build a small binary that registers your components.

```go
func main() {
	r := gockup.NewRegistry() // the layout primitives are built in
	r.Register("PrimaryButton", gockup.Component{
		Props: []gockup.Prop{{Name: "text", Type: gockup.String}},
		Layout: func(c *gockup.Ctx) layout.Dimensions {
			clk := gockup.State[widget.Clickable](c, nil) // survives frames and file reloads
			return ds.PrimaryButton(theme, clk, c.String("text")).Layout(c.Gtx)
		},
	})
	gockup.Main(r)
}
```

`material/material.go` is a complete example adapting Gio's `widget/material`.

## MCP

The projects window serves MCP over HTTP while it is open, on the database it shows (`-mcp addr` moves it,
`-mcp ""` turns it off):

```sh
claude mcp add --transport http gockup http://127.0.0.1:7531/mcp
```

With no window, the `mcp` command serves it on stdio: `claude mcp add gockup -- /path/to/your-gockup-binary mcp`.

Tools: `list_components`, `list_projects`, `create_project`, `rename_project`, `delete_project`, `list_assets`, `add_asset`, `delete_asset`, `read_project`, `read_item`,
`list_places`, `place_screens` (where frames sit on the board, moved as one undoable change),
`write_item` (one screen, fragment or note; the whole project is validated, nothing invalid is written), `edit_item`
(replace a snippet), `rename_item` (the gotos, calls and notes pointing at it follow), `delete_item`, `move_item`, `validate_item`, `render_screen` (PNG via the headless GPU renderer),
`render_overview` (every screen on one PNG). Keep the projects window open to watch the model work live.

The `from_app` prompt (`/mcp__gockup__from_app` in Claude Code) mocks up an app you already have: the
model reads its UI code and rebuilds every screen as a project, with the components your binary registers,
listing the widgets none of them draws.

When the Go source of the binary changes (your adapters, or gockup itself), `preview` and `mcp` rebuild and restart themselves in place; a build error shows up in the preview banner and in tool results while the previous build keeps running. Windows only gets the warning.

Rendering needs a GPU context (EGL on Linux, Metal on macOS, D3D11 on Windows).

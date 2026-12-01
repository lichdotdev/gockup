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
`Overlay` (draw an open menu or a dialog over a base). `goto="Screen"` on any node walks a flow in the preview,
`theme=` on a screen picks a look. [docs/AUTHORING.md](docs/AUTHORING.md) is the guide for mockups of many screens.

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

```sh
claude mcp add gockup -- /path/to/your-gockup-binary mcp -dir ./mockups
```

Tools: `list_components`, `list_mockups`, `read_mockup`, `write_mockup` (validates, refuses invalid files), `edit_mockup` (replace a snippet), `validate_mockup`, `render_mockup` (PNG via the headless GPU renderer), `render_overview` (every screen on one PNG). Keep `preview` open on the same file to watch the model edit it live.

When the Go source of the binary changes (your adapters, or gockup itself), `preview` and `mcp` rebuild and restart themselves in place; a build error shows up in the preview banner and in tool results while the previous build keeps running. Windows only gets the warning.

Rendering needs a GPU context (EGL on Linux, Metal on macOS, D3D11 on Windows).

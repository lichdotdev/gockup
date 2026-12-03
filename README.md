<div align="center">

<picture>
  <source media="(prefers-color-scheme: light)" srcset="site/icon-light.svg">
  <img src="site/icon-dark.svg" width="88" alt="">
</picture>

# gockup

**Mockups drawn with your real components.**

Ask your model for a screen. gockup draws it with the widgets your [Gio](https://gioui.org) app ships,
on a board you watch fill up.

[![release](https://img.shields.io/github/v/release/lichdotdev/gockup?color=ff5f3d&label=release)](https://github.com/lichdotdev/gockup/releases/latest)
[![ci](https://github.com/lichdotdev/gockup/actions/workflows/ci.yml/badge.svg)](https://github.com/lichdotdev/gockup/actions/workflows/ci.yml)
[![license](https://img.shields.io/badge/license-MIT-ff5f3d)](LICENSE)

[Website](https://lichdotdev.github.io/gockup/) · [Guide](docs/GUIDE.md) · [Changelog](CHANGELOG.md)

<picture>
  <source media="(prefers-color-scheme: light)" srcset="site/img/board-light.png">
  <img src="site/img/board-dark.png" alt="The gockup window: six screens of a hiking app on a board, arrows between them, notes beside two of them">
</picture>

</div>

## Why

A mockup in a drawing tool is a picture of buttons you don't have. Someone then rebuilds it with the ones
you do, and the two drift apart from the first day.

In gockup there is nothing to rebuild. Every button, field and card on the board is your own Go widget, laid
out by the same code as in your app. If it fits in the mockup, it fits in the window.

## Install

Linux and macOS:

```sh
curl -fsSL https://raw.githubusercontent.com/lichdotdev/gockup/main/install.sh | sh
```

It installs the app, with its entry in the applications menu or in `~/Applications`, and puts the `gockup` command in
`~/.local/bin`. On Arch with `yay` or `paru` it installs `gockup-bin` from the AUR instead.

Or from a package manager:

```sh
brew install --cask lichdotdev/tap/gockup   # macOS
yay -S gockup-bin                           # Arch, from the AUR
```

On Windows, run the
[installer](https://github.com/lichdotdev/gockup/releases/latest/download/gockup_windows_amd64_setup.exe).

Open gockup: it finds the coding agents on your computer (Claude Code, Codex, Cursor, Gemini CLI, opencode, Copilot
CLI) and connects the ones you pick. Any other MCP client takes `gockup mcp` over stdio. Then talk to your model:

> Add my design system at ~/code/my-app/ui to gockup

> Mock up the checkout: the cart, the payment, and what happens when the card is declined

The model writes the adapter for your design system, creates the project, writes the screens and renders each
one to check its own work. You watch it happen.

## What you get

- **Your design system, for real.** One adapter registers your widgets and every project can draw with them.
  Gio's Material is built in, so you can start before writing one.
- **A board, not a pile of files.** Every screen side by side, arrows for the flow, pages, zoom, search, and
  Tidy up to lay the journey out.
- **The model at work, in the open.** What it changes lights up on the board, and one click takes it back.
- **Notes that stay.** Pin the why to a screen. The model reads it before touching that screen again.
- **A flow you can click.** Present a screen and walk the app through its links, with live widgets.
- **A journey you can try.** Use the mockup as if it were the app, and see the clicks that did nothing and the
  screens nobody can reach.
- **An app you already have.** The `from_app` prompt reads your UI code and rebuilds its screens as a project.
- **Plain text underneath.** A project exports to one `.gockup` file you can review and version; screens
  export to PNG.
- **Yours.** Everything is in one SQLite file on your machine. No account and no cloud.

## A screen is this much text

<img src="site/img/screen-declined.png" width="240" align="right" alt="The payment screen it draws, with the card declined">

```
screen "Payment – declined" width=360 height=720 {
  StepScreen title="Payment" action="Try again" {
    Alert text="Your bank declined the card. Your spot…"
    Panel {
      Editor hint="Card number"
      Flex axis=horizontal spacing=16 {
        Editor hint="MM / YY" weight=1
        Editor hint="CVC" password=true weight=1
      }
    }
    Panel { Line label="Total" value="$57" }
  }
}
```

`Editor` is a widget of the design system. `StepScreen`, `Alert`, `Panel` and `Line` are fragments: pieces you
(or the model) compose once and reuse. The whole app in the picture above is
[one file](examples/trailhead.gockup):

```sh
git clone https://github.com/lichdotdev/gockup && cd gockup
gockup import examples/trailhead.gockup && gockup
```

<br clear="right">

## Requirements

- **To run it:** a GPU driver (EGL on Linux, Metal on macOS, D3D11 on Windows). On Linux, also the Wayland, X11
  and xkbcommon libraries a desktop already has, and glibc 2.35 or newer.
- **To add your own design system:** [Go](https://go.dev/dl). Go can't load packages at runtime, so gockup
  compiles itself with yours and restarts into that build.
- **Your app's UI in Gio.** gockup draws Gio widgets and no other toolkit's.

gockup is young: before 1.0 the language and the adapter API may change between minor versions. The
[changelog](CHANGELOG.md) says when they do.

## Build from source

```sh
git clone https://github.com/lichdotdev/gockup && cd gockup
go install ./cmd/gockup
```

Keep the checkout: design systems are compiled against it. `go install …@latest` does not work, because
gockup's `go.mod` replaces `gioui.org` with the [lichdotdev fork](https://github.com/lichdotdev/gio).

## License

[MIT](LICENSE)

# Changelog

All notable changes to this project are documented here.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [0.8.0] - 2026-12-22

### Added

- Your model has a pointer on the board, with its name: it goes to each thing it changed, which comes as the pointer
  gets there, and a new screen is made part by part under it. It takes the place of the light running round the frame.

### Fixed

- Panning, zooming and dragging frames on a board is smoother, most of all with a screen full of detail selected or
  many screens in the window.
- The window stops for less time when your model writes to a big project.
- The window takes much less memory on projects of many screens.

## [0.7.2] - 2026-12-17

### Changed

- A design system added by module path stays on the version it was added at, shown in Design systems, instead of
  moving to whatever is latest the next time gockup builds. Add it again to update it.
- While a design system is added or rebuilt, the window's status says what the build is doing (fetching a module,
  resolving modules, compiling) instead of nothing till it ends.

### Fixed

- An error building a design system no longer shows the token of a private module proxy or Git server to your model:
  the credentials in a URL are hidden.
- Two gockup windows building design systems at the same time no longer break each other's build.
- Adding or rebuilding a design system no longer waits forever when the network or the Go module proxy stops
  answering: after ten minutes fetching, or twenty compiling, it gives up and says so.

## [0.7.1] - 2026-12-06

### Changed

- Every MCP tool now says whether it only reads, overwrites or deletes, so your MCP client can run the reads without
  asking and ask you before a delete.

### Fixed

- A screen nested many levels deep stays readable in the sidebar's layers: each level steps in less as the tree gets
  deeper, and when even that is too wide the layers scroll sideways.

## [0.7.0] - 2026-12-05

### Added

- Your model can see an animation: `render_screen` draws a screen at a moment after it opens (`at`), or several moments
  side by side on one image (`frames`), so a widget of your design system that animates is checked mid-way, not only
  once it has settled.
- Mockups can move: a `motion` declares an animation (opacity, position, scale, height, over keyframes) and `enter=` on
  any node plays it as the node appears, as its screen opens or as a click shows it. Try how a new row grows into a
  list or a dialog comes in before building it. `exit=` plays one backwards as a node goes, and `setAfter=` moves the
  screen to its next state once a motion ends, so a sequence (a row dragged to its place) plays from one click.
- `hover=` and `press=` play a motion while the pointer is over a node or pressing it, and back after; your model draws
  the screen hovered or pressed with `render_screen`.
- A node with `dragAxis=` follows the pointer and, let go far enough, moves the screen to its next state (`drop=`): a row
  dragged to its place, a card swiped away, with what it passes making room (`follow=`). Your model drags in
  `try_journey`.
- `follow=` plays a motion as far as a list has scrolled (`Scroll id=`), for a header that shrinks as you scroll.
- `loop=` plays a motion over and over, for a pulse or a skeleton's shine, and `Box clip=true` cuts what is in it to its
  shape.
- **What changed, after an update.** The first time a newer gockup opens, it shows what is new since the version you
  had, once. **Settings › Changelog** lists every version, the one you use marked.

## [0.6.2] - 2026-12-04

### Fixed

- Code in a mockup no longer loses strokes when the board is zoomed, once your design system's adapter asks for it: the
  steps your model follows to write one now say how, and so does the guide. An adapter you already have needs the change
  too: ask your model to make it.

## [0.6.1] - 2026-12-04

### Fixed

- Writing in a note, a name, the search or a mockup's field no longer opens Present, picks a tool or takes the hand: the
  letters, the space and, while presenting, the arrows are the field's alone.
- With the cursor in a field, Ctrl+Z, Ctrl+Shift+Z and Ctrl+A undo, redo and select its text, no longer the project's
  last change and the board's screens.
- On Linux, a window wider or taller than 4096 pixels, as on a 5K screen, no longer closes gockup.
- The applications menu shows **Gockup**, with a capital G, like the other apps in it.

## [0.6.0] - 2026-12-03

### Added

- **Your model tries the journeys too.** Ask it to book the hike, or to give up halfway: it clicks through the mockup
  looking at each screen, as a user would, and tells you where it got stuck, the clicks that did nothing and the screens
  no click opens.

### Fixed

- In the light theme, a screen being presented or tried has the thin outline it has on the board: one with a white or
  cream ground no longer fades into the window.

## [0.5.0] - 2026-12-03

### Added

- **Screens that change by a click**: while a journey is tried, a click can show a field's error, open a menu or go to a
  form's next step on the same screen, with what was typed still there. A screen declares its `state`, `set` changes it
  and `When` shows what goes with it; your model writes them, and `render_screen` draws a screen in any state.
- **Settings › Updates**: gockup tells when there is a new version, what is in it, and updates itself in a click, opening
  again where you were. Installed from the AUR or Homebrew, it gives the command instead. It looks once a day, when it
  opens, and you can turn that off.

## [0.4.0] - 2026-12-03

### Added

- **Your agent knows how to version a project.** Ask it to keep the mockups in your repository and it runs
  `gockup export`, which writes the `.gockup` file and its assets.
- **Journeys**: name a way through your mockup, from the screen it starts at to the one it is meant to get to. The board
  flags where each starts and marks the screens it goes through; a click on the flag lights the way, numbered, with what
  is clicked on each screen: the shortest way, or the one through a screen you name with `via`. J, or the route button beside Present, lists them in the sidebar.
- **Try a journey**: use the mockup as if it were the app. The path shows each screen and what you clicked, and at the
  end, the clicks that did nothing and the screens no click opens.
- `goto=back`, for a back arrow or a Cancel: while a journey is tried, it opens the screen the user came from.

### Fixed

- The tooltip of Present, in the top bar, was cut by the window's edge: it opens below the button.

## [0.3.0] - 2026-12-03

### Added

- **gockup connects your coding agents itself.** The first time it opens, it finds Claude Code, Codex, Cursor, Gemini
  CLI, opencode and Copilot CLI on your computer and adds its MCP server to the ones you pick; one you install later
  is offered on the projects page.
- **Settings › MCP**: what each agent has of gockup, to connect, disconnect or update, and what any other MCP client
  takes.
- **What the model changed waits for you**, with another project open or gockup closed: the project's card says how many
  screens, the overview names the pages at its top, and their folders have the green dot. "Mark all as seen" clears it.
- **A click on the notice of what the model changed** goes to the screen or the component it names.

### Changed

- `install.sh` no longer adds the MCP server to Claude Code: gockup does, when it opens.
- The database is brought up to date when this version opens it, and an older gockup no longer does: after updating,
  close the open window and restart the agents that run `gockup mcp`.

### Fixed

- SVGs of many icon sets (Lobe Icons and others that are minified) were drawn empty or refused with "no viewBox size".
- An SVG's strokes are as wide as its size asks: small icons were drawn too bold, gockup's own included, and large ones
  too thin.

## [0.2.0] - 2026-12-03

### Added

- **gockup is on Homebrew and on the AUR**: `brew install --cask lichdotdev/tap/gockup`, `yay -S gockup-bin`. The install script takes it from the AUR on Arch when there is `yay` or `paru`.
- **`gockup app -pprof 127.0.0.1:7533`** serves Go's profiler, to find what makes the window slow.

### Changed

- **A project opens on its pages.** Overview takes the place of All screens: a card for each page, with its first screens, how many it has and when it was last edited. A project with no groups still opens on the board.
- **Notes on the bare board show on every page**, not only with every screen on the board.

### Fixed

- **A project of many screens stays smooth while the model works on it.** Each write redrew every screen of the board live, down to a frame a second with 70 screens, for minutes after a burst of them. Only the screens a write changes are rendered again now, in the background, and the board shows how they were till they are ready.
- **Zooming a board of many screens is smooth**, and stays sharp all the way.
- **Dragging the board no longer waits for the frames it brings in**: the ones near the window are ready before.

## [0.1.0] - 2026-12-02

The first release.

### Added

- **Mockups drawn with real Gio widgets**, written in a small language: screens, fragments with parameters, layout primitives, images, and links between screens. Gio's Material is built in.
- **Your own design system.** An adapter registers its widgets, gockup compiles itself with it and restarts into that build. The Design systems tab shows each one's state, with Rebuild and Remove. One that stops compiling keeps drawing from its last good build.
- **An MCP server**, over stdio (`gockup mcp`) and over HTTP while the window is open. A model adds the design system, creates projects, writes and edits screens, renders them to check, and lays the board out.
- **The `from_app` prompt**, which rebuilds the screens of an app you already have as a project.
- **The projects window.** Every screen on a board with arrows for the flow, pages, layers, notes, quick search, undo and redo, in a light and a dark theme. What the model changes lights up and can be undone at once.
- **Presenting.** One screen at a time, live, walking its links.
- **Import and export.** A project as one `.gockup` file, a screen or a page as PNGs.
- **Files without a project.** `gockup preview`, `render`, `overview` and `check` work on a `.gockup` file.
- **Linux, macOS and Windows**, on amd64 and arm64, with a launcher on each: an entry in the applications menu, `gockup.app`, or an installer with a Start Menu entry. One command installs it on Linux and macOS.

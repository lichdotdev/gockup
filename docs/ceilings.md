# Known Ceilings

Deliberate limits and shortcuts, and the traps they set. A bullet earns its place by naming something that
breaks work when nobody knows it and that the call site never shows. The mechanism stays in the code; this
file is the trap alone.

## Rendering

- **Off-screen renders take turns** (`render.go`, `renderMu`): two EGL contexts made at once crashed in
  `eglInitialize`. Every headless render, the board's snapshots and MCP's `render_screen` alike, holds the
  lock while it draws, never while it waits for `Settle`: that made a board of thirty screens take thirty
  times the wait. Their layouts take turns on another (`layoutTurn`), then the window's; a render at scale 0 is refused, the GPU panics on an empty framebuffer.
- **The headless renderer can be software** (`gpu/headless`): where Mesa finds no driver for the GPU it
  falls back to the CPU, a few hundred ms for a large frame. That is why the board draws frames live from
  100% up (`liveZoom`) and renders snapshots only of the visible frames below it.
- **The off-screen window only grows** (`offscreenOf`): a new one recompiles the GPU's shaders. A smaller
  render takes its top left corner, read back at the window's full height so OpenGL's bottom-left origin
  still lands it at the top.
- **A snapshot is laid out at the window's px per dp and only drawn smaller** (`renderLaidOutAt`): laying
  it out at the zoom's scale rounded every dp and wrapped text otherwise, and the frame changed its look
  when its sharper snapshot came.
- **Text a design system draws as images is only as good as their filter**: the zoom resamples them, live or in a
  snapshot, and `paint.FilterNearest` drops strokes off 100%. gockup cannot change it from outside; the adapter does
  (godemirror's `Scaled`). `render_screen` lays out at the scale it draws, so it never shows the defect.
- **One snapshot a screen, at one scale** (`snapshotOf`): two things on the window asking for different scales
  of the same screen render it in turn forever. A new preview takes its scale from `thumbKey`.
- **Never draw dozens of frames live**: one takes the GPU side 20ms or so, against nothing for a snapshot;
  71 were a frame a second. What makes many snapshots stale at once must leave the old ones on the board.
- **A live frame is a picture while a gesture moves the board** (`board.layoutLive`): its widgets are still laid out,
  under an empty clip, so they keep the focus and learn that the pointer left. What must be seen moving on it during
  a pan, a zoom or a drag is not. The picture is as big as the frame was when the gesture began: zoomed in past it,
  or with a side over `maxPictureSide`, the frame draws live, and slow.
- **What the pointer has not shown yet is drawn from the old snapshot** (`board.layoutBefore`): a live frame, the selected
  one or any from 100% up, has none, so its changes show at once and the pointer only goes round them. One by one they
  come only if the two snapshots are the same out of the changes (`sameBut`), which takes them at the same scale.
- **While the model's pointer moves, the window is a recording** (`still.go`): nothing is laid out again but what
  `board.layoutOver` draws, till there is input, a frame asked for with `invalidate`, or one a widget asked for falls
  due. What changes the window from another goroutine calls `studio.invalidate`, never the window's own, or it does not
  show till the pointer stops; an animation in the window while the pointer moves makes every frame a whole one again.
- **The pointer's name is the last agent to write, in any project** (`writerSetting`): the MCP server is often another
  process, and tells the window through the database. Over HTTP every client shares one server, and the last to
  connect names them all; one connected before the window restarted has no name till it connects again.
- **A write from outside is read before the window waits for it** (`readAhead`): what a load comes to need from the
  declarations and assets alone goes in `read`, not in `loadProject`, or the window stops for it. The user's own
  changes, and a write that lands during the reading, are still read with the window waiting.
- **A widget is made with the window waiting** (`State`'s init, under `studio.mu`): a design system's slow one
  stalls it. lich's code and diff views run `fc-match`, 50 to 100ms each, so the snapshots' session is kept
  between loads (`studio.snaps`); opening a project still pays it once a screen.
- **A screen is rendered again when its `contentPrint` changes**: whatever else a screen comes to draw from
  has to go in it, or the board keeps the old snapshot.
- **The full size snapshots take memory** (`bigsLimit`, 512 MB): some 70 screens of 1440x900 at 1 px per dp,
  a quarter of that at 2. Past it the farthest from the middle of the window go without, and a fast zoom
  into one shows its bare ground for a moment.

## Input (Gio)

- **One tag, one area**: a tag registered in two places keeps only the last area. A live frame that is not
  selected is covered by its own tag (`board.cover`) so its widgets take no clicks; the board, the area
  around, still gets them.
- **A tag takes the focus only if it asks for focus events** (`key.FocusFilter`); a `FocusCmd` to any other
  tag does nothing.
- **Events queued between two frames are in the last frame's places**: a handle that moves with what it
  drags (the sidebar's edge) measures from where it was laid out (`sideLaid`), or it overshoots and flickers.
- **A goto passes its click on** to what is under it, so nested gotos all fire. Something that must take a
  click alone, as a dialog's veil, is a builtin with an area of its own (`Veil`), never a `Box goto`. Trying a
  journey takes the innermost one only, as one step.
- **Where a goto is on its screen comes from Gio's semantic tree** (`Session.gotoAreas`): Gio tells no widget its
  place, so the screen is laid out once more, each goto labelled. It is as the screen opens, so on a live frame
  scrolled by hand the ring stays where the goto was.
  A goto in a `When` not shown as the screen starts has no place: its arrow leaves from the frame's edge, with no ring.
- **`try_journey` starts over at every call** and does all its clicks again: nothing is kept between calls, so a project
  changed in between is walked as it is now. It clicks and scrolls and does not type, as nothing reads what is typed.
  A click by text finds its place as a goto's is found, so what a list has not scrolled to is not there.
- **A node's motion plays when it was missing from its screen's last layout** (`Session.play`), or after a goto
  (`replay`, which restarts every motion of the session). One a design system's widget skips laying out for a frame plays
  again. A render's clock starts at its own first frame: two renders of one session are not one timeline.
- **An exit plays on the children of the `When` that stopped holding** (`Ctx.leaving`), not on what is deeper: a node
  inside a `Box` in it just goes. `setAfter` runs where a click could (a journey, the preview), never in a render.
- **A loop keeps the window drawing**: every frame while a screen with one is live, the whole window. A snapshot draws it
  at its start (`Session.still`), so the board shows it as written, not moving.
- **A hover is where the node is laid out, not where its motion takes it** (`layoutMoving`): a node that grows still
  leaves at its old edge. On the board it plays only on the selected frame: the others are covered by their own tag.
- **A follow knows how far its Scroll is into its first child only** (`Scroll`'s layout): past it, the follow is at its
  end. Make `over` shorter than the first child. One drawn before its Scroll in the frame takes the last frame's value,
  which is why a change draws the window again.
- **A node a motion moves over another is drawn in source order**: one written before passes under the one after.
  Only a node being dragged is raised (`op.Defer`).
- **A drag is measured where the node is laid out** (`dragged`): the area does not move with it, so a press lands where
  the row was, not where a motion drew it. Its drop runs where clicks can: a journey, the preview, never on the board.
- **A motion's `height` grows the node, not the gap before it**: a `Flex`'s `spacing` comes at once as the node appears;
  a row that grows in smoothly keeps its space inside itself (an `Inset`).
- **`import` brings fragments, not motions**: a fragment of an imported file that plays one of that file's motions is
  told it names no motion.
- **A `When` is never laid out**: `Ctx.Children` gives its parent what is in it, in its place, or nothing. So it takes no
  `weight`, `goto`, `set` or `enter`, cannot be a screen's root, and picking one in the layers outlines nothing.
- **A click that did nothing is told by the state its node keeps** (`Session.answers`): a leaf that keeps only a
  `widget.Clickable`, or nothing, did nothing without a goto. An adapter with a click type of its own passes for
  one that answers, so its dead buttons are not told; a bare `Box` or `Spacer` never is.
- **A key goes to a filter with no Focus even as a field writes it**: a shortcut with no Ctrl, or one a field has too
  (Ctrl+Z, Ctrl+A), asks `studio.writing` first. It finds a mockup's editor in the state its node keeps, or in a struct
  in it; one behind a pointer or in a slice is not found, and its keys are shortcuts too.
- **The window's keys are read on every page** by the `WindowKeys` builtin `overPage` adds; a key for the
  whole window goes in `windowKeys` and in the `shortcuts` table, which Ctrl+/ shows.

## Theme

- **The theme is package state** (`applyTheme`): it rewrites the colors in `themed`. A test that turns the
  light theme on turns it off in `t.Cleanup`, or every test after it runs light.
- **The light theme is a text replacement** over the generated UI (`lightSource`): a color that must keep
  its own theme (a theme preview) is written in capitals, which the replacer leaves. A color with no letter
  (`#1a1614`) cannot escape that way.
- **The system theme is read once**, when the window opens; a change of the system's with the window open
  shows at the next start.

## Store and MCP

- **Every page shares the board's coordinates**: a free note is on all of them at the same place, which on a
  page far from it is out of sight; Fit frames the screens, not the notes.
- **A note's place lives in its source**: moving or editing a note in the window rewrites its declaration
  and drops the comments above it.
- **`edit_item` refuses a rename that leaves a goto behind**; `rename_item` is the one that carries the
  gotos, calls, notes and journeys along.
- **A screen a journey starts at or goes to cannot be deleted** before the journey is, as one a goto leads to.
- **The window serves MCP from its own connection** (`serveMCPHTTP`): the window learns of a write by
  SQLite's `data_version`, which only moves for another connection's writes.
- **What the user has seen is a print of each item** (`seen.go`), kept in `projects.seen`: whatever differs is told as
  the model's, so a `gockup import` from a terminal is too. Its way of hashing must not change, or every screen of
  every project shows as changed once. Assets are left out: a new icon marks nothing.
- **One window a port**: a second window on the same address cannot serve MCP and says so in its status;
  give it another `-mcp`.
- **Claude Code and Codex are written by their own commands** (`agents.go`), Codex read by it too: Claude Code
  rewrites `~/.claude.json` while it runs and would lose an edit, and Codex's settings are TOML. The others' JSON is
  edited in place (`jsonc.go`), comments and order kept; one that does not parse is refused.
- **An agent is on the computer when its command is on the PATH**, the window's or the user's shell's (or its app is
  in `/Applications`, for Cursor): a Cursor run from an AppImage is not found.
- **A settings directory moved by a variable** (`CLAUDE_CONFIG_DIR`, `CODEX_HOME`, `XDG_CONFIG_HOME`) is followed
  only when the window was started with it: from the desktop's launcher it often is not.
- **An SVG stroke under a transform that scales, inside the file, has the wrong width** (`scaleStrokes`): oksvg keeps
  the transform to itself, and only the scale to the size drawn is counted.
- **An SVG that uses a gradient before its `<defs>` is refused** ("cannot read color string url(#…)"): oksvg reads
  in one pass. Some colored variants of icon sets are written so; moving the `<defs>` first is enough.
- **A new MCP tool is unseen until the client reloads**: the server restarts itself on a source change, the
  client's tool list does not refresh.
- **The changelog the window shows is the `CHANGELOG.md` it was built with** (`changelog.go`): a version is a
  `## [0.6.2] - 2026-12-04` heading, as `task release` writes it; one written otherwise is not shown, Unreleased
  included. The dialog after an update is told by `changelog-seen`, set at the first start: a gockup older than it
  never wrote it, so the update that brings it shows nothing.
- **The sidebar's width is not kept**: it is back to 270dp at every start.
- **The layers' step is worked out from widths written twice** (`layerChrome`, `sideTreeInset` in `layers.go`): they
  copy `LayerRow`'s and `SidebarTree`'s insets in `app.gockup`. Change those and the deepest name gets more or less
  than its 100dp. The sideways scroll bar sits under the tree's last row, not at the sidebar's foot: a long tree
  shows it only once scrolled down.
- **Export and import dialogs need xdg-desktop-portal on Linux** (`gioui.org/x/explorer`): without a
  portal the status shows the D-Bus error and nothing is written. The file picked to import must be a file
  on disk: its assets are read from beside it.

## Design systems

- **On macOS a build of design systems runs from the cache, out of `gockup.app`**: once one is added, the Dock
  may show the window without the icon.
- **The packages are not signed by a known developer**: one downloaded with a browser is stopped by Gatekeeper
  or SmartScreen; `install.sh` takes it with curl, which leaves no quarantine mark.
- **`go install …@version` does not install gockup**: its `go.mod` replaces `gioui.org` with the lichdotdev
  fork, and Go refuses that for a module with replaces. It comes as a release binary, or from a checkout,
  which must stay: a build of the installed design systems compiles gockup from it.
- **A release binary must be stamped with its exact tag** (`gockup version`): a build of design systems fetches
  that version of gockup. One built with a file too many in the checkout is stamped `+dirty` and cannot add a
  design system; the release pipeline checks it.
- **Every installed design system compiles into one build, on one `go.mod`**: they share a version of every
  module, Gio included. A design system's `replace` wins over gockup's (its fork of Gio, say); two design
  systems replacing the same module differently cannot be installed together, and `add_design_system` says so.
- **An adapter's `replace`s are copied into the build** (Go does not inherit them), local paths made
  absolute; a design system fetched by module path brings none of its own.
- **A design system fetched by module path stays on the version it was added at**: its source is recorded with the
  version `go get` came out with, and only adding it again moves it. One recorded unpinned, by an older gockup, is
  pinned the next time it is added.
- **The installed list is per machine** (`design-systems.json` in the user config directory), not per
  database: `task dev` on its scratch database sees the same design systems and hands over to the same build.
- **The build follows its sources by fingerprint, not by watch, for gockup's own checkout**: the window in
  use restarts when an adapter changes, never when gockup's source does; `task install` and a new start
  pick that up.
- **A build's error hides only the credentials in a URL** (`https://user:token@…`, a private GOPROXY's): it goes to
  the model over MCP, and any other secret go prints, in a path or a header, goes with it.
- **A go command of a build is stopped when it runs too long**: ten minutes for fetching (`go get`, `go mod tidy`),
  twenty for compiling. A first build on a very slow connection or machine can hit that; Rebuild tries again.
- **Two processes building at once each build in a directory of their own** beside `gockup/build`, and the last
  to finish puts its binary there. Of two that built different lists, the binary and the `fingerprint` beside it
  can come from different builds, which only a next build puts right. A build whose process was killed leaves
  its directory for a day.
- **Rebuild and Remove act on the whole build**: every installed design system is compiled again and the
  window restarts. One that fails puts all of them on the last good build, with that same compiler line.
- **The last good build is a whole gockup, not only its design systems**: it is opened only when it is of
  the release started or, for a gockup from a checkout, newer than its file, or an update of gockup would
  be undone. After one, an adapter that does not compile leaves material alone.
- **A `.gockup` file does not say its design system**: `import` takes the first that draws it without errors.

## Mockups

- **The mockup project lives in the user's database** (`~/.config/gockup/gockup.db` on Linux),
  outside git, served by the installed window: a new or changed MCP tool reaches it, and the mockups,
  only after `task install`.
- **The light mockups are copies** (`Light…` fragments, "… – light" screens), made with the same color map as
  the window's theme: a change to a dark fragment does not reach its light twin; change both.

## Updates

- **The checksum is the release's own** (`checksums.txt`, from the same place): it tells a broken download, not a release
  published by someone else. Nothing is signed. The new gockup must also start and tell the version it is for.
- **The gockup updated is the one the user installed** (`baseBin`), which the environment carries to the build of design
  systems that runs in its place. That build is made again for the new version when it opens, with no window till it is
  done.
- **Windows keeps the replaced binary** as `gockup.exe.old` until the next start, and its list of installed programs keeps
  the version of the installer. On macOS the whole `gockup.app` is replaced, for its signature.
- **Only Linux's launcher stays as installed**: an update brings the binary, not the `.desktop` file nor its icon.
- **GitHub answers 60 questions an hour to an address** with no account: many windows behind one can be told 403.

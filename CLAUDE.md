# gockup

`gockup` mocks up Gio apps with the user's **real** design system: a `.gockup` DSL, projects kept in
SQLite, a Gio desktop window that is itself a gockup screen, and an MCP server so a model writes and renders
mockups. It is a library: each design system builds its own binary (`cmd/gockup-material` is the example).

**This file is instruction, not documentation.** What the project *is* lives in the code, `README.md` and
`docs/`; never restate it here.

## Where things are written down

- **Deliberate limits and the traps they set**: `docs/ceilings.md`. Read it before touching rendering, the
  board, input handling, the theme or the store. A change that sets a new trap or closes an old one moves
  that file in the same commit.
- **How the window looks and behaves**: `DESIGN.md`. Read it before drawing or changing UI; a decision the
  user makes lands there in the same commit, before the code.
- **Writing mockups of many screens**: `docs/AUTHORING.md`.
- **Every task**: `task --list`. `task dev` runs the window on the dev database `.dev/gockup.db`, away from
  the user's own; `task dev:mcp` is the MCP server on it.

## Workflow for a UI change

1. Mock it up first in the `gockup` project of the dev database, through the MCP tools, as a user would:
   options side by side with the current UI, or a before and an after. Every mockup in **both themes**: the
   light one beside the dark one, in the same page.
2. Render each with `render_screen` and look at it before showing it.
3. Implement only what the user approved; delete the mockups of the options not chosen, so the project
   holds the UI as it is.
4. Lay the project's boards out as the user's journey (`DESIGN.md` › Journey layout) and keep its folders
   and names readable: one folder per flow, screens named "Area – state".

## Rules of the codebase

- The app's UI is generated gockup source: fragments in `app.gockup`, screens written by `app.go`. A color
  written there needs its light one in `lightColors` (`theme.go`); `TestEveryAppColorHasALightOne` fails
  otherwise.
- A Go-side color the window paints joins `themed` in `theme.go`, or it stays dark in the light theme.
- No new dependency without asking. The system theme is read by shelling out to tools the OS ships
  (`gdbus`, `gsettings`, `defaults`, `reg`) for that reason.

## Local gate (before every commit)

- `gofmt -l .` and `go vet ./...` clean.
- `go test -race ./...` green. The GPU tests run headless (EGL on Linux).
- Changed what the window draws? Render the window headless and look at the PNG, in both themes; the
  user's look in the real window is the one to trust.
- `LOOP_LOG.md` never goes in a commit. Push only when the user asks.

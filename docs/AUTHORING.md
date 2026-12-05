# Authoring complex mockups

What a mockup of more than one screen needs, learned building lich's screens with its native kit.

## Lay the project out

- A project's **fragments** are its component library (Window, Sidebar, SessionRow, MenuItem…): every screen
  of the project sees all of them, no import needed.
- A screen per **state** of a flow (Session → Menu → Confirm); `goto="Screen"` on the node you would click
  links them, so the app walks the flow; `goto=back` on a back arrow or a Cancel opens, while a journey is tried,
  wherever the user came from.
- A state the user should see on the board, or that looks like another screen, is a screen of its own. One that keeps
  what was typed (a field's error, an open menu, a step of a form) is a `state` with `When` and `set` in the same screen:
  going to another screen starts its fields empty.
- A **journey** per thing the user came to do (`journey "Create account" from="Login" to="Welcome"`). The board
  shows the shortest way there: `via="Register"` takes it through a screen that one skips. Trying it
  tells the clicks that did nothing and the screens no click opens: link every step, the ways out too.
  The model tries it with `try_journey`: ask it to book, sign up or give up halfway, and to tell where it got stuck.
- `theme=light` on a screen draws it in another look of the registry; copy a screen to compare both.
- Files are for versioning: `export` writes a project as one `.gockup`, `import` reads one back (its own
  `import "lib/…"` lines inlined). Outside a project, a library file shared with `import` still works.

## Fragments

```
fragment SessionRow name="" meta="" tone=pass selected=false {
  Row selected=$selected { StatusDot tone=$tone Text text=$name weight=1 Text text=$meta size=xs }
}
```

- Every parameter has a default, which is also its documentation. An enum default is an identifier
  (`tone=pass`), not a string (`tone="pass"`): the value is passed through as written.
- `Slot` is where the call's children go; it may repeat or stay empty.
- `weight` and `goto` on a call land on the fragment's root, so a fragment stretches and links like a node.
- An error inside an imported fragment names its file; a value passed in carries the caller's line.

## Layout, and Gio's surprises

The builtins follow CSS where Gio does not:

- `Flex align=stretch` fills the cross axis; any other `align` hands children **no** cross minimum, so
  `align=end` works even inside a stretched parent (Gio would pass the minimum on).
- `Center` fills only what it is made to fill (the screen, a `weight`, an `align=stretch`), as in CSS;
  elsewhere it is as big as its child. `axis=horizontal` keeps its child at the top, the reading column of
  Settings and chat (`Center axis=horizontal weight=1 { Sized width=560 { … } }`).
- `Sized width= height=` fixes a region (a 260dp sidebar); without it a fill-the-space component takes all.
- `Overlay align=nw { base Inset left=230 top=60 { Popover … } }`: an open menu, a dialog or a toast over a
  screen. The first child sets the size; Inset moves an overlay off its edge.
- Components that fill the space given (an island, a code view, a diff, a tree) need a `weight` or a `Sized`
  inside a Flex, or they take everything.

## Working with the model (MCP)

1. `list_components`: the syntax, the themes and every component with its props and docs.
2. `list_projects` / `create_project`, then `write_item` per screen or fragment; `edit_item` (a unique
   snippet) for changes, not a full rewrite.
3. `render_overview` to see the whole flow on one image; `render_screen screen=…` for one screen at 2x.
4. Warnings are design rules (buttons in a row share a size…): the file is written, fix them anyway.

Keep the projects window open: it follows every write, and rebuilds itself when the Go code changes.

## Wiring a design system

`gockup.Registry` is all of it:

| Field / call | For |
| --- | --- |
| `Register(name, Component)` | an adapter: props with types, defaults and docs, a `Layout` |
| `State[T](c, init)` | widget state kept across frames and reloads; re-seeded when the node's props change |
| `c.Provide` / `c.Lookup` | hand a value to a subtree: a surface's theme for widgets that composite on it |
| `Prop.Check` | vet a string the type cannot (an icon name) |
| `Background`, `Themes` | the screen's ground; named looks a screen picks with `theme=` (`ThemeKey`) |
| `Rules` | the design system's conventions as warnings |
| `Settle` | real time a render waits for widgets' background work (code highlighting) |

A design system's widgets that animate in are caught by the render, which lays out a frame, moves the clock
a second and keeps the next one. `render_screen` with `at` keeps another moment, and with `frames` several of them
side by side, to look at the animation itself.

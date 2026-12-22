# Design

The decisions behind the gockup window's UI. Change one here first, then in the code.

## How the UI is made

- The app's UI is a gockup screen: [app.gockup](app.gockup) holds its fragments, `app.go` writes the
  screens that use them. Colors live in `app.gockup`; the few the generated source needs are constants
  in `app.go`.
- A change to the UI starts as a mockup in the `gockup` project (the user's database), written through the
  MCP tools as a user would, in both themes: the light one beside the dark one. Options go side by side with the current UI for comparison, a before and an
  after for a single direction. Options not chosen are deleted; the project keeps only mockups of the UI
  as it is.

## Look

Dark, quiet, one accent. A mashup of mixmusic, Pomodoist, VoiceStudio and Lody, laid out like Figma's
UI3: the board runs under everything and the rest floats over it.

### Colors

Coral on warm grays. The grays lean to the coral's hue, never to blue; purple is godemirror's. The error is
a pink and the warning a yellow, so neither reads as the accent.

| Role | Color |
|---|---|
| Window and board ground | `#13100e` (board), `#0e0b0a` (pages) |
| Floating surface: cards, pills, panels | `#1a1614`, border `#302824` |
| Toast surface | `#231d1a`, border `#3a302b` |
| Text | `#fbf3ee`; secondary `#bbaca3`, `#9c8d84`; muted `#80726a`, `#6f625b` |
| Accent: the selected frame, open tab, main button | `#ff5f3d`, a coral |
| What is selected: row, page, active tool | fill `#3a2019`, text `#ff9a80`; a row under another selected one, or a layer, `#2a1a15` |
| Screens | `#4db5ff` |
| Components | `#ffab5e`, an apricot |
| Images | `#34e08f` |
| Valid, changed by the model | `#34e08f` |
| Warning | `#ffcf4a` |
| Error | `#ff4d7d` |

A status color tints its own background at `1f` alpha (the status pill).

### Light theme

Every dark color has a light one that takes its role (`lightColors` in `theme.go`, the one place they are
listed): ground `#f7f1eb` with `#dbccbf` dots, white surfaces with `#ebe0d7` borders, text `#241a15`,
`#5e4c43`, `#948177`, the accent a deeper `#d93d1f` for contrast on white. Frames, and the screen
presented or tried, get a hairline `#ebe0d7` edge, or a white or cream one is lost in the light ground. The theme follows the system's (read when the app opens) until
the user picks Light or Dark in the settings; System, the default, follows it again.

### Shape

- Everything that floats is rounded: cards 16dp, the inspector 14dp, rows 8dp, frames 12dp of the
  screen's dp (they scale with the zoom).
- Pills (radius 999) for controls on the board: the top bar's two pills, the status, the inspector button,
  the tool bar, the zoom bar, the toast.
- Controls side by side share a height: the status and the inspector button are both 30dp.
- Borders are 1dp; outlines of frames 2dp.
- Floating things keep 10dp off the window's edge; content keeps room inside its pill (6dp at least), never
  touching the border.

### Type

Sans-serif everywhere; Go Mono only for source in the inspector. Section titles in small bold caps at
11sp.

## Layout

- **Board** under the whole window: subtle dots (`#463a34`) that light up in the accent around the
  pointer (the flashlight), over the bare board only: never over a frame or anything floating (the
  sidebar, the pills, a menu, the toast, the inspector). Fit, focus and the zoom buttons leave out what the sidebar and the top bar
  cover.
- **Sidebar**: a floating card on the left, 270dp wide until its right edge is dragged (220 to 480dp; the
  board, the crumbs, the toast and the context menus follow it). Back link, project name, then the tabs.
- **Top bar**: two floating pills, the crumbs (Projects / project / item) on the left beside the sidebar,
  the status and the inspector button on the right.
- **Inspector**: a floating panel under the status pill, closed until asked for (the button or the
  status): the problems, then the selected item's source. A component selected shows over its source
  what uses it, USED IN · N: the screens, then the components, that call it in their own text (one used
  through another counts for that one), "×2" for more than one call; a click selects it. None: "Used
  nowhere".
- **Tools and zoom**: pills in the bottom right corner.

## Design systems

- **The icon** opens the home's head, 52dp, as tall as the titles and the line under them; each theme has its
  own (`appicons/logo-dark.svg`, `logo-light.svg`, the same as `site/icon-*.svg`). The desktop's, on a dark
  tile, is `packaging/gockup.svg`.
- **The home has two tabs**, its titles: Projects and Design systems, a coral line under the open one.
  Import and New project are on Projects only. Design systems are not a setting: they never go in Settings.
- **The Design systems tab** is the projects' grid, a card each: name, components and projects drawn with it,
  where it comes from, its state: Ready; Ready, last good build, in amber over the compiler's first line,
  when its source stopped compiling and it draws as it last did; Did not build, in red, when it draws
  nothing. With a last good build running a notice on both tabs says so. An added one has
  Rebuild and Remove, which asks for a second click; the built-in one has a "Built in" tag and neither.
  Until gockup restarts a removed one says "Removing…". Under the grid, "Add your design system": the
  sentence to give the model, with Copy.
- **New project** opens a dialog: the name, focused ("Untitled" when left empty), and the design systems as
  radio rows with their source and components, the user's own before the built-in, the first picked. One
  design system shows alone, picked. "Manage design systems" goes to the tab. Enter creates, Esc, Cancel or
  a click outside closes; a name taken is told in the dialog, which stays open.
- **A project card** ends its detail with its design system ("11 screens · 19 components · lich") when
  there is more than one.

## Export and import

The system's own dialogs pick where (xdg-desktop-portal on Linux); a dialog closed without a pick does
nothing; what was done, or why not, shows in the status.

- **A screen as a PNG**: Export PNG in its menu, or Ctrl+Shift+E with it selected; the save dialog, named
  for the screen. 2x, as `render_screen` draws it.
- **A page as PNGs**: Export page as PNGs in the menu of its head (a right click on it, which fills the head
  as a row's menu fills its row); a folder picked,
  and in it a folder named for the page, a PNG a screen.
- **A project as a `.gockup` file**: Export on its card, on the projects page; a folder picked, and in it
  the file and its assets beside it, as `gockup export` writes them.
- **Import**, beside New project: a `.gockup` file picked, with the assets beside it, becomes the project
  named for the file, which opens; one changed since its last import or export is left as it is and the status says so.

## Present

The ▶ button in the top bar, or P, with a screen selected: that screen alone on the dark ground, live,
centered, scaled down to fit and never up. Its gotos navigate; ← and → and the chevrons of the bottom pill
(name, "i / n") go through its page in the board's order and stop at the ends. Esc, or the "Back to the
board" pill, comes back with the last screen presented selected.

## Trying a journey

Present shows screens; trying a journey is using the app, to find where it fails. They stay two modes.

- A journey is in sight on the board: a flag with its name over the screen it starts at, and the route mark in the
  title of every screen one goes through. Nothing has to be opened to know it is there.
- A click on the flag **lights** it, the board staying where it is: its screens outlined in coral and numbered, a ring
  around what is clicked on each, the arrow leaving from it, and the rest dimmed, with no other arrows. The way is the
  shortest to the journey's end, through the screen it is `via` if it names one; one with no end lights every screen its start leads to, with no numbers. The
  selected frame, when not on the way, is outlined in gray. A second click or Esc turns it off.
- The lit journey has a bar at the board's bottom left: name, how many screens, "Try it". The flag's ▶ tries it too.
- The sidebar's **Journeys** are listed only when asked for, by the route button beside ▶, J, or a route mark, which
  also lights the journey. They stay under the tree, over Settings, and scroll past 280dp. The lit one has its steps
  ("1 Login · Create an account"), a click on one going to it, a pencil and a bin; one no click leads to the end of
  says so in yellow. "New journey from Login" makes one from the selected screen, its name ready to be written.
- The window is the app, live and alone, as Present draws it, and the path in the sidebar's place: each screen gone
  through, numbered, with what was clicked on it, the one it is on in coral. The last 8 are listed.
- The bottom pill has a step back, the screen's name, start over, and the route button, which hides the path and
  stays as it was left. There is no next: only the app's own links lead on.
- What is typed stays on the way back; starting over clears it. A step back undoes the step, the app's own back
  (`goto=back`) is one more.
- A click that changes the screen's state (`set`) is a step too, on the same screen: "With error=yes: you are here", and
  the state beside the screen's name in the bottom pill. Only what is not as the screen starts is told. The state lasts
  from a screen to the next; a step back undoes it and starting over clears it. The board and Present show every screen
  as it starts.
- At the end, the journey's `to` or a screen nothing leads out of, once through its `via`, the path says "Got to Welcome in 4 steps" and
  **what it showed**: the clicks that did nothing, in yellow, and the screens of its pages no click opens, in blue.
  Three names at most, then "and 2 more"; with neither, one green line says so.
- Esc goes back to the board with the screen it was on selected.

## Settings

- Settings is a row at the foot of a project's sidebar, under a rule, there whatever the list's length (the
  rows scroll above it); on the projects page, a gear beside New project. Either opens the settings over the
  view it was opened from; the arrow before the title goes back to it.
- Laid out as a project: the sections are rows in the floating sidebar, under "← Settings"; the open one
  fills the rest of the window as a card titled level with the sidebar's title. The ground is the plain
  one of the pages: the dots are the board's alone.
- The sections are Appearance, MCP, Updates and Changelog. A part of a section is its name at 15 over a line at 12, then what it holds.
- Theme is a selector of the app in miniature in each theme (ground, sidebar, top bar, a frame), System
  showing both, overlapped; each preview keeps its own theme's colors whatever theme shows it.

## Updates

- Settings › Updates is a card with the version in use, a green check and when gockup last looked, "Look now" at its
  right. With a newer one out it is that one, in coral: what is new, six changes at most from the release's notes, and
  "Update and restart". The section's row has a coral dot till then.
- Updating shows the megabytes and a bar, and can be cancelled. gockup then restarts where the user was. One that fails
  says why under the card and leaves gockup as it was.
- **gockup replaces only what it installed.** From the AUR or Homebrew the card gives the command to copy, in the button's
  place; where it cannot write, "Download" opens the release; built from source, it only says so.
- The projects page tells of a new version once, over the projects: "Not now" closes it till the next one.
- It looks once a day, when it opens. The switch at the foot of the page turns that off; "Look now" still works.

## Changelog

- Settings › Changelog is every version, the newest first, from the `CHANGELOG.md` gockup was built with: its number,
  its date, the one in use marked "in use", then its changes under Added, Changed, Fixed, a rule between versions.
- The first start of a newer version opens **gockup is now 0.6.2** over the page it opens on: the versions since the one
  the user had, laid out as in Settings, scrolled past four changes; "Got it" closes it, and it is not shown again. Not
  on the first start of all, nor of a build from source.

## Agents

gockup sets up its own MCP server: nothing else does, the install script included.

- The first start that finds an agent without it opens **Connect your agents**, a 560dp dialog: a row each, its
  mark in a 32dp tile tinted with its color, its name over the settings file, a coral checkbox, all picked. Nothing
  is written before "Connect 4". Then each row tells its state, the title how many were connected, and the one thing
  left to do is said: restart them, and what to ask.
- gockup asks about an agent once. One installed later is a row over the projects, "opencode is on this computer
  now", with Connect and Dismiss, not the dialog again.
- Settings › MCP lists the agents on the computer: Connected (Disconnect beside it), Old entry in amber, when it
  starts a gockup that is gone (Update), Not connected (Connect). The ones not there are a line under the list. Any
  other agent has the command and the window's address to copy. With none found, the section says which it looks for.
- One that fails keeps its row, why in pink under the name, with "Copy the entry" and "Try again"; its settings stay
  as they were.
- The marks are Lobe Icons' (`appicons/agent-*.svg`, MIT), in the brand's color, the same in both themes; a black or
  white brand takes the text's.

## Sidebar

- Two tabs, **Pages** and **Assets**, plain text with a coral line under the open one. Pages holds the
  screens; Assets holds the components and the images, each a section.
- In Pages, the groups are pages, as in Figma: Overview on top, then each group with its count. A click
  on a group's name enters it and the board shows only its screens, framed; the chevron only folds its
  rows. Selecting a screen in the sidebar opens its group's page, and one in no group opens Ungrouped; a
  click on a frame on the board leaves the page as it is. The crumbs show the group entered. The open
  page is a coral pill, and the selected row under it a lighter one.
- Folders, the screens' and the components' groups, start closed; selecting an item, from the sidebar or the
  board, opens its folder once, and the user can close it again.
- In Assets, the components' groups are sections with a small caps title that fold. Items in no group go
  under Ungrouped, shown only when there are groups.
- A row: kind icon in the kind's color, name. The selected row is a coral pill and shows its menu's
  `⋯`. An item with problems paints its icon red or yellow.
- A row is reordered by dragging it (screens and components; images stay in name order): it fades while a
  2dp coral line shows where it drops, before or after the row under the pointer; dropped on a group's
  head it goes first in that group, dropped among another group's rows it moves to that group. One change
  for Undo.
- A row's actions (rename, duplicate, move to a group, new group, delete) are a context menu: from the row's more button or a
  right click, floating 8dp past the sidebar's edge, level with the row, over the board. Esc or a click
  outside closes it, and that click still does what it was on (a right click on another row opens that
  row's menu). Delete asks for a second click with the menu still open. A right click never follows a
  goto and only opens the menu: the selection, the board and the page stay as they are; the row it was
  on gets a quiet fill while its menu is open.
- Duplicate (or Ctrl+D on the selected item) adds "Name copy" (a component "NameCopy") right under the
  original, in its group; a placed screen's copy goes right of it on the board, and the copy is selected.
- Renaming happens in the row itself: from the menu's Rename or a double click on the name, the row turns
  into a field of its size with the name selected. Enter keeps the new name, Esc or a click elsewhere
  drops it. A screen's gotos, a fragment's calls and an image's srcs follow the new name, in one change
  for Ctrl+Z. A double click on the project's name over the tabs renames the project the same way.
- The selected screen opens in its layers under its row, as Figma's tree: the nodes as written in the
  screen, a fragment call one layer in the components' apricot with what was written inside it as its
  children, the others with `#`; beside each, its text (or another prop that names it) in a fainter gray.
  The chevron folds a layer's children, the one left of the screen's row the whole tree (the root has
  none of its own); a click on a layer gives it a faint coral fill and outlines it
  in coral, 2dp, where it is drawn on its frame; a second click lets it go.
- A layer is 16dp in from its parent while the deepest one keeps 100dp for its name; a deeper tree takes a
  smaller step, down to 5dp, and past that the layers scroll sideways (Shift+wheel or the touchpad), with a
  3dp bar under the last one. The rows above them stay put.
- Pages shows as a list or as a grid of previews (the board's snapshots), switched beside the tabs.
- Under the project's name, a search field with its `Ctrl K` keycap opens the quick search.

## Overview

What a project with groups opens on, and what its name in the crumbs goes back to: its pages as cards, not a
board of every screen, which a large project never fit at a size that reads. A project with no groups has no
overview: it opens on the board, with every screen.

- Three cards a row, scrolling under the top bar, on the board's ground without the dots. A card is the
  page's first four screens, 16:10 (a phone's shows its top), its name, how many screens it has and when one
  was last edited. The pointer over it outlines it in coral; a click opens the page.
- A page the model changed is outlined in green and says "3 changed by the model", with the green dot, until its
  changed screens are selected.
- Over the cards, while there are any, a strip names the pages the model changed, four at most, each with how many
  screens and a click to open it: their cards can be far down. "Mark all as seen" at its right takes every mark off.
- Nothing is selected on it: no row but Overview is filled, and there are no tools, zoom or Present; the
  journeys are the project's, so their button stays, and lighting one opens its page.

## Dialogs

A dialog opens over the whole window, behind a veil (black at 40% in the dark, `#241a15` at 15% in the
light); a click on the veil or Esc closes it and does nothing else.

- **Quick search** (Ctrl+K or the sidebar's field): a 560dp box near the top, the field over the results
  in sections, Screens, Components, Notes, 6 each at most. The typed part of a name is bold; names starting
  with it come first; with nothing typed it lists the screens. The arrows move the coral pick, Enter or
  a click goes to it: a screen or a component is selected and centered, a note goes to its screen.
- **Shortcuts** (Ctrl+/): every key of the window, by what it acts on, in two columns, each key a keycap.
- Esc closes what is open, innermost first: a dialog, the note being written, a rename, a menu, the
  settings.

## Board

- Frames are titled above, rounded, the selected one outlined in coral. A title is cut with an ellipsis
  at its frame's width, and left out when it would fall on another frame.
- A screen with no place of its own takes the next free spot of the rows, around the frames dragged
  somewhere, so no frame lands on another; dragging one over another stays the user's call. Frames keep
  a tenth of the widest screen apart across and a fifth of the tallest down; a row holds four of the
  widest.
- Tidy up (the zoom bar, Ctrl+Alt+T) lays the frames out as the user's journey, one change for Ctrl+Z:
  the screens a goto leads to in the column after, left to right from the first screen; a screen's states
  ("Login – error" of "Login") in rows of three under it; screens on no journey in rows under the rest.
  A page is laid out from where its frames start.
- The flow is on the board, under the frames: an arrow from each screen to every screen its gotos
  open, once per target, a dot where it starts and a head where it ends, 2dp. From frame edge to frame
  edge along the line between their middles; one that would cross another frame arcs over the row going
  right and under it going back left. Two screens leading to each other get two arrows, side by side.
  The selected frame's arrows, both ways, are coral; the others gray (`#6f625b`, `#ab988d` light).
  A screen that four or more on the board lead to is navigation: the arrows to it show only from the
  selected frame, or a bar every screen repeats would bury the flow.
- A frame is never drawn blurred: zoomed out it draws from a snapshot at the zoom's scale. Till that one
  comes it draws from its full size snapshot, shrunk, never from a smaller one stretched; a frame or two are
  laid out live instead. With neither ready, as a project opens, a frame is its bare ground. Frames up to
  half a window away are ready before a drag brings them in. From 100% up, where few fit the window, it is
  always live. A frame that is live but not selected takes no clicks itself: a click selects it.
- While the board is panned, zoomed or a frame dragged, nothing waits for a sharper drawing: a frame draws from
  the snapshot it has that is big enough, and a live one, the selected or any from 100% up, from a picture of
  itself, its motions stopped. The sharp snapshots and the live frames come back as the gesture rests, 150ms
  after its last step.
- Tools as in Figma: Move (V) drags frames and, on the bare board, draws a box to pick them; Hand (H, or
  Space or Ctrl held, or the middle button, or scrolling) pans; Note (N) places a note. Each tool shows its
  name and shortcuts in a tooltip, above it; the top bar's open below, where there is room.
- Frames are picked together by Shift+click (on a picked one, it leaves), by the box (the frames it
  touches; with Shift, added) or Ctrl+A (the page's); Esc or a click on one frame goes back to one. Each
  picked frame is outlined, the whole of them in a coral hairline 4dp out, the crumbs say "3 screens",
  their rows are filled (the menu and the layers stay the last one's). Dragging one moves them all, one
  change for Undo. The align bar floats left of the tools: the count, then align left, center, right,
  top, middle, bottom by the outermost frames, and spread across or down (three or more) keeping the
  outermost where they are and the gaps even; each one change for Undo.

### Journey layout

A board reads as the user's journey, left to right. Tidy up approximates it from the gotos and the names;
a model lays it out on purpose with `list_places` and `place_screens`.

- **Columns are steps.** A screen sits left of the screens it leads to, one column per step.
- **The top row is the main path**, the journey the user takes most (Home → Project → a group).
- **Under a screen, its states**: the same screen looking otherwise, with no click to get there (the
  pointer's flashlight, a change by the model, loading, an error).
- **In the next column, its destinations**: where a click on it leads, the main one on top, side branches
  (a tab, a panel) below it.
- Columns keep twice the frames' gap apart (256dp for 1280 wide screens), rows a fifth of the height
  (160dp for 800 tall), so steps read apart from states and every title fits.
- Ctrl+Z undoes and Ctrl+Shift+Z redoes, back to when the project was opened: screens, components,
  places and images, a deleted image's bytes included while the history still holds it. With the cursor in a
  text field, they and Ctrl+A are the text's, as the letters and the space are: no shortcut of the board's.

## Notes

Context on the board, for the user and for the model: why a screen is the way it is, what is still to do.

- A note is a card (`#231d1a`, border `#3a302b`, 12dp corners, 220dp wide) with its text always in sight:
  its status on top, the text, then where and whose it is ("On Login · you, Dec 1"). It scales with the
  zoom, as the frames do.
- Pinned to a frame it goes where the frame goes; free, it stays where it was put on the ground, on every page. Dropped on
  a frame it pins to it, on the ground it comes loose. Deleting a screen deletes its notes with it.
- Three statuses: To do (`#bbaca3`), In progress (`#ffcf4a`), Decided (`#34e08f`), a dot and the name in
  the status color. A frame's title shows the most open status of its notes (In progress, then To do,
  then Decided) as a pill tinted at `1f`, when it fits beside the title.
- The Note tool, then a click on a frame or the ground, opens a new note there and goes back to Move. The
  card itself turns into the field, outlined in coral (280dp wide, for the statuses side by side):
  the statuses to pick, the text with the cursor, where it is. A click outside keeps it, Esc drops it, an
  empty one is dropped. Enter is a new line.
- A double click on a note opens it the same way, with Delete where Esc was; a click selects it
  (coral border) and Delete or Backspace deletes it. Every change is one Ctrl+Z.
- The model writes notes through MCP like any item, stamped as the model's; it reads a screen's notes with
  the screen.

## What the model changes

A change from outside the window (the model through MCP) shows:

- a toast pill at the bottom of the board: "The model edited **Register** and 2 more", with an Undo that
  takes the whole batch back; a click on its text goes to the item it names, a note's screen for a note,
  nowhere for one deleted; it goes away 5 seconds after the last change, or as soon as the user changes
  something;
- a green outline on each changed frame, and on the frames that use a changed component;
- a green dot on the changed item's row, on the rows of the screens that use a changed component, and on their
  pages' rows, open or closed.

The outline and the dot stay until the item is selected, or "Mark all as seen" is clicked on the overview. They are
kept by project: changes made with another project open, or with gockup closed, wait there. The project's card on the
projects page tells them, in green in place of its date: "5 screens changed by the model". The user's own changes
are never marked.

The model has a pointer on the board (board_motion.go), as a person in a shared Figma file, green, with the agent's name
under it ("Claude Code", "Codex"; "Model" for one gockup does not know):

- it goes to each thing an edit changed, as smooth as the user's own, in 320ms to 700ms by how far it is, and stands
  there 700ms: a green ring closes round it and the change comes, over 200ms; what it has not got to yet still shows as
  it was. An edit that moved the rest of the screen comes whole at the first stop;
- a new screen fades and grows in empty, from 94%, in 250ms, then is made part by part, from the top down, each as the
  pointer gets there; it stands 280ms at each, with no ring;
- a screen has six stops at most: past that, changes near each other are one. Twelve wait at most, and the changes past
  them, or out of the window, show at once;
- after the last it waits 3 seconds for the model's next write, then fades.

Nothing else moves: the outline stays as above and the toast has its pencil. The window draws every frame only while the
pointer goes or a change comes, never while it stands. Meanwhile the live frames are pictures, unless the user is at one
or it has a loop, and what can wait does.

The model writes a screen whole, in one write: the building the pointer shows is told after it.

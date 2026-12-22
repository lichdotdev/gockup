package gockup

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"gioui.org/f32"

	"github.com/lichdotdev/gockup/dsl"
	"github.com/lichdotdev/gockup/store"
)

const mcpProtocolVersion = "2025-06-18"

const fileExt = dsl.FileExt

// defaultRenderScale is pixels per dp for render_mockup; 2 keeps text legible to the model.
const defaultRenderScale = 2

const syntaxReference = `.gockup syntax:

screen "Name" width=360 height=640 theme=dark {   // size in dp, defaults 360x640; theme is optional
  Component prop=value prop=value {    // braces only for components that accept children
    Child prop="text"
  }
}

- Each screen has exactly one root node.
- Values: "string", 12 or 1.5 (number), identifiers for enums and true/false. Colors are strings "#rrggbb" or "#rrggbbaa".
- weight=N on any child of a Flex makes it take a share of the free space.
- // starts a comment.
- Reuse with fragments, declared anywhere in the file. Every parameter needs a default; $name reads it;
  Slot marks where the call's children go:
    fragment Card title="" {
      Box color="#ffffff" radius=8 { Inset all=16 { Flex axis=vertical spacing=8 { H6 text=$title Slot } } }
    }
    Card title="Profile" weight=1 { Body1 text="..." }
  weight on a call applies to the fragment's root.
- A project stores each screen and each fragment as its own item (one declaration per write_item);
  every screen sees every fragment of its project, so a project's fragments are its component library.
- Groups are the sidebar's folders: a flow of screens, a family of fragments. In a file:
  group "Auth" { fragment Tab { … } fragment Field { … } }; in a project, write_item's group or group_item.
  A group only organizes: names stay unique across the project and every screen still sees every fragment.
- In a .gockup file, import "lib/shared.gockup" (relative to the importing file) brings in that file's
  fragments; its screens stay its own showcase. Importing such a file into a project inlines them.
- Use one screen per state you want to show (e.g. "Login", "Login – error").
- Image src="logo.svg" draws an asset of the project (.svg or .png; add_asset adds one); width or height
  alone keeps its aspect, color="#rrggbb" repaints a one-color icon.
- goto="Screen" on any node makes it open that screen when clicked in the app or preview, to walk a flow.
  goto=back, an identifier, opens the screen the user came from while a journey is tried.
- A screen can change by a click while a journey is tried, with no second screen for the state it goes to:
    screen "Register" {
      state error=no
      Flex axis=vertical spacing=16 {
        Editor hint="E-mail"
        When error=yes { Caption text="That is not an e-mail yet" }
        When error=no  { Button text="Create account" set="error=yes" }
        When error=yes { Button text="Create account" goto="Welcome" }
      }
    }
  state, first in the screen's body, declares the names and what each starts as. set="name=value" on any node gives one
  a value; When has its children only while the names it lists have those values. Nothing else: no expressions, and
  what is typed is not read. The board, and render_screen without state, show the screen as it starts.
- A motion is an animation, one item each, to try how something should move before it is built:
    motion "Grow in" dur=240 ease=out {
      at 0% height=0 opacity=0
    }
    When new=yes { SessionRow title="New" enter="Grow in" }
  enter="Motion" on any node plays it as the node appears: as its screen opens, or as a set makes its When hold.
  Keyframes move opacity and height (0 to 1), x and y (dp) and scale; a value a keyframe at 0% or 100% leaves out is
  the node's own there, so at 0% opacity=0 alone fades it in. height grows the space it takes, pushing what follows;
  x, y and scale move it over the others. dur is in ms (200 by default), ease linear, in, out (the default) or inout.
  exit="Motion" on a node inside a When plays it backwards as the When stops holding. setAfter="state=value" beside an
  enter gives the state that value once the motion ends, to chain steps: a row dragged to its place is a click that
  sets order=moving, a When order=moving whose rows move and setAfter="order=ba", and a When order=ba.
  loop="Motion" plays it over and over while the node is on the screen: a pulse, or a skeleton's shine with a band
  moved across a Box clip=true. The board and render_screen without at or frames show a loop at its start.
  hover="Motion" plays it on while the pointer is over the node and back as it leaves; press="Motion" while it is
  pressed. render_screen with hover or press (a point, in dp) draws the screen so.
  follow="Motion" followId="feed" plays it as far as the Scroll id="feed" has scrolled over its over= (dp, 100 by
  default): a header that shrinks as the list goes up. try_journey's scroll moves it.
  dragAxis=y (or x) dropAt=56 drop="order=ba" makes a node follow the pointer on that axis while pressed, drawn over the
  rest: let go dropAt dp along (negative for up or left) or further, it gives the state that value; short of it, it
  goes back. With an id, a follow with that followId goes as far as it is of its dropAt: the row it passes making room.
  try_journey's drag does it.
  Try it in a journey; render_screen with at and frames shows its moments on one image.
- Journeys are the ways through the app the user tries as if it were working, one item each:
    journey "Create account" from="Login" via="Register" to="Welcome"
  from is where it starts, to the screen it is meant to get to (left out, one nothing leads out of). The board shows
  the shortest way; via, optional, is a screen it must go through when a shorter one skips the point. Link every
  step with a goto: the journey tells the clicks that did nothing and the screens no click opens. try_journey walks it
  with your clicks: do it after linking a flow, and tell the user where you got stuck.
- Notes give context on the board, for the user and for you: why a screen is the way it is, what is
  still to do. One line each, on its own item:
    note "Why the eye" on="Login" status=decided x=40 y=600 text="The user asked for it in the review."
  on pins it to a screen (x, y from the screen's top left corner, in dp), left out leaves it free on the
  board; status is todo, doing or decided; text takes \n for a new line. read_item of a screen shows its
  notes: read them before changing the screen, and leave one when you decide something worth knowing.

Components:
`

type rpcRequest struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type content struct {
	Type     string `json:"type"`
	Text     string `json:"text,omitempty"`
	Data     string `json:"data,omitempty"`
	MimeType string `json:"mimeType,omitempty"`
}

type toolResult struct {
	Content []content `json:"content"`
	IsError bool      `json:"isError,omitempty"`
}

type mcpServer struct {
	sys *systems
	db  *store.DB
	// client is the agent on the other side, as it named itself.
	client string

	mu      sync.Mutex
	rebuilt string // binary to restart into, set by the source watch
}

// replayEnv names a file holding the request that arrived as the server was
// restarting into a new build; the new process answers it first.
const replayEnv = "GOCKUP_MCP_REPLAY"

// ServeMCP speaks the Model Context Protocol over newline-delimited JSON-RPC,
// letting a model read, write and render the projects in db.
func (r *Registry) ServeMCP(db *store.DB, in io.Reader, out io.Writer) error {
	return single(r).serveMCP(db, in, out)
}

func (sys *systems) serveMCP(db *store.DB, in io.Reader, out io.Writer) error {
	s := &mcpServer{sys: sys, db: db, client: os.Getenv(clientEnv)}
	os.Unsetenv(clientEnv)
	r := sys.first()
	enc := json.NewEncoder(out)
	if path := os.Getenv(replayEnv); path != "" {
		os.Unsetenv(replayEnv)
		line, err := os.ReadFile(path)
		os.Remove(path)
		if err == nil {
			if err := s.serveLine(enc, line); err != nil {
				return err
			}
		}
	}
	if r.src != nil {
		go r.src.run(s.restartLater)
	}
	br := bufio.NewReaderSize(in, 1<<20)
	for {
		line, err := br.ReadBytes('\n')
		if len(bytes.TrimSpace(line)) > 0 {
			// with nothing else buffered, handing this one line over loses no input
			if br.Buffered() == 0 {
				s.restart(line)
			}
			if err := s.serveLine(enc, line); err != nil {
				return err
			}
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

// restart re-execs into a pending rebuild, passing it the unanswered request;
// it only returns when there is no rebuild or the exec failed.
func (s *mcpServer) restart(line []byte) {
	s.mu.Lock()
	bin := s.rebuilt
	s.rebuilt = ""
	s.mu.Unlock()
	if bin == "" {
		return
	}
	f, err := os.CreateTemp("", "gockup-replay-*.json")
	if err == nil {
		_, err = f.Write(line)
		f.Close()
	}
	if err == nil {
		err = execSelf(bin, append(os.Environ(), replayEnv+"="+f.Name(), clientEnv+"="+s.client))
		os.Remove(f.Name())
	}
	s.sys.first().src.setStatus("Restart into the new build failed: " + err.Error())
}

// restartLater makes the next request restart into bin, handing it over.
func (s *mcpServer) restartLater(bin string) {
	s.mu.Lock()
	s.rebuilt = bin
	s.mu.Unlock()
}

// registry is the one project draws with.
func (s *mcpServer) registry(project string) (*Registry, error) {
	ds, err := s.db.DesignSystem(project)
	if err != nil {
		return nil, err
	}
	return s.sys.get(ds)
}

func (s *mcpServer) serveLine(enc *json.Encoder, line []byte) error {
	var req rpcRequest
	if err := json.Unmarshal(line, &req); err != nil {
		return enc.Encode(rpcResponse{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: &rpcError{-32700, "parse error"}})
	}
	if req.ID == nil {
		return nil // notification
	}
	result, rerr := s.handle(req)
	return enc.Encode(rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: result, Error: rerr})
}

func (s *mcpServer) handle(req rpcRequest) (any, *rpcError) {
	switch req.Method {
	case "initialize":
		s.client = clientName(req.Params)
		return map[string]any{
			"protocolVersion": mcpProtocolVersion,
			"capabilities":    map[string]any{"tools": map[string]any{}, "prompts": map[string]any{}},
			"serverInfo":      map[string]any{"name": "gockup", "version": version()},
			"instructions": "Build UI mockups with the user's real Gio design system, organized in projects of screens and fragments " +
				"(reusable components). Every project is drawn with one design system, chosen when it is created. Start with list_design_systems: " +
				"when the user's own is not installed, import it first (it tells how: write an adapter, then add_design_system), and tell the user you are doing so. " +
				"Then list_projects; create_project names the design system, and list_components shows its components. " +
				"Add or replace one screen or fragment per write_item, change one with edit_item and always check them with render_screen. " +
				"Once a flow is linked, write its journey and walk it with try_journey before showing it. " +
				"To version a project in the user's repository, run `gockup export \"<project>\" -o <file>.gockup` in a shell: it writes the file and the project's assets beside it.",
		}, nil
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		return map[string]any{"tools": tools}, nil
	case "prompts/list":
		return map[string]any{"prompts": prompts}, nil
	case "prompts/get":
		return s.getPrompt(req.Params)
	case "tools/call":
		var p struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return nil, &rpcError{-32602, "invalid params"}
		}
		s.sign(p.Name)
		res, err := s.call(p.Name, p.Arguments)
		if err != nil {
			res = toolResult{Content: []content{{Type: "text", Text: err.Error()}}, IsError: true}
		}
		if st := s.sys.first().src.Status(); st != "" {
			res.Content = append(res.Content, content{Type: "text", Text: "warning (gockup): " + st})
		}
		return res, nil
	}
	return nil, &rpcError{-32601, "method not found: " + req.Method}
}

// The four MCP tool hints, every one explicit: OpenAI's directory rejects a tool missing any.
type toolHints struct {
	ReadOnly    bool `json:"readOnlyHint"`
	Destructive bool `json:"destructiveHint"`
	Idempotent  bool `json:"idempotentHint"`
	OpenWorld   bool `json:"openWorldHint"`
}

var (
	reads      = toolHints{ReadOnly: true, Idempotent: true}
	changes    = toolHints{Idempotent: true}
	overwrites = toolHints{Destructive: true, Idempotent: true}
	adds       = toolHints{}
	builds     = toolHints{OpenWorld: true} // add_design_system: go build may fetch the adapter's modules
)

func schema(props map[string]any, required ...string) map[string]any {
	if required == nil {
		required = []string{} // MCP clients reject a null required
	}
	return map[string]any{"type": "object", "properties": props, "required": required}
}

var (
	projectArg      = map[string]any{"type": "string", "description": "project name"}
	kindArg         = map[string]any{"type": "string", "enum": []string{string(dsl.ScreenDecl), string(dsl.FragmentDecl), string(dsl.NoteDecl), string(dsl.JourneyDecl), string(dsl.MotionDecl)}, "description": "screen, fragment (a reusable component), note, journey or motion"}
	nameArg         = map[string]any{"type": "string", "description": "the screen's, fragment's, note's or journey's name"}
	groupArg        = map[string]any{"type": "string", "description": "the group (a sidebar folder: a flow of screens, a family of fragments); omit to keep the item's, empty for none"}
	designSystemArg = map[string]any{"type": "string", "description": "a design system list_design_systems names; the default when omitted"}
	sourceArg       = map[string]any{"type": "string", "description": "exactly one declaration: a screen \"Name\" { … }, a fragment Name { … }, a note \"Name\" on=\"Screen\" status=todo text=\"…\" or a journey \"Name\" from=\"Screen\" via=\"Screen\" to=\"Screen\""}
	tools           = []map[string]any{
		{"name": "list_components", "annotations": reads, "description": "Syntax reference and every component of a design system with its properties: the project's, the one named, or the default.",
			"inputSchema": schema(map[string]any{"project": projectArg, "design_system": designSystemArg})},
		{"name": "list_design_systems", "annotations": reads, "description": "The design systems installed, each with its state, and how to import the user's own.", "inputSchema": schema(map[string]any{})},
		{"name": "add_design_system", "annotations": builds, "description": "Import the user's design system into gockup, or rebuild it after its adapter changed: gockup compiles itself with the adapter " +
			"package and restarts into that build. A compile error comes back to fix in the adapter. list_design_systems tells how to write one.",
			"inputSchema": schema(map[string]any{
				"source": map[string]any{"type": "string", "description": "the adapter package: an absolute directory, or a module path with an optional @version, pinned to the version it resolves to: add it again to update it"},
				"name":   map[string]any{"type": "string", "description": "what projects call it; the package's name without a gockup- prefix when omitted"},
			}, "source")},
		{"name": "remove_design_system", "annotations": overwrites, "description": "Remove a design system added with add_design_system; its projects stay. Only when the user asked for it.",
			"inputSchema": schema(map[string]any{"name": map[string]any{"type": "string", "description": "the design system, as list_design_systems names it"}}, "name")},
		{"name": "list_projects", "annotations": reads, "description": "List the projects with their design system and how many screens and fragments each has.", "inputSchema": schema(map[string]any{})},
		{"name": "create_project", "annotations": adds, "description": "Create an empty project drawn with a design system, which it keeps; required when more than one is installed.",
			"inputSchema": schema(map[string]any{"project": projectArg, "design_system": designSystemArg}, "project")},
		{"name": "rename_project", "annotations": changes, "description": "Rename a project.",
			"inputSchema": schema(map[string]any{"project": projectArg, "name": map[string]any{"type": "string", "description": "new name"}}, "project", "name")},
		{"name": "delete_project", "annotations": overwrites, "description": "Delete a project with all its screens and fragments. Only when the user asked for it.",
			"inputSchema": schema(map[string]any{"project": projectArg}, "project")},
		{"name": "list_places", "annotations": reads, "description": "Where each screen sits on the board and its size, in dp: placed (dragged, or by place_screens) or automatic.",
			"inputSchema": schema(map[string]any{"project": projectArg}, "project")},
		{"name": "place_screens", "annotations": changes, "description": "Move screens on the board, in dp, one change the user can undo. Lay them out as the user's journey: " +
			"each screen left of the ones it leads to, a screen's states (\"Login – error\") under it, frames apart by about a tenth of their width " +
			"across and a fifth of their height down, so their titles fit. Check list_places first.",
			"inputSchema": schema(map[string]any{"project": projectArg, "places": map[string]any{
				"type": "object", "description": "by screen name, where its top left corner goes",
				"additionalProperties": map[string]any{"type": "object", "properties": map[string]any{
					"x": map[string]any{"type": "number"}, "y": map[string]any{"type": "number"}}, "required": []string{"x", "y"}},
			}}, "project", "places")},
		{"name": "list_assets", "annotations": reads, "description": "List the project's assets, the .svg and .png files Image src= draws.",
			"inputSchema": schema(map[string]any{"project": projectArg}, "project")},
		{"name": "add_asset", "annotations": overwrites, "description": "Add or replace an asset: a file from disk (path), or SVG text (name and svg). Draw it with Image src=\"name\".",
			"inputSchema": schema(map[string]any{
				"project": projectArg,
				"path":    map[string]any{"type": "string", "description": "an .svg or .png on disk; the asset takes its file name unless name is given"},
				"name":    map[string]any{"type": "string", "description": "the asset's name, ending in .svg or .png"},
				"svg":     map[string]any{"type": "string", "description": "SVG source, instead of a path"},
			}, "project")},
		{"name": "delete_asset", "annotations": overwrites, "description": "Delete an asset; refused while an Image still draws it.",
			"inputSchema": schema(map[string]any{"project": projectArg, "name": map[string]any{"type": "string"}}, "project", "name")},
		{"name": "read_project", "annotations": reads, "description": "Read a whole project as one .gockup text: its fragments, then its screens, in order.",
			"inputSchema": schema(map[string]any{"project": projectArg}, "project")},
		{"name": "read_item", "annotations": reads, "description": "Read one screen, fragment, note, journey or motion of a project; a screen comes with the notes pinned to it.",
			"inputSchema": schema(map[string]any{"project": projectArg, "kind": kindArg, "name": nameArg}, "project", "kind", "name")},
		{"name": "write_item", "annotations": overwrites, "description": "Create a screen, fragment, note, journey or motion, or replace the one of the same kind and name. " +
			"The whole project is validated with it first and nothing is written if it has problems.",
			"inputSchema": schema(map[string]any{"project": projectArg, "source": sourceArg, "group": groupArg}, "project", "source")},
		{"name": "group_item", "annotations": changes, "description": "Put a screen or fragment in a group, the folders of the sidebar (screens and fragments have their own); an empty group takes it out.",
			"inputSchema": schema(map[string]any{"project": projectArg, "kind": kindArg, "name": nameArg, "group": groupArg}, "project", "kind", "name", "group")},
		{"name": "edit_item", "annotations": adds, "description": "Replace text in a screen or fragment without resending all of it: old must occur exactly once " +
			"(include surrounding text to make it unique) unless all is true. A changed name renames the item. The project is validated and nothing is written if it has problems.",
			"inputSchema": schema(map[string]any{
				"project": projectArg, "kind": kindArg, "name": nameArg,
				"old": map[string]any{"type": "string", "description": "exact text to replace"},
				"new": map[string]any{"type": "string", "description": "replacement text"},
				"all": map[string]any{"type": "boolean", "description": "replace every occurrence"},
			}, "project", "kind", "name", "old", "new")},
		{"name": "rename_item", "annotations": changes, "description": "Rename a screen, fragment, journey or motion; the gotos, calls, notes, journeys and enters pointing at it follow, one change the user can undo.",
			"inputSchema": schema(map[string]any{
				"project": projectArg, "kind": kindArg, "name": nameArg,
				"new": map[string]any{"type": "string", "description": "the new name"},
			}, "project", "kind", "name", "new")},
		{"name": "delete_item", "annotations": overwrites, "description": "Delete a screen, fragment, note, journey or motion; a screen goes with the notes pinned to it. Refused if the rest of the project would stop being valid (a goto, a call, a journey or an enter still uses it).",
			"inputSchema": schema(map[string]any{"project": projectArg, "kind": kindArg, "name": nameArg}, "project", "kind", "name")},
		{"name": "move_item", "annotations": changes, "description": "Move a screen or fragment to position among its kind (0 is first; clamped to the ends).",
			"inputSchema": schema(map[string]any{
				"project": projectArg, "kind": kindArg, "name": nameArg,
				"position": map[string]any{"type": "integer"},
			}, "project", "kind", "name", "position")},
		{"name": "validate_item", "annotations": reads, "description": "Check a declaration as write_item would, without writing anything.",
			"inputSchema": schema(map[string]any{"project": projectArg, "source": sourceArg}, "project", "source")},
		{"name": "render_screen", "annotations": reads, "description": "Render screens of a project to PNG with the real components.",
			"inputSchema": schema(map[string]any{
				"project": projectArg,
				"screen":  map[string]any{"type": "string", "description": "screen name; all screens when omitted"},
				"scale":   map[string]any{"type": "number", "description": "pixels per dp, default 2"},
				"state":   map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "string"}, "description": "the screen's states to draw it in, {\"error\": \"yes\"}; the others are as it starts. Needs screen."},
				"at":      map[string]any{"type": "number", "description": "draw the screen this many ms after it opens, in the middle of what animates; by default once it has settled"},
				"frames":  map[string]any{"type": "integer", "description": "draw that many moments, evenly from the opening to at (or to settled), side by side on one image, to see an animation. Needs screen."},
				"hover":   map[string]any{"type": "object", "properties": map[string]any{"x": map[string]any{"type": "number"}, "y": map[string]any{"type": "number"}}, "description": "draw it with the pointer at this point, in dp, from as it opens: what a hover plays. Needs screen."},
				"press":   map[string]any{"type": "object", "properties": map[string]any{"x": map[string]any{"type": "number"}, "y": map[string]any{"type": "number"}}, "description": "draw it pressed at this point, in dp: what a press plays. Needs screen."},
			}, "project")},
		{"name": "render_overview", "annotations": reads, "description": "Render every screen of a project side by side on one PNG, to check a whole flow at once.",
			"inputSchema": schema(map[string]any{
				"project": projectArg,
				"scale":   map[string]any{"type": "number", "description": "pixels per dp, default 1"},
			}, "project")},
		{"name": "try_journey", "annotations": reads, "description": "Use the mockup as its user would: walk a journey from its start, with live widgets, and see where it gets stuck. " +
			"Every call starts over and does all the clicks, so add one to the list after looking at the picture of where the last got to. " +
			"Click what someone who only sees the picture would, not what the source says is linked; then tell the user the clicks that did nothing, " +
			"the screens no click opens and where it was not clear what to do. Nothing is written.",
			"inputSchema": schema(map[string]any{
				"project": projectArg,
				"journey": map[string]any{"type": "string", "description": "the journey's name"},
				"clicks": map[string]any{"type": "array", "description": "what is done, in order; none shows where the journey starts",
					"items": map[string]any{"type": "object", "properties": map[string]any{
						"text":   map[string]any{"type": "string", "description": "click what says exactly this: a button's text, a field's hint"},
						"x":      map[string]any{"type": "number", "description": "with y, click this point instead, in dp: an icon, or one of two with the same text"},
						"y":      map[string]any{"type": "number"},
						"scroll": map[string]any{"type": "number", "description": "turn the wheel instead of clicking, in dp, down when positive; at x and y, or the screen's middle"},
						"drag":   map[string]any{"type": "object", "properties": map[string]any{"x": map[string]any{"type": "number"}, "y": map[string]any{"type": "number"}}, "description": "press, move by this much in dp and let go instead of clicking: what a dragAxis= does"},
					}}},
			}, "project", "journey")},
	}
)

func (s *mcpServer) call(name string, raw json.RawMessage) (toolResult, error) {
	var args struct {
		Project      string            `json:"project"`
		Kind         dsl.DeclKind      `json:"kind"`
		Name         string            `json:"name"`
		Source       string            `json:"source"`
		Screen       string            `json:"screen"`
		Scale        float32           `json:"scale"`
		State        map[string]string `json:"state"`
		At           *float64          `json:"at"`
		Hover        *dp               `json:"hover"`
		Press        *dp               `json:"press"`
		Frames       int               `json:"frames"`
		Old          string            `json:"old"`
		New          string            `json:"new"`
		All          bool              `json:"all"`
		Position     int               `json:"position"`
		Path         string            `json:"path"`
		Group        *string           `json:"group"`
		SVG          string            `json:"svg"`
		DesignSystem string            `json:"design_system"`
		Journey      string            `json:"journey"`
		Clicks       []walkClick       `json:"clicks"`
		Places       map[string]struct {
			X float32 `json:"x"`
			Y float32 `json:"y"`
		} `json:"places"`
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &args); err != nil {
			return toolResult{}, fmt.Errorf("invalid arguments: %w", err)
		}
	}
	switch name {
	case "list_components":
		return s.listComponents(args.Project, args.DesignSystem)
	case "list_projects":
		return s.listProjects()
	case "list_design_systems":
		return s.designSystems()
	case "remove_design_system":
		if err := uninstall(args.Name); err != nil {
			return toolResult{}, err
		}
		return textResult(fmt.Sprintf("removed %s; gockup restarts without it within seconds. Its projects stay, and open again once it is added back.", args.Name)), nil
	case "add_design_system":
		src := s.sys.first().src
		was := src.Status()
		name, err := install(args.Name, args.Source, func(step string) { src.setStatus("Adding a design system: " + step + "…") })
		src.setStatus(was)
		if err != nil {
			return toolResult{}, err
		}
		return textResult(fmt.Sprintf("built gockup with %s; it restarts into that build within seconds, then create_project with design_system %q "+
			"and list_components with it. Call add_design_system again after changing the adapter.", name, name)), nil
	case "create_project":
		if args.DesignSystem == "" && len(s.sys.names) > 1 {
			return toolResult{}, fmt.Errorf("name the design_system the project is drawn with, one of: %s (ask the user when it is not clear)", strings.Join(s.sys.names, ", "))
		}
		ds, err := s.sys.resolve(args.DesignSystem)
		if err != nil {
			return toolResult{}, err
		}
		if err := s.db.CreateProject(args.Project, ds); err != nil {
			return toolResult{}, err
		}
		return textResult(fmt.Sprintf("created %s, drawn with %s", args.Project, ds)), nil
	case "rename_project":
		if err := s.db.RenameProject(args.Project, args.Name); err != nil {
			return toolResult{}, err
		}
		return textResult("renamed to " + args.Name), nil
	case "delete_project":
		if err := s.db.DeleteProject(args.Project); err != nil {
			return toolResult{}, err
		}
		return textResult("deleted " + args.Project), nil
	case "move_item":
		if err := s.db.Move(args.Project, args.Kind, args.Name, args.Position); err != nil {
			return toolResult{}, err
		}
		return textResult(fmt.Sprintf("moved %s %q to %d", args.Kind, args.Name, args.Position)), nil
	case "list_assets":
		assets, err := s.db.Assets(args.Project)
		if err != nil {
			return toolResult{}, err
		}
		if len(assets) == 0 {
			return textResult("no assets yet"), nil
		}
		var lines []string
		for _, name := range slices.Sorted(maps.Keys(assets)) {
			lines = append(lines, fmt.Sprintf("%s (%d bytes)", name, len(assets[name])))
		}
		return textResult(strings.Join(lines, "\n")), nil
	case "add_asset":
		return s.addAsset(args.Project, args.Path, args.Name, args.SVG)
	case "delete_asset":
		return s.deleteAsset(args.Project, args.Name)
	case "read_project":
		decls, err := s.db.Decls(args.Project)
		if err != nil {
			return toolResult{}, err
		}
		if len(decls) == 0 {
			return textResult("the project is empty"), nil
		}
		return textResult(dsl.JoinDecls(decls)), nil
	case "read_item":
		decls, err := s.db.Decls(args.Project)
		if err != nil {
			return toolResult{}, err
		}
		i := findDecl(decls, args.Kind, args.Name)
		if i < 0 {
			return toolResult{}, fmt.Errorf("no %s %q in %s", args.Kind, args.Name, args.Project)
		}
		text := decls[i].Text
		if args.Kind == dsl.ScreenDecl {
			for _, n := range notesOn(decls, args.Name) {
				text += "\n\n" + decls[findDecl(decls, dsl.NoteDecl, n)].Text
			}
		}
		return textResult(text), nil
	case "write_item":
		return s.writeItem(args.Project, args.Source, args.Group, false)
	case "validate_item":
		return s.writeItem(args.Project, args.Source, nil, true)
	case "list_places":
		return s.listPlaces(args.Project)
	case "place_screens":
		if len(args.Places) == 0 {
			return toolResult{}, errors.New("places is required: the screens to place, by name, each with its x and y")
		}
		places := map[string][2]float32{}
		for name, p := range args.Places {
			places[name] = [2]float32{p.X, p.Y}
		}
		if err := s.db.Arrange(args.Project, places); err != nil {
			return toolResult{}, err
		}
		return s.listPlaces(args.Project)
	case "group_item":
		if args.Group == nil {
			return toolResult{}, errors.New("group is required; empty takes the item out of its group")
		}
		if err := s.db.SetGroup(args.Project, args.Kind, args.Name, *args.Group); err != nil {
			return toolResult{}, err
		}
		return textResult(fmt.Sprintf("%s %q is in group %q", args.Kind, args.Name, *args.Group)), nil
	case "edit_item":
		return s.editItem(args.Project, args.Kind, args.Name, args.Old, args.New, args.All)
	case "rename_item":
		return s.renameItem(args.Project, args.Kind, args.Name, args.New)
	case "delete_item":
		return s.deleteItem(args.Project, args.Kind, args.Name)
	case "render_screen":
		var at *pointing
		if args.Press != nil {
			at = &pointing{at: f32.Pt(args.Press.X, args.Press.Y), press: true}
		} else if args.Hover != nil {
			at = &pointing{at: f32.Pt(args.Hover.X, args.Hover.Y)}
		}
		return s.renderScreen(args.Project, args.Screen, args.Scale, args.State, args.At, args.Frames, at)
	case "render_overview":
		return s.renderOverview(args.Project, args.Scale)
	case "try_journey":
		return s.tryJourney(args.Project, args.Journey, args.Clicks)
	}
	return toolResult{}, fmt.Errorf("unknown tool %q", name)
}

func textResult(s string) toolResult { return toolResult{Content: []content{{Type: "text", Text: s}}} }

func findDecl(decls []dsl.Decl, kind dsl.DeclKind, name string) int {
	return slices.IndexFunc(decls, func(d dsl.Decl) bool { return d.Kind == kind && d.Name == name })
}

// listPlaces tells where each screen sits on the board and its size, in dp:
// placed by a drag or place_screens, or automatic, the next free spot of the rows.
func (s *mcpServer) listPlaces(project string) (toolResult, error) {
	decls, err := s.db.Decls(project)
	if err != nil {
		return toolResult{}, err
	}
	f, err := dsl.ParseDecls(decls)
	if err != nil {
		return toolResult{}, err
	}
	stored, err := s.db.Places(project)
	if err != nil {
		return toolResult{}, err
	}
	if len(f.Screens) == 0 {
		return textResult("no screens yet"), nil
	}
	var b strings.Builder
	for i, p := range boardPlaces(f.Screens, stored) {
		sc, how := f.Screens[i], "automatic"
		if _, ok := stored[sc.Name]; ok {
			how = "placed"
		}
		fmt.Fprintf(&b, "%q x=%g y=%g width=%d height=%d (%s)\n", sc.Name, p.X, p.Y, sc.Width, sc.Height, how)
	}
	return textResult(b.String()), nil
}

func (s *mcpServer) listProjects() (toolResult, error) {
	ps, err := s.db.Projects()
	if err != nil {
		return toolResult{}, err
	}
	if len(ps) == 0 {
		return textResult("no projects yet"), nil
	}
	lines := make([]string, len(ps))
	for i, p := range ps {
		ds := p.DesignSystem
		if ds == "" {
			ds = s.sys.names[0]
		}
		if ds != "" {
			ds += "; "
		}
		lines[i] = fmt.Sprintf("%s (%s%d screens, %d fragments)", p.Name, ds, p.Screens, p.Fragments)
	}
	return textResult(strings.Join(lines, "\n")), nil
}

// checkDecls validates a project as it would be with next as its declarations;
// it returns the warnings, or an error when there is anything worse.
func (r *Registry) checkDecls(next []dsl.Decl, assets map[string][]byte) ([]Problem, error) {
	_, probs, err := r.LoadDecls(next, assets)
	if err != nil {
		return nil, err
	}
	if errs := Errors(probs); len(errs) > 0 {
		return nil, errors.New(joinProblems(probs))
	}
	return probs, nil
}

func (s *mcpServer) writeItem(project, src string, group *string, dryRun bool) (toolResult, error) {
	d, err := dsl.ParseDecl(src)
	if err != nil {
		return toolResult{}, err
	}
	if d.Kind == dsl.NoteDecl {
		d.Text = stampNote(d.Text, "model", time.Now())
	}
	decls, assets, err := s.read(project)
	if err != nil {
		return toolResult{}, err
	}
	next := slices.Clone(decls)
	if i := findDecl(next, d.Kind, d.Name); i >= 0 {
		next[i] = d
	} else {
		next = append(next, d)
	}
	probs, err := s.check(project, next, assets)
	if dryRun {
		if err != nil {
			return toolResult{}, err
		}
		return warned("ok", "valid", probs), nil
	}
	if err != nil {
		return toolResult{}, fmt.Errorf("not written: %w", err)
	}
	if err := s.db.Put(project, "", d); err != nil {
		return toolResult{}, err
	}
	if group != nil {
		if err := s.db.SetGroup(project, d.Kind, d.Name, *group); err != nil {
			return toolResult{}, err
		}
	}
	return warned("wrote "+d.Label(), "wrote "+d.Label(), probs), nil
}

func (s *mcpServer) editItem(project string, kind dsl.DeclKind, name, old, repl string, all bool) (toolResult, error) {
	decls, assets, err := s.read(project)
	if err != nil {
		return toolResult{}, err
	}
	i := findDecl(decls, kind, name)
	if i < 0 {
		return toolResult{}, fmt.Errorf("no %s %q in %s", kind, name, project)
	}
	if old == "" {
		return toolResult{}, errors.New("old is empty")
	}
	n := strings.Count(decls[i].Text, old)
	switch {
	case n == 0:
		return toolResult{}, fmt.Errorf("old was not found in %s (read_item shows the current text)", decls[i].Label())
	case n > 1 && !all:
		return toolResult{}, fmt.Errorf("old occurs %d times in %s: include more surrounding text, or set all", n, decls[i].Label())
	}
	d, err := dsl.ParseDecl(strings.ReplaceAll(decls[i].Text, old, repl))
	if err != nil {
		return toolResult{}, fmt.Errorf("not written: %w", err)
	}
	if d.Kind != kind {
		return toolResult{}, fmt.Errorf("not written: the edit turns the %s into a %s", kind, d.Kind)
	}
	next := slices.Clone(decls)
	next[i] = d
	probs, err := s.check(project, next, assets)
	if err != nil {
		return toolResult{}, fmt.Errorf("not written: %w", err)
	}
	if err := s.db.Put(project, name, d); err != nil {
		return toolResult{}, err
	}
	return warned("wrote "+d.Label(), "wrote "+d.Label(), probs), nil
}

func (s *mcpServer) renameItem(project string, kind dsl.DeclKind, name, to string) (toolResult, error) {
	decls, assets, err := s.read(project)
	if err != nil {
		return toolResult{}, err
	}
	if findDecl(decls, kind, name) < 0 {
		return toolResult{}, fmt.Errorf("no %s %q in %s", kind, name, project)
	}
	var next []dsl.Decl
	switch kind {
	case dsl.ScreenDecl:
		next, err = dsl.RenameScreen(decls, name, to)
	case dsl.FragmentDecl:
		next, err = dsl.RenameFragment(decls, name, to)
	case dsl.JourneyDecl:
		next, err = dsl.RenameJourney(decls, name, to)
	case dsl.MotionDecl:
		next, err = dsl.RenameMotion(decls, name, to)
	default:
		return toolResult{}, fmt.Errorf("rename_item renames a screen, a fragment, a journey or a motion, not a %s", kind)
	}
	if err != nil {
		return toolResult{}, err
	}
	if _, err := s.check(project, next, assets); err != nil {
		return toolResult{}, fmt.Errorf("not renamed: %w", err)
	}
	if err := s.db.Rename(project, kind, name, to, next); err != nil {
		return toolResult{}, err
	}
	return textResult(fmt.Sprintf("renamed %s %q to %q", kind, name, to)), nil
}

func (s *mcpServer) deleteItem(project string, kind dsl.DeclKind, name string) (toolResult, error) {
	decls, assets, err := s.read(project)
	if err != nil {
		return toolResult{}, err
	}
	i := findDecl(decls, kind, name)
	if i < 0 {
		return toolResult{}, fmt.Errorf("no %s %q in %s", kind, name, project)
	}
	if kind == dsl.ScreenDecl {
		notes := notesOn(decls, name)
		reg, err := s.registry(project)
		if err != nil {
			return toolResult{}, err
		}
		if err := deleteScreen(reg, s.db, project, decls, assets, name, notes); err != nil {
			return toolResult{}, err
		}
		return textResult(fmt.Sprintf("deleted %s; notes pinned to it, deleted too: %d", decls[i].Label(), len(notes))), nil
	}
	if _, err := s.check(project, slices.Delete(slices.Clone(decls), i, i+1), assets); err != nil {
		return toolResult{}, fmt.Errorf("not deleted, the rest of the project needs it: %w", err)
	}
	if err := s.db.Delete(project, kind, name); err != nil {
		return toolResult{}, err
	}
	return textResult("deleted " + decls[i].Label()), nil
}

func (s *mcpServer) addAsset(project, path, name, svg string) (toolResult, error) {
	var data []byte
	switch {
	case path != "" && svg != "":
		return toolResult{}, errors.New("give path or svg, not both")
	case path != "":
		var err error
		if data, err = os.ReadFile(path); err != nil {
			return toolResult{}, err
		}
		if name == "" {
			name = filepath.Base(path)
		}
	case svg != "":
		if name == "" {
			return toolResult{}, errors.New("svg needs a name ending in .svg")
		}
		data = []byte(svg)
	default:
		return toolResult{}, errors.New("give path, or name and svg")
	}
	if err := CheckAsset(name, data); err != nil {
		return toolResult{}, err
	}
	if err := s.db.PutAsset(project, name, data); err != nil {
		return toolResult{}, err
	}
	return textResult(fmt.Sprintf("added %s; draw it with Image src=%q", name, name)), nil
}

func (s *mcpServer) deleteAsset(project, name string) (toolResult, error) {
	decls, assets, err := s.read(project)
	if err != nil {
		return toolResult{}, err
	}
	rest := maps.Clone(assets)
	delete(rest, name)
	if _, err := s.check(project, decls, rest); err != nil {
		return toolResult{}, fmt.Errorf("not deleted, the project still draws it: %w", err)
	}
	if err := s.db.DeleteAsset(project, name); err != nil {
		return toolResult{}, err
	}
	return textResult("deleted " + name), nil
}

// warned is ok, or withWarnings followed by the design warnings to fix.
func warned(ok, withWarnings string, probs []Problem) toolResult {
	if len(probs) == 0 {
		return textResult(ok)
	}
	return textResult(withWarnings + ", with design warnings to fix:\n" + joinProblems(probs))
}

// read returns the project's declarations and assets.
func (s *mcpServer) read(project string) ([]dsl.Decl, map[string][]byte, error) {
	decls, err := s.db.Decls(project)
	if err != nil {
		return nil, nil, err
	}
	assets, err := s.db.Assets(project)
	return decls, assets, err
}

// load parses the project and readies a session drawing it with its assets.
func (s *mcpServer) load(project string) (*dsl.File, []Problem, *Session, error) {
	decls, assets, err := s.read(project)
	if err != nil {
		return nil, nil, nil, err
	}
	reg, err := s.registry(project)
	if err != nil {
		return nil, nil, nil, err
	}
	f, probs, err := reg.LoadDecls(decls, assets)
	sess := NewSession(reg)
	sess.SetAssets(assets)
	sess.layoutMu = s.sys.layoutMu
	return f, probs, sess, err
}

// maxFrames keeps a strip of moments one a model still reads.
const maxFrames = 12

// maxAt is the furthest moment render_screen draws.
const maxAt = dsl.MaxMotionDur

// renderTimes are the moments render_screen draws, after the screen opens;
// end is when it is still, for an at left out.
func renderTimes(atMs *float64, frames int, end time.Duration) ([]time.Duration, error) {
	if atMs != nil {
		end = time.Duration(*atMs * float64(time.Millisecond))
		if end < 0 || end > maxAt {
			return nil, fmt.Errorf("at is %gms: it must be between 0 and %d", *atMs, maxAt.Milliseconds())
		}
	}
	if frames > maxFrames {
		return nil, fmt.Errorf("frames is %d: at most %d", frames, maxFrames)
	}
	if frames <= 1 {
		return []time.Duration{end}, nil
	}
	times := make([]time.Duration, frames)
	for i := range times {
		times[i] = end * time.Duration(i) / time.Duration(frames-1)
	}
	return times, nil
}

// dp is a point on a screen, from its top left corner.
type dp struct {
	X float32 `json:"x"`
	Y float32 `json:"y"`
}

func (s *mcpServer) renderScreen(project, screen string, scale float32, state map[string]string, atMs *float64, frames int, at *pointing) (toolResult, error) {
	if _, err := renderTimes(atMs, frames, settleTime); err != nil {
		return toolResult{}, err
	}
	f, probs, sess, err := s.load(project)
	if err != nil {
		return toolResult{}, err
	}
	if scale <= 0 {
		scale = defaultRenderScale
	}
	screens := f.Screens
	if screen != "" {
		sc := f.Screen(screen)
		if sc == nil {
			return toolResult{}, fmt.Errorf("no screen %q in %s", screen, project)
		}
		for name := range state {
			if _, ok := sc.StateOf(name); !ok {
				return toolResult{}, errors.New(noState(sc, name))
			}
		}
		sess.vars = map[string]map[string]string{sc.Name: state}
		sess.pointing = at
		screens = []*dsl.Screen{sc}
	} else if len(state) > 0 {
		return toolResult{}, errors.New("state is a screen's: name the screen too")
	} else if frames > 1 {
		return toolResult{}, errors.New("frames are a screen's: name the screen too")
	} else if at != nil {
		return toolResult{}, errors.New("hover and press are on a screen: name the screen too")
	}
	if len(screens) == 0 {
		return toolResult{}, fmt.Errorf("%s has no screens yet", project)
	}
	var res toolResult
	if len(probs) > 0 {
		res.Content = append(res.Content, content{Type: "text", Text: "problems:\n" + joinProblems(probs)})
	}
	for _, sc := range screens {
		// settled, a screen is drawn at rest: its loops at their start
		var img []byte
		times, _ := renderTimes(atMs, frames, settleOf(sc))
		if atMs == nil && frames <= 1 {
			img, err = sess.RenderPNG(sc, scale)
		} else {
			img, err = sess.RenderFramesPNG(sc, scale, times)
		}
		if err != nil {
			return toolResult{}, err
		}
		res.Content = append(res.Content,
			content{Type: "text", Text: fmt.Sprintf("screen %q (%dx%d dp)%s", sc.Name, sc.Width, sc.Height, momentsOf(times))},
			content{Type: "image", Data: base64.StdEncoding.EncodeToString(img), MimeType: "image/png"},
		)
	}
	return res, nil
}

// momentsOf says when the frames of a strip were drawn.
func momentsOf(times []time.Duration) string {
	if len(times) < 2 {
		return ""
	}
	ms := make([]string, len(times))
	for i, t := range times {
		ms[i] = strconv.FormatInt(t.Milliseconds(), 10)
	}
	return ", left to right at " + strings.Join(ms, ", ") + " ms"
}

// defaultOverviewScale keeps a sheet of several screens within what a model reads at once.
const defaultOverviewScale = 1

func (s *mcpServer) renderOverview(project string, scale float32) (toolResult, error) {
	f, probs, sess, err := s.load(project)
	if err != nil {
		return toolResult{}, err
	}
	if len(f.Screens) == 0 {
		return toolResult{}, fmt.Errorf("%s has no screens yet", project)
	}
	if scale <= 0 {
		scale = defaultOverviewScale
	}
	img, err := sess.RenderOverview(f.Screens, scale)
	if err != nil {
		return toolResult{}, err
	}
	names := make([]string, len(f.Screens))
	for i, sc := range f.Screens {
		names[i] = strconv.Quote(sc.Name)
	}
	var res toolResult
	if len(probs) > 0 {
		res.Content = append(res.Content, content{Type: "text", Text: "problems:\n" + joinProblems(probs)})
	}
	res.Content = append(res.Content,
		content{Type: "text", Text: "screens left to right, top to bottom: " + strings.Join(names, ", ")},
		content{Type: "image", Data: base64.StdEncoding.EncodeToString(img), MimeType: "image/png"},
	)
	return res, nil
}

func joinProblems(probs []Problem) string {
	lines := make([]string, len(probs))
	for i, p := range probs {
		lines[i] = p.String()
	}
	return strings.Join(lines, "\n")
}

// check validates project as it would be with next, drawn with its design system.
func (s *mcpServer) check(project string, next []dsl.Decl, assets map[string][]byte) ([]Problem, error) {
	reg, err := s.registry(project)
	if err != nil {
		return nil, err
	}
	return reg.checkDecls(next, assets)
}

// listComponents describes the design system of project, or the one named,
// or the default.
func (s *mcpServer) listComponents(project, ds string) (toolResult, error) {
	var reg *Registry
	var err error
	if project != "" {
		reg, err = s.registry(project)
	} else {
		reg, err = s.sys.get(ds)
	}
	if err != nil {
		return toolResult{}, err
	}
	return textResult(syntaxReference + reg.Describe()), nil
}

// adapterGuide tells a model how to bring the user's design system in.
const adapterGuide = `To add the user's design system, write an adapter and call add_design_system with its directory:

1. Find the design system: the Go package of the user's widgets (buttons, inputs, cards…) and how their app builds its theme.
2. Write the adapter in a new directory beside it, gockup-<name>/, a Go module of its own:
   go mod init <their module>/gockup-<name>; go get github.com/lichdotdev/gockup; require their design system module,
   with a replace to its local checkout and the replaces their app's go.mod has (a fork of gioui.org, say).
3. The adapter's package exports func Register(r *gockup.Registry). It builds the theme as their app does, sets r.Background
   to the app's ground, and registers every widget as a component:

   r.Register("Button", gockup.Component{
       Doc:   "primary button",
       Props: []gockup.Prop{{Name: "text", Type: gockup.String}, {Name: "disabled", Type: gockup.Bool, Default: false}},
       Layout: func(c *gockup.Ctx) layout.Dimensions {
           clk := gockup.State[widget.Clickable](c, nil) // state survives frames
           return ds.Button(th, clk, c.String("text")).Layout(c.Gtx)
       },
   })

   Props are String, Number, Bool, Color or Enum (listing its values in Enum); read them with c.String, c.Number, c.Bool, c.Color, c.Enum;
   c.Children() lays out the node's children, for containers. A light and a dark look become r.Themes, picked per screen
   with theme=. https://github.com/lichdotdev/gockup/blob/main/material/material.go is a complete adapter.
   The board draws screens at any zoom: a widget that draws its text as images (a code view, a terminal) needs them filtered
   with paint.FilterLinear, or strokes go missing off 100%. godemirror's views have Scaled for it: set it to true.
4. add_design_system with the adapter's absolute directory. A compile error comes back: fix the adapter and call it again.
5. create_project with design_system set to its name, list_components to see it, then the screens.
`

func (s *mcpServer) designSystems() (toolResult, error) {
	ps, err := s.db.Projects()
	if err != nil {
		return toolResult{}, err
	}
	var b strings.Builder
	b.WriteString("Installed design systems:\n")
	for i, st := range s.sys.states() {
		fmt.Fprintf(&b, "- %s: %s", st.Name, st.State)
		if st.Problem != "" {
			fmt.Fprintf(&b, " (%s; fix the adapter, then add_design_system again)", st.Problem)
		}
		fmt.Fprintf(&b, "; %d components, %d projects", st.Components, s.sys.projectsOn(ps, st.Name))
		switch {
		case i == 0:
			b.WriteString("; built in, the default")
		case st.BuiltIn:
			b.WriteString("; built in")
		default:
			fmt.Fprintf(&b, "; from %s", st.Source)
		}
		b.WriteString("\n")
	}
	return textResult(b.String() + "\n" + adapterGuide), nil
}

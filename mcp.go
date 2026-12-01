package gockup

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/lichdotdev/gockup/dsl"
)

const mcpProtocolVersion = "2025-06-18"

const fileExt = ".gockup"

// defaultRenderScale is pixels per dp for render_mockup; 2 keeps text legible to the model.
const defaultRenderScale = 2

const syntaxReference = `.gockup syntax:

screen "Name" width=360 height=640 theme=dark {   // size in dp, defaults 360x640; theme is optional
  Component prop=value prop=value {    // braces only for components that accept children
    Child prop="text"
  }
}

- A file holds one or more screens; each screen has exactly one root node.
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
- import "lib/shared.gockup" (relative to the importing file) brings in that file's fragments; its screens
  stay its own showcase. Keep a design system's recurring pieces in such a library.
- Use one screen per state you want to show (e.g. "Login", "Login – error").
- goto="Screen" on any node makes it open that screen when clicked in the preview, to walk a flow.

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
	reg *Registry
	dir string

	mu      sync.Mutex
	rebuilt string // binary to restart into, set by the source watch
}

// replayEnv names a file holding the request that arrived as the server was
// restarting into a new build; the new process answers it first.
const replayEnv = "GOCKUP_MCP_REPLAY"

// ServeMCP speaks the Model Context Protocol over newline-delimited JSON-RPC,
// letting a model read, write and render the mockups under dir.
func (r *Registry) ServeMCP(dir string, in io.Reader, out io.Writer) error {
	s := &mcpServer{reg: r, dir: dir}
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
		go r.src.run(func(bin string) {
			s.mu.Lock()
			s.rebuilt = bin
			s.mu.Unlock()
		})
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
		err = execSelf(bin, append(os.Environ(), replayEnv+"="+f.Name()))
		os.Remove(f.Name())
	}
	s.reg.src.setStatus("Restart into the new build failed: " + err.Error())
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
		return map[string]any{
			"protocolVersion": mcpProtocolVersion,
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": "gockup", "version": "0.1.0"},
			"instructions": "Build UI mockups with the user's real Gio design system. Call list_components first, " +
				"write .gockup files with write_mockup, change them with edit_mockup and always check them with render_mockup. Shared fragments live in their own files, pulled in with import.",
		}, nil
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		return map[string]any{"tools": tools}, nil
	case "tools/call":
		var p struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return nil, &rpcError{-32602, "invalid params"}
		}
		res, err := s.call(p.Name, p.Arguments)
		if err != nil {
			res = toolResult{Content: []content{{Type: "text", Text: err.Error()}}, IsError: true}
		}
		if st := s.reg.src.Status(); st != "" {
			res.Content = append(res.Content, content{Type: "text", Text: "warning (gockup): " + st})
		}
		return res, nil
	}
	return nil, &rpcError{-32601, "method not found: " + req.Method}
}

func schema(props map[string]any, required ...string) map[string]any {
	if required == nil {
		required = []string{} // MCP clients reject a null required
	}
	return map[string]any{"type": "object", "properties": props, "required": required}
}

var (
	fileArg = map[string]any{"type": "string", "description": "path of the .gockup file, relative to the mockups directory"}
	tools   = []map[string]any{
		{"name": "list_components", "description": "Syntax reference and every component of the design system with its properties.", "inputSchema": schema(map[string]any{})},
		{"name": "list_mockups", "description": "List the .gockup files in the mockups directory.", "inputSchema": schema(map[string]any{})},
		{"name": "read_mockup", "description": "Read a .gockup file.", "inputSchema": schema(map[string]any{"file": fileArg}, "file")},
		{"name": "write_mockup", "description": "Create or replace a .gockup file. The source is validated first and nothing is written if it has problems.",
			"inputSchema": schema(map[string]any{"file": fileArg, "source": map[string]any{"type": "string"}}, "file", "source")},
		{"name": "edit_mockup", "description": "Replace text in a .gockup file without resending all of it: old must occur exactly once " +
			"(include surrounding lines to make it unique) unless all is true. The result is validated and nothing is written if it has problems.",
			"inputSchema": schema(map[string]any{
				"file": fileArg,
				"old":  map[string]any{"type": "string", "description": "exact text to replace"},
				"new":  map[string]any{"type": "string", "description": "replacement text"},
				"all":  map[string]any{"type": "boolean", "description": "replace every occurrence"},
			}, "file", "old", "new")},
		{"name": "validate_mockup", "description": "Check a .gockup file, or source as if it were that file, without writing anything.",
			"inputSchema": schema(map[string]any{"file": fileArg, "source": map[string]any{"type": "string", "description": "optional; the file on disk when omitted"}}, "file")},
		{"name": "render_mockup", "description": "Render screens of a .gockup file to PNG with the real components.",
			"inputSchema": schema(map[string]any{
				"file":   fileArg,
				"screen": map[string]any{"type": "string", "description": "screen name; all screens when omitted"},
				"scale":  map[string]any{"type": "number", "description": "pixels per dp, default 2"},
			}, "file")},
		{"name": "render_overview", "description": "Render every screen of a .gockup file side by side on one PNG, to check a whole flow at once.",
			"inputSchema": schema(map[string]any{
				"file":  fileArg,
				"scale": map[string]any{"type": "number", "description": "pixels per dp, default 1"},
			}, "file")},
	}
)

func (s *mcpServer) call(name string, raw json.RawMessage) (toolResult, error) {
	var args struct {
		File   string  `json:"file"`
		Source string  `json:"source"`
		Screen string  `json:"screen"`
		Scale  float32 `json:"scale"`
		Old    string  `json:"old"`
		New    string  `json:"new"`
		All    bool    `json:"all"`
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &args); err != nil {
			return toolResult{}, fmt.Errorf("invalid arguments: %w", err)
		}
	}
	switch name {
	case "list_components":
		return textResult(syntaxReference + s.reg.Describe()), nil
	case "list_mockups":
		return s.listMockups()
	case "read_mockup":
		path, err := s.resolve(args.File)
		if err != nil {
			return toolResult{}, err
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return toolResult{}, err
		}
		return textResult(string(src)), nil
	case "write_mockup":
		return s.writeMockup(args.File, args.Source)
	case "edit_mockup":
		return s.editMockup(args.File, args.Old, args.New, args.All)
	case "validate_mockup":
		return s.validateMockup(args.File, args.Source)
	case "render_mockup":
		return s.renderMockup(args.File, args.Screen, args.Scale)
	case "render_overview":
		return s.renderOverview(args.File, args.Scale)
	}
	return toolResult{}, fmt.Errorf("unknown tool %q", name)
}

func textResult(s string) toolResult { return toolResult{Content: []content{{Type: "text", Text: s}}} }

// resolve keeps the model inside the mockups directory.
func (s *mcpServer) resolve(file string) (string, error) {
	if file == "" || filepath.IsAbs(file) || !filepath.IsLocal(file) {
		return "", fmt.Errorf("file must be a relative path inside the mockups directory, got %q", file)
	}
	if filepath.Ext(file) != fileExt {
		return "", fmt.Errorf("file must end in %s", fileExt)
	}
	return filepath.Join(s.dir, file), nil
}

func (s *mcpServer) listMockups() (toolResult, error) {
	var files []string
	err := filepath.WalkDir(s.dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && filepath.Ext(path) == fileExt {
			rel, _ := filepath.Rel(s.dir, path)
			files = append(files, rel)
		}
		return nil
	})
	if err != nil {
		return toolResult{}, err
	}
	sort.Strings(files)
	if len(files) == 0 {
		return textResult("no mockups yet"), nil
	}
	return textResult(strings.Join(files, "\n")), nil
}

func (s *mcpServer) writeMockup(file, src string) (toolResult, error) {
	path, err := s.resolve(file)
	if err != nil {
		return toolResult{}, err
	}
	_, probs, err := s.reg.LoadSource(src, path)
	if err != nil {
		return toolResult{}, fmt.Errorf("not written: %w", err)
	}
	if errs := Errors(probs); len(errs) > 0 {
		return toolResult{}, errors.New("not written:\n" + joinProblems(probs))
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return toolResult{}, err
	}
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		return toolResult{}, err
	}
	if len(probs) > 0 {
		return textResult("wrote " + file + ", with design warnings to fix:\n" + joinProblems(probs)), nil
	}
	return textResult("wrote " + file), nil
}

func (s *mcpServer) editMockup(file, old, repl string, all bool) (toolResult, error) {
	path, err := s.resolve(file)
	if err != nil {
		return toolResult{}, err
	}
	src, err := os.ReadFile(path)
	if err != nil {
		return toolResult{}, err
	}
	if old == "" {
		return toolResult{}, errors.New("old is empty")
	}
	n := strings.Count(string(src), old)
	switch {
	case n == 0:
		return toolResult{}, fmt.Errorf("old was not found in %s (read_mockup shows the current text)", file)
	case n > 1 && !all:
		return toolResult{}, fmt.Errorf("old occurs %d times in %s: include more surrounding text, or set all", n, file)
	}
	return s.writeMockup(file, strings.ReplaceAll(string(src), old, repl))
}

func (s *mcpServer) validateMockup(file, src string) (toolResult, error) {
	path, err := s.resolve(file)
	if err != nil {
		return toolResult{}, err
	}
	var probs []Problem
	if src == "" {
		_, probs, err = s.reg.Load(path)
	} else {
		_, probs, err = s.reg.LoadSource(src, path)
	}
	if err != nil {
		return toolResult{}, err
	}
	if errs := Errors(probs); len(errs) > 0 {
		return toolResult{}, errors.New(joinProblems(probs))
	}
	if len(probs) > 0 {
		return textResult("valid, with design warnings:\n" + joinProblems(probs)), nil
	}
	return textResult("ok"), nil
}

func (s *mcpServer) renderMockup(file, screen string, scale float32) (toolResult, error) {
	path, err := s.resolve(file)
	if err != nil {
		return toolResult{}, err
	}
	f, probs, err := s.reg.Load(path)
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
			return toolResult{}, fmt.Errorf("no screen %q in %s", screen, file)
		}
		screens = []*dsl.Screen{sc}
	}
	var res toolResult
	if len(probs) > 0 {
		res.Content = append(res.Content, content{Type: "text", Text: "problems:\n" + joinProblems(probs)})
	}
	sess := NewSession(s.reg)
	for _, sc := range screens {
		img, err := sess.RenderPNG(sc, scale)
		if err != nil {
			return toolResult{}, err
		}
		res.Content = append(res.Content,
			content{Type: "text", Text: fmt.Sprintf("screen %q (%dx%d dp)", sc.Name, sc.Width, sc.Height)},
			content{Type: "image", Data: base64.StdEncoding.EncodeToString(img), MimeType: "image/png"},
		)
	}
	return res, nil
}

// defaultOverviewScale keeps a sheet of several screens within what a model reads at once.
const defaultOverviewScale = 1

func (s *mcpServer) renderOverview(file string, scale float32) (toolResult, error) {
	path, err := s.resolve(file)
	if err != nil {
		return toolResult{}, err
	}
	f, probs, err := s.reg.Load(path)
	if err != nil {
		return toolResult{}, err
	}
	if scale <= 0 {
		scale = defaultOverviewScale
	}
	img, err := NewSession(s.reg).RenderOverview(f.Screens, scale)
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

package gockup

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
)

const (
	// mcpEntryName is the name gockup's server has in an agent's settings.
	mcpEntryName = "gockup"
	// agentTimeout bounds a command of an agent's own.
	agentTimeout = 30 * time.Second
)

// agent is a coding agent gockup knows how to add its MCP server to, for all
// the user's projects.
type agent struct {
	id, name, color string
	// bins are its commands: one of them on the PATH is the agent on this computer
	bins []string
	// macApp is its app on macOS, whose command is an option of its own
	macApp     string
	settings   func() string
	server     func() (mcpEntry, error)
	connect    func(gockup string) error
	disconnect func() error
	// entry is what connect writes, for the user to write it by hand
	entry func(gockup string) string
}

// mcpEntry is gockup's server as an agent's settings have it: the command
// that starts it, or the address it answers at.
type mcpEntry struct{ command, url string }

// The marks are black or white in their brands: those take the text's color.
// The others are written in capitals, which the light theme leaves as they are.
var agents = []agent{
	claudeCode(),
	codexAgent(),
	jsonAgent(agent{id: "cursor", name: "Cursor", color: "#fbf3ee", bins: []string{"cursor", "cursor-agent"}, macApp: "Cursor.app",
		settings: func() string { return inHome(".cursor", "mcp.json") }}, "mcpServers", plainEntry),
	jsonAgent(agent{id: "gemini", name: "Gemini CLI", color: "#4285F4", bins: []string{"gemini"},
		settings: func() string { return inHome(".gemini", "settings.json") }}, "mcpServers", plainEntry),
	jsonAgent(agent{id: "opencode", name: "opencode", color: "#fbf3ee", bins: []string{"opencode"},
		settings: opencodeSettings}, "mcp", func(gockup string) any {
		return struct {
			Type    string   `json:"type"`
			Command []string `json:"command"`
			Enabled bool     `json:"enabled"`
		}{"local", []string{gockup, "mcp"}, true}
	}),
	jsonAgent(agent{id: "copilot", name: "Copilot CLI", color: "#fbf3ee", bins: []string{"copilot"},
		settings: func() string { return inHome(".copilot", "mcp-config.json") }}, "mcpServers", func(gockup string) any {
		return struct {
			Type    string   `json:"type"`
			Command string   `json:"command"`
			Args    []string `json:"args"`
			Tools   []string `json:"tools"`
		}{"local", gockup, []string{"mcp"}, []string{"*"}}
	}),
}

func plainEntry(gockup string) any {
	return struct {
		Command string   `json:"command"`
		Args    []string `json:"args"`
	}{gockup, []string{"mcp"}}
}

func inHome(parts ...string) string {
	home, _ := os.UserHomeDir()
	return filepath.Join(append([]string{home}, parts...)...)
}

// opencodeSettings is the file opencode reads, of the two it can: the one
// there is, or the one it would create.
func opencodeSettings() string {
	dir := filepath.Join(cmp.Or(os.Getenv("XDG_CONFIG_HOME"), inHome(".config")), "opencode")
	if p := filepath.Join(dir, "opencode.jsonc"); isFile(p) {
		return p
	}
	return filepath.Join(dir, "opencode.json")
}

// claudeCode is written by its own command: it rewrites its settings file
// while it runs, and would lose an edit of gockup's.
func claudeCode() agent {
	settings := func() string { return filepath.Join(cmp.Or(os.Getenv("CLAUDE_CONFIG_DIR"), inHome()), ".claude.json") }
	server := func() (mcpEntry, error) { return jsonServer(settings(), "mcpServers") }
	disconnect := func() error {
		_, err := runAgent("claude", "mcp", "remove", "--scope", "user", mcpEntryName)
		return err
	}
	return agent{id: "claude", name: "Claude Code", color: "#D97757", bins: []string{"claude"},
		settings: settings, server: server, disconnect: disconnect,
		connect: func(gockup string) error {
			// add refuses a name it already has
			if s, err := server(); err == nil && s != (mcpEntry{}) {
				if err := disconnect(); err != nil {
					return err
				}
			}
			_, err := runAgent("claude", "mcp", "add", "--scope", "user", mcpEntryName, "--", gockup, "mcp")
			return err
		},
		entry: func(gockup string) string { return jsonEntry(plainEntry(gockup)) },
	}
}

// codexAgent is read and written by its own command: its settings are TOML.
func codexAgent() agent {
	return agent{id: "codex", name: "Codex", color: "#6E7BFF", bins: []string{"codex"},
		settings: func() string {
			return filepath.Join(cmp.Or(os.Getenv("CODEX_HOME"), inHome(".codex")), "config.toml")
		},
		server: func() (mcpEntry, error) {
			out, err := runAgent("codex", "mcp", "get", mcpEntryName, "--json")
			if err != nil {
				return mcpEntry{}, err
			}
			var got struct {
				Transport struct{ Command, URL string }
			}
			err = json.Unmarshal(out, &got)
			return mcpEntry{got.Transport.Command, got.Transport.URL}, err
		},
		connect: func(gockup string) error {
			_, err := runAgent("codex", "mcp", "add", mcpEntryName, "--", gockup, "mcp")
			return err
		},
		disconnect: func() error {
			_, err := runAgent("codex", "mcp", "remove", mcpEntryName)
			return err
		},
		entry: func(gockup string) string {
			return fmt.Sprintf("[mcp_servers.%s]\ncommand = %s\nargs = [\"mcp\"]\n", mcpEntryName, quoteJSON(gockup))
		},
	}
}

// jsonAgent is ag with its settings read and written by gockup: a JSON file
// with the servers by name under key, each as entry makes it.
func jsonAgent(ag agent, key string, entry func(gockup string) any) agent {
	ag.server = func() (mcpEntry, error) { return jsonServer(ag.settings(), key) }
	ag.connect = func(gockup string) error {
		value, err := json.Marshal(entry(gockup))
		if err != nil {
			return err
		}
		return editSettings(ag.settings(), func(src string) (string, error) {
			return setJSONMember(src, key, mcpEntryName, string(value))
		})
	}
	ag.disconnect = func() error {
		return editSettings(ag.settings(), func(src string) (string, error) {
			return removeJSONMember(src, key, mcpEntryName)
		})
	}
	ag.entry = func(gockup string) string { return jsonEntry(entry(gockup)) }
	return ag
}

func jsonEntry(entry any) string {
	value, _ := json.Marshal(entry)
	return quoteJSON(mcpEntryName) + ": " + string(value)
}

// jsonServer is the gockup server in the settings at path, none when the
// file or the entry is not there.
func jsonServer(path, key string) (mcpEntry, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) || err == nil && strings.TrimSpace(string(data)) == "" {
		return mcpEntry{}, nil
	}
	if err != nil {
		return mcpEntry{}, err
	}
	root, err := parseJSONC(string(data))
	if err != nil {
		return mcpEntry{}, err
	}
	settings, _ := root.val.(map[string]any)
	servers, _ := settings[key].(map[string]any)
	entry, _ := servers[mcpEntryName].(map[string]any)
	var s mcpEntry
	switch command := entry["command"].(type) {
	case string:
		s.command = command
	case []any:
		if len(command) > 0 {
			s.command, _ = command[0].(string)
		}
	}
	for _, k := range []string{"url", "httpUrl"} {
		if url, ok := entry[k].(string); ok {
			s.url = url
		}
	}
	return s, nil
}

// editSettings writes what edit makes of the settings at path, "" when there
// are none. An error leaves them as they were.
func editSettings(path string, edit func(src string) (string, error)) error {
	fail := func(err error) error {
		return fmt.Errorf("Its settings were left as they are: %s, %w", filepath.Base(path), err)
	}
	mode := fs.FileMode(0o600)
	// a link, as dotfiles managers make, stays one: its target is what is written
	if target, err := filepath.EvalSymlinks(path); err == nil {
		path = target
	}
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fail(err)
	}
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}
	out, err := edit(string(data))
	if err != nil {
		return fail(err)
	}
	if out == string(data) {
		return nil
	}
	if _, err := parseJSONC(out); err != nil {
		return fail(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fail(err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*")
	if err != nil {
		return fail(err)
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.WriteString(out)
	if err = errors.Join(err, tmp.Chmod(mode), tmp.Close()); err != nil {
		return fail(err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return fail(err)
	}
	return nil
}

// runAgent runs a command of an agent's, from the home directory: the
// settings of a project it was run in are not the user's.
func runAgent(name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), agentTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = inHome()
	cmd.WaitDelay = time.Second
	quiet(cmd)
	out, err := cmd.Output()
	if err == nil {
		return out, nil
	}
	if ctx.Err() != nil {
		return nil, fmt.Errorf("%s did not answer in %s", name, agentTimeout)
	}
	why := err.Error()
	if exit, ok := errors.AsType[*exec.ExitError](err); ok {
		why = cmp.Or(reason(string(exit.Stderr)+"\n"+string(out)), why)
	}
	return nil, fmt.Errorf("%s %s %s failed: %s", name, args[0], args[1], why)
}

// reason is the line of a failed command's output that tells why: the cause
// Codex gives under "Caused by:", or the first that is not a warning.
func reason(out string) string {
	lines := slices.DeleteFunc(strings.Split(out, "\n"), func(l string) bool {
		return strings.TrimSpace(l) == "" || strings.HasPrefix(l, "WARNING")
	})
	if len(lines) == 0 {
		return ""
	}
	line := lines[0]
	if i := slices.Index(lines, "Caused by:"); i >= 0 && i+1 < len(lines) {
		line = strings.TrimPrefix(strings.TrimSpace(lines[i+1]), "0: ")
	}
	return strings.TrimSpace(line)
}

// useShellPath adds to the PATH what the user's shell has in its: a window
// started from the desktop's launcher is often without the agents', and
// without the node some of them run on.
func useShellPath() {
	if path := shellPath(); path != "" {
		os.Setenv("PATH", os.Getenv("PATH")+string(os.PathListSeparator)+path)
	}
}

// gockupCommand is the gockup an agent is to start: the one on the PATH, by
// the name that stays from one version to the next, or the one running. Never
// os.Executable, a build in the cache when there are design systems installed.
func gockupCommand() (string, error) {
	p, err := exec.LookPath("gockup")
	if err != nil {
		p, err = exec.LookPath(os.Args[0])
	}
	if err != nil {
		return "", err
	}
	return filepath.Abs(p)
}

type agentState int

const (
	agentMissing agentState = iota // not on this computer
	agentOff
	agentOld // its entry starts a gockup that is gone
	agentOn
)

// agentStatus is an agent as it was last looked at, and the command of its entry.
type agentStatus struct {
	agent
	state   agentState
	command string
}

func (ag agent) look() agentStatus {
	st := agentStatus{agent: ag}
	if !ag.here() {
		return st
	}
	st.state = agentOff
	s, err := ag.server()
	if err != nil {
		// settings that cannot be read say why when they are connected
		return st
	}
	st.command = s.command
	switch {
	case s.url != "":
		st.state = agentOn
	case s.command != "":
		st.state = agentOn
		if _, err := exec.LookPath(s.command); err != nil {
			st.state = agentOld
		}
	}
	return st
}

func (ag agent) here() bool {
	if runtime.GOOS == "darwin" && ag.macApp != "" && (isDir("/Applications/"+ag.macApp) || isDir(inHome("Applications", ag.macApp))) {
		return true
	}
	return slices.ContainsFunc(ag.bins, func(bin string) bool {
		_, err := exec.LookPath(bin)
		return err == nil
	})
}

// tilde is path with the user's home as ~.
func tilde(path string) string {
	if rest, ok := strings.CutPrefix(path, inHome()+string(os.PathSeparator)); ok {
		return "~/" + filepath.ToSlash(rest)
	}
	return path
}

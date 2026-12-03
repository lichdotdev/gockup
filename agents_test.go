package gockup

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"gioui.org/layout"
	"gioui.org/op"

	"github.com/lichdotdev/gockup/dsl"
)

// fakeClaude and fakeCodex keep what they were told to add as the real ones
// do, and refuse what they refuse.
const (
	fakeClaude = `f="$HOME/.claude.json"
case "$2" in
add) if [ -s "$f" ]; then echo "MCP server gockup already exists in user config" >&2; exit 1; fi
	echo "{\"mcpServers\":{\"gockup\":{\"type\":\"stdio\",\"command\":\"$7\",\"args\":[\"$8\"]}}}" >"$f" ;;
remove) : >"$f" ;;
esac`
	fakeCodex = `f="$HOME/.codex-entry"
if [ -f "$HOME/.codex-broken" ]; then
	printf 'WARNING: x\nError: failed to load configuration\n\nCaused by:\n    0: config.toml:12:7: extra =\n' >&2; exit 1
fi
case "$2" in
add) echo "{\"transport\":{\"type\":\"stdio\",\"command\":\"$5\"}}" >"$f" ;;
get) cat "$f" 2>/dev/null ;;
remove) rm "$f" ;;
esac`
)

// agentsHome is a computer with the agents of bins and gockup on it, and
// nothing else: the home directory and where gockup is.
func agentsHome(t *testing.T, bins ...string) (home, gockup string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake agents are shell scripts")
	}
	home = t.TempDir()
	bin := t.TempDir()
	t.Setenv("HOME", home)
	for _, env := range []string{"XDG_CONFIG_HOME", "CLAUDE_CONFIG_DIR", "CODEX_HOME"} {
		t.Setenv(env, "")
	}
	t.Setenv("PATH", bin+":/usr/bin:/bin")
	for _, name := range append(bins, "gockup") {
		body := map[string]string{"claude": fakeClaude, "codex": fakeCodex}[name]
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	onlyAgents(t, bins...)
	return home, filepath.Join(bin, "gockup")
}

// onlyAgents leaves gockup the agents of bins to know of, whatever else the
// machine running the test has in /usr/bin.
func onlyAgents(t *testing.T, bins ...string) {
	all := agents
	t.Cleanup(func() { agents = all })
	agents = slices.DeleteFunc(slices.Clone(all), func(ag agent) bool {
		return !slices.Contains(bins, ag.bins[0])
	})
}

func writeFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o640); err != nil {
		t.Fatal(err)
	}
}

func TestEachAgentIsConnectedAndDisconnected(t *testing.T) {
	_, gockup := agentsHome(t, "claude", "codex", "cursor", "gemini", "opencode", "copilot")
	if len(agents) != 6 {
		t.Fatalf("%d agents, want 6", len(agents))
	}
	for _, ag := range agents {
		t.Run(ag.id, func(t *testing.T) {
			if st := ag.look(); st.state != agentOff {
				t.Fatalf("at first: %v", st.state)
			}
			if err := ag.connect("/gone/gockup"); err != nil {
				t.Fatal(err)
			}
			if st := ag.look(); st.state != agentOld || st.command != "/gone/gockup" {
				t.Errorf("an entry of a gockup that is gone: %v, %s", st.state, st.command)
			}
			if err := ag.connect(gockup); err != nil {
				t.Fatal(err)
			}
			if st := ag.look(); st.state != agentOn || st.command != gockup {
				t.Errorf("connected: %v, %s", st.state, st.command)
			}
			if err := ag.disconnect(); err != nil {
				t.Fatal(err)
			}
			if st := ag.look(); st.state != agentOff {
				t.Errorf("disconnected: %v", st.state)
			}
			if !strings.Contains(ag.entry(gockup), gockup) {
				t.Errorf("entry to copy: %s", ag.entry(gockup))
			}
		})
	}
}

func TestAnEntryByAddressIsConnected(t *testing.T) {
	home, _ := agentsHome(t, "cursor")
	writeFile(t, filepath.Join(home, ".cursor", "mcp.json"), `{"mcpServers": {"gockup": {"url": "http://127.0.0.1:7531/mcp"}}}`)
	if st := agents[0].look(); st.state != agentOn {
		t.Errorf("state %v", st.state)
	}
}

func TestConnectingKeepsALinkAndItsTargetsMode(t *testing.T) {
	home, gockup := agentsHome(t, "gemini")
	target := filepath.Join(home, "dotfiles", "gemini.json")
	writeFile(t, target, "{}")
	link := filepath.Join(home, ".gemini", "settings.json")
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	before, _ := os.Stat(target)
	if err := agents[0].connect(gockup); err != nil {
		t.Fatal(err)
	}
	if info, _ := os.Lstat(link); info.Mode()&os.ModeSymlink == 0 {
		t.Error("the link was replaced by a file")
	}
	after, _ := os.Stat(target)
	if data, _ := os.ReadFile(target); !strings.Contains(string(data), gockup) || after.Mode() != before.Mode() {
		t.Errorf("the target: %v, %s", after.Mode(), data)
	}
}

func TestSettingsThatDoNotParseAreLeftAsTheyWere(t *testing.T) {
	home, gockup := agentsHome(t, "codex", "cursor")
	path := filepath.Join(home, ".cursor", "mcp.json")
	const broken = "{\n  \"mcpServers\": {\n    oops\n  }\n}"
	writeFile(t, path, broken)
	err := agents[1].connect(gockup)
	if err == nil || err.Error() != "Its settings were left as they are: mcp.json, line 3: a name in quotes is missing" {
		t.Errorf("error %v", err)
	}
	if data, _ := os.ReadFile(path); string(data) != broken {
		t.Errorf("written anyway: %s", data)
	}
	writeFile(t, filepath.Join(home, ".codex-broken"), "")
	if err := agents[0].connect(gockup); err == nil || err.Error() != "codex mcp add failed: config.toml:12:7: extra =" {
		t.Errorf("error %v", err)
	}
}

// startStudio is the window as its start leaves it, the agents looked for.
func startStudio(t *testing.T) *studio {
	t.Helper()
	a := newStudio(single(NewRegistry()), testDB(t), func() {})
	a.checkAgents()
	a.askAboutAgents()
	return a
}

func (a *studio) inTurn(f func()) {
	a.mu.Lock()
	defer a.mu.Unlock()
	f()
}

// settled waits for the agents' commands to be done, and checks the screen they leave.
func settled(t *testing.T, a *studio) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(time.Millisecond) {
		busy := false
		a.inTurn(func() { busy = len(a.agents.busy) > 0 })
		if !busy {
			break
		}
		if time.Now().After(end) {
			t.Fatal("still connecting")
		}
	}
	a.inTurn(func() { checkUI(t, a) })
}

func checkUI(t *testing.T, a *studio) {
	t.Helper()
	for _, p := range a.ui.Validate(&dsl.File{Screens: []*dsl.Screen{a.view}}) {
		if !strings.Contains(p.Msg, "goto") {
			t.Errorf("app UI problem: %s", p)
		}
	}
	a.uiSess.Layout(layout.Context{Ops: new(op.Ops)}, a.view)
}

func (a *studio) dialogSource() string {
	var b strings.Builder
	a.agentsDialog(&b)
	return b.String()
}

func has(t *testing.T, src string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(src, w) {
			t.Errorf("no %q in\n%s", w, src)
		}
	}
}

func TestTheFirstStartConnectsTheAgentsPicked(t *testing.T) {
	home, gockup := agentsHome(t, "claude", "codex", "cursor", "gemini")
	writeFile(t, filepath.Join(home, ".cursor", "mcp.json"), "{oops")
	a := startStudio(t)
	if a.dialog != "agents" {
		t.Fatalf("dialog %q", a.dialog)
	}
	checkUI(t, a)
	has(t, a.dialogSource(), `name="Claude Code" detail="~/.claude.json"`, `text="Connect 4"`)
	a.act("agent-pick:gemini")
	has(t, a.dialogSource(), `text="Connect 3"`)
	a.inTurn(func() { a.act("agents-connect") })
	settled(t, a)
	has(t, a.dialogSource(), `title="2 of 3 agents connected"`, "Its settings were left as they are", "agent-copy:cursor",
		"Cursor and Gemini CLI stay in Settings › MCP, not connected")
	a.act("agent-copy:cursor")
	if !strings.Contains(a.clip, gockup) {
		t.Errorf("copied %q", a.clip)
	}
	writeFile(t, filepath.Join(home, ".cursor", "mcp.json"), "{}")
	a.inTurn(func() { a.act("agent-connect:cursor") })
	settled(t, a)
	has(t, a.dialogSource(), `title="3 agents connected"`, askForMockup)
	a.act("dialog-close")
	a.checkAgents()
	a.askAboutAgents()
	if a.dialog != "" || strings.Contains(a.homeScreen(), "AgentRow") {
		t.Errorf("asked again about what it was told: dialog %q", a.dialog)
	}
	if isFile(filepath.Join(home, ".gemini", "settings.json")) {
		t.Error("the agent taken out was written to")
	}
}

func TestAnAgentInstalledLaterGetsANotice(t *testing.T) {
	agentsHome(t, "cursor", "gemini", "opencode")
	all := agents
	agents = all[:1]
	a := startStudio(t)
	a.act("dialog-close")
	agents = all
	a.checkAgents()
	a.askAboutAgents()
	if a.dialog != "" {
		t.Fatalf("dialog %q, want the notice", a.dialog)
	}
	checkUI(t, a)
	has(t, a.homeScreen(), "Gemini CLI is on this computer now", "opencode is on this computer now")
	a.act("agent-dismiss:gemini")
	if strings.Contains(a.homeScreen(), "Gemini CLI") {
		t.Error("still there when dismissed")
	}
	a.inTurn(func() { a.act("agent-connect:opencode") })
	settled(t, a)
	if a.status != "opencode is connected. Restart it if it is open." || strings.Contains(a.homeScreen(), "AgentRow") {
		t.Errorf("connected: status %q\n%s", a.status, a.homeScreen())
	}
}

func TestWithEveryAgentConnectedTheStartAsksNothing(t *testing.T) {
	_, gockup := agentsHome(t, "cursor")
	if err := agents[0].connect(gockup); err != nil {
		t.Fatal(err)
	}
	a := startStudio(t)
	if seen, _ := a.db.Setting(agentsSeenSetting); a.dialog != "" || seen != "cursor" {
		t.Errorf("dialog %q, seen %q", a.dialog, seen)
	}
}

func TestTheSettingsConnectAndDisconnectAgents(t *testing.T) {
	_, gockup := agentsHome(t, "cursor", "gemini")
	if err := agents[0].connect("/gone/gockup"); err != nil {
		t.Fatal(err)
	}
	a := startStudio(t)
	a.act("dialog-close")
	a.act("settings")
	has(t, a.settingsScreen(), `open="settings-section:mcp"`, "ThemeSegment")
	a.sys.mcpURL = "http://127.0.0.1:7531/mcp"
	frames := make(chan bool, 10)
	a.invalidate = func() { frames <- true }
	a.inTurn(func() { a.act("settings-section:" + mcpSettings) })
	// the click's, then that of the agents looked at again
	<-frames
	<-frames
	a.invalidate = func() {}
	a.inTurn(func() {
		has(t, a.settingsScreen(), "It starts /gone/gockup, which is gone", "Update", "Not connected", "gockup mcp", a.sys.mcpURL)
		a.act("agent-connect:cursor")
	})
	settled(t, a)
	a.inTurn(func() {
		if st := a.agent("cursor"); st.state != agentOn || st.command != gockup {
			t.Errorf("updated: %v, %s", st.state, st.command)
		}
		has(t, a.settingsScreen(), `goto="agent-off:cursor"`)
		a.act("agent-off:cursor")
	})
	settled(t, a)
	a.inTurn(func() {
		if st := a.agent("cursor"); st.state != agentOff {
			t.Errorf("disconnected: %v", st.state)
		}
	})
}

func TestTheSettingsSayWhenThereIsNoAgent(t *testing.T) {
	agentsHome(t)
	agents = []agent{{id: "a", name: "A"}, {id: "b", name: "B"}}
	a := startStudio(t)
	if a.dialog != "" {
		t.Errorf("dialog %q with no agent", a.dialog)
	}
	a.settings, a.section = true, mcpSettings
	a.regen()
	checkUI(t, a)
	has(t, a.settingsScreen(), "AgentsNone", "gockup looks for A and B.")
}

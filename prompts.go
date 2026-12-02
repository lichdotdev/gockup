package gockup

import (
	"encoding/json"
	"fmt"
	"strings"
)

// prompts are the MCP prompts the server offers; Claude Code shows each as
// the slash command /mcp__gockup__<name>.
var prompts = []map[string]any{{
	"name": "from_app",
	"description": "Mock up an existing Gio app: read its UI code and rebuild every screen as a gockup project " +
		"drawn with the design system's components.",
	"arguments": []map[string]any{
		{"name": "project", "description": "the project to write, named after the app when omitted", "required": false},
		{"name": "path", "description": "where the app's UI code is, the whole repository when omitted", "required": false},
		{"name": "design_system", "description": "the design system to draw with, as list_design_systems names it; the default when omitted", "required": false},
	},
}}

func (s *mcpServer) getPrompt(params json.RawMessage) (any, *rpcError) {
	var p struct {
		Name      string            `json:"name"`
		Arguments map[string]string `json:"arguments"`
	}
	if err := json.Unmarshal(params, &p); err != nil || p.Name != "from_app" {
		return nil, &rpcError{-32602, fmt.Sprintf("no prompt %q", p.Name)}
	}
	reg, err := s.sys.get(p.Arguments["design_system"])
	if err != nil {
		return nil, &rpcError{-32602, err.Error()}
	}
	text := fromAppText(reg, p.Arguments["project"], p.Arguments["path"], p.Arguments["design_system"])
	return map[string]any{
		"description": prompts[0]["description"],
		"messages":    []map[string]any{{"role": "user", "content": map[string]any{"type": "text", "text": text}}},
	}, nil
}

// fromAppText is the from_app prompt: the steps, then the components the
// mockups can use, reg's.
func fromAppText(reg *Registry, project, path, ds string) string {
	if project == "" {
		project = "a project named after the app"
	} else {
		project = fmt.Sprintf("the project %q", project)
	}
	if path == "" {
		path = "this repository"
	} else {
		path = "`" + path + "`"
	}
	with := ""
	if ds != "" {
		with = fmt.Sprintf(" and design_system %q", ds)
	}
	var b strings.Builder
	fmt.Fprintf(&b, `Turn the existing Gio app's UI into %s: one gockup screen for every screen of the app, drawn with the design system's real components below, so the user can rework the UI in mockups.

1. Survey. Read the app's UI code in %s: every screen (a function or type that lays out a whole window or page), the navigation between screens, and the states each screen shows (empty, loading, error, filled). Done when you hold a list of every screen with its states and where each control leads; show that list to the user.
2. Map. Match each widget of those screens to a component below. Done when every widget has its component or sits on a list of gaps: a widget no component draws is a gap, drawn meanwhile as a plain Box of its size; when the user wants it drawn for real, register it in the design system's adapter package and call add_design_system again.
3. Project. Create %s with create_project%s. Give every flow (sign in, onboarding, settings) a group, and every piece repeated across screens a fragment in a group of its family, written before the screens that use it.
4. Screens. Write one screen per write_item, sized as the app's window, with every state as a screen of its own ("Login – error") and every control that navigates carrying goto to its target. After each write, render_screen and compare it with the app (with a screenshot when the user has one); fix it until it matches. Done when every screen and state of the survey is written, renders, and links as the app does.
5. Report the screens written, the gaps, and what was approximated.

`, project, path, project, with)
	b.WriteString(syntaxReference)
	b.WriteString(reg.Describe())
	return b.String()
}

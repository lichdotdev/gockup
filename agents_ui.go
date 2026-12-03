package gockup

import (
	"fmt"
	"slices"
	"strings"
	"sync"
)

// agentsSeenSetting is the settings key of the agents, by id, the user was
// asked about: gockup asks once for each.
const agentsSeenSetting = "agents-seen"

// askForMockup is what the user can tell an agent just connected.
const askForMockup = "Draw my app's main screen in gockup"

// agentsUI is what the window knows of the agents, and what it is doing with them.
type agentsUI struct {
	list []agentStatus // nil until they were looked for
	// asking are those the Connect dialog lists, unpicked the ones the user
	// took out; asked is whether Connect was clicked.
	asking   []string
	unpicked map[string]bool
	asked    bool
	busy     map[string]bool
	failed   map[string]string // why, by agent
}

func (a *studio) agent(id string) *agentStatus {
	i := slices.IndexFunc(a.agents.list, func(st agentStatus) bool { return st.id == id })
	if i < 0 {
		return nil
	}
	return &a.agents.list[i]
}

// checkAgents looks at every agent on this computer; it runs their commands,
// so never with a.mu held.
func (a *studio) checkAgents() {
	list := make([]agentStatus, len(agents))
	var wg sync.WaitGroup
	for i, ag := range agents {
		wg.Go(func() { list[i] = ag.look() })
	}
	wg.Wait()
	a.mu.Lock()
	// one being connected or disconnected tells its own state when it is done
	for i := range list {
		if old := a.agent(list[i].id); old != nil && a.agents.busy[old.id] {
			list[i] = *old
		}
	}
	a.agents.list = list
	a.regen()
	a.mu.Unlock()
	a.invalidate()
}

// askAboutAgents opens the Connect dialog at the first start that finds an
// agent to connect; the ones installed later get a notice (newAgents).
func (a *studio) askAboutAgents() {
	a.mu.Lock()
	defer a.mu.Unlock()
	asking := a.newAgents()
	if len(asking) == 0 {
		// all connected already: the next one is new
		a.sawAgents(a.agentsHere()...)
		return
	}
	if seen, err := a.db.Setting(agentsSeenSetting); seen != "" || err != nil || a.dialog != "" {
		return
	}
	a.dialog, a.agents.asking = "agents", asking
	a.regen()
	a.invalidate()
}

func (a *studio) agentsHere() []string {
	var ids []string
	for _, st := range a.agents.list {
		if st.state != agentMissing {
			ids = append(ids, st.id)
		}
	}
	return ids
}

// newAgents are the agents to connect the user was not asked about yet.
func (a *studio) newAgents() []string {
	kept, _ := a.db.Setting(agentsSeenSetting)
	seen := strings.Split(kept, ",")
	return slices.DeleteFunc(a.agentsHere(), func(id string) bool {
		return a.agent(id).state == agentOn || slices.Contains(seen, id)
	})
}

func (a *studio) sawAgents(ids ...string) {
	kept, _ := a.db.Setting(agentsSeenSetting)
	seen := strings.FieldsFunc(kept, func(r rune) bool { return r == ',' })
	for _, id := range ids {
		if !slices.Contains(seen, id) {
			seen = append(seen, id)
		}
	}
	if err := a.db.SetSetting(agentsSeenSetting, strings.Join(seen, ",")); err != nil {
		a.status = err.Error()
	}
}

func (a *studio) closeAgents() {
	a.sawAgents(a.agents.asking...)
	a.agents.asking, a.agents.unpicked, a.agents.asked = nil, nil, false
}

// pickAgent takes the agent out of the ones to connect, or back in.
func (a *studio) pickAgent(id string) {
	if a.agents.unpicked == nil {
		a.agents.unpicked = map[string]bool{}
	}
	a.agents.unpicked[id] = !a.agents.unpicked[id]
}

func (a *studio) connectPicked() {
	a.agents.asked = true
	for _, id := range a.pickedAgents() {
		a.connectAgent(id)
	}
}

// pickedAgents are the ones Connect connects.
func (a *studio) pickedAgents() []string {
	return slices.DeleteFunc(slices.Clone(a.agents.asking), func(id string) bool { return a.agents.unpicked[id] })
}

func (a *studio) connectAgent(id string) {
	a.changeAgent(id, func(ag agent) error {
		gockup, err := gockupCommand()
		if err != nil {
			return err
		}
		return ag.connect(gockup)
	})
}

func (a *studio) disconnectAgent(id string) {
	a.changeAgent(id, func(ag agent) error { return ag.disconnect() })
}

// changeAgent runs change on the agent, off the window's turn, and then looks
// at what it is.
func (a *studio) changeAgent(id string, change func(agent) error) {
	st := a.agent(id)
	if st == nil || a.agents.busy[id] {
		return
	}
	if a.agents.busy == nil {
		a.agents.busy, a.agents.failed = map[string]bool{}, map[string]string{}
	}
	a.agents.busy[id] = true
	delete(a.agents.failed, id)
	ag := st.agent
	go func() {
		err := change(ag)
		now := ag.look()
		a.mu.Lock()
		delete(a.agents.busy, id)
		*a.agent(id) = now
		if err != nil {
			a.agents.failed[id] = err.Error()
		} else {
			a.sawAgents(id)
			if now.state == agentOn && a.dialog == "" && !a.settings {
				a.status = ag.name + " is connected. Restart it if it is open."
			}
		}
		a.regen()
		a.mu.Unlock()
		a.invalidate()
	}()
}

// copyAgentEntry copies what connecting the agent would have written.
func (a *studio) copyAgentEntry(id string) error {
	gockup, err := gockupCommand()
	if st := a.agent(id); err == nil && st != nil {
		a.clip = st.entry(gockup)
	}
	return err
}

// agentsDialog writes the Connect dialog: what it asks, and once Connect was
// clicked, what came of each.
func (a *studio) agentsDialog(b *strings.Builder) {
	picked := a.pickedAgents()
	on := 0
	var left []string
	for _, id := range a.agents.asking {
		if a.agent(id).state == agentOn {
			on++
		} else if !a.agents.busy[id] {
			left = append(left, a.agent(id).name)
		}
	}
	working := slices.ContainsFunc(picked, func(id string) bool { return a.agents.busy[id] })
	title, text := "Connect your agents", "Your agent draws the mockups, through gockup's MCP server. These are on this computer and don't have it yet."
	done := a.agents.asked && !working
	if done {
		title, text = plural(on, "agent")+" connected", "Restart the ones that are open: an agent finds its MCP servers when it starts."
		switch {
		case on == 0:
			title, text = "Not connected", "The entry can be copied, for you to put it there by hand."
		case on < len(picked):
			title = fmt.Sprintf("%d of %s connected", on, plural(len(picked), "agent"))
		}
	}
	fmt.Fprintf(b, "Flex axis=horizontal justify=center { Inset top=90 { Surface { AgentsBox title=%q text=%q {\n", title, text)
	rows := a.agents.asking
	if a.agents.asked {
		rows = picked
	}
	b.WriteString("AgentList {\n")
	for i, id := range rows {
		if i > 0 {
			b.WriteString("HLine\n")
		}
		if a.agents.asked {
			a.agentRow(b, id, "")
			continue
		}
		pick := "AgentPick"
		if a.agents.unpicked[id] {
			pick = `AgentPick bg="#00000000" line="#80726a" mark="#00000000"`
		}
		st := a.agent(id)
		writeAgentRow(b, st, st.name, tilde(st.settings()), "#9c8d84", "agent-pick:"+id, pick)
	}
	b.WriteString("}\n")
	switch {
	case !a.agents.asked:
		b.WriteString("Text text=\"Each gets one entry, gockup, for all your projects. Nothing else in its settings changes.\" size=12 color=\"#9c8d84\"\n")
		b.WriteString("AgentsFoot text=\"Later, in Settings › MCP\" {\nAgentsCancel\n")
		if len(picked) > 0 {
			fmt.Fprintf(b, "AgentsMain text=\"Connect %d\" open=\"agents-connect\"\n", len(picked))
		}
		b.WriteString("}\n")
	case working:
		b.WriteString("AgentsFoot text=\"Connecting…\"\n")
	default:
		if on > 0 {
			b.WriteString("Flex axis=vertical spacing=8 align=stretch {\nText text=\"Then ask one of them, in your app's folder:\" size=12 color=\"#9c8d84\"\n")
			a.copyBox(b, askForMockup)
			b.WriteString("}\n")
		}
		fmt.Fprintf(b, "AgentsFoot text=%q { AgentsMain text=\"Done\" open=\"dialog-close\" }\n", leftToSettings(left))
	}
	b.WriteString("} } } }\n")
}

// leftToSettings tells where the agents named, not connected, can be later.
func leftToSettings(names []string) string {
	switch n := len(names); n {
	case 0:
		return ""
	case 1:
		return names[0] + " stays in Settings › MCP, not connected"
	default:
		return strings.Join(names[:n-1], ", ") + " and " + names[n-1] + " stay in Settings › MCP, not connected"
	}
}

func (a *studio) copyBox(b *strings.Builder, text string) {
	label := "Copy"
	if a.copied == text {
		label = "Copied"
	}
	fmt.Fprintf(b, "CopyBox text=%q copyText=%q copy=%q\n", text, label, "copy:"+text)
}

func writeAgentRow(b *strings.Builder, st *agentStatus, name, detail, detailColor, open, right string) {
	fmt.Fprintf(b, "AgentRow name=%q detail=%q detailColor=%q icon=%q color=%q tint=%q open=%q {\n%s\n}\n",
		name, detail, detailColor, "agent-"+st.id+".svg", st.color, st.color+"26", open, right)
}

// agentRow writes an agent with its state and what can be done about it;
// off is what it offers one that is on, "" for nothing.
func (a *studio) agentRow(b *strings.Builder, id, off string) {
	st := a.agent(id)
	detail, detailColor, right := tilde(st.settings()), "#9c8d84", ""
	state := func(text, color string) { right = fmt.Sprintf("AgentState text=%q color=%q\n", text, color) }
	button := func(text, open string) { right += fmt.Sprintf("AgentButton text=%q open=%q\n", text, open) }
	connect := "agent-connect:" + id
	switch {
	case a.agents.busy[id] && st.state == agentOn:
		state("Disconnecting…", "#9c8d84")
	case a.agents.busy[id]:
		state("Connecting…", "#9c8d84")
	case a.agents.failed[id] != "":
		detail, detailColor = a.agents.failed[id], "#ff8fab"
		copyText, copyEntry := "Copy the entry", "agent-copy:"+id
		if a.copied == copyEntry {
			copyText = "Copied"
		}
		button(copyText, copyEntry)
		if st.state == agentOn {
			button("Try again", off)
		} else {
			button("Try again", connect)
		}
	case st.state == agentOn:
		state("Connected", okColor)
		if off != "" {
			right += fmt.Sprintf("Inset left=6 { Text text=\"Disconnect\" size=12 color=\"#9c8d84\" goto=%q }\n", off)
		}
	case st.state == agentOld:
		detail, detailColor = "It starts "+tilde(st.command)+", which is gone", warnColor
		state("Old entry", warnColor)
		button("Update", connect)
	default:
		state("Not connected", "#9c8d84")
		button("Connect", connect)
	}
	writeAgentRow(b, st, st.name, detail, detailColor, "", right)
}

// agentNotices writes, over the projects, the agents installed since the user
// was last asked.
func (a *studio) agentNotices(b *strings.Builder) {
	if a.dialog == "agents" {
		return
	}
	for _, id := range a.newAgents() {
		b.WriteString("AgentList {\n")
		if st := a.agent(id); a.agents.busy[id] || a.agents.failed[id] != "" {
			a.agentRow(b, id, "")
		} else {
			writeAgentRow(b, st, st.name+" is on this computer now", "Connect it to draw mockups from it too.", "#9c8d84", "",
				fmt.Sprintf("Inset right=6 { Text text=\"Dismiss\" size=12 color=\"#9c8d84\" goto=%q }\nAgentsMain text=\"Connect\" open=%q", "agent-dismiss:"+id, "agent-connect:"+id))
		}
		b.WriteString("}\n")
	}
}

// mcpSection writes the settings' MCP section: the agents on this computer,
// then what any other takes.
func (a *studio) mcpSection(b *strings.Builder) {
	var missing, names []string
	for _, ag := range agents {
		names = append(names, ag.name)
	}
	for _, st := range a.agents.list {
		if st.state == agentMissing {
			missing = append(missing, st.name)
		}
	}
	here := a.agentsHere()
	about := "The ones on this computer. One connected draws in gockup from any folder, once it is restarted."
	if len(here) == 0 {
		about = "Your agent draws the mockups, through gockup's MCP server."
	}
	fmt.Fprintf(b, "Flex axis=vertical spacing=10 align=stretch {\nSettingsTitle title=\"Agents\" text=%q\n", about)
	switch {
	case a.agents.list == nil:
		b.WriteString("Text text=\"Looking for them…\" size=12 color=\"#9c8d84\"\n")
	case len(here) == 0:
		fmt.Fprintf(b, "AgentsNone text=%q\n", "gockup looks for "+strings.Join(names[:len(names)-1], ", ")+" and "+names[len(names)-1]+". Install one and it shows here.")
	default:
		b.WriteString("AgentList {\n")
		for i, id := range here {
			if i > 0 {
				b.WriteString("HLine\n")
			}
			a.agentRow(b, id, "agent-off:"+id)
		}
		b.WriteString("}\n")
		if len(missing) > 0 {
			fmt.Fprintf(b, "Text text=%q size=12 color=%q\n", "Not on this computer: "+strings.Join(missing, ", "), mutedColor)
		}
	}
	b.WriteString("}\n")
	other := "Add a server named gockup that runs this command."
	if a.sys.mcpURL != "" {
		other = "Add a server named gockup that runs this command, or with this window open, at the address."
	}
	fmt.Fprintf(b, "Flex axis=vertical spacing=10 align=stretch {\nSettingsTitle title=\"Any other agent\" text=%q\n", other)
	a.copyBox(b, "gockup mcp")
	if a.sys.mcpURL != "" {
		a.copyBox(b, a.sys.mcpURL)
	}
	b.WriteString("}\n")
}

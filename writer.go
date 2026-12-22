package gockup

import (
	"encoding/json"
	"strings"
)

// writerSetting is the agent that wrote last over MCP, as it names itself: its
// server is often another process than the window that draws its pointer.
const writerSetting = "mcp-writer"

// unknownWriter names the pointer of an agent gockup does not know.
const unknownWriter = "Model"

// clientEnv hands the client's name to the server started in this one's place,
// which no initialize will tell it.
const clientEnv = "GOCKUP_MCP_CLIENT"

// clientName is the name in initialize's params.
func clientName(params json.RawMessage) string {
	var p struct {
		ClientInfo struct {
			Name string `json:"name"`
		} `json:"clientInfo"`
	}
	json.Unmarshal(params, &p)
	return p.ClientInfo.Name
}

// sign tells the window who is about to write. One that fails leaves the
// pointer with another name, which is no reason to refuse the write.
func (s *mcpServer) sign(tool string) {
	for _, t := range tools {
		if t["name"] == tool && t["annotations"] == reads {
			return
		}
	}
	if was, err := s.db.Setting(writerSetting); err == nil && was != s.client {
		s.db.SetSetting(writerSetting, s.client)
	}
}

// writer is the name on the model's pointer: the agent's, as the settings list
// it, for its id is in the name it gives ("claude-code", "codex-mcp-client").
func (a *studio) writer() string {
	client, _ := a.db.Setting(writerSetting)
	for _, g := range agents {
		if strings.Contains(strings.ToLower(client), g.id) {
			return g.name
		}
	}
	return unknownWriter
}

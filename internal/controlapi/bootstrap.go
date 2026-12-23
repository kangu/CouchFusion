// Package controlapi contains the wire types shared by the local launcher and
// the managed server. The two programs register their own routes and guards.
package controlapi

// Bootstrap describes the deployment, independently of the server language.
// Backend is retained for workbenches that predate mode. Those clients use
// "go" to enable local writes and "rust" to select managed views.
type Bootstrap struct {
	Version      string     `json:"version"`
	Mode         string     `json:"mode"`
	Backend      string     `json:"backend"`
	Capabilities []string   `json:"capabilities"`
	DevOrigins   []string   `json:"devOrigins,omitempty"`
	WorkspaceID  string     `json:"workspaceId,omitempty"`
	SiteID       string     `json:"siteId,omitempty"`
	Agent        *AgentInfo `json:"agent,omitempty"`
}

type AgentInfo struct {
	Model           *string `json:"model"`
	ReasoningEffort *string `json:"reasoningEffort"`
}

func LocalBootstrap() Bootstrap {
	return Bootstrap{Version: "1", Mode: "local", Backend: "go", Capabilities: []string{}}
}

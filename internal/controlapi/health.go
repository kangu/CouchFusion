package controlapi

import "github.com/nuxt-apps/couchfusion/internal/agent/model"

type DependencyHealth struct {
	Available bool   `json:"available"`
	Version   string `json:"version,omitempty"`
	Path      string `json:"path,omitempty"`
	URL       string `json:"url,omitempty"`
	Problem   string `json:"problem,omitempty"`
}

type Health struct {
	Git     DependencyHealth     `json:"git"`
	Bun     DependencyHealth     `json:"bun"`
	Node    DependencyHealth     `json:"node"`
	CouchDB DependencyHealth     `json:"couchdb"`
	Agent   model.AgentReadiness `json:"agent"`
}

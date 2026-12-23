package controlapi

type WorkspaceSummary struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Root         string `json:"root"`
	Available    bool   `json:"available"`
	Problem      string `json:"problem,omitempty"`
	CreatedAt    string `json:"createdAt"`
	LastOpenedAt string `json:"lastOpenedAt"`
}

//go:build linux || darwin

package managed

import (
	"net/http/httptest"
	"strings"
	"testing"
)

// Lock down the managed v1 surface independently of which implementation
// ships. Probe the actual ServeMux without executing any mutating handlers.
func TestManagedV1RouteContract(t *testing.T) {
	s := testServer(t)
	for _, want := range []string{
		"GET /api/v1/bootstrap",
		"GET /api/v1/onboarding",
		"GET /api/v1/workspaces",
		"GET /api/v1/workspaces/{ws}",
		"GET /api/v1/workspaces/{ws}/health",
		"GET /api/v1/workspaces/{ws}/sites/{site}",
		"GET /api/v1/workspaces/{ws}/sites/{site}/components",
		"POST /api/v1/workspaces/{ws}/sites/{site}/components/generate",
		"GET /api/v1/workspaces/{ws}/sites/{site}/components/trash",
		"POST /api/v1/workspaces/{ws}/sites/{site}/components/trash/{tid}/restore",
		"POST /api/v1/workspaces/{ws}/sites/{site}/components/registry/rebuild",
		"DELETE /api/v1/workspaces/{ws}/sites/{site}/components/{cid}",
		"GET /api/v1/workspaces/{ws}/sites/{site}/components/{cid}/usage",
		"GET /api/v1/workspaces/{ws}/sites/{site}/components/{cid}/source",
		"GET /api/v1/workspaces/{ws}/sites/{site}/dev",
		"POST /api/v1/workspaces/{ws}/sites/{site}/dev/start",
		"POST /api/v1/workspaces/{ws}/sites/{site}/dev/stop",
		"POST /api/v1/workspaces/{ws}/sites/{site}/dev/restart",
		"GET /api/v1/workspaces/{ws}/sites/{site}/events",
		"GET /api/v1/jobs/{id}",
		"POST /api/v1/jobs/{id}/cancel",
		"GET /api/v1/jobs/{id}/events",
		"GET /api/v1/workspaces/{ws}/repos",
		"GET /api/v1/workspaces/{ws}/repos/{repo}/status",
		"GET /api/v1/workspaces/{ws}/repos/{repo}/diff",
		"POST /api/v1/workspaces/{ws}/repos/{repo}/discard",
		"POST /api/v1/workspaces/{ws}/repos/{repo}/commit",
		"POST /api/v1/workspaces/{ws}/repos/{repo}/fetch",
		"POST /api/v1/workspaces/{ws}/repos/{repo}/pull",
		"POST /api/v1/workspaces/{ws}/repos/{repo}/push",
		"GET /api/v1/workspaces/{ws}/sites/{site}/pages",
		"POST /api/v1/workspaces/{ws}/sites/{site}/requests",
		"GET /api/v1/workspaces/{ws}/sites/{site}/requests",
		"POST /api/v1/workspaces/{ws}/sites/{site}/requests/{jid}/apply",
		"GET /api/v1/workspaces/{ws}/sites/{site}/prod",
		"POST /api/v1/workspaces/{ws}/sites/{site}/prod/deploy",
		"POST /api/v1/workspaces/{ws}/sites/{site}/prod/rollback",
		"GET /api/v1/services",
		"GET /api/v1/services/{unit}/logs",
	} {
		method, path, _ := strings.Cut(want, " ")
		_, matched := s.mux.Handler(httptest.NewRequest(method, path, nil))
		if matched != want {
			t.Errorf("%s matched %q", want, matched)
		}
	}
	for _, route := range []string{
		"POST /api/v1/workspaces/register", "POST /api/v1/workspaces/initialize",
		"POST /api/v1/workspaces/demo/sites", "POST /api/v1/workspaces/demo/layers",
		"POST /api/v1/system/dependencies/bun/install", "PUT /api/v1/config",
		"POST /api/v1/workspaces/demo/sites/blog/agent-conversations",
		"POST /api/v1/processes/example/restart", "PATCH /api/v1/onboarding",
	} {
		method, path, _ := strings.Cut(route, " ")
		_, matched := s.mux.Handler(httptest.NewRequest(method, path, nil))
		if matched != "/api/" {
			t.Errorf("local-only route %s exposed under %s", route, matched)
		}
	}
}

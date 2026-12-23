package state

import (
	"database/sql"
	"testing"
)

func TestAuditSeparatesTunnelAndTailnetLogins(t *testing.T) {
	s := openStore(t, t.TempDir())
	for _, tc := range []struct{ login, via string }{{"operator@example.test", "tailnet"}, {"", "tunnel"}} {
		if err := s.Audit(t.Context(), tc.login, "POST", "/api/v1/test", 409); err != nil {
			t.Fatal(err)
		}
		var login sql.NullString
		var via, method, path string
		var status int
		if err := s.db.QueryRow("SELECT via,login,method,path,status FROM audit ORDER BY id DESC LIMIT 1").Scan(&via, &login, &method, &path, &status); err != nil {
			t.Fatal(err)
		}
		if via != tc.via || login.String != tc.login || login.Valid != (tc.login != "") || method != "POST" || path != "/api/v1/test" || status != 409 {
			t.Fatal("wrong audit identity or request")
		}
	}
}

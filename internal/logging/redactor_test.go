package logging

import (
	"strings"
	"testing"
)

func TestRedactorCoversManagedJournalAndLauncherOutput(t *testing.T) {
	common := NewRedactor([]string{"CUSTOM"})
	with := common.WithValues([]string{"exact-private", ""})
	for _, text := range []string{
		"CUSTOM=private", "cf_cp_s=private;", "AuthSession=private", "Cookie: foo=private",
		"Authorization: Bearer private", "https://user:private@example.test", "access_token=private",
		`{"api_key":"private"}`, "admin_auth: 'private value'", "passwd=private",
		"COUCHFUSION_CONTROL_TOKEN=private", "secret=private", "https://example.test/?token=private&n=2",
		"console exact-private", "Set-Cookie AuthSession=private; Version=1",
	} {
		if safe := with.Text(text); strings.Contains(safe, "private") || !strings.Contains(safe, "[redacted]") {
			t.Errorf("secret leaked in %q", safe)
		}
	}
	if common.Text("console exact-private") != "console exact-private" {
		t.Fatal("request-specific secret bled into global redactor")
	}
}

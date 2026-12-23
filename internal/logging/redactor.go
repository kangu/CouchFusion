package logging

import (
	"regexp"
	"strings"
)

// Redactor is shared by launcher processes, job snapshots and the managed
// journal. WithValues adds secrets specific to a single process or request.
type Redactor struct {
	secrets *regexp.Regexp
	values  []string
}

var (
	userinfo        = regexp.MustCompile(`(?i)([a-z][a-z0-9+.-]*://)([^\s/@]+(?::[^\s/@]*)?@)`)
	sensitiveHeader = regexp.MustCompile(`(?i)(\b(?:authorization|cookie|set-cookie)\s*:\s*)[^\r\n]+`)
)

func NewRedactor(extraKeys []string) Redactor {
	keys := []string{"password", "passwd", "token", "authorization", "cookie_secret", "admin_auth", "secret", "api_key", "private_key", "AuthSession", "cf_cp_s"}
	for _, key := range extraKeys {
		if key = strings.TrimSpace(key); key != "" {
			keys = append(keys, regexp.QuoteMeta(key))
		}
	}
	// Accept prefixed environment names, query parameters and quoted JSON.
	pattern := `(?i)((?:` + strings.Join(keys, "|") + `)["']?\s*[:=]\s*)("(?:\\.|[^"\\])*"|'[^']*'|[^\s,;&]+)`
	return Redactor{secrets: regexp.MustCompile(pattern)}
}

func (r Redactor) WithValues(values []string) Redactor {
	r.values = append(append([]string{}, r.values...), values...)
	return r
}

func (r Redactor) Text(value string) string {
	for _, secret := range r.values {
		if secret != "" {
			value = strings.ReplaceAll(value, secret, "[redacted]")
		}
	}
	value = userinfo.ReplaceAllString(value, `${1}[redacted]@`)
	value = sensitiveHeader.ReplaceAllString(value, `${1}[redacted]`)
	return r.secrets.ReplaceAllString(value, `${1}[redacted]`)
}

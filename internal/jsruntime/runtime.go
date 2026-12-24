// Package jsruntime defines the two local site toolchains. Runtime preferences
// are identifiers, never command names supplied by a workspace or a browser.
package jsruntime

const (
	Bun  = "bun"
	Node = "node"
)

func Valid(value string) bool { return value == Bun || value == Node }

// WithDefault preserves the old Bun behavior for configuration predating the
// runtime setting. Unknown values still have to pass validation.
func WithDefault(value string) string {
	if value == "" {
		return Bun
	}
	return value
}

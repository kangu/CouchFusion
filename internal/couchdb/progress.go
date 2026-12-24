package couchdb

import (
	"strings"

	"github.com/nuxt-apps/couchfusion/internal/aptprogress"
)

const progressPrelude = `
cf_progress() {
  if [ "${COUCHFUSION_WEB_INSTALL:-}" = 1 ]; then
    echo "cf:couchdb:$1"
  fi
}
`

var installStages = map[string]string{
	"update":       "Updating package lists",
	"dependencies": "Checking required packages",
	"repository":   "Adding the Apache CouchDB repository",
	"refresh":      "Checking available CouchDB versions",
	"configure":    "Configuring CouchDB for local access",
	"packages":     "Preparing the CouchDB package",
	"brew.update":  "Updating Homebrew",
	"brew.install": "Installing CouchDB with Homebrew",
	"start":        "Starting the CouchDB service",
	"verify":       "Checking CouchDB and its system databases",
}

// InstallProgress returns a line handler for one installation. Script output can
// contain credentials. Only fixed labels and validated APT percentages may leave
// this function, never command output or the free-form APT status message.
func InstallProgress(report func(stage, text string, percent int)) func(string) {
	var apt func(string)
	return func(line string) {
		if key, ok := strings.CutPrefix(line, "cf:couchdb:"); ok {
			if label, known := installStages[key]; known {
				report(key, label, 0)
				switch key {
				case "packages":
					apt = aptprogress.For("CouchDB", report)
				case "dependencies":
					apt = aptprogress.For("required packages", func(stage, text string, percent int) {
						report("dependencies."+stage, text, percent)
					})
				default:
					apt = nil
				}
			}
			return
		}
		if apt != nil {
			apt(line)
		}
	}
}

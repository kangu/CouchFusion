package couchdb

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestInstallProgressAcceptsOnlyKnownPhasesAndMeasuredPercentages(t *testing.T) {
	var seen []string
	handle := InstallProgress(func(stage, text string, percent int) {
		if strings.Contains(text, "fixture") {
			t.Fatal("leaked package output")
		}
		seen = append(seen, fmt.Sprintf("%s:%d", stage, percent))
	})
	for _, line := range []string{
		"cf:couchdb:fixture", "dlstatus:1:12:fixture", "cf:couchdb:dependencies", "dlstatus:1:97.2354:fixture",
		"cf:couchdb:packages", "unknown:1:30:fixture", "dlstatus:1:NaN:fixture", "dlstatus:1:+Inf:fixture",
		"dlstatus:1:-1:fixture", "dlstatus:1:150:fixture", "dlstatus:1:0:fixture", "dlstatus:1:0:fixture",
		"dlstatus:1:3.71:fixture", "dlstatus:1:5:fixture", "dlstatus:1:1:fixture", "dlstatus:1:99.1:fixture",
		"dlstatus:1:100:fixture", "pmstatus:couchdb:20.9:fixture", "pmstatus:couchdb:20.9:fixture",
		"cf:couchdb:verify", "pmstatus:couchdb:99:fixture",
	} {
		handle(line)
	}
	want := []string{"dependencies:0", "dependencies.download:97", "packages:0", "download:0", "download:3",
		"download:99", "download:100", "install:20", "verify:0"}
	if !slices.Equal(seen, want) {
		t.Fatalf("unexpected progress: %v", seen)
	}
}

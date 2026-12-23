package prompt

import (
	_ "embed"
	"strings"
)

// These instructions are shared verbatim with the Rust runner during cutover.
//
//go:embed managed/vps-line.txt
var vpsLine string

//go:embed managed/unattended-line.txt
var unattendedLine string

//go:embed managed/validation-line.txt
var validationLine string

//go:embed managed/request-instructions.txt
var requestInstructions string

//go:embed managed/request-pages.txt
var requestPages string

func ManagedComponent(text string) string {
	return DeveloperInstructions() + "\n" + vpsLine + "\n" + unattendedLine + "\n" + validationLine +
		"\n\nFollow this first-party skill:\n\n" + ComponentGuide() + "\n\n---\n\nComponent request:\n\n" + strings.TrimSpace(text) + "\n"
}

func ManagedRequest(text string) string {
	return requestInstructions + "\n" + vpsLine + "\n" + unattendedLine + "\n" + validationLine + "\n\n" + requestPages +
		"\nIf .couchfusion/request/conversation.json exists, read it for the preceding requests and outcomes before handling this follow-up.\n\nFor content components follow this first-party skill:\n\n" +
		ComponentGuide() + "\n\n---\n\nRequest:\n\n" + strings.TrimSpace(text) + "\n"
}

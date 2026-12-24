// Package aptprogress converts APT::Status-Fd lines into safe web job updates.
package aptprogress

import (
	"math"
	"strconv"
	"strings"
)

// For returns a line handler for one package command. APT emits
// kind:item:percentage:message. Never log the item or the free-form message.
func For(subject string, report func(stage, text string, percent int)) func(string) {
	var previous string
	var last int
	return func(line string) {
		fields := strings.SplitN(line, ":", 4)
		if len(fields) != 4 || fields[1] == "" {
			return
		}
		var operation, label string
		switch fields[0] {
		case "dlstatus":
			operation, label = "download", "Downloading "
		case "pmstatus":
			operation, label = "install", "Installing "
		default:
			return
		}
		value, err := strconv.ParseFloat(fields[2], 64)
		if err != nil || math.IsNaN(value) || value < 0 || value > 100 {
			return
		}
		percent := int(value)
		// Download and installation each run from 0 to 100. Keep the first,
		// final and roughly every fifth percentage point in the bounded log.
		if operation == previous && (percent <= last || percent-last < 5 && percent != 100 && last != 0) {
			return
		}
		previous, last = operation, percent
		report(operation, label+subject, percent)
	}
}

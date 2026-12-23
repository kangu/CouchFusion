//go:build linux || darwin

package managed

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/nuxt-apps/couchfusion/internal/controlapi"
)

const maxProposalBytes = 5 << 20

type operationSummary struct {
	Op   string `json:"op"`
	Path string `json:"path"`
	Text string `json:"text"`
}

type proposal struct {
	Summary    string            `json:"summary"`
	Operations []json.RawMessage `json:"operations"`
}

type checkedProposal struct {
	Operations []json.RawMessage `json:"operations"`
	BaseRevs   map[string]string `json:"baseRevs"`
}

func shortSummary(text string) string {
	s := strings.TrimSpace(text)
	if utf8.RuneCountInString(s) > 4000 {
		s = string([]rune(s)[:4000])
	}
	return s
}

// Only the description (and the layer's check preview) goes into the job.
// Preserve raw operations with their base revisions in private controller state.
func describeOperations(ops []json.RawMessage) ([]operationSummary, error) {
	if len(ops) > 50 {
		return nil, errors.New("A request may propose at most 50 page operations.")
	}
	summaries := make([]operationSummary, 0, len(ops))
	for i, op := range ops {
		var row map[string]json.RawMessage
		if json.Unmarshal(op, &row) != nil {
			return nil, fmt.Errorf("Operation %d must be an object.", i+1)
		}
		text := func(key string) string {
			var value string
			_ = json.Unmarshal(row[key], &value)
			return value
		}
		kind, name := text("op"), text("path")
		var label string
		switch kind {
		case "page.update":
			var fields []string
			for _, field := range []string{"title", "seo", "body", "layout"} {
				if raw, ok := row[field]; ok && !bytes.Equal(raw, []byte("null")) {
					fields = append(fields, field)
				}
			}
			locale := ""
			if lang := text("locale"); lang != "" {
				locale = " (" + lang + ")"
			}
			label = "Update " + name + locale + ": " + strings.Join(fields, ", ")
		case "page.create":
			state := text("publicationState")
			if state == "" {
				state = "draft"
			}
			label = fmt.Sprintf("Create %s \"%s\" (%s)", name, text("title"), state)
		case "page.move":
			name = text("from")
			label = "Move " + name + " to " + text("to")
			if string(row["keepRedirect"]) == "true" {
				label += ", keep a redirect"
			}
		case "page.copyContent":
			name = text("to")
			label = "Replace the content of " + name + " with " + text("from")
		case "page.publication":
			label = "Set " + name + " to " + text("state")
		default:
			return nil, fmt.Errorf("Operation %d has an unknown type.", i+1)
		}
		summaries = append(summaries, operationSummary{Op: kind, Path: name, Text: label})
	}
	return summaries, nil
}

func readProposal(f *requestFolder) (proposal, []operationSummary, error) {
	var p proposal
	data, err := f.files.read("operations.json", maxProposalBytes)
	if errors.Is(err, fs.ErrNotExist) {
		return p, []operationSummary{}, nil
	}
	if err != nil {
		return p, nil, errors.New("Could not safely read operations.json within the 5 MiB limit.")
	}
	data = bytes.TrimSpace(data)
	if len(data) == 0 || data[0] != '{' || json.Unmarshal(data, &p) != nil {
		return p, nil, errors.New("Expected operations.json to contain a summary and a list of operations.")
	}
	summaries, err := describeOperations(p.Operations)
	return p, summaries, err
}

func (s *server) proposals() tree { return tree{root: s.cfg.Server.StateDir, prefix: "requests"} }

func (s *server) proposalState(id string) string {
	if !agentID.MatchString(id) {
		return "none"
	}
	for _, suffix := range []string{"", "applied.", "partial."} {
		if info, err := fs.Stat(s.proposals(), id+"."+suffix+"json"); err == nil && info.Mode().IsRegular() {
			if suffix == "" {
				return "pending"
			}
			return strings.TrimSuffix(suffix, ".")
		}
	}
	return "none"
}

type pageProblem struct {
	Index   *int   `json:"index"`
	Message string `json:"message"`
}

type pageCheck struct {
	OK       bool              `json:"ok"`
	Preview  []json.RawMessage `json:"preview"`
	Problems []pageProblem     `json:"problems"`
}

func (t *task) checkProposal(p proposal, descriptions []operationSummary, err error, fallback string, revs map[string]string, result map[string]any) *controlapi.Error {
	result["summary"] = optional(shortSummary(fallback))
	if err != nil {
		t.warn("request.proposal", err.Error())
		result["operations"] = []operationSummary{}
		result["check"] = pageCheck{Problems: []pageProblem{{Message: err.Error()}}, Preview: []json.RawMessage{}}
		return nil
	}
	if summary := shortSummary(p.Summary); summary != "" {
		result["summary"] = summary
	}
	result["operations"] = descriptions
	if len(p.Operations) == 0 {
		t.info("request.proposal", "No page changes proposed.")
		return nil
	}
	t.info("request.check", fmt.Sprintf("Checking %d proposed page operations.", len(p.Operations)))
	body, err := json.Marshal(checkedProposal{Operations: p.Operations, BaseRevs: revs})
	if err != nil || len(body) > maxControlResponse {
		return problem("validation", "The checked page proposal is too large.")
	}
	status, raw, issue := t.s.dev[t.snapshot.SiteID].pageControl(t.ctx, "pages/check", body, time.Minute)
	if issue != nil {
		return issue
	}
	var check pageCheck
	if json.Unmarshal(raw, &check) != nil {
		return problem("process", "The dev server sent an invalid check result.")
	}
	check.OK = check.OK && status == 200
	if check.Preview == nil {
		check.Preview = []json.RawMessage{}
	}
	if check.Problems == nil {
		check.Problems = []pageProblem{}
	}
	if !check.OK && len(check.Problems) == 0 {
		check.Problems = append(check.Problems, pageProblem{Message: "The page check failed."})
	}
	result["check"] = check
	if !check.OK {
		t.warn("request.proposal", "The proposed page changes failed validation and cannot be applied.")
		return nil
	}
	path := filepath.Join(t.s.cfg.Server.StateDir, "requests")
	if os.MkdirAll(path, 0700) != nil || t.s.proposals().createExclusive(t.snapshot.ID+".json", body, 0600) != nil {
		return problem("filesystem", "Could not save the checked page proposal.")
	}
	result["applyState"] = "pending"
	t.info("request.proposal", "Page changes are ready for review.")
	return nil
}

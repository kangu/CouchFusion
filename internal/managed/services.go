//go:build linux || darwin

package managed

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/nuxt-apps/couchfusion/internal/controlapi"
	"github.com/nuxt-apps/couchfusion/internal/jobs"
)

type serviceSnapshot struct {
	Unit               string  `json:"unit"`
	Description        string  `json:"description"`
	Kind               string  `json:"kind"`
	ActiveState        string  `json:"activeState"`
	SubState           string  `json:"subState"`
	MainPID            uint32  `json:"mainPid,omitempty"`
	MemoryCurrentBytes *uint64 `json:"memoryCurrentBytes,omitempty"`
	Since              string  `json:"since,omitempty"`
	User               string  `json:"user,omitempty"`
	StartsAtBoot       *bool   `json:"startsAtBoot,omitempty"`
}

const showProperties = "Id,Description,ActiveState,SubState,MainPID,MemoryCurrent,ActiveEnterTimestamp,User,UnitFileState"

func serviceKind(unit string) string {
	switch {
	case strings.HasPrefix(unit, "cf-site@") || strings.HasPrefix(unit, "cf-build@"):
		return "prod"
	case strings.HasPrefix(unit, "cf-"):
		return "dev"
	case slices.Contains([]string{"caddy.service", "couchdb.service", "couchfusion.service", "tailscaled.service", "polkit.service", "ssh.service"}, unit):
		return "system"
	default:
		return "adopted"
	}
}

func properties(raw []byte) map[string]string {
	result := map[string]string{}
	for line := range strings.SplitSeq(string(raw), "\n") {
		if k, v, ok := strings.Cut(line, "="); ok {
			result[k] = v
		}
	}
	return result
}

func (s *server) showService(ctx context.Context, unit string) serviceSnapshot {
	raw, _ := runTool(ctx, 128<<10, s.cfg.Toolchain.Systemctl, nil, "show", unit, "-p", showProperties, "--timestamp=unix")
	props := properties(raw)
	result := serviceSnapshot{Unit: unit, Kind: serviceKind(unit), Description: props["Description"], ActiveState: props["ActiveState"], SubState: props["SubState"], User: props["User"]}
	if result.ActiveState == "" {
		result.ActiveState = "unknown"
	}
	if result.SubState == "" {
		result.SubState = "unknown"
	}
	if n, err := strconv.ParseUint(props["MainPID"], 10, 32); err == nil {
		result.MainPID = uint32(n)
	}
	if n, err := strconv.ParseUint(props["MemoryCurrent"], 10, 64); err == nil {
		result.MemoryCurrentBytes = &n
	}
	if v := props["UnitFileState"]; v != "" {
		enabled := strings.HasPrefix(v, "enabled")
		result.StartsAtBoot = &enabled
	}
	if raw, ok := strings.CutPrefix(props["ActiveEnterTimestamp"], "@"); ok {
		if t, err := strconv.ParseInt(raw, 10, 64); err == nil && t > 0 && t <= 253402300799 {
			result.Since = time.Unix(t, 0).UTC().Format(time.RFC3339)
		}
	}
	return result
}

func (s *server) services(w http.ResponseWriter, r *http.Request) {
	statuses := make([]serviceSnapshot, len(s.cfg.Services.Units))
	ctx, cancel := context.WithTimeout(r.Context(), toolTimeout)
	defer cancel()
	for i, unit := range s.cfg.Services.Units {
		statuses[i] = s.showService(ctx, unit)
	}
	controlapi.WriteData(w, 200, statuses)
}

func journalEvent(line []byte) (jobs.Event, bool) {
	var entry struct {
		Message   json.RawMessage `json:"MESSAGE"`
		Priority  string          `json:"PRIORITY"`
		Timestamp string          `json:"__REALTIME_TIMESTAMP"`
	}
	if json.Unmarshal(line, &entry) != nil || len(entry.Message) == 0 {
		return jobs.Event{}, false
	}
	var msg string
	switch entry.Message[0] {
	case '"':
		if json.Unmarshal(entry.Message, &msg) != nil {
			return jobs.Event{}, false
		}
	case '[':
		var raw []byte
		if json.Unmarshal(entry.Message, &raw) != nil {
			return jobs.Event{}, false
		}
		msg = strings.ToValidUTF8(string(raw), "�")
	default:
		return jobs.Event{}, false
	}
	event := jobs.Event{Code: "journal", Text: redact.Text(msg), Stream: "stdout"}
	if n, err := strconv.ParseUint(entry.Priority, 10, 8); err == nil && n <= 3 {
		event.Stream = "stderr"
	}
	if micros, err := strconv.ParseInt(entry.Timestamp, 10, 64); err == nil && micros >= 0 && micros <= 253402300799999999 {
		event.Time = time.UnixMicro(micros).UTC()
	}
	return event, true
}

func (s *server) serviceLogs(w http.ResponseWriter, r *http.Request) {
	unit := r.PathValue("unit")
	if !slices.Contains(s.cfg.Services.Units, unit) {
		fail(w, "not_found", "Service not found.")
		return
	}
	count := 200
	if raw := r.URL.Query().Get("lines"); raw != "" {
		n, err := strconv.ParseUint(raw, 10, 16)
		if err != nil || n < 1 || n > 1000 {
			fail(w, "validation", "lines must be 1–1000.")
			return
		}
		count = int(n)
	}
	logs, err := runTool(r.Context(), 4<<20, s.cfg.Toolchain.Journalctl, nil, "-u", unit, "-n", strconv.Itoa(count), "-o", "json", "--no-pager")
	if err != nil {
		fail(w, "unavailable", "Could not read the journal.")
		return
	}
	events := []jobs.Event{}
	for line := range bytes.SplitSeq(logs, []byte{'\n'}) {
		if e, ok := journalEvent(line); ok {
			e.ID = uint64(len(events)) + 1
			events = append(events, e)
			if len(events) >= count {
				break
			}
		}
	}
	controlapi.WriteData(w, 200, events)
}

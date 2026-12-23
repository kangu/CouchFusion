package controlapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
)

// Error contains only information that is safe to show in a browser and save with a job.
type Error struct {
	Code    string         `json:"code"`
	Message string         `json:"message"`
	Fields  map[string]any `json:"fields,omitempty"`
}

func (e *Error) Error() string { return e.Message }

func Status(code string) int {
	switch code {
	case "validation", "config":
		return http.StatusUnprocessableEntity
	case "conflict", "process":
		return http.StatusConflict
	case "not_found":
		return http.StatusNotFound
	case "unavailable":
		return http.StatusServiceUnavailable
	case "git":
		return http.StatusBadGateway
	case "unauthorized":
		return http.StatusUnauthorized
	case "forbidden":
		return http.StatusForbidden
	case "unsupported_media_type":
		return http.StatusUnsupportedMediaType
	case "request_too_large":
		return http.StatusRequestEntityTooLarge
	case "invalid_request":
		return http.StatusBadRequest
	default:
		return http.StatusInternalServerError
	}
}

func WriteJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func WriteError(w http.ResponseWriter, problem *Error) {
	WriteJSON(w, Status(problem.Code), map[string]any{"error": problem})
}

func WriteData(w http.ResponseWriter, status int, data any) {
	WriteJSON(w, status, map[string]any{"data": data})
}

// Cursor gives a reconnecting EventSource priority over its original URL.
func Cursor(r *http.Request) (uint64, error) {
	value := r.Header.Get("Last-Event-ID")
	if value == "" {
		value = r.URL.Query().Get("after")
	}
	if value == "" {
		return 0, nil
	}
	return strconv.ParseUint(value, 10, 64)
}

// Stream is written by a single goroutine, including heartbeats.
type Stream struct {
	w       http.ResponseWriter
	flusher http.Flusher
	event   string
}

func StartStream(w http.ResponseWriter, name string) *Stream {
	f, ok := w.(http.Flusher)
	if !ok {
		WriteError(w, &Error{Code: "internal", Message: "Streaming is unavailable"})
		return nil
	}
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	f.Flush()
	return &Stream{w: w, flusher: f, event: name}
}

func (s *Stream) Send(id uint64, payload any) bool {
	data, err := json.Marshal(payload)
	if err != nil {
		return false
	}
	if _, err = fmt.Fprintf(s.w, "id: %d\nevent: %s\ndata: %s\n\n", id, s.event, data); err != nil {
		return false
	}
	s.flusher.Flush()
	return true
}

func (s *Stream) KeepAlive() bool {
	if _, err := fmt.Fprint(s.w, ":keepalive\n\n"); err != nil {
		return false
	}
	s.flusher.Flush()
	return true
}

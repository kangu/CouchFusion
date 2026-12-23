package controlapi

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestErrorAndDataEnvelopes(t *testing.T) {
	for code, want := range map[string]int{"config": 422, "validation": 422, "conflict": 409, "process": 409, "not_found": 404, "unavailable": 503, "git": 502, "unauthorized": 401, "forbidden": 403, "unsupported_media_type": 415, "request_too_large": 413, "invalid_request": 400, "internal": 500, "filesystem": 500} {
		w := httptest.NewRecorder()
		WriteError(w, &Error{Code: code, Message: "problem", Fields: map[string]any{"count": 3}})
		if w.Code != want || !strings.Contains(w.Body.String(), `"error":{"code":"`+code+`","message":"problem","fields":{"count":3}}`) || w.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%s: %v %s", code, w.Code, w.Body)
		}
	}
	w := httptest.NewRecorder()
	WriteData(w, 202, false)
	if w.Code != 202 || w.Body.String() != "{\"data\":false}\n" || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("invalid data response %v", w)
	}
}

func TestSSECursorAndFraming(t *testing.T) {
	r := httptest.NewRequest("GET", "/events?after=13", nil)
	if cursor, err := Cursor(r); err != nil || cursor != 13 {
		t.Fatal(cursor, err)
	}
	r.Header.Set("Last-Event-ID", "17")
	if cursor, err := Cursor(r); err != nil || cursor != 17 {
		t.Fatal(cursor, err)
	}
	r.Header.Set("Last-Event-ID", "-2")
	if _, err := Cursor(r); err == nil {
		t.Fatal("bad cursor accepted")
	}
	w := httptest.NewRecorder()
	stream := StartStream(w, "job")
	if stream == nil || !stream.Send(18, "line1\nline2") || !stream.KeepAlive() || !w.Flushed || w.Body.String() != "id: 18\nevent: job\ndata: \"line1\\nline2\"\n\n:keepalive\n\n" || w.Header().Get("X-Accel-Buffering") != "no" {
		t.Fatalf("invalid SSE %v", w)
	}
}

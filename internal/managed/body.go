//go:build linux || darwin

package managed

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"time"

	"github.com/nuxt-apps/couchfusion/internal/controlapi"
)

const maxBody = 1 << 20

func readBody(w http.ResponseWriter, r *http.Request, dst any, limit int64) bool {
	rc := http.NewResponseController(w)
	_ = rc.SetReadDeadline(time.Now().Add(60 * time.Second))
	defer rc.SetReadDeadline(time.Time{})
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
	if err != nil {
		fail(w, "request_too_large", "Request body is too large or could not be read.")
		return false
	}
	b = bytes.TrimSpace(b)
	if len(b) == 0 {
		b = []byte("{}")
	}
	decoder := json.NewDecoder(bytes.NewReader(b))
	decoder.DisallowUnknownFields()
	if b[0] != '{' || decoder.Decode(dst) != nil || decoder.Decode(&struct{}{}) != io.EOF {
		fail(w, "invalid_request", "Expected one valid JSON request object.")
		return false
	}
	return true
}

func problem(code, message string) *controlapi.Error {
	return &controlapi.Error{Code: code, Message: message}
}

func respond(w http.ResponseWriter, status int, data any, err *controlapi.Error) {
	if err != nil {
		controlapi.WriteError(w, err)
		return
	}
	controlapi.WriteData(w, status, data)
}

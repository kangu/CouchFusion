//go:build linux || darwin

package managed

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/nuxt-apps/couchfusion/internal/controlapi"
)

const maxBody = 1 << 20

func readBody[T any](w http.ResponseWriter, r *http.Request, dst *T, limit int64) bool {
	rc := http.NewResponseController(w)
	_ = rc.SetReadDeadline(time.Now().Add(60 * time.Second))
	defer rc.SetReadDeadline(time.Time{})
	if r.ContentLength > limit {
		fail(w, "request_too_large", "Request body is too large.")
		return false
	}
	// Decode straight from the bounded stream. Keeping another complete
	// copy is expensive for requests with base64-encoded screenshots.
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	decoder.DisallowUnknownFields()
	// Every destination is a request struct. Decode through its pointer so
	// an explicit JSON null can be distinguished from an empty object.
	err := decoder.Decode(&dst)
	if err == io.EOF {
		return true // an empty body is equivalent to {}
	}
	if err == nil && dst != nil {
		_, err = decoder.Token()
		if err == io.EOF {
			return true
		}
	}
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		fail(w, "request_too_large", "Request body is too large.")
	} else {
		fail(w, "invalid_request", "Expected one valid JSON request object.")
	}
	return false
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

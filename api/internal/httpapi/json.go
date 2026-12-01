package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
)

// errorBody is the shape of every error response: {"error":"message"}.
type errorBody struct {
	Error string `json:"error"`
}

// writeJSON sends v as JSON with the given status code. Headers must be set
// before WriteHeader, because WriteHeader sends them.
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	// Encode errors here mean the client went away; nothing useful to do.
	_ = json.NewEncoder(w).Encode(v)
}

// writeError sends {"error": msg}. Keep msg safe to show to anyone: no
// internal details, SQL, or token contents.
func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, errorBody{Error: msg})
}

// decodeJSON reads exactly one JSON value from the body into dst, with a
// size cap and strict field checking.
func decodeJSON(w http.ResponseWriter, r *http.Request, maxBytes int64, dst any) error {
	// MaxBytesReader stops reading after maxBytes and makes Decode fail with
	// *http.MaxBytesError, which the caller turns into 413.
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields() // typos like "task" instead of "tasks" fail loudly
	if err := dec.Decode(dst); err != nil {
		return err
	}
	// A second Decode must hit EOF, otherwise the body had trailing data.
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return errors.New("body must contain a single JSON object")
	}
	return nil
}

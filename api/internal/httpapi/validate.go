package httpapi

import (
	"bytes"
	"errors"
	"fmt"
	"regexp"
	"strconv"

	"grove-api/internal/merge"
	"grove-api/internal/store"
)

// Limits on what one sync request may contain.
const (
	maxIDLen          = 128
	maxRecordsPerKind = 5000
)

// idPattern allows the characters Grove ids use (task_abc_123, proj-x, a.b:c).
// regexp.MustCompile panics on a bad pattern, which is fine for a constant
// pattern checked once at startup.
var idPattern = regexp.MustCompile(`^[A-Za-z0-9_.:-]+$`)

// syncRequest is the POST /api/sync body.
type syncRequest struct {
	Since    int64          `json:"since"`
	Tasks    []store.Record `json:"tasks"`
	Projects []store.Record `json:"projects"`
	Garden   *store.Garden  `json:"garden"`
}

// validate checks everything the store relies on. Errors name the bad field,
// for example "tasks[3]: id has invalid characters".
func (req syncRequest) validate() error {
	if req.Since < 0 {
		return errors.New("since must be >= 0")
	}
	if len(req.Tasks) > maxRecordsPerKind || len(req.Projects) > maxRecordsPerKind {
		return fmt.Errorf("at most %d tasks and %d projects per request", maxRecordsPerKind, maxRecordsPerKind)
	}
	for i, r := range req.Tasks {
		if err := validateRecord(r); err != nil {
			return fmt.Errorf("tasks[%d]: %w", i, err)
		}
	}
	for i, r := range req.Projects {
		if err := validateRecord(r); err != nil {
			return fmt.Errorf("projects[%d]: %w", i, err)
		}
	}
	if g := req.Garden; g != nil {
		if _, err := merge.ParseTime(g.UpdatedAt); err != nil {
			return errors.New("garden: updatedAt must be an RFC 3339 timestamp")
		}
		if !isJSONObject(g.Data) {
			return errors.New("garden: data must be a JSON object")
		}
	}
	return nil
}

func validateRecord(r store.Record) error {
	switch {
	case r.ID == "":
		return errors.New("id is required")
	case len(r.ID) > maxIDLen:
		return fmt.Errorf("id longer than %d characters", maxIDLen)
	case !idPattern.MatchString(r.ID):
		return errors.New("id has invalid characters")
	}
	if _, err := merge.ParseTime(r.UpdatedAt); err != nil {
		return errors.New("updatedAt must be an RFC 3339 timestamp")
	}
	if r.DeletedAt != nil {
		if _, err := merge.ParseTime(*r.DeletedAt); err != nil {
			return errors.New("deletedAt must be an RFC 3339 timestamp")
		}
		return nil // tombstones may omit data
	}
	if !isJSONObject(r.Data) {
		return errors.New("data must be a JSON object")
	}
	return nil
}

// isJSONObject reports whether raw (already valid JSON, thanks to the
// decoder) is an object like {...} rather than a number, string or array.
func isJSONObject(raw []byte) bool {
	raw = bytes.TrimSpace(raw)
	return len(raw) > 0 && raw[0] == '{'
}

// parseSince reads the ?since= query value. Missing means 0 (everything).
func parseSince(s string) (int64, error) {
	if s == "" {
		return 0, nil
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n < 0 {
		return 0, errors.New("since must be a non-negative integer")
	}
	return n, nil
}

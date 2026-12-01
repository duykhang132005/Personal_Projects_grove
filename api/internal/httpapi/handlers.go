package httpapi

import (
	"errors"
	"log/slog"
	"net/http"

	"grove-api/internal/auth"
	"grove-api/internal/store"
)

// api holds what the handlers share. Methods on a struct are the usual Go
// way to give handlers dependencies without global variables.
type api struct {
	store   store.Store
	log     *slog.Logger
	maxBody int64
}

// syncResponse embeds store.Changes, so its fields (tasks, projects,
// garden) appear at the top level of the JSON next to seq.
type syncResponse struct {
	store.Changes
	Seq int64 `json:"seq"`
}

// handleHealthz answers {"ok":true}. No auth, so uptime checks can call it.
func handleHealthz(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// getSync: GET /api/sync?since=N returns changes after cursor N.
func (a *api) getSync(w http.ResponseWriter, r *http.Request) {
	id, ok := a.identity(w, r)
	if !ok {
		return
	}
	since, err := parseSince(r.URL.Query().Get("since"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := a.store.EnsureUser(r.Context(), id.Sub, id.Email); err != nil {
		a.serverError(w, "ensure user", err)
		return
	}
	a.respondChanges(w, r, id.Sub, since)
}

// postSync: POST /api/sync applies the client's changes (last write wins),
// then returns everything changed since the client's cursor. That reply can
// include the client's own writes that just won; the client simply saves
// them again, which is harmless.
func (a *api) postSync(w http.ResponseWriter, r *http.Request) {
	id, ok := a.identity(w, r)
	if !ok {
		return
	}
	var req syncRequest
	if err := decodeJSON(w, r, a.maxBody, &req); err != nil {
		// errors.As finds a *http.MaxBytesError anywhere in the error chain.
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeError(w, http.StatusRequestEntityTooLarge, "request body too large")
			return
		}
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if err := req.validate(); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := a.store.EnsureUser(r.Context(), id.Sub, id.Email); err != nil {
		a.serverError(w, "ensure user", err)
		return
	}
	in := store.Changes{Tasks: req.Tasks, Projects: req.Projects, Garden: req.Garden}
	if err := a.store.Push(r.Context(), id.Sub, in); err != nil {
		a.serverError(w, "push", err)
		return
	}
	a.respondChanges(w, r, id.Sub, req.Since)
}

// deleteAccount: DELETE /api/account wipes all of the caller's rows.
func (a *api) deleteAccount(w http.ResponseWriter, r *http.Request) {
	id, ok := a.identity(w, r)
	if !ok {
		return
	}
	if err := a.store.DeleteUser(r.Context(), id.Sub); err != nil {
		a.serverError(w, "delete user", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

func (a *api) respondChanges(w http.ResponseWriter, r *http.Request, sub string, since int64) {
	changes, seq, err := a.store.Pull(r.Context(), sub, since)
	if err != nil {
		a.serverError(w, "pull", err)
		return
	}
	writeJSON(w, http.StatusOK, syncResponse{Changes: changes, Seq: seq})
}

// identity reads the Identity requireAuth stored. Missing means a wiring
// bug (a route registered without protect), so it is a 500, not a 401.
func (a *api) identity(w http.ResponseWriter, r *http.Request) (auth.Identity, bool) {
	id, ok := auth.FromContext(r.Context())
	if !ok {
		a.serverError(w, "identity", errors.New("no identity in context"))
	}
	return id, ok
}

// serverError logs the real error and sends a generic 500 to the client.
func (a *api) serverError(w http.ResponseWriter, op string, err error) {
	a.log.Error("request failed", "op", op, "err", err)
	writeError(w, http.StatusInternalServerError, "internal error")
}

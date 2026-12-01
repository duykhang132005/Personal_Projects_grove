# Grove API

This is the `api/` folder of the Grove repo; the Grove web app lives at the
repo root. It is a small Go server that lets Grove sync your tasks between devices. Grove
still saves everything in the browser first; when you are signed in with
Google, it also sends changes here and pulls changes from your other devices.

Status: local only. Not deployed yet.

## Folder map

Paths are relative to `api/`.

| Path | What it holds |
| --- | --- |
| `cmd/server/main.go` | Starts the server: reads settings, opens the database, handles shutdown |
| `internal/auth` | Checks Google sign-in tokens (`GoogleVerifier`), plus a fake one for tests |
| `internal/store` | Saves data in SQLite; `migrations/001_init.sql` is the table layout |
| `internal/merge` | Last-write-wins rules: which of two edits to keep |
| `internal/httpapi` | Routes, handlers, CORS, sign-in check, size and rate limits |
| `.env.example` | Sample settings to copy into `.env` |

## Run it locally

You need Go 1.22 or newer (`go version`). Run every command below from the
`api` folder (`cd api` from the repo root).

1. Copy the sample settings: `Copy-Item .env.example .env`, then edit `.env`.
   Leave `GOOGLE_CLIENT_ID` empty if you do not have one yet; sign-in is
   then disabled but `/healthz` still works.
2. Start the server: `go run ./cmd/server`
3. Check it in another PowerShell window: `curl.exe http://127.0.0.1:8080/healthz`
   (you should see `{"ok":true}`).
4. Stop it with Ctrl+C.

On Render, set `TRUST_PROXY=1` so the per-IP rate limit uses the visitor's
IP from Render's proxy headers instead of the proxy's own address. Leave it
off everywhere else.

Instead of `.env` you can set variables in PowerShell for the current window:

```powershell
$env:PORT = "8080"
$env:GOOGLE_CLIENT_ID = "your-client-id.apps.googleusercontent.com"
go run ./cmd/server
```

## Run the tests

From the `api` folder:

```powershell
go test ./...                 # all tests
go test -v ./internal/merge   # one package, with each test name
go vet ./...                  # common mistakes check
```

Tests use a temporary database and a fake sign-in, so they need no
internet and no Google account.

## Endpoints

| Method and path | Sign-in | What it does |
| --- | --- | --- |
| `GET /healthz` | No | Returns `{"ok":true}` |
| `GET /api/sync?since=N` | Yes | Returns tasks, projects and garden changed after cursor `N`, plus the new `seq` |
| `POST /api/sync` | Yes | Body `{since, tasks, projects, garden}`. Saves newer edits, then returns changes since `since` |
| `DELETE /api/account` | Yes | Deletes all of your synced data |

Sign-in means an `Authorization: Bearer <Google ID token>` header.

How syncing decides: each record has an `updatedAt` time. A newer edit
replaces an older one; on a tie the server copy stays. Deleted items are kept
as "tombstones" (`deletedAt` set) so other devices learn about the delete.
The reply to a POST may include your own edits that just won; saving them
again is harmless.

## Next steps (not done yet)

- Turso: create a free database and switch the store to a libSQL driver.
- Render: deploy the server with Root Directory set to `api`, build command
  `go build -o server ./cmd/server` and start command `./server` (free tier
  sleeps after about 15 minutes idle).
  Check current free-tier terms for both.
- Google Cloud Console: create the OAuth client id, with the GitHub Pages and
  localhost origins allowed.
- Frontend: sign-in button and background sync in `src/data/storage.ts` at
  the repo root.

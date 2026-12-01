-- 001_init.sql: first schema for grove-api.
-- Every row is scoped by user_sub, the Google account's stable "sub" id.
-- Timestamps are RFC 3339 text so they read the same in SQLite and libSQL (Turso).

-- seq is the per-user change counter. Each accepted write bumps it by one and
-- stamps the new value on the row, so "give me changes since N" is a simple
-- WHERE seq > N query.
CREATE TABLE users (
    sub        TEXT PRIMARY KEY,
    email      TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    seq        INTEGER NOT NULL DEFAULT 0
);

-- data is the record's JSON exactly as Grove sent it. deleted_at is NULL for
-- live records and set for tombstones (deleted records kept so other devices
-- learn about the delete).
CREATE TABLE tasks (
    user_sub   TEXT NOT NULL REFERENCES users(sub) ON DELETE CASCADE,
    id         TEXT NOT NULL,
    data       TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    deleted_at TEXT,
    seq        INTEGER NOT NULL,
    PRIMARY KEY (user_sub, id)
);
CREATE INDEX tasks_user_seq ON tasks (user_sub, seq);

CREATE TABLE projects (
    user_sub   TEXT NOT NULL REFERENCES users(sub) ON DELETE CASCADE,
    id         TEXT NOT NULL,
    data       TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    deleted_at TEXT,
    seq        INTEGER NOT NULL,
    PRIMARY KEY (user_sub, id)
);
CREATE INDEX projects_user_seq ON projects (user_sub, seq);

-- One garden blob per user (XP, plants, streaks).
CREATE TABLE garden (
    user_sub   TEXT PRIMARY KEY REFERENCES users(sub) ON DELETE CASCADE,
    data       TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    seq        INTEGER NOT NULL
);

CREATE TABLE invites (
    id TEXT PRIMARY KEY,
    token_hash BLOB NOT NULL UNIQUE CHECK (length(token_hash) = 32),
    issued_by INTEGER NOT NULL REFERENCES users(gitea_id),
    created_at INTEGER NOT NULL,
    expires_at INTEGER NOT NULL,
    state TEXT NOT NULL CHECK (state IN ('available','reserved','uncertain','consumed','revoked','expired')),
    reserved_at INTEGER,
    attempt_id TEXT UNIQUE,
    requested_login TEXT,
    consumed_user_id INTEGER,
    consumed_at INTEGER,
    revoked_at INTEGER
);
CREATE INDEX invites_state_expiry_idx ON invites(state, expires_at);
CREATE INDEX invites_issued_by_idx ON invites(issued_by);
CREATE TABLE audit_events (
    id INTEGER PRIMARY KEY,
    actor_user_id INTEGER REFERENCES users(gitea_id) ON DELETE SET NULL,
    action TEXT NOT NULL,
    target_type TEXT NOT NULL,
    target_id TEXT NOT NULL,
    result TEXT NOT NULL,
    created_at INTEGER NOT NULL,
    safe_detail TEXT
);
CREATE INDEX audit_events_created_idx ON audit_events(created_at DESC, id DESC);
CREATE INDEX audit_events_actor_idx ON audit_events(actor_user_id);

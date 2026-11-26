CREATE TABLE users (
    gitea_id INTEGER PRIMARY KEY,
    login TEXT NOT NULL,
    login_key TEXT NOT NULL UNIQUE,
    created_at INTEGER,
    last_seen_at INTEGER,
    last_checked_at INTEGER
);
CREATE TABLE profiles (
    user_id INTEGER PRIMARY KEY REFERENCES users(gitea_id) ON DELETE CASCADE,
    accent TEXT,
    stats_visible INTEGER NOT NULL DEFAULT 1 CHECK (stats_visible IN (0, 1)),
    badges_visible INTEGER NOT NULL DEFAULT 1 CHECK (badges_visible IN (0, 1)),
    updated_at INTEGER NOT NULL,
    version INTEGER NOT NULL DEFAULT 1
);

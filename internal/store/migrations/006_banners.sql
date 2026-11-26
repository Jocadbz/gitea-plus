CREATE TABLE banners (
    user_id INTEGER PRIMARY KEY REFERENCES users(gitea_id) ON DELETE CASCADE,
    revision TEXT NOT NULL,
    mime TEXT NOT NULL CHECK (mime IN ('image/png', 'image/jpeg')),
    image BLOB NOT NULL,
    alt TEXT NOT NULL DEFAULT '',
    updated_at INTEGER NOT NULL
);

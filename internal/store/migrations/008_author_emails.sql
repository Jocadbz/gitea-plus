CREATE TABLE author_email_hashes (
    user_id INTEGER NOT NULL REFERENCES users(gitea_id) ON DELETE CASCADE,
    email_hash BLOB NOT NULL CHECK(length(email_hash)=32),
    source TEXT NOT NULL CHECK(source IN ('verified','custom')),
    PRIMARY KEY(user_id,email_hash,source)
);

CREATE TABLE oauth_states (
    state_hash BLOB PRIMARY KEY CHECK(length(state_hash) = 32),
    binding_hash BLOB NOT NULL CHECK(length(binding_hash) = 32),
    verifier_ciphertext BLOB NOT NULL,
    nonce BLOB NOT NULL,
    return_path TEXT NOT NULL,
    expires_at INTEGER NOT NULL
);
CREATE INDEX oauth_states_expiry_idx ON oauth_states(expires_at);

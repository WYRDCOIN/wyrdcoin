CREATE TABLE representative_change_intents (
    token_hash TEXT PRIMARY KEY,
    user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    account TEXT NOT NULL,
    previous_representative TEXT NOT NULL,
    representative TEXT NOT NULL,
    block_json TEXT NOT NULL,
    expires_at INTEGER NOT NULL
);

CREATE INDEX idx_representative_change_intents_user_expiry
    ON representative_change_intents(user_id, expires_at);

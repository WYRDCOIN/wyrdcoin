CREATE TABLE claim_intents (
    token_hash TEXT PRIMARY KEY,
    user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    account TEXT NOT NULL,
    source_reference TEXT NOT NULL,
    amount TEXT NOT NULL,
    block_json TEXT NOT NULL,
    expires_at INTEGER NOT NULL
);
CREATE INDEX claim_intents_expiry ON claim_intents(expires_at);

CREATE TABLE wallet_preferences (
    user_id INTEGER PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    auto_claim INTEGER NOT NULL CHECK (auto_claim IN (0, 1))
);

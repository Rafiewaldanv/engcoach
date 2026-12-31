ALTER TABLE users
    ADD COLUMN google_sub TEXT UNIQUE,
    -- Sesi yang dibuat sebelum waktu ini tidak berlaku lagi.
    ADD COLUMN sessions_valid_from TIMESTAMPTZ NOT NULL DEFAULT 'epoch';

-- Hanya hash token yang disimpan, jadi isi database tidak bisa dipakai untuk mereset password.
CREATE TABLE password_resets (
    token_hash BYTEA PRIMARY KEY,
    user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    expires_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_password_resets_user ON password_resets (user_id);

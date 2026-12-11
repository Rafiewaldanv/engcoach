-- +goose Up
CREATE TABLE IF NOT EXISTS user_vocabulary (
    id BIGSERIAL PRIMARY KEY,
    user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    word TEXT NOT NULL,
    phonetic TEXT NOT NULL DEFAULT '',
    part_of_speech TEXT NOT NULL DEFAULT 'vocabulary',
    definition_en TEXT NOT NULL DEFAULT '',
    definition_id TEXT NOT NULL DEFAULT '',
    examples JSONB NOT NULL DEFAULT '[]'::jsonb,
    synonyms JSONB NOT NULL DEFAULT '[]'::jsonb,
    word_family JSONB NOT NULL DEFAULT '[]'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (user_id, word)
);

CREATE INDEX IF NOT EXISTS idx_user_vocabulary_user_created ON user_vocabulary(user_id, created_at DESC);
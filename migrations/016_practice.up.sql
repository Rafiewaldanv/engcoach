-- Latihan harian terpadu: satu topik untuk dengar, bicara, dan tulis.
CREATE TABLE practice_sessions (
    id BIGSERIAL PRIMARY KEY,
    user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    day DATE NOT NULL DEFAULT CURRENT_DATE,
    level TEXT NOT NULL,
    lesson JSONB NOT NULL,
    completed_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_practice_sessions_user_day ON practice_sessions (user_id, day DESC, id DESC);

CREATE TABLE practice_attempts (
    id BIGSERIAL PRIMARY KEY,
    session_id BIGINT NOT NULL REFERENCES practice_sessions(id) ON DELETE CASCADE,
    step TEXT NOT NULL CHECK (step IN ('gist', 'dictation', 'shadow', 'speak', 'write')),
    idx INT NOT NULL DEFAULT 0,
    answer TEXT NOT NULL,
    -- gist/dictation/shadow: persen benar; speak: kata per menit; write: jumlah koreksi
    score INT NOT NULL DEFAULT 0,
    detail JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_practice_attempts_session ON practice_attempts (session_id, id);

-- Kartu ulang berjeda dari kesalahan sendiri dan kosakata tersimpan.
CREATE TABLE review_cards (
    id BIGSERIAL PRIMARY KEY,
    user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    kind TEXT NOT NULL CHECK (kind IN ('fix', 'vocab')),
    front TEXT NOT NULL,
    hint TEXT NOT NULL DEFAULT '',
    back TEXT NOT NULL,
    note TEXT NOT NULL DEFAULT '',
    step INT NOT NULL DEFAULT 0,
    due DATE NOT NULL DEFAULT CURRENT_DATE + 1,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (user_id, kind, front, back)
);
CREATE INDEX idx_review_cards_due ON review_cards (user_id, due);

INSERT INTO review_cards (user_id, kind, front, back, note, due)
SELECT user_id, 'vocab', definition_id, word, COALESCE(examples->>0, ''), CURRENT_DATE
FROM user_vocabulary
WHERE definition_id <> ''
ON CONFLICT DO NOTHING;

-- Cache lama memakai arti pertama dari kamus, yang sering arti langka (mis. "thorough" = parit).
DELETE FROM dictionary_cache;

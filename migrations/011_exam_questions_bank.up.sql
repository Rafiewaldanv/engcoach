CREATE TABLE IF NOT EXISTS exam_questions (
    id BIGSERIAL PRIMARY KEY,
    exam_id TEXT NOT NULL,
    skill TEXT NOT NULL CHECK (skill IN ('reading', 'listening', 'writing', 'speaking')),
    title TEXT NOT NULL,
    passage_text TEXT NOT NULL,
    audio_url TEXT,
    questions JSONB NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

ALTER TABLE exam_questions DROP CONSTRAINT IF EXISTS exam_questions_exam_id_key;
ALTER TABLE exam_questions DROP CONSTRAINT IF EXISTS exam_questions_skill_check;
ALTER TABLE exam_questions ADD CONSTRAINT exam_questions_skill_check CHECK (skill IN ('reading', 'listening', 'writing', 'speaking'));
CREATE INDEX IF NOT EXISTS idx_exam_questions_exam_id ON exam_questions(exam_id);
CREATE INDEX IF NOT EXISTS idx_exam_questions_skill ON exam_questions(skill);

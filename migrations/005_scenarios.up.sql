CREATE TABLE IF NOT EXISTS scenarios (
    id TEXT PRIMARY KEY,
    title_en TEXT NOT NULL,
    title_id TEXT NOT NULL,
    opening_prompt TEXT NOT NULL,
    system_prompt TEXT NOT NULL,
    level TEXT NOT NULL CHECK (level IN ('beginner', 'intermediate', 'advanced'))
);
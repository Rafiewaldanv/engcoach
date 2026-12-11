-- +goose Up
ALTER TABLE placements
    ADD COLUMN IF NOT EXISTS current_question_index INT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS answers_json JSONB NOT NULL DEFAULT '[]'::jsonb,
    ADD COLUMN IF NOT EXISTS weakness_json JSONB NOT NULL DEFAULT '{}'::jsonb,
    ADD COLUMN IF NOT EXISTS completed_at TIMESTAMPTZ;

DO $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM information_schema.columns
        WHERE table_schema = 'public' AND table_name = 'placements' AND column_name = 'answers'
    ) THEN
        EXECUTE 'UPDATE placements SET answers_json = COALESCE(answers, ''[]''::jsonb) WHERE answers_json = ''[]''::jsonb AND answers IS NOT NULL';
    END IF;

    IF EXISTS (
        SELECT 1 FROM information_schema.columns
        WHERE table_schema = 'public' AND table_name = 'placements' AND column_name = 'weakness_map'
    ) THEN
        EXECUTE 'UPDATE placements SET weakness_json = COALESCE(weakness_map, ''{}''::jsonb) WHERE weakness_json = ''{}''::jsonb AND weakness_map IS NOT NULL';
    END IF;
END $$;

ALTER TABLE study_plans
    ADD COLUMN IF NOT EXISTS weeks_count INT NOT NULL DEFAULT 4,
    ADD COLUMN IF NOT EXISTS plan_json JSONB NOT NULL DEFAULT '{}'::jsonb;

DO $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM information_schema.columns
        WHERE table_schema = 'public' AND table_name = 'study_plans' AND column_name = 'weeks'
    ) THEN
        EXECUTE 'UPDATE study_plans SET weeks_count = COALESCE(weeks, 4) WHERE weeks_count = 4 AND weeks IS NOT NULL';
    END IF;

    IF EXISTS (
        SELECT 1 FROM information_schema.columns
        WHERE table_schema = 'public' AND table_name = 'study_plans' AND column_name = 'plan'
    ) THEN
        EXECUTE 'UPDATE study_plans SET plan_json = COALESCE(plan, ''{}''::jsonb) WHERE plan_json = ''{}''::jsonb AND plan IS NOT NULL';
    END IF;
END $$;
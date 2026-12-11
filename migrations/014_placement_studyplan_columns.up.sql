-- +goose Up
ALTER TABLE placements
    ADD COLUMN IF NOT EXISTS cefr_level TEXT NOT NULL DEFAULT 'B1',
    ADD COLUMN IF NOT EXISTS summary TEXT NOT NULL DEFAULT '';

ALTER TABLE study_plans
    ADD COLUMN IF NOT EXISTS plan_payload JSONB NOT NULL DEFAULT '{}'::jsonb;

DO $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM information_schema.columns
        WHERE table_schema = 'public' AND table_name = 'study_plans' AND column_name = 'plan_json'
    ) THEN
        EXECUTE 'UPDATE study_plans SET plan_payload = COALESCE(plan_json, ''{}''::jsonb) WHERE plan_payload = ''{}''::jsonb AND plan_json IS NOT NULL';
    END IF;
END $$;
-- +goose Up
ALTER TABLE placements
    ALTER COLUMN estimated_band TYPE NUMERIC(4,1),
    ADD COLUMN IF NOT EXISTS cefr_level TEXT NOT NULL DEFAULT 'B2',
    ADD COLUMN IF NOT EXISTS summary TEXT NOT NULL DEFAULT '';

ALTER TABLE study_plans
    ADD COLUMN IF NOT EXISTS weeks_count INT NOT NULL DEFAULT 4,
    ADD COLUMN IF NOT EXISTS plan_payload JSONB NOT NULL DEFAULT '{}'::jsonb;

UPDATE study_plans
SET weeks_count = COALESCE(weeks, 4),
    plan_payload = COALESCE(plan, '{}'::jsonb)
WHERE plan_payload = '{}'::jsonb AND plan IS NOT NULL AND plan <> '{}'::jsonb;
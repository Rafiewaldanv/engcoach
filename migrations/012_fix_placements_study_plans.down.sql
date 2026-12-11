-- +goose Down
ALTER TABLE placements
    DROP COLUMN IF EXISTS summary,
    DROP COLUMN IF EXISTS cefr_level;

ALTER TABLE study_plans
    DROP COLUMN IF EXISTS plan_payload,
    DROP COLUMN IF EXISTS weeks_count;
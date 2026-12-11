-- +goose Down
ALTER TABLE placements
    DROP COLUMN IF EXISTS cefr_level,
    DROP COLUMN IF EXISTS summary;

ALTER TABLE study_plans
    DROP COLUMN IF EXISTS plan_payload;
-- +goose Down
-- +goose StatementBegin
ALTER TABLE users
    DROP COLUMN IF EXISTS avatar_url,
    DROP COLUMN IF EXISTS school_name,
    DROP COLUMN IF EXISTS education_level,
    DROP COLUMN IF EXISTS age;
-- +goose StatementEnd
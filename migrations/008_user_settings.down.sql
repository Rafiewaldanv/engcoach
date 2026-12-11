-- +goose Down
-- +goose StatementBegin
ALTER TABLE users
    DROP COLUMN IF EXISTS dark_mode_enabled,
    DROP COLUMN IF EXISTS daily_reminder_enabled;
-- +goose StatementEnd
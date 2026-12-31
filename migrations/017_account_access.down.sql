DROP TABLE IF EXISTS password_resets;
ALTER TABLE users DROP COLUMN IF EXISTS google_sub, DROP COLUMN IF EXISTS sessions_valid_from;

-- +goose Up
ALTER TABLE tasks ADD COLUMN state INTEGER NOT NULL;

-- +goose Down
ALTER TABLE tasks DROP COLUMN state;
-- +goose Up
CREATE TABLE tasks (
    id INTEGER PRIMARY KEY,
    title TEXT NOT NULL DEFAULT ''
);

-- +goose Down
DROP TABLE IF EXISTS tasks;
-- +goose Up
CREATE TABLE contacts (id INTEGER PRIMARY KEY, name TEXT NOT NULL);

-- +goose Down
DROP TABLE contacts;

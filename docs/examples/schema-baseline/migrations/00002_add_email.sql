-- +goose Up
ALTER TABLE contacts ADD COLUMN email TEXT NOT NULL DEFAULT '';
CREATE INDEX contacts_email ON contacts(email);

-- +goose Down
DROP INDEX contacts_email;
ALTER TABLE contacts DROP COLUMN email;

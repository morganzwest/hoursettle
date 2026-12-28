-- +goose Up

-- A report's choices, kept as the part of its address after the "?".
CREATE TABLE saved_reports (
    id      bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id bigint NOT NULL REFERENCES users ON DELETE CASCADE,
    name    text NOT NULL,
    query   text NOT NULL,
    shared  boolean NOT NULL -- with everyone who can see reports
);
CREATE UNIQUE INDEX saved_reports_name_idx ON saved_reports (user_id, lower(name));

-- +goose Down
DROP TABLE saved_reports;

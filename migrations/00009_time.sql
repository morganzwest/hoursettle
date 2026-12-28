-- +goose Up

-- What a company uses to get its time logged and checked. All of it starts off.
CREATE TABLE time_settings (
    only_row      boolean PRIMARY KEY DEFAULT true CHECK (only_row),
    approval      text NOT NULL DEFAULT 'off' CHECK (approval IN ('off', 'warn', 'block')),
    approval_from date NOT NULL DEFAULT '0001-01-01', -- the Monday of the first week that needs it
    week_minutes  integer CHECK (week_minutes BETWEEN 1 AND 10080), -- expected of each person on a project
    nudges        boolean NOT NULL DEFAULT false, -- on Fridays, to those with fewer. Needs email too
    nudges_from   date NOT NULL DEFAULT '0001-01-01',
    nudges_skip   date, -- a Friday without one
    timers        boolean NOT NULL DEFAULT false,
    calendars     boolean NOT NULL DEFAULT false
);
INSERT INTO time_settings DEFAULT VALUES;

-- People expected to log a different number of hours. 0 is none.
CREATE TABLE expected_hours (
    user_id      bigint PRIMARY KEY REFERENCES users ON DELETE CASCADE,
    week_minutes integer NOT NULL CHECK (week_minutes BETWEEN 0 AND 10080),
    nudges_from  date NOT NULL
);

-- A week somebody has submitted, or that was approved. A week in two months
-- has a row for each part, so that closing one never waits for the other.
CREATE TABLE timesheets (
    user_id      bigint NOT NULL REFERENCES users ON DELETE CASCADE,
    first_day    date NOT NULL, -- a Monday, or the first of a month
    status       text NOT NULL CHECK (status IN ('open', 'submitted', 'approved', 'returned')),
    changed      boolean NOT NULL DEFAULT false, -- since it was last approved
    late         boolean NOT NULL DEFAULT false, -- before the first week that needs approval, but changed since
    note         text NOT NULL DEFAULT '', -- from the person
    submitted_at timestamptz, -- null if it never was
    reason       text NOT NULL DEFAULT '', -- why it was sent back
    decided_by   bigint REFERENCES users ON DELETE SET NULL,
    decided_at   timestamptz,
    PRIMARY KEY (user_id, first_day)
);

-- One for each person. The number tells one timer from the next.
CREATE TABLE timers (
    user_id     bigint PRIMARY KEY REFERENCES users ON DELETE CASCADE,
    id          bigint NOT NULL GENERATED ALWAYS AS IDENTITY UNIQUE,
    started_at  timestamptz NOT NULL,
    started_on  date NOT NULL, -- where the person was
    project_id  bigint REFERENCES projects ON DELETE SET NULL,
    description text NOT NULL DEFAULT '',
    billable    boolean NOT NULL
);

CREATE TABLE calendars (
    user_id bigint PRIMARY KEY REFERENCES users ON DELETE CASCADE,
    id      bigint NOT NULL GENERATED ALWAYS AS IDENTITY UNIQUE, -- new for each address
    address bytea NOT NULL, -- encrypted
    site    text NOT NULL,
    read_at timestamptz -- when it last worked
);

-- Meetings that somebody added or ignored, as fingerprints only.
CREATE TABLE meetings (
    user_id  bigint NOT NULL REFERENCES users ON DELETE CASCADE,
    meeting  bytea NOT NULL, -- one occurrence, or all zeros for every one of the series
    series   bytea NOT NULL,
    entry_id bigint REFERENCES time_entries ON DELETE CASCADE, -- null means ignored
    PRIMARY KEY (user_id, series, meeting)
);
CREATE INDEX meetings_entry_idx ON meetings (entry_id);

-- Who has had a Friday email, so that nobody gets two.
CREATE TABLE nudges (
    user_id bigint NOT NULL REFERENCES users ON DELETE CASCADE,
    week    date NOT NULL,
    PRIMARY KEY (user_id, week)
);

-- Nobody is asked for weeks from before they were on a project.
ALTER TABLE project_members ADD COLUMN added_on date NOT NULL DEFAULT '0001-01-01';

-- Emails about somebody's week.
ALTER TABLE emails
    ADD COLUMN user_id bigint REFERENCES users ON DELETE CASCADE,
    ADD COLUMN week    date;

-- +goose Down
DELETE FROM emails WHERE user_id IS NOT NULL;
ALTER TABLE emails DROP COLUMN user_id, DROP COLUMN week;
ALTER TABLE project_members DROP COLUMN added_on;
DROP TABLE nudges, meetings, calendars, timers, timesheets, expected_hours, time_settings;

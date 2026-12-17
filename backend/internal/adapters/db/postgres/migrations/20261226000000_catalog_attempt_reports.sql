-- +goose Up
ALTER TABLE catalog_runs ADD COLUMN attempt_number integer NOT NULL DEFAULT 0 CHECK (attempt_number >= 0);

CREATE TABLE catalog_attempts (
    id uuid PRIMARY KEY,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    deleted_at timestamptz,
    run_id uuid NOT NULL REFERENCES catalog_runs(id) ON DELETE RESTRICT,
    number integer NOT NULL CHECK (number > 0),
    version integer NOT NULL CHECK (version > 0),
    complete boolean NOT NULL DEFAULT false,
    status text NOT NULL,
    started_at timestamptz NOT NULL,
    finished_at timestamptz,
    steps jsonb NOT NULL,
    UNIQUE (run_id, number)
);

-- +goose Down
DROP TABLE catalog_attempts;
ALTER TABLE catalog_runs DROP COLUMN attempt_number;

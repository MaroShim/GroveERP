-- +goose Up
-- SQL in this section is executed when the migration is applied.

-- MariaDB composite index optimizing pending outbox dispatch
CREATE INDEX IF NOT EXISTS idx_outbox_events_pending ON outbox_events(status, created_at ASC);

-- +goose Down
-- SQL in this section is executed when the migration is rolled back.

DROP INDEX IF EXISTS idx_outbox_events_pending ON outbox_events;

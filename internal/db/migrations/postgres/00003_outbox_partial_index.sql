-- +goose Up
-- SQL in this section is executed when the migration is applied.

-- Partial index on outbox_events to accelerate pending batch fetching under heavy volume
CREATE INDEX IF NOT EXISTS idx_outbox_events_pending ON outbox_events(created_at ASC) WHERE status = 'PENDING';

-- +goose Down
-- SQL in this section is executed when the migration is rolled back.

DROP INDEX IF EXISTS idx_outbox_events_pending;

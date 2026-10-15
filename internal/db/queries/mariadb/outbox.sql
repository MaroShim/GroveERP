-- name: CreateOutboxEvent :exec
INSERT INTO outbox_events (
    id, aggregate_type, aggregate_id, event_type, payload, status, retry_count, created_by, updated_by
) VALUES (
    ?, ?, ?, ?, ?, ?, ?, ?, ?
);

-- name: ListPendingOutboxEvents :many
SELECT * FROM outbox_events
WHERE status = 'PENDING'
ORDER BY created_at ASC
LIMIT ?
FOR UPDATE SKIP LOCKED;

-- name: MarkOutboxEventPublished :exec
UPDATE outbox_events
SET status = 'PUBLISHED',
    updated_by = ?,
    updated_at = CURRENT_TIMESTAMP(6)
WHERE id = ?;

-- name: IncrementOutboxEventRetry :exec
UPDATE outbox_events
SET retry_count = retry_count + 1,
    status = CASE WHEN retry_count + 1 >= 5 THEN 'FAILED' ELSE 'PENDING' END,
    updated_by = ?,
    updated_at = CURRENT_TIMESTAMP(6)
WHERE id = ?;

-- name: CreateOutboxEvent :one
INSERT INTO outbox_events (
    id, aggregate_type, aggregate_id, event_type, payload, status, retry_count, created_by, updated_by
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9
)
RETURNING *;

-- name: ListPendingOutboxEvents :many
SELECT * FROM outbox_events
WHERE status = 'PENDING'
ORDER BY created_at ASC
LIMIT $1
FOR UPDATE SKIP LOCKED;

-- name: MarkOutboxEventPublished :one
UPDATE outbox_events
SET status = 'PUBLISHED',
    updated_by = $2,
    updated_at = CURRENT_TIMESTAMP
WHERE id = $1
RETURNING *;

-- name: IncrementOutboxEventRetry :one
UPDATE outbox_events
SET retry_count = retry_count + 1,
    status = CASE WHEN retry_count + 1 >= 5 THEN 'FAILED' ELSE 'PENDING' END,
    updated_by = $2,
    updated_at = CURRENT_TIMESTAMP
WHERE id = $1
RETURNING *;

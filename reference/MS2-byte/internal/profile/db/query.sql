-- name: GetProfileByUserID :one
SELECT user_id, nickname, bio, avatar_url, created_at, updated_at
FROM profiles
WHERE user_id = $1 LIMIT 1;

-- name: UpsertProfile :one
INSERT INTO profiles (user_id, nickname, bio, avatar_url, updated_at)
VALUES ($1, $2, $3, $4, CURRENT_TIMESTAMP)
ON CONFLICT (user_id) DO UPDATE
SET nickname = EXCLUDED.nickname,
    bio = EXCLUDED.bio,
    avatar_url = EXCLUDED.avatar_url,
    updated_at = CURRENT_TIMESTAMP
RETURNING user_id, nickname, bio, avatar_url, updated_at;

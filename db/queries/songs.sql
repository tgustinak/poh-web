-- name: ListSongs :many
SELECT id, title, duration_seconds, created_at, updated_at
FROM songs
ORDER BY title COLLATE NOCASE ASC, id ASC;

-- name: GetSongByID :one
SELECT id, title, duration_seconds, created_at, updated_at
FROM songs
WHERE id = ?;

-- name: CreateSong :one
INSERT INTO songs (title, duration_seconds)
VALUES (?, ?)
RETURNING id, title, duration_seconds, created_at, updated_at;

-- name: UpdateSong :one
UPDATE songs
SET title = ?, duration_seconds = ?, updated_at = CURRENT_TIMESTAMP
WHERE id = ?
RETURNING id, title, duration_seconds, created_at, updated_at;

-- name: DeleteSong :exec
DELETE FROM songs
WHERE id = ?;

-- name: CountSongPlaylists :one
SELECT COUNT(*)
FROM playlist_items
WHERE song_id = ?;

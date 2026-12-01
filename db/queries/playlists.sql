-- name: ListPlaylistSummaries :many
SELECT
  p.id,
  p.name,
  p.description,
  p.gap_seconds,
  p.updated_at,
  COUNT(pi.id) AS song_count,
  CAST(COALESCE(SUM(s.duration_seconds), 0) AS INTEGER) AS songs_seconds
FROM playlists p
LEFT JOIN playlist_items pi ON pi.playlist_id = p.id
LEFT JOIN songs s ON s.id = pi.song_id
GROUP BY p.id
ORDER BY p.updated_at DESC, p.id DESC;

-- name: GetPlaylistByID :one
SELECT id, name, description, gap_seconds, created_at, updated_at
FROM playlists
WHERE id = ?;

-- name: CreatePlaylist :one
INSERT INTO playlists (name, description, gap_seconds)
VALUES (?, ?, ?)
RETURNING id, name, description, gap_seconds, created_at, updated_at;

-- name: UpdatePlaylist :one
UPDATE playlists
SET name = ?, description = ?, gap_seconds = ?, updated_at = CURRENT_TIMESTAMP
WHERE id = ?
RETURNING id, name, description, gap_seconds, created_at, updated_at;

-- name: TouchPlaylist :exec
UPDATE playlists
SET updated_at = CURRENT_TIMESTAMP
WHERE id = ?;

-- name: DeletePlaylist :exec
DELETE FROM playlists
WHERE id = ?;

-- name: ListPlaylistItems :many
SELECT
  pi.id,
  pi.playlist_id,
  pi.song_id,
  pi.is_extra,
  pi.position,
  s.title,
  s.duration_seconds
FROM playlist_items pi
JOIN songs s ON s.id = pi.song_id
WHERE pi.playlist_id = ?
ORDER BY pi.position ASC, pi.id ASC;

-- name: GetPlaylistItem :one
SELECT id, playlist_id, song_id, is_extra, position
FROM playlist_items
WHERE id = ? AND playlist_id = ?;

-- name: CreatePlaylistItem :one
INSERT INTO playlist_items (playlist_id, song_id, is_extra, position)
VALUES (?, ?, ?, ?)
RETURNING id, playlist_id, song_id, is_extra, position;

-- name: SetPlaylistItemPlacement :exec
UPDATE playlist_items
SET is_extra = ?, position = ?
WHERE id = ? AND playlist_id = ?;

-- name: DeletePlaylistItem :exec
DELETE FROM playlist_items
WHERE id = ? AND playlist_id = ?;

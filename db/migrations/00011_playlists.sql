-- +goose Up
-- Playlist builder for concerts (setlists printed as PDF).
-- songs is the library; playlists reference songs through playlist_items.
-- A playlist has a main set and "extra" songs (below the line, encores):
-- position orders every item of a playlist, main set first, and is_extra
-- marks which side of the line an item is on.
-- gap_seconds is the pause between two consecutive songs and counts
-- towards the expected duration.
CREATE TABLE songs (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  title TEXT NOT NULL,
  duration_seconds INTEGER NOT NULL CHECK (duration_seconds BETWEEN 1 AND 5999),
  created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE playlists (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  name TEXT NOT NULL,
  description TEXT NOT NULL DEFAULT '',
  gap_seconds INTEGER NOT NULL DEFAULT 0 CHECK (gap_seconds BETWEEN 0 AND 600),
  created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE playlist_items (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  playlist_id INTEGER NOT NULL REFERENCES playlists(id) ON DELETE CASCADE,
  song_id INTEGER NOT NULL REFERENCES songs(id) ON DELETE CASCADE,
  is_extra INTEGER NOT NULL DEFAULT 0 CHECK (is_extra IN (0, 1)),
  position INTEGER NOT NULL DEFAULT 0,
  UNIQUE (playlist_id, song_id)
);

CREATE INDEX idx_playlist_items_playlist ON playlist_items(playlist_id, position, id);
CREATE INDEX idx_playlist_items_song ON playlist_items(song_id);

-- +goose Down
DROP INDEX IF EXISTS idx_playlist_items_song;
DROP INDEX IF EXISTS idx_playlist_items_playlist;
DROP TABLE IF EXISTS playlist_items;
DROP TABLE IF EXISTS playlists;
DROP TABLE IF EXISTS songs;

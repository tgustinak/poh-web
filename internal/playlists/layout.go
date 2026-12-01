package playlists

import (
	"context"
	"errors"
	"strings"

	"github.com/tgustinak/poh-web/internal/db"
)

var (
	// ErrDuplicate means the song is already in the playlist.
	ErrDuplicate = errors.New("playlists: song already in playlist")
	// ErrStale means the submitted ids no longer match the playlist
	// (an item was added, moved or removed meanwhile).
	ErrStale = errors.New("playlists: list changed")
)

// layout is the ordered item ids of a playlist split by the line.
type layout struct {
	main  []int64
	extra []int64
}

func layoutOf(items []db.ListPlaylistItemsRow) layout {
	var l layout

	for _, it := range items {
		if it.IsExtra == 1 {
			l.extra = append(l.extra, it.ID)
		} else {
			l.main = append(l.main, it.ID)
		}
	}

	return l
}

// without returns ids without id.
func without(ids []int64, id int64) []int64 {
	out := make([]int64, 0, len(ids))

	for _, v := range ids {
		if v != id {
			out = append(out, v)
		}
	}

	return out
}

// apply stores the layout: main set first, then extras, with positions
// 1..n and no gaps.
func apply(ctx context.Context, q *db.Queries, playlistID int64, l layout) error {
	position := int64(0)

	place := func(ids []int64, extra int64) error {
		for _, id := range ids {
			position++

			err := q.SetPlaylistItemPlacement(ctx, db.SetPlaylistItemPlacementParams{
				IsExtra:    extra,
				Position:   position,
				ID:         id,
				PlaylistID: playlistID,
			})
			if err != nil {
				return err
			}
		}

		return nil
	}

	if err := place(l.main, 0); err != nil {
		return err
	}

	if err := place(l.extra, 1); err != nil {
		return err
	}

	return q.TouchPlaylist(ctx, playlistID)
}

func currentLayout(ctx context.Context, q *db.Queries, playlistID int64) (layout, error) {
	items, err := q.ListPlaylistItems(ctx, playlistID)
	if err != nil {
		return layout{}, err
	}

	return layoutOf(items), nil
}

// AddSong appends the song to the end of the main set, or to the end of
// the extras. A song can be in a playlist only once (ErrDuplicate).
func AddSong(ctx context.Context, q *db.Queries, playlistID, songID int64, extra bool) error {
	return q.InTx(ctx, func(q *db.Queries) error {
		l, err := currentLayout(ctx, q, playlistID)
		if err != nil {
			return err
		}

		var isExtra int64
		if extra {
			isExtra = 1
		}

		item, err := q.CreatePlaylistItem(ctx, db.CreatePlaylistItemParams{
			PlaylistID: playlistID,
			SongID:     songID,
			IsExtra:    isExtra,
			Position:   int64(len(l.main)+len(l.extra)) + 1,
		})
		if err != nil {
			if isUnique(err) {
				return ErrDuplicate
			}

			return err
		}

		if extra {
			l.extra = append(l.extra, item.ID)
		} else {
			l.main = append(l.main, item.ID)
		}

		return apply(ctx, q, playlistID, l)
	})
}

// RemoveItem takes an item out of the playlist.
func RemoveItem(ctx context.Context, q *db.Queries, playlistID, itemID int64) error {
	return q.InTx(ctx, func(q *db.Queries) error {
		if err := q.DeletePlaylistItem(ctx, db.DeletePlaylistItemParams{ID: itemID, PlaylistID: playlistID}); err != nil {
			return err
		}

		l, err := currentLayout(ctx, q, playlistID)
		if err != nil {
			return err
		}

		return apply(ctx, q, playlistID, l)
	})
}

// SetExtra moves an item over the line. An item moved to the extras
// becomes the first extra, an item moved back to the main set becomes
// its last song, so it always lands next to the line.
func SetExtra(ctx context.Context, q *db.Queries, playlistID, itemID int64, extra bool) error {
	return q.InTx(ctx, func(q *db.Queries) error {
		l, err := currentLayout(ctx, q, playlistID)
		if err != nil {
			return err
		}

		l.main = without(l.main, itemID)
		l.extra = without(l.extra, itemID)

		if extra {
			l.extra = append([]int64{itemID}, l.extra...)
		} else {
			l.main = append(l.main, itemID)
		}

		return apply(ctx, q, playlistID, l)
	})
}

// ReorderGroup stores a new order of the main set or of the extras.
// ids must be exactly the item ids currently in that group (ErrStale
// otherwise). Either the whole new order is applied or none of it.
func ReorderGroup(ctx context.Context, q *db.Queries, playlistID int64, extra bool, ids []int64) error {
	return q.InTx(ctx, func(q *db.Queries) error {
		l, err := currentLayout(ctx, q, playlistID)
		if err != nil {
			return err
		}

		current := l.main
		if extra {
			current = l.extra
		}

		if !sameSet(current, ids) {
			return ErrStale
		}

		if extra {
			l.extra = ids
		} else {
			l.main = ids
		}

		return apply(ctx, q, playlistID, l)
	})
}

// sameSet reports whether a and b hold the same ids, without duplicates.
func sameSet(a, b []int64) bool {
	if len(a) != len(b) {
		return false
	}

	known := make(map[int64]struct{}, len(a))
	for _, id := range a {
		known[id] = struct{}{}
	}

	seen := make(map[int64]struct{}, len(b))

	for _, id := range b {
		if _, ok := known[id]; !ok {
			return false
		}

		if _, dup := seen[id]; dup {
			return false
		}

		seen[id] = struct{}{}
	}

	return true
}

func isUnique(err error) bool {
	return strings.Contains(strings.ToLower(err.Error()), "unique")
}

package playlists_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tgustinak/poh-web/internal/database"
	"github.com/tgustinak/poh-web/internal/db"
	"github.com/tgustinak/poh-web/internal/playlists"
)

func TestParseDuration(t *testing.T) {
	good := map[string]int64{"3:45": 225, "03:45": 225, "0:01": 1, " 12:05 ": 725, "99:59": 5999}
	for in, want := range good {
		if got, ok := playlists.ParseDuration(in); !ok || got != want {
			t.Errorf("ParseDuration(%q) = %d, %v; want %d", in, got, ok, want)
		}
	}

	for _, in := range []string{"", "0:00", "3:60", "3:5", "345", "-1:30", "100:00", "a:bc", "3:45:10"} {
		if _, ok := playlists.ParseDuration(in); ok {
			t.Errorf("ParseDuration(%q) should be rejected", in)
		}
	}
}

func TestFormatDuration(t *testing.T) {
	cases := map[int64]string{0: "0:00", 5: "0:05", 225: "3:45", 3599: "59:59"}
	for in, want := range cases {
		if got := playlists.FormatDuration(in); got != want {
			t.Errorf("FormatDuration(%d) = %q; want %q", in, got, want)
		}
	}

	totals := map[int64]string{59: "0:59", 3599: "59:59", 3600: "1:00:00", 3725: "1:02:05"}
	for in, want := range totals {
		if got := playlists.FormatTotal(in); got != want {
			t.Errorf("FormatTotal(%d) = %q; want %q", in, got, want)
		}
	}
}

func TestSongsLabel(t *testing.T) {
	cases := map[int]string{0: "0 skladieb", 1: "1 skladba", 2: "2 skladby", 4: "4 skladby", 5: "5 skladieb", 15: "15 skladieb"}
	for in, want := range cases {
		if got := playlists.SongsLabel(in); got != want {
			t.Errorf("SongsLabel(%d) = %q; want %q", in, got, want)
		}
	}
}

func TestParseGap(t *testing.T) {
	for in, want := range map[string]int64{"": 0, "0": 0, "20": 20, " 600 ": 600} {
		if got, ok := playlists.ParseGap(in); !ok || got != want {
			t.Errorf("ParseGap(%q) = %d, %v; want %d", in, got, ok, want)
		}
	}

	for _, in := range []string{"-1", "601", "1.5", "abc"} {
		if _, ok := playlists.ParseGap(in); ok {
			t.Errorf("ParseGap(%q) should be rejected", in)
		}
	}
}

func TestExpectedDurationAddsGapBetweenSongsOnly(t *testing.T) {
	entry := func(sec int64) playlists.Entry { return playlists.Entry{DurationSeconds: sec} }

	p := playlists.Playlist{
		GapSeconds: 20,
		Main:       []playlists.Entry{entry(200), entry(100)},
		Extra:      []playlists.Entry{entry(60)},
	}

	got := p.ExpectedDuration()
	if got.Main != 300 || got.Extra != 60 {
		t.Errorf("main/extra = %d/%d; want 300/60", got.Main, got.Extra)
	}

	// 360 s of songs + 2 pauses (between 3 songs).
	if got.Total != 400 {
		t.Errorf("total = %d; want 400", got.Total)
	}

	if empty := (playlists.Playlist{GapSeconds: 20}).ExpectedDuration(); empty.Total != 0 {
		t.Errorf("empty playlist total = %d; want 0", empty.Total)
	}

	single := playlists.Playlist{GapSeconds: 20, Main: []playlists.Entry{entry(90)}}
	if got := single.ExpectedDuration().Total; got != 90 {
		t.Errorf("single song total = %d; want 90 (no pause)", got)
	}
}

// fixture opens a migrated database (foreign keys on) with one playlist
// and n songs.
func fixture(t *testing.T, n int) (*db.Queries, int64, []int64) {
	t.Helper()

	conn, err := database.Open(context.Background(), filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}

	t.Cleanup(func() { _ = conn.Close() })

	q := db.New(conn)

	pl, err := q.CreatePlaylist(t.Context(), db.CreatePlaylistParams{Name: "Test"})
	if err != nil {
		t.Fatalf("create playlist: %v", err)
	}

	songs := make([]int64, n)

	for i := range songs {
		s, err := q.CreateSong(t.Context(), db.CreateSongParams{Title: fmt.Sprintf("Song %d", i), DurationSeconds: 180})
		if err != nil {
			t.Fatalf("create song: %v", err)
		}

		songs[i] = s.ID
	}

	return q, pl.ID, songs
}

// order returns "song ids" of the playlist as "main|extra", e.g. "1,2|3".
func order(t *testing.T, q *db.Queries, playlistID int64) string {
	t.Helper()

	items, err := q.ListPlaylistItems(t.Context(), playlistID)
	if err != nil {
		t.Fatalf("list items: %v", err)
	}

	var main, extra []string

	for i, it := range items {
		if it.Position != int64(i+1) {
			t.Fatalf("positions must be 1..n without gaps, item %d has %d", i, it.Position)
		}

		if it.IsExtra == 1 {
			extra = append(extra, fmt.Sprint(it.SongID))
		} else {
			main = append(main, fmt.Sprint(it.SongID))
		}
	}

	return strings.Join(main, ",") + "|" + strings.Join(extra, ",")
}

func itemIDOf(t *testing.T, q *db.Queries, playlistID, songID int64) int64 {
	t.Helper()

	items, _ := q.ListPlaylistItems(t.Context(), playlistID)
	for _, it := range items {
		if it.SongID == songID {
			return it.ID
		}
	}

	t.Fatalf("song %d not in playlist", songID)

	return 0
}

func TestLayoutOperations(t *testing.T) {
	q, pl, s := fixture(t, 5)
	ctx := t.Context()

	// Main songs always land before extras, whatever the add order.
	for _, step := range []struct {
		song  int64
		extra bool
	}{{s[0], false}, {s[1], true}, {s[2], false}, {s[3], true}} {
		if err := playlists.AddSong(ctx, q, pl, step.song, step.extra); err != nil {
			t.Fatalf("add: %v", err)
		}
	}

	want := fmt.Sprintf("%d,%d|%d,%d", s[0], s[2], s[1], s[3])
	if got := order(t, q, pl); got != want {
		t.Fatalf("after adds: %s; want %s", got, want)
	}

	if err := playlists.AddSong(ctx, q, pl, s[0], false); !errors.Is(err, playlists.ErrDuplicate) {
		t.Fatalf("expected ErrDuplicate, got %v", err)
	}

	if got := order(t, q, pl); got != want {
		t.Fatalf("a rejected duplicate changed the playlist: %s", got)
	}

	// Reorder the main set; extras stay.
	a, b := itemIDOf(t, q, pl, s[0]), itemIDOf(t, q, pl, s[2])
	if err := playlists.ReorderGroup(ctx, q, pl, false, []int64{b, a}); err != nil {
		t.Fatalf("reorder: %v", err)
	}

	if got, want := order(t, q, pl), fmt.Sprintf("%d,%d|%d,%d", s[2], s[0], s[1], s[3]); got != want {
		t.Fatalf("after reorder: %s; want %s", got, want)
	}

	// Stale, partial, foreign and duplicated id lists change nothing.
	extraItem := itemIDOf(t, q, pl, s[1])
	for name, ids := range map[string][]int64{
		"partial":   {a},
		"foreign":   {a, extraItem},
		"duplicate": {a, a},
		"unknown":   {a, 9999},
	} {
		if err := playlists.ReorderGroup(ctx, q, pl, false, ids); !errors.Is(err, playlists.ErrStale) {
			t.Errorf("%s: expected ErrStale, got %v", name, err)
		}
	}

	if got, want := order(t, q, pl), fmt.Sprintf("%d,%d|%d,%d", s[2], s[0], s[1], s[3]); got != want {
		t.Fatalf("rejected reorders changed the playlist: %s", got)
	}

	// Moving over the line lands next to it on both sides.
	if err := playlists.SetExtra(ctx, q, pl, a, true); err != nil {
		t.Fatalf("set extra: %v", err)
	}

	if got, want := order(t, q, pl), fmt.Sprintf("%d|%d,%d,%d", s[2], s[0], s[1], s[3]); got != want {
		t.Fatalf("after move to extra: %s; want %s", got, want)
	}

	if err := playlists.SetExtra(ctx, q, pl, extraItem, false); err != nil {
		t.Fatalf("set main: %v", err)
	}

	if got, want := order(t, q, pl), fmt.Sprintf("%d,%d|%d,%d", s[2], s[1], s[0], s[3]); got != want {
		t.Fatalf("after move to main: %s; want %s", got, want)
	}

	// Removing closes the gap.
	if err := playlists.RemoveItem(ctx, q, pl, a); err != nil {
		t.Fatalf("remove: %v", err)
	}

	if got, want := order(t, q, pl), fmt.Sprintf("%d,%d|%d", s[2], s[1], s[3]); got != want {
		t.Fatalf("after remove: %s; want %s", got, want)
	}
}

func TestDeletingSongOrPlaylistCascades(t *testing.T) {
	q, pl, s := fixture(t, 2)
	ctx := t.Context()

	for _, id := range s {
		if err := playlists.AddSong(ctx, q, pl, id, false); err != nil {
			t.Fatalf("add: %v", err)
		}
	}

	if err := q.DeleteSong(ctx, s[0]); err != nil {
		t.Fatalf("delete song: %v", err)
	}

	// Positions may keep a gap after the cascade; only the order matters.
	items, err := q.ListPlaylistItems(ctx, pl)
	if err != nil {
		t.Fatalf("list items: %v", err)
	}

	if len(items) != 1 || items[0].SongID != s[1] {
		t.Fatalf("deleting a song must remove it from playlists, got %+v", items)
	}

	if err := q.DeletePlaylist(ctx, pl); err != nil {
		t.Fatalf("delete playlist: %v", err)
	}

	if _, err := q.GetSongByID(ctx, s[1]); err != nil {
		t.Fatalf("deleting a playlist must keep its songs: %v", err)
	}
}

func TestRenderPDF(t *testing.T) {
	entries := func(n int, prefix string) []playlists.Entry {
		out := make([]playlists.Entry, n)
		for i := range out {
			out[i] = playlists.Entry{Title: fmt.Sprintf("%s %d – Čakať v rade, ľúbim žiť", prefix, i+1), DurationSeconds: 200}
		}

		return out
	}

	cases := map[string]playlists.Playlist{
		"empty":        {Name: "Prázdny"},
		"typical":      {Name: "Koncert", Description: "Klub Lúč", GapSeconds: 20, Main: entries(12, "A"), Extra: entries(3, "B")},
		"no extras":    {Name: "Bez extra", Main: entries(5, "A")},
		"only extras":  {Name: "Len extra", Extra: entries(2, "B")},
		"long name":    {Name: strings.Repeat("Veľmi dlhý názov koncertu ", 6), Description: strings.Repeat("Dlhý popis. ", 40), Main: entries(3, "A")},
		"long title":   {Name: "X", Main: []playlists.Entry{{Title: strings.Repeat("Veľmi dlhý názov skladby ", 8)}}},
		"overflowing":  {Name: "Veľa", GapSeconds: 5, Main: entries(60, "A"), Extra: entries(10, "B")},
		"special char": {Name: `A&B <i> "q" (x)`, Main: []playlists.Entry{{Title: `Back\slash (paren) <tag> & "q"`}}},
	}

	for name, p := range cases {
		t.Run(name, func(t *testing.T) {
			var buf bytes.Buffer
			if err := playlists.RenderPDF(&buf, p); err != nil {
				t.Fatalf("RenderPDF: %v", err)
			}

			if !bytes.HasPrefix(buf.Bytes(), []byte("%PDF-")) || !bytes.Contains(buf.Bytes(), []byte("%%EOF")) {
				t.Fatal("output is not a complete PDF")
			}
		})
	}
}

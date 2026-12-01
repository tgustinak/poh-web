// Package playlists provides the domain logic of the concert playlist
// builder: song and playlist validation, m:ss durations, the expected
// playlist length and the layout of a playlist (main set, then "extra"
// songs below the line).
package playlists

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/tgustinak/poh-web/internal/db"
)

const (
	// MaxSongSeconds is the longest song (99:59), the limit of the
	// mm:ss notation.
	MaxSongSeconds = 99*60 + 59
	// MaxGapSeconds is the longest pause between two songs.
	MaxGapSeconds = 600

	maxTitleRunes       = 200
	maxNameRunes        = 120
	maxDescriptionRunes = 600
)

var durationPattern = regexp.MustCompile(`^(\d{1,2}):([0-5]\d)$`)

// ParseDuration parses "m:ss" or "mm:ss" into seconds. A zero or
// out-of-range length is rejected.
func ParseDuration(s string) (int64, bool) {
	m := durationPattern.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return 0, false
	}

	minutes, _ := strconv.ParseInt(m[1], 10, 64)
	seconds, _ := strconv.ParseInt(m[2], 10, 64)

	total := minutes*60 + seconds
	if total < 1 || total > MaxSongSeconds {
		return 0, false
	}

	return total, true
}

// FormatDuration formats seconds as "m:ss" ("3:05").
func FormatDuration(seconds int64) string {
	if seconds < 0 {
		seconds = 0
	}

	return fmt.Sprintf("%d:%02d", seconds/60, seconds%60)
}

// FormatTotal formats a playlist length: "m:ss" below an hour,
// "h:mm:ss" from an hour up.
func FormatTotal(seconds int64) string {
	if seconds < 0 {
		seconds = 0
	}

	if seconds < 3600 {
		return FormatDuration(seconds)
	}

	return fmt.Sprintf("%d:%02d:%02d", seconds/3600, (seconds%3600)/60, seconds%60)
}

// SongsLabel is the Slovak count label: "1 skladba", "3 skladby",
// "5 skladieb".
func SongsLabel(n int) string {
	switch {
	case n == 1:
		return "1 skladba"
	case n >= 2 && n <= 4:
		return fmt.Sprintf("%d skladby", n)
	default:
		return fmt.Sprintf("%d skladieb", n)
	}
}

// ValidateTitle checks a song title (1..200 chars after trim).
func ValidateTitle(title string) (string, bool) {
	t := strings.TrimSpace(title)
	if t == "" || len([]rune(t)) > maxTitleRunes {
		return "", false
	}

	return t, true
}

// ValidateName checks a playlist name (1..120 chars after trim).
func ValidateName(name string) (string, bool) {
	n := strings.TrimSpace(name)
	if n == "" || len([]rune(n)) > maxNameRunes {
		return "", false
	}

	return n, true
}

// ValidateDescription checks the optional description (max 600 chars).
func ValidateDescription(description string) (string, bool) {
	d := strings.TrimSpace(description)
	if len([]rune(d)) > maxDescriptionRunes {
		return "", false
	}

	return d, true
}

// ParseGap parses the pause between songs in whole seconds (0..600).
// An empty value means no pause.
func ParseGap(s string) (int64, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, true
	}

	gap, err := strconv.ParseInt(s, 10, 64)
	if err != nil || gap < 0 || gap > MaxGapSeconds {
		return 0, false
	}

	return gap, true
}

// Entry is one song placed in a playlist.
type Entry struct {
	// ItemID identifies the playlist item (not the song).
	ItemID          int64
	SongID          int64
	Title           string
	DurationSeconds int64
}

// Playlist is a playlist with its songs in display order.
type Playlist struct {
	ID          int64
	Name        string
	Description string
	GapSeconds  int64
	// Main is the main set, Extra the songs below the line.
	Main  []Entry
	Extra []Entry
}

// SongCount is the number of songs, main set and extras together.
func (p Playlist) SongCount() int {
	return len(p.Main) + len(p.Extra)
}

// Load builds a Playlist from its row and items (in position order).
func Load(row db.Playlist, items []db.ListPlaylistItemsRow) Playlist {
	p := Playlist{
		ID:          row.ID,
		Name:        row.Name,
		Description: row.Description,
		GapSeconds:  row.GapSeconds,
	}

	for _, it := range items {
		e := Entry{ItemID: it.ID, SongID: it.SongID, Title: it.Title, DurationSeconds: it.DurationSeconds}

		if it.IsExtra == 1 {
			p.Extra = append(p.Extra, e)
		} else {
			p.Main = append(p.Main, e)
		}
	}

	return p
}

// Durations are the playlist lengths shown to the user. Every pause is
// counted between two consecutive songs, also between the last song of
// the main set and the first extra.
type Durations struct {
	Main  int64
	Extra int64
	Total int64
}

// ExpectedDuration adds up song lengths and the pauses between songs.
func (p Playlist) ExpectedDuration() Durations {
	var d Durations

	for _, e := range p.Main {
		d.Main += e.DurationSeconds
	}

	for _, e := range p.Extra {
		d.Extra += e.DurationSeconds
	}

	d.Total = TotalSeconds(d.Main+d.Extra, p.SongCount(), p.GapSeconds)

	return d
}

// TotalSeconds is the length of count songs lasting songsSeconds in
// total with gap seconds between every two consecutive songs.
func TotalSeconds(songsSeconds int64, count int, gap int64) int64 {
	if count < 1 {
		return 0
	}

	return songsSeconds + gap*int64(count-1)
}

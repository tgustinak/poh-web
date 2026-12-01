package admin

import (
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/tgustinak/poh-web/internal/auth"
	"github.com/tgustinak/poh-web/internal/db"
	"github.com/tgustinak/poh-web/internal/htmx"
	"github.com/tgustinak/poh-web/internal/playlists"
	admintemplates "github.com/tgustinak/poh-web/web/templates/admin"
)

// SongsHandler serves the admin song library (CRUD). Songs are picked
// into playlists by the playlists handler.
type SongsHandler struct {
	queries *db.Queries
}

// NewSongsHandler creates an admin songs handler.
func NewSongsHandler(queries *db.Queries) *SongsHandler {
	return &SongsHandler{queries: queries}
}

// ListPage renders the song library.
func (h *SongsHandler) ListPage(w http.ResponseWriter, r *http.Request) {
	csrf, _ := auth.CsrfFromRequest(r)

	rows, err := h.queries.ListSongs(r.Context())
	if err != nil {
		http.Error(w, "Interná chyba servera", http.StatusInternalServerError)

		return
	}

	admintemplates.AdminSongs(rows, csrf).Render(r.Context(), w)
}

// Create adds a song. htmx requests get the refreshed list plus a
// toast; plain form posts redirect back to the list.
func (h *SongsHandler) Create(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		h.createFailed(w, r, "Nepodarilo sa spracovať formulár, skús to znova.")

		return
	}

	title, seconds, errMsg := parseSongForm(r)
	if errMsg != "" {
		h.createFailed(w, r, errMsg)

		return
	}

	if _, err := h.queries.CreateSong(r.Context(), db.CreateSongParams{Title: title, DurationSeconds: seconds}); err != nil {
		h.createFailed(w, r, "Skladbu sa nepodarilo uložiť, skús to znova.")

		return
	}

	if !htmx.IsHtmxRequest(r) {
		htmx.Redirect(w, r, "/admin/songs")

		return
	}

	htmx.Trigger(w, htmx.Events{ShowToast: "Skladba pridaná.", FormReset: "song-create-form"})
	h.renderList(w, r)
}

// Row renders one song row (also the cancel target of inline editing).
func (h *SongsHandler) Row(w http.ResponseWriter, r *http.Request) {
	song, ok := h.findSong(w, r)
	if !ok {
		return
	}

	if !htmx.IsHtmxRequest(r) {
		htmx.Redirect(w, r, "/admin/songs")

		return
	}

	admintemplates.AdminSongRow(song).Render(r.Context(), w)
}

// EditForm renders the inline edit row of a song.
func (h *SongsHandler) EditForm(w http.ResponseWriter, r *http.Request) {
	song, ok := h.findSong(w, r)
	if !ok {
		return
	}

	if !htmx.IsHtmxRequest(r) {
		htmx.Redirect(w, r, "/admin/songs")

		return
	}

	admintemplates.AdminSongEditRow(song, "").Render(r.Context(), w)
}

// Update saves an edited song. On success it returns the updated row
// plus a toast; on a validation error the edit form with the message.
func (h *SongsHandler) Update(w http.ResponseWriter, r *http.Request) {
	song, ok := h.findSong(w, r)
	if !ok {
		return
	}

	if err := r.ParseForm(); err != nil {
		h.updateFailed(w, r, song, "Nepodarilo sa spracovať formulár, skús to znova.")

		return
	}

	title, seconds, errMsg := parseSongForm(r)
	if errMsg != "" {
		h.updateFailed(w, r, song, errMsg)

		return
	}

	updated, err := h.queries.UpdateSong(r.Context(), db.UpdateSongParams{Title: title, DurationSeconds: seconds, ID: song.ID})
	if err != nil {
		h.updateFailed(w, r, song, "Skladbu sa nepodarilo uložiť, skús to znova.")

		return
	}

	if !htmx.IsHtmxRequest(r) {
		htmx.Redirect(w, r, "/admin/songs")

		return
	}

	htmx.Toast(w, "Skladba uložená.")
	admintemplates.AdminSongRow(updated).Render(r.Context(), w)
}

// Delete removes a song; it disappears from every playlist too
// (ON DELETE CASCADE). The htmx swap deletes the row client-side.
func (h *SongsHandler) Delete(w http.ResponseWriter, r *http.Request) {
	song, ok := h.findSong(w, r)
	if !ok {
		return
	}

	if err := h.queries.DeleteSong(r.Context(), song.ID); err != nil {
		http.Error(w, "Interná chyba servera", http.StatusInternalServerError)

		return
	}

	if !htmx.IsHtmxRequest(r) {
		htmx.Redirect(w, r, "/admin/songs")

		return
	}

	htmx.Toast(w, "Skladba zmazaná.")
}

func (h *SongsHandler) createFailed(w http.ResponseWriter, r *http.Request, msg string) {
	if !htmx.IsHtmxRequest(r) {
		http.Error(w, msg, http.StatusBadRequest)

		return
	}

	htmx.Toast(w, msg)
	h.renderList(w, r)
}

func (h *SongsHandler) updateFailed(w http.ResponseWriter, r *http.Request, song db.Song, msg string) {
	if !htmx.IsHtmxRequest(r) {
		http.Error(w, msg, http.StatusBadRequest)

		return
	}

	admintemplates.AdminSongEditRow(song, msg).Render(r.Context(), w)
}

func (h *SongsHandler) renderList(w http.ResponseWriter, r *http.Request) {
	rows, err := h.queries.ListSongs(r.Context())
	if err != nil {
		http.Error(w, "Interná chyba servera", http.StatusInternalServerError)

		return
	}

	admintemplates.AdminSongList(rows).Render(r.Context(), w)
}

// findSong loads the song addressed by the {id} path value, writing 404
// when the id is invalid or the song does not exist.
func (h *SongsHandler) findSong(w http.ResponseWriter, r *http.Request) (db.Song, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.Error(w, "Skladba sa nenašla.", http.StatusNotFound)

		return db.Song{}, false
	}

	song, err := h.queries.GetSongByID(r.Context(), id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			http.Error(w, "Skladba sa nenašla.", http.StatusNotFound)

			return db.Song{}, false
		}

		http.Error(w, "Interná chyba servera", http.StatusInternalServerError)

		return db.Song{}, false
	}

	return song, true
}

// parseSongForm validates the song form: the cleaned title and length in
// seconds, or a Slovak error message.
func parseSongForm(r *http.Request) (string, int64, string) {
	title, ok := playlists.ValidateTitle(r.FormValue("title"))
	if !ok {
		if strings.TrimSpace(r.FormValue("title")) == "" {
			return "", 0, "Zadaj názov skladby."
		}

		return "", 0, "Názov je príliš dlhý (max 200 znakov)."
	}

	seconds, ok := playlists.ParseDuration(r.FormValue("duration"))
	if !ok {
		return "", 0, "Zadaj dĺžku v tvare mm:ss (napr. 3:45)."
	}

	return title, seconds, ""
}

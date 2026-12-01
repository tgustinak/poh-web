package admin

import (
	"bytes"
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

// PlaylistsHandler serves the admin playlist builder: playlist CRUD,
// picking and ordering songs, and the printable PDF.
type PlaylistsHandler struct {
	queries *db.Queries
}

// NewPlaylistsHandler creates an admin playlists handler.
func NewPlaylistsHandler(queries *db.Queries) *PlaylistsHandler {
	return &PlaylistsHandler{queries: queries}
}

// ListPage renders the playlists overview with the create form.
func (h *PlaylistsHandler) ListPage(w http.ResponseWriter, r *http.Request) {
	csrf, _ := auth.CsrfFromRequest(r)

	rows, err := h.queries.ListPlaylistSummaries(r.Context())
	if err != nil {
		http.Error(w, "Interná chyba servera", http.StatusInternalServerError)

		return
	}

	admintemplates.AdminPlaylists(rows, csrf).Render(r.Context(), w)
}

// Create adds an empty playlist and opens it for editing.
func (h *PlaylistsHandler) Create(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		h.createFailed(w, r, "Nepodarilo sa spracovať formulár, skús to znova.")

		return
	}

	name, description, gap, errMsg := parsePlaylistForm(r)
	if errMsg != "" {
		h.createFailed(w, r, errMsg)

		return
	}

	created, err := h.queries.CreatePlaylist(r.Context(), db.CreatePlaylistParams{Name: name, Description: description, GapSeconds: gap})
	if err != nil {
		h.createFailed(w, r, "Playlist sa nepodarilo uložiť, skús to znova.")

		return
	}

	htmx.Redirect(w, r, playlistPath(created.ID))
}

// EditPage renders the playlist editor.
func (h *PlaylistsHandler) EditPage(w http.ResponseWriter, r *http.Request) {
	csrf, _ := auth.CsrfFromRequest(r)

	row, ok := h.findPlaylist(w, r)
	if !ok {
		return
	}

	data, err := h.workspace(r, row)
	if err != nil {
		http.Error(w, "Interná chyba servera", http.StatusInternalServerError)

		return
	}

	admintemplates.AdminPlaylistEdit(row, data, csrf).Render(r.Context(), w)
}

// Update saves name, description and the pause between songs and
// returns the refreshed workspace (the totals depend on the pause).
func (h *PlaylistsHandler) Update(w http.ResponseWriter, r *http.Request) {
	row, ok := h.findPlaylist(w, r)
	if !ok {
		return
	}

	if err := r.ParseForm(); err != nil {
		h.mutationFailed(w, r, row, "Nepodarilo sa spracovať formulár, skús to znova.")

		return
	}

	name, description, gap, errMsg := parsePlaylistForm(r)
	if errMsg != "" {
		h.mutationFailed(w, r, row, errMsg)

		return
	}

	updated, err := h.queries.UpdatePlaylist(r.Context(), db.UpdatePlaylistParams{
		Name: name, Description: description, GapSeconds: gap, ID: row.ID,
	})
	if err != nil {
		h.mutationFailed(w, r, row, "Playlist sa nepodarilo uložiť, skús to znova.")

		return
	}

	if !htmx.IsHtmxRequest(r) {
		htmx.Redirect(w, r, playlistPath(updated.ID))

		return
	}

	h.renderWorkspace(w, r, updated, "Playlist uložený.")
}

// Delete removes a playlist (its songs stay in the library). The htmx
// swap deletes the row client-side.
func (h *PlaylistsHandler) Delete(w http.ResponseWriter, r *http.Request) {
	row, ok := h.findPlaylist(w, r)
	if !ok {
		return
	}

	if err := h.queries.DeletePlaylist(r.Context(), row.ID); err != nil {
		http.Error(w, "Interná chyba servera", http.StatusInternalServerError)

		return
	}

	if !htmx.IsHtmxRequest(r) {
		htmx.Redirect(w, r, "/admin/playlists")

		return
	}

	htmx.Toast(w, "Playlist zmazaný.")
}

// AddItem puts a library song into the playlist, at the end of the main
// set or (extra=1) of the extras.
func (h *PlaylistsHandler) AddItem(w http.ResponseWriter, r *http.Request) {
	row, ok := h.findPlaylist(w, r)
	if !ok {
		return
	}

	if err := r.ParseForm(); err != nil {
		h.mutationFailed(w, r, row, "Nepodarilo sa spracovať formulár, skús to znova.")

		return
	}

	songID, err := strconv.ParseInt(r.FormValue("song_id"), 10, 64)
	if err != nil || songID <= 0 {
		h.mutationFailed(w, r, row, "Skladba sa nenašla.")

		return
	}

	if _, err := h.queries.GetSongByID(r.Context(), songID); err != nil {
		h.mutationFailed(w, r, row, "Skladba sa nenašla.")

		return
	}

	err = playlists.AddSong(r.Context(), h.queries, row.ID, songID, r.FormValue("extra") == "1")
	if errors.Is(err, playlists.ErrDuplicate) {
		h.mutationFailed(w, r, row, "Táto skladba už v playliste je.")

		return
	}

	if err != nil {
		h.mutationFailed(w, r, row, "Skladbu sa nepodarilo pridať, skús to znova.")

		return
	}

	h.mutated(w, r, row, "Skladba pridaná.")
}

// RemoveItem takes a song out of the playlist.
func (h *PlaylistsHandler) RemoveItem(w http.ResponseWriter, r *http.Request) {
	row, ok := h.findPlaylist(w, r)
	if !ok {
		return
	}

	itemID, err := strconv.ParseInt(r.PathValue("item"), 10, 64)
	if err != nil || itemID <= 0 {
		h.mutationFailed(w, r, row, "Skladba sa v playliste nenašla.")

		return
	}

	if err := playlists.RemoveItem(r.Context(), h.queries, row.ID, itemID); err != nil {
		h.mutationFailed(w, r, row, "Skladbu sa nepodarilo odobrať, skús to znova.")

		return
	}

	h.mutated(w, r, row, "Skladba odobraná.")
}

// MoveItem moves a song over the line: extra=1 to the extras, extra=0
// back to the main set.
func (h *PlaylistsHandler) MoveItem(w http.ResponseWriter, r *http.Request) {
	row, ok := h.findPlaylist(w, r)
	if !ok {
		return
	}

	if err := r.ParseForm(); err != nil {
		h.mutationFailed(w, r, row, "Nepodarilo sa spracovať formulár, skús to znova.")

		return
	}

	itemID, err := strconv.ParseInt(r.PathValue("item"), 10, 64)
	if err != nil || itemID <= 0 {
		h.mutationFailed(w, r, row, "Skladba sa v playliste nenašla.")

		return
	}

	if _, err := h.queries.GetPlaylistItem(r.Context(), db.GetPlaylistItemParams{ID: itemID, PlaylistID: row.ID}); err != nil {
		h.mutationFailed(w, r, row, "Skladba sa v playliste nenašla.")

		return
	}

	if err := playlists.SetExtra(r.Context(), h.queries, row.ID, itemID, r.FormValue("extra") == "1"); err != nil {
		h.mutationFailed(w, r, row, "Skladbu sa nepodarilo presunúť, skús to znova.")

		return
	}

	h.mutated(w, r, row, "Skladba presunutá.")
}

// Reorder saves the order of the main set (group=main) or of the extras
// (group=extra) sent by drag & drop as repeated "id" fields (item ids).
func (h *PlaylistsHandler) Reorder(w http.ResponseWriter, r *http.Request) {
	row, ok := h.findPlaylist(w, r)
	if !ok {
		return
	}

	if err := r.ParseForm(); err != nil {
		h.mutationFailed(w, r, row, "Poradie sa nepodarilo uložiť, skús to znova.")

		return
	}

	group := r.FormValue("group")
	if group != "main" && group != "extra" {
		h.mutationFailed(w, r, row, "Poradie sa nepodarilo uložiť, skús to znova.")

		return
	}

	ids := make([]int64, 0, len(r.Form["id"]))

	for _, raw := range r.Form["id"] {
		id, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
		if err != nil || id <= 0 {
			h.mutationFailed(w, r, row, "Poradie sa nepodarilo uložiť, skús to znova.")

			return
		}

		ids = append(ids, id)
	}

	err := playlists.ReorderGroup(r.Context(), h.queries, row.ID, group == "extra", ids)
	if errors.Is(err, playlists.ErrStale) {
		h.mutationFailed(w, r, row, "Zoznam sa medzitým zmenil, obnov stránku a skús znova.")

		return
	}

	if err != nil {
		h.mutationFailed(w, r, row, "Poradie sa nepodarilo uložiť, skús to znova.")

		return
	}

	h.mutated(w, r, row, "Poradie uložené.")
}

// PDF renders the printable playlist.
func (h *PlaylistsHandler) PDF(w http.ResponseWriter, r *http.Request) {
	row, ok := h.findPlaylist(w, r)
	if !ok {
		return
	}

	items, err := h.queries.ListPlaylistItems(r.Context(), row.ID)
	if err != nil {
		http.Error(w, "Interná chyba servera", http.StatusInternalServerError)

		return
	}

	var buf bytes.Buffer
	if err := playlists.RenderPDF(&buf, playlists.Load(row, items)); err != nil {
		http.Error(w, "PDF sa nepodarilo vytvoriť.", http.StatusInternalServerError)

		return
	}

	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", `inline; filename="`+pdfFilename(row.Name)+`"`)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(buf.Bytes())
}

// mutated answers a successful editor change: the refreshed workspace
// plus a toast for htmx, a redirect back to the editor otherwise.
func (h *PlaylistsHandler) mutated(w http.ResponseWriter, r *http.Request, row db.Playlist, toast string) {
	if !htmx.IsHtmxRequest(r) {
		htmx.Redirect(w, r, playlistPath(row.ID))

		return
	}

	h.renderWorkspace(w, r, row, toast)
}

// mutationFailed answers a failed editor change: a toast plus the
// unchanged workspace for htmx, a plain error otherwise.
func (h *PlaylistsHandler) mutationFailed(w http.ResponseWriter, r *http.Request, row db.Playlist, msg string) {
	if !htmx.IsHtmxRequest(r) {
		http.Error(w, msg, http.StatusBadRequest)

		return
	}

	h.renderWorkspace(w, r, row, msg)
}

func (h *PlaylistsHandler) createFailed(w http.ResponseWriter, r *http.Request, msg string) {
	if !htmx.IsHtmxRequest(r) {
		http.Error(w, msg, http.StatusBadRequest)

		return
	}

	htmx.Toast(w, msg)
}

// renderWorkspace renders the editor workspace (totals, both song lists
// and the song picker) with a toast.
func (h *PlaylistsHandler) renderWorkspace(w http.ResponseWriter, r *http.Request, row db.Playlist, toast string) {
	// Reload: the playlist row may have changed (gap) or just be stale.
	fresh, err := h.queries.GetPlaylistByID(r.Context(), row.ID)
	if err != nil {
		http.Error(w, "Interná chyba servera", http.StatusInternalServerError)

		return
	}

	data, err := h.workspace(r, fresh)
	if err != nil {
		http.Error(w, "Interná chyba servera", http.StatusInternalServerError)

		return
	}

	htmx.Toast(w, toast)
	admintemplates.AdminPlaylistWorkspace(data).Render(r.Context(), w)
}

// workspace loads the playlist with its songs and the library songs
// that are not in it yet.
func (h *PlaylistsHandler) workspace(r *http.Request, row db.Playlist) (admintemplates.PlaylistWorkspace, error) {
	items, err := h.queries.ListPlaylistItems(r.Context(), row.ID)
	if err != nil {
		return admintemplates.PlaylistWorkspace{}, err
	}

	songs, err := h.queries.ListSongs(r.Context())
	if err != nil {
		return admintemplates.PlaylistWorkspace{}, err
	}

	used := make(map[int64]struct{}, len(items))
	for _, it := range items {
		used[it.SongID] = struct{}{}
	}

	available := make([]db.Song, 0, len(songs))

	for _, s := range songs {
		if _, ok := used[s.ID]; !ok {
			available = append(available, s)
		}
	}

	return admintemplates.PlaylistWorkspace{
		Playlist:    playlists.Load(row, items),
		Available:   available,
		LibrarySize: len(songs),
	}, nil
}

// findPlaylist loads the playlist addressed by the {id} path value,
// writing 404 when the id is invalid or the playlist does not exist.
func (h *PlaylistsHandler) findPlaylist(w http.ResponseWriter, r *http.Request) (db.Playlist, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.Error(w, "Playlist sa nenašiel.", http.StatusNotFound)

		return db.Playlist{}, false
	}

	row, err := h.queries.GetPlaylistByID(r.Context(), id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			http.Error(w, "Playlist sa nenašiel.", http.StatusNotFound)

			return db.Playlist{}, false
		}

		http.Error(w, "Interná chyba servera", http.StatusInternalServerError)

		return db.Playlist{}, false
	}

	return row, true
}

func playlistPath(id int64) string {
	return "/admin/playlists/" + strconv.FormatInt(id, 10)
}

// parsePlaylistForm validates the playlist form: cleaned name,
// description and pause between songs, or a Slovak error message.
func parsePlaylistForm(r *http.Request) (string, string, int64, string) {
	name, ok := playlists.ValidateName(r.FormValue("name"))
	if !ok {
		if strings.TrimSpace(r.FormValue("name")) == "" {
			return "", "", 0, "Zadaj názov playlistu."
		}

		return "", "", 0, "Názov je príliš dlhý (max 120 znakov)."
	}

	description, ok := playlists.ValidateDescription(r.FormValue("description"))
	if !ok {
		return "", "", 0, "Popis je príliš dlhý (max 600 znakov)."
	}

	gap, ok := playlists.ParseGap(r.FormValue("gap_seconds"))
	if !ok {
		return "", "", 0, "Pauza medzi skladbami musí byť 0 až 600 sekúnd."
	}

	return name, description, gap, ""
}

// asciiFold maps the Slovak and Czech letters to ASCII for file names.
var asciiFold = strings.NewReplacer(
	"á", "a", "ä", "a", "č", "c", "ď", "d", "é", "e", "ě", "e", "í", "i", "ĺ", "l", "ľ", "l",
	"ň", "n", "ó", "o", "ô", "o", "ö", "o", "ŕ", "r", "ř", "r", "š", "s", "ť", "t", "ú", "u",
	"ů", "u", "ü", "u", "ý", "y", "ž", "z",
)

// pdfFilename builds a safe download name from the playlist name:
// ASCII letters and digits (diacritics folded), everything else becomes
// a dash.
func pdfFilename(name string) string {
	var b strings.Builder

	dash := false

	for _, r := range asciiFold.Replace(strings.ToLower(name)) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)

			dash = false
		case !dash && b.Len() > 0:
			b.WriteByte('-')

			dash = true
		}
	}

	base := strings.Trim(b.String(), "-")
	if base == "" {
		base = "playlist"
	}

	return base + ".pdf"
}

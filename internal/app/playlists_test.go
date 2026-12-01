package app_test

import (
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/tgustinak/poh-web/internal/auth"
)

var itemIDPattern = regexp.MustCompile(`<li data-id="(\d+)"`)

// adminDo sends an authenticated admin request (htmx unless plain) and
// returns the response with its body already read.
func adminDo(t *testing.T, client *http.Client, base, method, path string, form url.Values, htmx bool) (*http.Response, string) {
	t.Helper()

	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}

	req, err := http.NewRequest(method, base+path, body)
	if err != nil {
		t.Fatalf("create request: %v", err)
	}

	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}

	if htmx {
		req.Header.Set("HX-Request", "true")
	}

	req.Header.Set(auth.CsrfHeaderName, jarCookie(t, client, base, auth.CsrfCookieName))

	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}

	return resp, readBody(t, resp)
}

func itemIDs(body string) []string {
	var ids []string
	for _, m := range itemIDPattern.FindAllStringSubmatch(body, -1) {
		ids = append(ids, m[1])
	}

	return ids
}

func TestAdminPlaylistsFlow(t *testing.T) {
	server, _, _ := testServer(t)
	client := testClient(t)

	assertRedirect(t, postLogin(t, client, server.URL, testAdminEmail, testAdminPassword, false), "/admin/dashboard")

	// Song library.
	for _, s := range []struct{ title, duration string }{
		{"Čakať v rade", "3:30"}, {"Blázon", "4:10"}, {"Intro", "0:45"},
	} {
		resp, _ := adminDo(t, client, server.URL, http.MethodPost, "/admin/songs",
			url.Values{"title": {s.title}, "duration": {s.duration}}, true)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("create song %q: %d", s.title, resp.StatusCode)
		}
	}

	resp, body := adminDo(t, client, server.URL, http.MethodPost, "/admin/songs",
		url.Values{"title": {"Zlá"}, "duration": {"3:75"}}, true)
	if resp.StatusCode != http.StatusOK || strings.Contains(body, "Zlá") {
		t.Fatalf("expected invalid duration to be rejected, got %d", resp.StatusCode)
	}

	_, body = adminDo(t, client, server.URL, http.MethodGet, "/admin/songs", nil, false)
	for _, want := range []string{"Čakať v rade", "3:30", "Blázon", "4:10", "Intro", "0:45", "3 skladby"} {
		if !strings.Contains(body, want) {
			t.Fatalf("expected songs page to contain %q", want)
		}
	}

	// Playlist: plain post redirects to the editor.
	resp, _ = adminDo(t, client, server.URL, http.MethodPost, "/admin/playlists",
		url.Values{"name": {"Koncert Trenčín"}, "description": {"Klub Lúč"}, "gap_seconds": {"20"}}, false)
	loc := resp.Header.Get("Location")
	if resp.StatusCode != http.StatusSeeOther || !strings.HasPrefix(loc, "/admin/playlists/") {
		t.Fatalf("expected redirect to the editor, got %d %q", resp.StatusCode, loc)
	}

	_, body = adminDo(t, client, server.URL, http.MethodGet, loc, nil, false)

	songIDs := regexp.MustCompile(`hx-vals="\{&#34;song_id&#34;:&#34;(\d+)&#34;\}"`).FindAllStringSubmatch(body, -1)
	if len(songIDs) != 3 {
		t.Fatalf("expected 3 songs to pick from, got %d", len(songIDs))
	}

	add := func(songID, extra string) string {
		t.Helper()

		form := url.Values{"song_id": {songID}}
		if extra != "" {
			form.Set("extra", extra)
		}

		resp, body := adminDo(t, client, server.URL, http.MethodPost, loc+"/items", form, true)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("add song %s: %d", songID, resp.StatusCode)
		}

		return body
	}

	add(songIDs[0][1], "")
	add(songIDs[1][1], "")
	body = add(songIDs[2][1], "1")

	// 3 songs: 3:30 + 4:10 + 0:45 = 8:25, two 20 s pauses = 9:05.
	for _, want := range []string{"9:05", "2 v sete + 1 extra", "vrátane 20 s pauzy"} {
		if !strings.Contains(body, want) {
			t.Fatalf("expected workspace to contain %q, got:\n%s", want, body)
		}
	}

	// A song can be in a playlist only once: toast, nothing added.
	resp, body = adminDo(t, client, server.URL, http.MethodPost, loc+"/items", url.Values{"song_id": {songIDs[0][1]}}, true)
	if resp.StatusCode != http.StatusOK || !strings.Contains(resp.Header.Get("HX-Trigger"), "showToast") {
		t.Fatalf("expected a duplicate toast, got %d %q", resp.StatusCode, resp.Header.Get("HX-Trigger"))
	}

	ids := itemIDs(body)
	if len(ids) != 3 {
		t.Fatalf("expected 3 items, got %v", ids)
	}

	main, extra := ids[:2], ids[2]

	// Reorder the main set.
	resp, body = adminDo(t, client, server.URL, http.MethodPost, loc+"/reorder",
		url.Values{"group": {"main"}, "id": {main[1], main[0]}}, true)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("reorder: %d", resp.StatusCode)
	}

	if got := itemIDs(body); strings.Join(got, ",") != strings.Join([]string{main[1], main[0], extra}, ",") {
		t.Fatalf("unexpected order after reorder: %v", got)
	}

	// A stale (incomplete) order is rejected and changes nothing.
	_, body = adminDo(t, client, server.URL, http.MethodPost, loc+"/reorder",
		url.Values{"group": {"main"}, "id": {main[0]}}, true)
	if got := itemIDs(body); strings.Join(got, ",") != strings.Join([]string{main[1], main[0], extra}, ",") {
		t.Fatalf("stale reorder must not change anything, got %v", got)
	}

	// Move the first main song over the line: it becomes the first extra.
	_, body = adminDo(t, client, server.URL, http.MethodPut, loc+"/items/"+main[1], url.Values{"extra": {"1"}}, true)
	if got := itemIDs(body); strings.Join(got, ",") != strings.Join([]string{main[0], main[1], extra}, ",") {
		t.Fatalf("unexpected order after move: %v", got)
	}

	if !strings.Contains(body, "1 v sete + 2 extra") {
		t.Fatalf("expected 1 + 2 split after move")
	}

	// PDF.
	resp, pdf := adminDo(t, client, server.URL, http.MethodGet, loc+"/pdf", nil, false)
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "application/pdf" {
		t.Fatalf("expected a PDF, got %d %q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}

	if !strings.HasPrefix(pdf, "%PDF-") {
		t.Fatalf("response is not a PDF: %.20q", pdf)
	}

	if !strings.Contains(resp.Header.Get("Content-Disposition"), "koncert-trencin.pdf") {
		t.Fatalf("unexpected filename: %q", resp.Header.Get("Content-Disposition"))
	}

	// Remove an item.
	_, body = adminDo(t, client, server.URL, http.MethodDelete, loc+"/items/"+extra, nil, true)
	if got := itemIDs(body); len(got) != 2 {
		t.Fatalf("expected 2 items after remove, got %v", got)
	}

	// Deleting a song takes it out of the playlist as well.
	_, body = adminDo(t, client, server.URL, http.MethodGet, "/admin/songs", nil, false)
	songRowID := regexp.MustCompile(`/admin/songs/(\d+)/edit`).FindStringSubmatch(body)[1]

	resp, _ = adminDo(t, client, server.URL, http.MethodDelete, "/admin/songs/"+songRowID, nil, true)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("delete song: %d", resp.StatusCode)
	}

	// Delete the playlist.
	resp, _ = adminDo(t, client, server.URL, http.MethodDelete, loc, nil, true)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("delete playlist: %d", resp.StatusCode)
	}

	resp, _ = adminDo(t, client, server.URL, http.MethodGet, loc+"/pdf", nil, false)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 for the deleted playlist, got %d", resp.StatusCode)
	}
}

func TestPlaylistPDFRequiresLogin(t *testing.T) {
	server, _, _ := testServer(t)
	client := testClient(t)

	resp, err := client.Get(server.URL + "/admin/playlists/1/pdf")
	if err != nil {
		t.Fatalf("get pdf: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusOK {
		t.Fatal("expected the PDF to require a login")
	}
}

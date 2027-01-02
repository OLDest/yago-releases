package subsonic

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"yago/internal/music"
)

func TestServerPlaylistEditsAreDeltas(t *testing.T) {
	const record = `"id":"test/1","name":"Старый","owner":"user","songCount":4,"changed":"v3"`
	const entries = `"entry":[{"id":"dup"},{"id":"skip","isVideo":true},{"id":"two"},{"id":"dup"}]`
	changes := make(chan url.Values, 8)
	c := fixture(t, func(method string, q url.Values) string {
		switch method {
		case "getPlaylists":
			return `"playlists":{"playlist":[{` + record + `}]}`
		case "getPlaylist":
			if q.Get("id") != "test/1" {
				t.Error("playlist ID changed")
			}
			return `"playlist":{` + record + `,` + entries + `}`
		default:
			q.Set("method", method)
			changes <- q
			return ""
		}
	})
	ctx := t.Context()
	p, tracks, err := c.PlaylistDetails(ctx, c.id("test/1"))
	if err != nil || len(tracks) != 3 || p.Changed != "v3" || p.ReadOnly {
		t.Fatal(p, tracks, err)
	}
	ids := []music.ID{tracks[0].ID, tracks[1].ID, tracks[2].ID}
	check := func(err error, want url.Values) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		select {
		case q := <-changes:
			for _, k := range []string{"u", "s", "t", "v", "c", "f"} {
				q.Del(k)
			}
			if q.Encode() != want.Encode() {
				t.Errorf("got %v want %v", q, want)
			}
		default:
			t.Fatal("missing edit")
		}
	}
	check(c.CreatePlaylist(ctx, " Новый ", ""), url.Values{"method": {"createPlaylist"}, "name": {"Новый"}})
	check(c.CreatePlaylist(ctx, "A + B", ids[0]), url.Values{"method": {"createPlaylist"}, "name": {"A + B"}, "songId": {"dup"}})
	check(c.RenamePlaylist(ctx, p, "Переименован"), url.Values{"method": {"updatePlaylist"}, "playlistId": {"test/1"}, "name": {"Переименован"}})
	check(c.AddPlaylistTrack(ctx, p, c.id("new/song")), url.Values{"method": {"updatePlaylist"}, "playlistId": {"test/1"}, "songIdToAdd": {"new/song"}})
	check(c.RemovePlaylistTrack(ctx, p, ids, 2), url.Values{"method": {"updatePlaylist"}, "playlistId": {"test/1"}, "songIndexToRemove": {"3"}})
	check(c.DeletePlaylist(ctx, p), url.Values{"method": {"deletePlaylist"}, "id": {"test/1"}})
	if err := c.CreatePlaylist(ctx, "СТАРЫЙ", ""); !errors.Is(err, errPlaylistExists) {
		t.Fatal("would overwrite", err)
	}
	if err := c.AddPlaylistTrack(ctx, p, ids[1]); !errors.Is(err, errSongExists) {
		t.Fatal("duplicate", err)
	}
	if err := c.AddPlaylistTrack(ctx, p, "subsonic-elsewhere-X"); !errors.Is(err, errID) {
		t.Fatal("foreign track", err)
	}
	ids[1] = c.id("changed")
	if err := c.RemovePlaylistTrack(ctx, p, ids, 2); !errors.Is(err, errPlaylistChanged) {
		t.Fatal("stale rows", err)
	}
	p.Changed = "v2"
	if err := c.DeletePlaylist(ctx, p); !errors.Is(err, errPlaylistChanged) {
		t.Fatal("stale revision", err)
	}
	if len(changes) != 0 {
		t.Fatal("unexpected write")
	}
}

func TestServerPlaylistRightsAndPaging(t *testing.T) {
	var entries []string
	for i := 0; i <= music.PageSize; i++ {
		entries = append(entries, fmt.Sprintf(`{"id":"%d"}`, i))
	}
	c := fixture(t, func(method string, q url.Values) string {
		switch method {
		case "getPlaylists":
			return `"playlists":{"playlist":[{"id":"a","readonly":true},{"id":"b","owner":"other"}]}`
		case "getPlaylist":
			return `"playlist":{"id":"a","name":"list","readonly":true,"entry":[` + strings.Join(entries, ",") + `]}`
		default:
			t.Error("write to read-only playlist")
			return ""
		}
	})
	lists, err := c.Playlists(t.Context(), "")
	if err != nil || len(lists) != 2 || !lists[0].ReadOnly || !lists[1].ReadOnly {
		t.Fatal(lists, err)
	}
	p := lists[0]
	p.ReadOnly = false
	if err := c.DeletePlaylist(t.Context(), p); !errors.Is(err, errPlaylistReadOnly) {
		t.Fatal(err)
	}
	for page := 0; page <= 1; page++ {
		tracks, more, err := c.PlaylistPage(t.Context(), p.Kind, page)
		if err != nil || more != (page == 0) || page == 0 && len(tracks) != music.PageSize || page == 1 && (len(tracks) != 1 || tracks[0].ID != c.id(music.ID(fmt.Sprint(music.PageSize)))) {
			t.Fatal(page, tracks, more, err)
		}
	}
}

func TestServerPlaylistNoReplayOrPrivateErrors(t *testing.T) {
	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/rest/getPlaylists.view" {
			fmt.Fprint(w, `{"subsonic-response":{"status":"ok","playlists":{}}}`)
			return
		}
		attempts.Add(1)
		if r.Method != http.MethodPost {
			t.Error("write must not be sent as GET")
		}
		fmt.Fprint(w, `{"subsonic-response":{"status":"failed","error":{"code":50,"message":"secret"}}}`)
	}))
	defer srv.Close()
	c, err := New(srv.URL, "user", password)
	if err != nil {
		t.Fatal(err)
	}
	err = c.CreatePlaylist(t.Context(), "test", "")
	if err == nil || attempts.Load() != 1 || strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), srv.URL) {
		t.Fatal(err)
	}
}
